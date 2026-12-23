package app

import (
	"errors"
	"image"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/units"

	"tuios.dev/ui/kit"
)

type ckImageView struct {
	imgs                         []*composer.Image
	idx                          int
	who                          string
	from                         string
	saved                        map[int]string
	box                          overlay.Rect
	cols, rows                   int
	mode                         composer.PreviewMode
	boxX, boxY                   int
	placeX, plcY                 int
	zoom                         picZoom
	fitCols, fitRows             int
	key                          previewKey
	crop                         image.Rectangle
	ph                           bool
	phCols, phRows, phCol, phRow int
}

// CockpitImageOpen reports whether the image view is up.
func (m *OS) CockpitImageOpen() bool { return m.ShowInbox && m.Inbox.ck.img != nil }

func (m *OS) cockpitOpenImage(i int) tea.Cmd {
	ed := m.Inbox.reply.editor
	if ed == nil {
		return nil
	}
	imgs := ckDraftImages(ed.comp)
	if i < 0 || i >= len(imgs) {
		return nil
	}
	m.Inbox.ck.img = &ckImageView{imgs: imgs, idx: i, who: ed.who, saved: map[int]string{}}
	m.cockpitTouch()
	return m.CockpitImagePicture()
}

// CockpitImageKey handles a key while the image view is up.
func (m *OS) CockpitImageKey(key string) tea.Cmd {
	v := m.Inbox.ck.img
	if v == nil {
		return nil
	}
	m.cockpitTouch()
	switch key {
	case "esc", "q":
		m.cockpitCloseImage()
	case "left", "h":
		if !m.cockpitImageZoom("column_left") {
			v.idx, v.zoom = (v.idx-1+len(v.imgs))%len(v.imgs), picZoom{}
		}
	case "right", "l":
		if !m.cockpitImageZoom("column_right") {
			v.idx, v.zoom = (v.idx+1)%len(v.imgs), picZoom{}
		}
	case "up", "k":
		m.cockpitImageZoom("line_up")
	case "down", "j":
		m.cockpitImageZoom("line_down")
	case "+", "=":
		m.cockpitImageZoom("zoom_in")
	case "-", "_":
		m.cockpitImageZoom("zoom_out")
	case "0":
		m.cockpitImageZoom("zoom_fit")
	case "1":
		m.cockpitImageZoom("zoom_actual")
	case "o":
		return m.replyOpenImage(v.imgs[v.idx])
	case "s":
		if path := m.cockpitSaveImage(); path != "" {
			m.ShowNotification("Saved to "+path, "success", m.Settings.NotificationDuration)
		}
	case "c":
		if path := m.cockpitSaveImage(); path != "" {
			cmd := m.CopyToClipboard(path)
			m.ShowNotification("Saved to "+path+". The path is copied.", "success", m.Settings.NotificationDuration)
			return cmd
		}
	}
	return nil
}

func (m *OS) cockpitCloseImage() {
	m.Inbox.ck.img = nil
	m.cockpitTouch()
}

func (m *OS) cockpitImageClick(x, y int) {
	v := m.Inbox.ck.img
	switch {
	case !v.box.Contains(x, y):
		m.cockpitCloseImage()
	case v.zoom.Scale > 0:
		v.zoom.Press(x, y)
	}
}

func (m *OS) cockpitImageGeom(w, h int) (quickLookZoomGeom, bool) {
	v := m.Inbox.ck.img
	img := v.imgs[v.idx]
	if v.mode != composer.PreviewPixels || img.Width <= 0 || img.Height <= 0 || v.fitCols <= 0 {
		return quickLookZoomGeom{}, false
	}
	margin := ckImageMargin(w)
	var g quickLookZoomGeom
	g.Cols, g.Rows = max(w-2*margin-4, 1), max(h-7, 3)-2
	g.CellW, g.CellH = m.quickLookCell()
	g.PicW, g.PicH = float64(img.Width), float64(img.Height)
	g.Fit = min(float64(v.fitCols*g.CellW)/g.PicW, float64(v.fitRows*g.CellH)/g.PicH)
	g.Max = max(kit.ZoomMax, g.Fit*kit.ZoomStep*kit.ZoomStep)
	if v.ph {
		g.Max = min(g.Max, float64(placeholderMaxCells*g.CellW)/g.PicW, float64(placeholderMaxCells*g.CellH)/g.PicH)
	}
	return g, g.Fit > 0 && g.Max > g.Fit*1.001
}

