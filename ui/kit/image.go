package kit

import (
	"bytes"
	"errors"
	"image"
	"io"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	slotImage        = ui.DefineSlot("image", ui.Spec{Fg: ui.Faint, Bg: ui.Fill})
	slotImageAlt     = ui.DefineSlot("image.alt", ui.Spec{Fg: ui.Muted, Bg: ui.Down})
	slotImageCaption = ui.DefineSlot("image.caption", ui.Spec{Fg: ui.Muted, Bg: ui.Fill})
	slotImageRing    = ui.DefineSlot("image.ring", ui.Spec{Fg: ui.Ring, Bg: ui.Fill})
)

// ImageFit is how a picture fills the rect Image draws in.
type ImageFit uint8

const (
	// FitContain shows the whole picture, centred, as large as fits.
	FitContain ImageFit = iota
	// FitCover fills the rect and cuts the edges that stick out.
	FitCover
	// FitActual shows the picture one pixel to one screen pixel, from the
	// top left, cut to the rect.
	FitActual
)

func (f ImageFit) String() string {
	switch f {
	case FitCover:
		return "cover"
	case FitActual:
		return "actual size"
	}
	return "contain"
}

// MaxImageBytes is the largest file Image reads.
const MaxImageBytes = 32 << 20

var imageSerial atomic.Uint64

// Image shows a PNG, JPEG, GIF or WebP picture, from Data, from Path or as
// a decoded Picture. An animated GIF or PNG plays while it is on screen and
// motion is full. On a host that shows pixels the picture goes out as kitty
// graphics, sixel or iTerm2 images. On any other host it is drawn with
// block glyphs, so it looks the same everywhere cells are shown.
//
// Nothing is read or decoded until the picture is first on screen. The
// decoded pixels are freed once it leaves the screen. The glyphs are kept
// for the size they were drawn at.
//
// Keys: f changes the fit, space plays or pauses an animation, enter
// activates. A click activates.
type Image struct {
	ID   hit.ID
	Name string
	// Data, Path and Picture are where the picture comes from. The first set
	// one is used. Change them through Set, so the picture is read again.
	Data    []byte
	Path    string
	Picture image.Image
	Fit     ImageFit
	// Blocks is the glyph set on a host that shows cells only.
	Blocks Blocks
	// Alt says what the picture shows. It is drawn when the picture cannot
	// be, and agents read it.
	Alt string
	// Caption is drawn under the picture.
	Caption string
	Focused bool
	// Paused stops an animation at its frame.
	Paused bool

	serial  uint64
	ver     uint64
	cfgDone bool
	w, h    int
	format  string
	err     error
	name    string
	clip    *clip
	src     *source
	timing  *clip
	mosaic  mosaicCache
	cells   cellsCache
	played  time.Duration
	since   time.Time
	playing bool
	now     time.Time
	box     cell.Rect
}

// Set changes the picture to data, path or img, the first one set.
func (im *Image) Set(data []byte, path string, img image.Image) {
	im.Data, im.Path, im.Picture = data, path, img
	im.reset()
}

func (im *Image) reset() {
	im.ver++
	im.cfgDone, im.w, im.h, im.format, im.err = false, 0, 0, "", nil
	im.name, im.clip, im.src, im.timing = "", nil, nil, nil
	im.mosaic, im.cells = mosaicCache{}, cellsCache{}
	im.played, im.playing = 0, false
}

// Release frees the decoded pixels. The frame calls it once the image is
// off screen.
func (im *Image) Release() {
	im.clip, im.src = nil, nil
	im.mosaic, im.cells = mosaicCache{}, cellsCache{}
	if im.playing {
		im.played += im.now.Sub(im.since)
		im.playing = false
	}
}