func (m *OS) cockpitImageGeomNow() (quickLookZoomGeom, bool) {
	res := m.viewReserve()
	return m.cockpitImageGeom(m.GetRenderWidth(), m.GetRenderHeight()-res.Top-res.Bottom)
}

func (m *OS) cockpitImageZoom(act string) bool {
	v := m.Inbox.ck.img
	g, ok := m.cockpitImageGeomNow()
	if !ok {
		return false
	}
	ok, fit := g.act(&v.zoom, act)
	if fit {
		v.zoom = picZoom{}
	}
	return ok
}

func (m *OS) cockpitImageWheel(x, y int, up bool) {
	v := m.Inbox.ck.img
	g, ok := m.cockpitImageGeomNow()
	if !ok || !v.box.Contains(x, y) {
		return
	}
	bx, by := (float64(x-v.boxX)+0.5)*float64(g.CellW), (float64(y-v.boxY)+0.5)*float64(g.CellH)
	if !g.wheel(&v.zoom, bx, by, up) {
		v.zoom = picZoom{}
	}
	m.cockpitTouch()
}

// CockpitImageDrag moves the zoomed picture with the pointer while a press
// on it is held. It reports whether one is.
func (m *OS) CockpitImageDrag(x, y int) bool {
	if !m.CockpitImageOpen() || !m.Inbox.ck.img.zoom.Dragging() {
		return false
	}
	v := m.Inbox.ck.img
	g, ok := m.cockpitImageGeomNow()
	if !ok || v.zoom.Scale <= 0 {
		v.zoom.Release()
		return false
	}
	g.DragTo(&v.zoom.Zoom, x, y)
	m.cockpitTouch()
	return true
}

// CockpitImageDragging reports whether a press on the zoomed picture is held.
func (m *OS) CockpitImageDragging() bool {
	return m.CockpitImageOpen() && m.Inbox.ck.img.zoom.Dragging()
}

// CockpitImageRelease ends a drag of the picture. It reports whether one was
// going on.
func (m *OS) CockpitImageRelease() bool {
	if !m.CockpitImageDragging() {
		return false
	}
	m.Inbox.ck.img.zoom.Release()
	return true
}

func (m *OS) cockpitSaveImage() string {
	v := m.Inbox.ck.img
	if path, ok := v.saved[v.idx]; ok {
		return path
	}
	cfg := config.ScreenshotConfig{}
	if m.UserConfig != nil {
		cfg = m.UserConfig.Screenshot
	}
	dir := cfg.ResolveDirectory()
	img := v.imgs[v.idx]
	name := img.Name
	if name == "" {
		name = "tuios-image-" + time.Now().Format("20060102-150405") + "." + img.Format
	}
	path, err := ckWriteNew(dir, filepath.Base(name), img.Data)
	if err != nil {
		m.ShowNotification("tuios cannot save the image: "+err.Error(), "error", m.Settings.NotificationDuration)
		return ""
	}
	v.saved[v.idx] = path
	return path
}

func ckWriteNew(dir, name string, data []byte) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	for i := 0; ; i++ {
		path := filepath.Join(dir, name)
		if i > 0 {
			path = filepath.Join(dir, strconv.Itoa(i)+"-"+name)
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) && i < 1000 {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return path, err
	}
}

func (m *OS) drawImageView(c *ckCanvas, l ckLook, top int) {
	v := m.Inbox.ck.img
	pal := l.pal
	img := v.imgs[v.idx]
	margin := ckImageMargin(c.w)
	x0, x1 := margin, c.w-margin
	y := 1
	head := []ckSeg{{t: l.g(ckGlyphImage) + " ", fg: pal.FgMute}, {t: ckImageName(img, v.idx), fg: pal.Fg, attrs: ckBold},
		{t: "   " + ckImageSize(img), fg: pal.FgDim}, {t: "   " + units.Bytes(int64(len(img.Data))), fg: pal.FgDim}}
	if v.from != "" {
		head = append(head, ckSeg{t: "   " + v.from, fg: pal.FgMute})
	} else if v.who != "" {
		head = append(head, ckSeg{t: "   pasted by you for " + v.who, fg: pal.FgMute})
	}
	rx := c.textR(x1, y, ckSeg{t: strconv.Itoa(v.idx+1) + " of " + strconv.Itoa(len(v.imgs)) + "   ", fg: pal.FgMute},
		ckSeg{t: "esc", fg: pal.AccentBright, attrs: ckBold}, ckSeg{t: " close", fg: pal.FgMute})
	c.text(x0, y, rx-2, head...)

	ay, ah := 3, max(c.h-7, 3)
	c.fill(x0, ay, x1-x0, ah, l.panel)
	p := m.replyPreviewer()
	m.cockpitImageLayout(c.w, c.h, top)
	px, py, cols, rows := v.placeX, v.plcY-top, v.cols, v.rows
	switch {
	case img.Width <= 0 || img.Height <= 0:
		msg := "tuios cannot draw this image."
		if p.CanOpen() {
			msg += " o opens it in the viewer."
		}
		c.text(max(x0+2, (c.w-len(msg))/2), ay+ah/2, x1-2, ckSeg{t: msg, fg: pal.FgDim})
	case v.ph:
		id := p.placeholderID(v.key)
		for i := range rows {
			c.draw(px, py+i, cols, placeholderLineAt(id, v.phRow+i, v.phCol, cols))
		}
	case v.mode == composer.PreviewCells:
		k := p.cellsKey(img, cols, rows)
		p.mu.Lock()
		pic := p.pics[k]
		p.mu.Unlock()
		if pic != nil {
			for i, s := range pic.lines {
				c.draw(px, py+i, cols, s)
			}
		}
	case v.mode == composer.PreviewText:
		msg := "This terminal cannot draw the picture."
		if p.CanOpen() {
			msg += " o opens it in the viewer."
		}
		c.text(max(x0+2, (c.w-len(msg))/2), ay+ah/2, x1-2, ckSeg{t: msg, fg: pal.FgDim})
	}

	fy := c.h - 2
	var hints []ckSeg
	key := func(k, words string) {
		hints = append(hints, ckSeg{t: k, fg: pal.AccentBright, attrs: ckBold}, ckSeg{t: " " + words + "   ", fg: pal.FgMute})
	}
	if p.CanOpen() {
		key("o", "open in viewer")
	}
	key("c", "copy path")
	key("s", "save")
	zoomed := v.zoom.Scale > 0
	if len(v.imgs) > 1 && !zoomed {
		key(chromekit.ArrowLeft()+" "+chromekit.ArrowRight(), "other images")
	}
	if _, ok := m.cockpitImageGeom(c.w, c.h); ok {
		key("+ -", zoomLabel(v.zoom.Scale))
	}
	if zoomed {
		key("0", "fit")
		key("h j k l", "move")
	}
	rx = c.textR(x1, fy, ckSeg{t: "Click outside the picture to close it.", fg: pal.FgMute})
	c.text(x0, fy, rx-2, hints...)
}

func (m *OS) cockpitImageLayout(w, h, top int) {
	v := m.Inbox.ck.img
	margin := ckImageMargin(w)
	ay, ah := 3, max(h-7, 3)
	cw, ch := m.quickLookCell()
	img := v.imgs[v.idx]
	v.mode = m.replyPreviewer().Mode()
	v.ph = v.mode == composer.PreviewPixels && m.threadPlaceholders()
	maxCols, maxRows := w-2*margin-4, ah-2
	if v.ph {
		maxCols, maxRows = min(maxCols, placeholderMaxCells), min(maxRows, placeholderMaxCells)
	}
	cols, rows := ckFitBox(img, maxCols, maxRows, float64(ch)/float64(cw), 1)
	px, py := margin+(w-2*margin-cols)/2, ay+(ah-rows)/2
	v.fitCols, v.fitRows = cols, rows
	v.boxX, v.boxY = margin+2, top+ay+1
	v.key, v.crop = pixelsKey(img, cols, rows), image.Rectangle{}
	v.phCols, v.phRows, v.phCol, v.phRow = cols, rows, 0, 0
	if g, ok := m.cockpitImageGeom(w, h); ok && v.zoom.Scale > 0 {
		s := v.zoom.Scale
		zv, cx, cy := g.view(s, v.zoom.X, v.zoom.Y)
		if v.zoom.heldOK && v.zoom.held.sum == v.key.sum {
			v.key = v.zoom.held
		}
		if !v.ph {
			p := m.replyPreviewer()
			p.mu.Lock()
			zv = g.place(&v.zoom, p.pics[v.key])
			p.mu.Unlock()
		}
		px, py, cols, rows = margin+1+zv.x, ay+zv.y, zv.cols, zv.rows
		if v.ph {
			v.phCols, v.phRows = max(int(g.PicW*s/float64(cw)+0.5), cols), max(int(g.PicH*s/float64(ch)+0.5), rows)
			v.phCol = max(min(int(cx*s/float64(cw)+0.5), v.phCols-cols), 0)
			v.phRow = max(min(int(cy*s/float64(ch)+0.5), v.phRows-rows), 0)
		} else {
			v.crop = zv.crop
		}
	} else if v.zoom.Scale > 0 {
		v.zoom = picZoom{}
	}
	v.box = overlay.Rect{X0: px, Y0: top + py, X1: px + cols, Y1: top + py + rows}
	v.cols, v.rows = cols, rows
	v.placeX, v.plcY = px, top+py
}