func (im *Image) read() ([]byte, error) {
	if im.Data != nil {
		return im.Data, nil
	}
	if im.Path == "" {
		return nil, errors.New("no picture")
	}
	fh, err := os.Open(im.Path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	data, err := io.ReadAll(io.LimitReader(fh, MaxImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxImageBytes {
		return nil, errTooLarge
	}
	return data, nil
}

func (im *Image) config() bool {
	if im.cfgDone {
		return im.err == nil
	}
	im.cfgDone = true
	if im.Picture != nil {
		b := im.Picture.Bounds()
		im.w, im.h, im.format = b.Dx(), b.Dy(), "image"
		if im.w <= 0 || im.h <= 0 {
			im.err = errors.New("the picture is empty")
		}
		return im.err == nil
	}
	data, err := im.read()
	if err != nil {
		im.err = err
		return false
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		im.err = err
		return false
	}
	im.w, im.h, im.format = cfg.Width, cfg.Height, format
	if im.w <= 0 || im.h <= 0 || im.w > maxImagePixels/im.h {
		im.err = errTooLarge
		return false
	}
	im.name = contentKey(data)
	im.timing = clipTiming(data, im.w, im.h, format)
	return true
}

func (im *Image) decode() *clip {
	if im.clip != nil || im.err != nil {
		return im.clip
	}
	if im.Picture != nil {
		im.clip = &clip{frames: []image.Image{im.Picture}}
		return im.clip
	}
	src := im.source()
	im.clip = src.get()
	im.err = src.err()
	return im.clip
}

func (im *Image) source() *source {
	if im.src == nil {
		data, path := im.Data, im.Path
		im.src = &source{load: func() (*clip, error) {
			b, err := (&Image{Data: data, Path: path}).read()
			if err != nil {
				return nil, err
			}
			return decodeClip(b)
		}}
	}
	return im.src
}

func (im *Image) pixels(n int) image.Image {
	if im.Picture != nil {
		return im.Picture
	}
	src := im.source()
	if im.err = src.err(); im.err != nil {
		return nil
	}
	return &lazyFrame{src: src, n: n, w: im.w, h: im.h, part: image.Rect(0, 0, im.w, im.h)}
}

// Bounds is the size of the picture in pixels, read from its header. ok is
// false when the picture cannot be read.
func (im *Image) Bounds() (w, h int, ok bool) {
	if !im.config() {
		return 0, 0, false
	}
	return im.w, im.h, true
}

// Err is why the picture cannot be shown, or nil.
func (im *Image) Err() error { return im.err }

func (im *Image) natural(f *ui.Frame) (cols, rows int) {
	cw, ch := f.CellSize()
	return max(1, (im.w+cw-1)/cw), max(1, (im.h+ch-1)/ch)
}

func (im *Image) contain(f *ui.Frame, w, h int) (cols, rows int) {
	cw, ch := f.CellSize()
	pw, ph := float64(w*cw), float64(h*ch)
	s := min(pw/float64(im.w), ph/float64(im.h))
	cols = min(w, max(1, int(float64(im.w)*s/float64(cw)+0.5)))
	rows = min(h, max(1, int(float64(im.h)*s/float64(ch)+0.5)))
	return cols, rows
}

func (im *Image) captionRows() int {
	if im.Caption == "" {
		return 0
	}
	return 1
}

// Size is the cells the picture takes inside at most w by h cells: its
// natural size, made smaller to fit, with the caption under it.
func (im *Image) Size(f *ui.Frame, w, h int) (cw, ch int) {
	h -= im.captionRows()
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	if !im.config() {
		return min(w, max(ui.Width(im.altText())+2, 12)), min(h, 3) + im.captionRows()
	}
	nc, nr := im.natural(f)
	if nc > w || nr > h {
		nc, nr = im.contain(f, w, h)
	}
	if im.Caption != "" {
		nc = max(nc, min(w, ui.Width(im.Caption)))
	}
	return nc, nr + im.captionRows()
}

// Height is the rows the picture takes at width w, when it may be as tall
// as it likes.
func (im *Image) Height(f *ui.Frame, w int) int {
	_, h := im.Size(f, w, 1<<14)
	return h
}

func (im *Image) altText() string {
	switch {
	case im.Alt != "":
		return im.Alt
	case im.Path != "":
		return im.Path
	}
	return "picture"
}

// Animated reports whether the picture has more than one frame. It is
// known once the picture has been on screen.
func (im *Image) Animated() bool { return im.timing.animated() }

// Draw draws the picture in r.
func (im *Image) Draw(f *ui.Frame, r cell.Rect) {
	im.box = cell.Rect{}
	if r.Empty() || r.Intersect(f.ClipRect()).Empty() {
		return
	}
	if im.serial == 0 {
		im.serial = imageSerial.Add(1)
	}
	body := r
	if im.Caption != "" && r.H > 1 {
		body.H--
		cs := slotImageCaption
		if im.Focused {
			cs = slotImageRing
		}
		f.FillSlot(cell.Rect{X: r.X, Y: r.Y + body.H, W: r.W, H: 1}, cs, 0)
		f.TextCut(r.X, r.Y+body.H, im.Caption, f.Style(cs, 0), r.W)
	}
	im.box = body
	if im.ID != 0 {
		f.Region(hit.Region{ID: im.ID, Rect: body, Kind: hit.Button, Cursor: hit.CursorPointer, Focusable: true})
	}
	defer im.report(f, r)
	if f.Depth() == token.NoColor || !im.config() {
		im.drawAlt(f, body)
		return
	}
	dst, src := im.place(f, body)
	if dst.Empty() {
		f.FillSlot(body, slotImage, 0)
		return
	}
	if f.Graphics == ui.GraphicsPixels {
		f.FillSlot(body, slotImage, 0)
		frame := im.frameAt(f, im.timing)
		pic := im.pixels(frame)
		if pic == nil {
			im.drawAlt(f, body)
			return
		}
		f.Keep(im)
		f.Picture(im.picture(pic, frame, src, dst, body))
	} else {
		frame := im.peekFrame(f, im.timing)
		if !im.encode(f, frame, dst, src) {
			im.drawAlt(f, body)
			return
		}
		if dst != body || body.Intersect(f.ClipRect()) != body {
			f.FillSlot(body, slotImage, 0)
		}
		f.Keep(im)
		frame = im.frameAt(f, im.timing)
		im.drawCells(f, frame, dst, body)
	}
	if im.Focused && im.Caption == "" {
		im.drawFocus(f, body)
	}
	if im.timing.animated() && body.W >= 6 && (im.Paused || f.Motion != motion.Full) {
		Badge(f, body.X+body.W-4, body.Y, "❚❚", ui.Neutral)
	}
}

func (im *Image) picture(pic image.Image, frame int, src image.Rectangle, dst, body cell.Rect) ui.Picture {
	whole := image.Rect(0, 0, im.w, im.h)
	if src.Dx()*src.Dy()*4 < im.w*im.h {
		return ui.Picture{Rect: dst, Clip: body, Image: crop(pic, src), Src: image.Rect(0, 0, src.Dx(), src.Dy()),
			Key: im.key(frame, src), Fit: ui.FitStretch, Else: im.earlier(pic, frame, src, src)}
	}
	return ui.Picture{Rect: dst, Clip: body, Image: pic, Src: src, Key: im.key(frame, whole), Fit: ui.FitStretch,
		Else: im.earlier(pic, frame, whole, src)}
}

func (im *Image) earlier(pic image.Image, frame int, name, src image.Rectangle) []ui.PictureCopy {
	if !im.timing.animated() {
		return nil
	}
	if name == src {
		src = image.Rect(0, 0, src.Dx(), src.Dy())
	}
	n := len(im.timing.delays)
	out := make([]ui.PictureCopy, 0, 2)
	for i := 1; i <= min(2, n-1); i++ {
		out = append(out, ui.PictureCopy{Image: pic, Key: im.key((frame-i+n)%n, name), Src: src})
	}
	return out
}

func (im *Image) key(frame int, src image.Rectangle) string {
	b := make([]byte, 0, 64)
	if im.name != "" {
		b = append(b, im.name...)
	} else {
		b = append(b, "kit.image."...)
		b = strconv.AppendUint(b, im.serial, 10)
		b = append(b, '.')
		b = strconv.AppendUint(b, im.ver, 10)
	}
	b = append(b, '.')
	b = strconv.AppendInt(b, int64(frame), 10)
	for _, v := range [4]int{src.Min.X, src.Min.Y, src.Max.X, src.Max.Y} {
		b = append(b, '.')
		b = strconv.AppendInt(b, int64(v), 10)
	}
	return string(b)
}

func (im *Image) place(f *ui.Frame, body cell.Rect) (dst cell.Rect, src image.Rectangle) {
	src = image.Rect(0, 0, im.w, im.h)
	switch im.Fit {
	case FitActual:
		cols, rows := im.natural(f)
		cw, ch := f.CellSize()
		cols, rows = min(cols, body.W), min(rows, body.H)
		src = image.Rect(0, 0, min(im.w, cols*cw), min(im.h, rows*ch))
		return cell.Rect{X: body.X, Y: body.Y, W: cols, H: rows}, src
	case FitCover:
		cw, ch := f.CellSize()
		bw, bh := float64(body.W*cw), float64(body.H*ch)
		s := max(bw/float64(im.w), bh/float64(im.h))
		sw, sh := min(im.w, int(bw/s+0.5)), min(im.h, int(bh/s+0.5))
		x0, y0 := (im.w-sw)/2, (im.h-sh)/2
		return body, image.Rect(x0, y0, x0+max(sw, 1), y0+max(sh, 1))
	}
	cols, rows := im.contain(f, body.W, body.H)
	return cell.Rect{X: body.X + (body.W-cols)/2, Y: body.Y + (body.H-rows)/2, W: cols, H: rows}, src
}

func crop(img image.Image, src image.Rectangle) image.Image {
	b := img.Bounds()
	src = src.Add(b.Min)
	if src == b {
		return img
	}
	if s, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return s.SubImage(src)
	}
	return img
}

func (im *Image) frameAt(f *ui.Frame, c *clip) int {
	if !c.animated() {
		return 0
	}
	im.now = f.Now
	play := !im.Paused && f.Motion == motion.Full
	switch {
	case play && !im.playing:
		im.playing, im.since = true, f.Now
	case !play && im.playing:
		im.played += f.Now.Sub(im.since)
		im.playing = false
	}
	at := im.played
	if im.playing {
		at += f.Now.Sub(im.since)
	}
	if c.loops > 0 && at >= c.total*time.Duration(c.loops+1) {
		return len(c.delays) - 1
	}
	i, next := c.at(at)
	if im.playing {
		f.Wake(f.Now.Add(next))
	}
	return i
}

func (im *Image) peekFrame(f *ui.Frame, c *clip) int {
	if !c.animated() {
		return 0
	}
	play := !im.Paused && f.Motion == motion.Full
	at := im.played
	if play && im.playing {
		at += f.Now.Sub(im.since)
	} else if !play && im.playing {
		at += f.Now.Sub(im.since)
	}
	if c.loops > 0 && at >= c.total*time.Duration(c.loops+1) {
		return len(c.delays) - 1
	}
	i, _ := c.at(at)
	return i
}

func (im *Image) encode(f *ui.Frame, frame int, dst cell.Rect, src image.Rectangle) bool {
	groundID := f.Style(slotImage, 0)
	tab := f.Buf.Tab
	st := tab.StyleOf(groundID)
	ground := f.Theme.Shown(token.Color(st.Bg))
	mkey := mosaicKey{cols: dst.W, rows: dst.H, src: src, blocks: im.Blocks, depth: f.Depth(),
		ground: ground, groundBg: st.Bg}
	ckey := cellsKey{tab: tab, gen: tab.Gen(), groundID: groundID}
	if im.mosaic.key == mkey && im.cells.key == ckey && frame < len(im.cells.valid) && im.cells.valid[frame] {
		return true
	}
	if im.mosaic.key != mkey || im.mosaic.frames == nil {
		c := im.decode()
		if c == nil {
			return false
		}
		n := len(c.frames)
		im.mosaic = mosaicCache{
			key:    mkey,
			frames: make([]mosaicFrame, n),
			built:  make([]bool, n),
		}
		im.cells = cellsCache{key: ckey, frames: make([][]cell.Cell, n), valid: make([]bool, n)}
		im.timing = c.timing()
	}
	if frame >= len(im.mosaic.frames) {
		return true
	}
	if !im.mosaic.built[frame] {
		c := im.decode()
		if c == nil {
			return false
		}
		im.mosaic.frames[frame] = encodeMosaic(c.frames[frame], src, dst.W, dst.H, im.Blocks, f.Depth(), ground, st.Bg)
		im.mosaic.built[frame] = true
		im.mosaic.encoded++
		if im.mosaic.encoded == len(im.mosaic.frames) {
			im.clip = nil
		}
	}
	if im.cells.key != ckey || len(im.cells.frames) != len(im.mosaic.frames) {
		im.cells.key = ckey
		if len(im.cells.frames) != len(im.mosaic.frames) {
			im.cells.frames = make([][]cell.Cell, len(im.mosaic.frames))
			im.cells.valid = make([]bool, len(im.mosaic.frames))
		} else {
			clear(im.cells.valid)
		}
	}
	if !im.cells.valid[frame] {
		im.cells.frames[frame], im.cells.idMap = internMosaic(im.cells.frames[frame], im.cells.idMap, &im.mosaic.frames[frame], tab, groundID)
		im.cells.valid[frame] = true
	}
	return true
}

func (im *Image) drawCells(f *ui.Frame, frame int, dst, body cell.Rect) {
	if frame >= len(im.cells.frames) {
		return
	}
	cells := im.cells.frames[frame]
	if cells == nil {
		return
	}
	clip := body.Intersect(f.ClipRect())
	y0 := max(dst.Y, clip.Y)
	y1 := min(dst.Y+dst.H, clip.Y+clip.H)
	x0 := max(dst.X, clip.X)
	x1 := min(dst.X+dst.W, clip.X+clip.W)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	b := f.Buf
	sx0 := x0 - dst.X
	w := x1 - x0
	for yy := y0; yy < y1; yy++ {
		drow := b.Row(yy)
		if x0 > 0 && drow[x0].Width == 0 {
			drow[x0-1] = cell.BlankStyle(drow[x0-1].Style)
		}
		srcOff := (yy-dst.Y)*dst.W + sx0
		copy(drow[x0:x1], cells[srcOff:srcOff+w])
		if x1 < b.W && drow[x1].Width == 0 {
			drow[x1] = cell.BlankStyle(drow[x1].Style)
		}
		b.Dirty[yy>>6] |= 1 << (uint(yy) & 63)
	}
}

func (im *Image) drawAlt(f *ui.Frame, r cell.Rect) {
	f.FillSlot(r, slotImageAlt, 0)
	st := f.Style(slotImageAlt, 0)
	text := im.altText()
	w := min(ui.Width(text), r.W)
	f.TextCut(r.X+(r.W-w)/2, r.Y+(r.H-1)/2, text, st, r.W)
	if im.Focused && im.Caption == "" {
		im.drawFocus(f, r)
	}
}

func (im *Image) drawFocus(f *ui.Frame, r cell.Rect) {
	st := f.Style(slotImageRing, 0)
	f.Set(r.X, r.Y, f.Glyph.Frame[0], st)
	f.Set(r.X+r.W-1, r.Y, f.Glyph.Frame[1], st)
	f.Set(r.X, r.Y+r.H-1, f.Glyph.Frame[2], st)
	f.Set(r.X+r.W-1, r.Y+r.H-1, f.Glyph.Frame[3], st)
}

func (im *Image) report(f *ui.Frame, r cell.Rect) {
	if !f.Reporting() {
		return
	}
	nd := ui.Node{ID: im.ID, Name: im.Name, Kind: "image", Label: im.altText(), Value: im.Caption, Rect: r,
		Acts: ui.CanPress, Cursor: -1}
	if im.Focused {
		nd.Flags |= ui.NodeFocused
	}
	if im.err != nil {
		nd.Value = im.err.Error()
	}
	f.Report(&nd)
}

// Update handles a key or a click.
func (im *Image) Update(ev ui.Event) ui.Action {
	switch ev.Kind {
	case ui.KeyEvent:
		if !im.Focused {
			return ui.Action{}
		}
		switch {
		case ev.Is("f"):
			im.Fit = (im.Fit + 1) % 3
			return ui.Action{Kind: ui.Change}
		case ev.Is("space") && im.Animated():
			im.Paused = !im.Paused
			return ui.Action{Kind: ui.Change}
		case ev.Is("enter"):
			return ui.Action{Kind: ui.Activate}
		}
	case ui.MouseEvent:
		m := ev.Mouse
		if m.Action == ui.Press && m.Button == ui.Left && inside(im.box, m.X, m.Y) {
			return ui.Action{Kind: ui.Activate}
		}
	}
	return ui.Action{}
}