func ckImageMargin(w int) int {
	if w >= 120 {
		return 8
	}
	return 2
}

// CockpitImagePicture lays the view out for the screen and prepares its
// picture when it is not ready. The input path calls it after every key and
// click while the agents view is up; it is nil when nothing is to be done.
func (m *OS) CockpitImagePicture() tea.Cmd {
	if !m.CockpitImageOpen() {
		return nil
	}
	res := m.viewReserve()
	m.cockpitImageLayout(m.GetRenderWidth(), m.GetRenderHeight()-res.Top-res.Bottom, res.Top)
	return batchCmds(m.cockpitImagePicture(), m.cockpitImageSharp())
}

func (m *OS) cockpitImageSharp() tea.Cmd {
	v := m.Inbox.ck.img
	if v == nil || v.zoom.Scale <= 0 {
		return nil
	}
	g, ok := m.cockpitImageGeomNow()
	if !ok {
		return nil
	}
	img := v.imgs[v.idx]
	want := quickLookZoomKey(g, v.zoom.Scale, img, v.fitCols, v.fitRows)
	want.edged = !v.ph
	if want == v.zoom.held && v.zoom.heldOK {
		return nil
	}
	p := m.replyPreviewer()
	p.mu.Lock()
	pic := p.pics[want]
	p.mu.Unlock()
	if pic != nil && len(pic.png) > 0 {
		v.zoom.held, v.zoom.heldOK = want, true
		m.cockpitTouch()
		return nil
	}
	return m.prepareKey(img, want, m.cockpitPalette().Panel)
}

func ckFitBox(img *composer.Image, maxCols, maxRows int, aspect, zoom float64) (int, int) {
	if img.Width <= 0 || img.Height <= 0 {
		return max(int(float64(maxCols)*zoom), 1), max(int(float64(maxRows)*zoom), 1)
	}
	ratio := float64(img.Width) / float64(img.Height) * aspect
	rows := float64(maxRows)
	cols := rows * ratio
	if cols > float64(maxCols) {
		cols = float64(maxCols)
		rows = cols / ratio
	}
	return max(int(math.Round(cols*zoom)), 1), max(int(math.Round(rows*zoom)), 1)
}

func (m *OS) cockpitImagePicture() tea.Cmd {
	v := m.Inbox.ck.img
	if v == nil || v.cols <= 0 || v.mode == composer.PreviewText {
		return nil
	}
	p := m.replyPreviewer()
	img := v.imgs[v.idx]
	k := pixelsKey(img, v.fitCols, v.fitRows)
	if v.mode == composer.PreviewCells {
		k = p.cellsKey(img, v.cols, v.rows)
	}
	return m.prepareKey(img, k, m.cockpitPalette().Panel)
}

func (m *OS) cockpitImagePlacement() (previewPlacement, bool) {
	v := m.Inbox.ck.img
	if !m.CockpitImageOpen() || v.mode != composer.PreviewPixels || v.cols <= 0 {
		return previewPlacement{}, false
	}
	if v.ph {
		return previewPlacement{key: v.key, cols: v.phCols, rows: v.phRows, virtual: true, box: image.Pt(v.phCols, v.phRows)}, true
	}
	return previewPlacement{key: v.key, x: v.placeX, y: v.plcY, cols: v.cols, rows: v.rows, crop: v.crop}, true
}
