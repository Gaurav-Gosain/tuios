package kit

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/bits"
	"slices"
	"strconv"
	"sync"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	slotViewer = ui.DefineSlot("viewer", ui.Spec{Fg: ui.Faint, Bg: ui.Down})
)

// ImageViewer shows a picture that a person can zoom into and move around.
// It reads the picture from Data, Path or Picture, as Image does, and draws
// it with kitty graphics, sixel or iTerm2 images on a host that shows
// pixels, and with block glyphs on any other.
//
// The wheel zooms around the pointer. A drag moves a zoomed picture. A
// double click goes between the fit and one picture pixel to one screen
// pixel, or a closer zoom when the fit is already larger than that. Keys,
// when focused: + and - zoom, 0 fits, f fills the box, 1 shows the picture
// at its own size, and the arrows or h, j, k and l move it. A zoom moves
// smoothly when motion is full and jumps at any other level. A chip in the
// corner shows the zoom on screen.
type ImageViewer struct {
	ID   hit.ID
	Name string
	// Data, Path and Picture are where the picture comes from. The first set
	// one is used. Change them through Set.
	Data    []byte
	Path    string
	Picture image.Image
	// Alt says what the picture shows. It is drawn when the picture cannot
	// be, and agents read it.
	Alt string
	// Blocks is the glyph set on a host that shows cells only.
	Blocks  Blocks
	Focused bool
	// Zoom is the zoom and the part in view. The zero value is the fit.
	Zoom Zoom
	// NoReadout hides the zoom readout.
	NoReadout bool

	im           Image
	synced       bool
	box          cell.Rect
	area         cell.Rect
	hole         cell.Rect
	chipText     string
	readoutSet   bool
	readoutS     float64
	readoutFit   float64
	readoutFill  float64
	readoutCache string
	geom         ZoomBox
	shown        Zoom
	pos          zoomPos
	anim         viewerAnim
	whole        []viewerCopy
	detail       viewerCopy
	rested       viewerCopy
	now          time.Time
	smooth       bool
}

type viewerAnim struct {
	on       bool
	from, to zoomPos
	start    time.Time
}

type viewerCopy struct {
	ZoomCopy
	key   string
	img   *copyImage
	level int
	frame int
}

type copyImage struct {
	pic           image.Image
	part          image.Rectangle
	w, h          int
	level, margin int
	once          sync.Once
	img           *image.RGBA
}

// Set changes the picture to data, path or img, the first one set, and
// goes back to the fit.
func (v *ImageViewer) Set(data []byte, path string, img image.Image) {
	v.Data, v.Path, v.Picture = data, path, img
	v.im.Set(data, path, img)
	v.synced = true
	v.readoutSet = false
	v.Zoom, v.shown, v.anim = Zoom{}, Zoom{}, viewerAnim{}
	v.whole, v.detail, v.rested = nil, viewerCopy{}, viewerCopy{}
}

func (v *ImageViewer) sync() {
	if !v.synced {
		v.im.Set(v.Data, v.Path, v.Picture)
		v.synced = true
	}
	v.im.Alt, v.im.Blocks = v.Alt, v.Blocks
}

// Release frees the decoded pixels. The frame calls it once the viewer is
// off screen.
func (v *ImageViewer) Release() {
	v.im.Release()
	v.whole, v.detail, v.rested = nil, viewerCopy{}, viewerCopy{}
}

// Bounds is the size of the picture in pixels. ok is false when the
// picture cannot be read.
func (v *ImageViewer) Bounds() (w, h int, ok bool) {
	v.sync()
	return v.im.Bounds()
}

// Err is why the picture cannot be shown, or nil.
func (v *ImageViewer) Err() error { return v.im.err }

// Readout is the zoom as the corner shows it: "Fit 25%", "Fill 60%",
// "1:1" or a percent of the picture's own size.
func (v *ImageViewer) Readout() string { return v.readoutOf(&v.Zoom) }

func (v *ImageViewer) readoutOf(z *Zoom) string {
	if !v.geom.Ok() {
		return ""
	}
	s := z.Scale
	fitS, fillS := v.geom.FitScale(), v.geom.FillScale()
	if v.readoutSet && v.readoutS == s && v.readoutFit == fitS && v.readoutFill == fillS {
		return v.readoutCache
	}
	switch {
	case s <= 0:
		return "Fit " + ZoomPercent(fitS)
	case math.Abs(s-1) < 1e-3:
		return "1:1"
	case math.Abs(s-fillS) < 1e-3:
		return "Fill " + ZoomPercent(s)
	}
	return ZoomPercent(s)
}

func (v *ImageViewer) readoutCached(z *Zoom) string {
	if !v.geom.Ok() {
		return ""
	}
	s := z.Scale
	fitS, fillS := v.geom.FitScale(), v.geom.FillScale()
	if v.readoutSet && v.readoutS == s && v.readoutFit == fitS && v.readoutFill == fillS {
		return v.readoutCache
	}
	out := v.readoutOf(z)
	v.readoutSet, v.readoutS, v.readoutFit, v.readoutFill, v.readoutCache = true, s, fitS, fillS, out
	return out
}

func (v *ImageViewer) current(f *ui.Frame) Zoom {
	a := &v.anim
	if a.on && a.start.IsZero() {
		a.start = f.Now
	}
	tw := motion.Tween{From: 0, To: 1, Start: a.start, Dur: motion.Fast, Ease: motion.OutCubic}
	if !a.on || !v.smooth || tw.Done(f.Now) || a.from.s <= 0 || a.to.s <= 0 {
		a.on, v.pos = false, v.geom.posOf(&v.Zoom)
		return v.Zoom
	}
	v.pos = a.from.to(a.to, math.Exp(math.Log(a.from.s)+(math.Log(a.to.s)-math.Log(a.from.s))*tw.At(f.Now)))
	f.Wake(f.Now)
	if v.pos.s <= v.geom.FitScale()*1.001 {
		return Zoom{}
	}
	at := v.geom.View(v.pos.s, -v.pos.x/v.pos.s, -v.pos.y/v.pos.s)
	return Zoom{Scale: v.pos.s, X: at.SrcX, Y: at.SrcY}
}

func (v *ImageViewer) point(x, y int) (bx, by float64) {
	return (float64(x-v.box.X) + 0.5) * float64(v.geom.CellW), (float64(y-v.box.Y) + 0.5) * float64(v.geom.CellH)
}

func (v *ImageViewer) middle() (x, y int) {
	view := v.geom.ViewOf(&v.shown)
	return v.box.X + view.X + view.Cols/2, v.box.Y + view.Y + view.Rows/2
}

func (v *ImageViewer) zoomTo(s float64, x, y int) ui.Action {
	if !v.geom.Ok() {
		return ui.Action{}
	}
	from := v.pos
	if !v.anim.on {
		from = v.geom.posOf(&v.Zoom)
	}
	bx, by := v.point(x, y)
	v.geom.zoomFrom(&v.Zoom, from, s, bx, by)
	to := v.geom.posOf(&v.Zoom)
	v.anim = viewerAnim{on: v.smooth && from.s != to.s, from: from, to: to}
	if !v.anim.on {
		v.shown = v.Zoom
	}
	return ui.Action{Kind: ui.Handled}
}

func (v *ImageViewer) scale() float64 {
	s, _, _ := v.geom.Now(&v.Zoom)
	return s
}

func (v *ImageViewer) pan(dx, dy float64) ui.Action {
	if !v.geom.Pan(&v.Zoom, dx, dy) {
		return ui.Action{}
	}
	v.anim.on, v.shown = false, v.Zoom
	return ui.Action{Kind: ui.Handled}
}

// Update handles a key, the wheel, a drag or a double click.
func (v *ImageViewer) Update(ev ui.Event) ui.Action {
	switch ev.Kind {
	case ui.KeyEvent:
		if !v.Focused {
			return ui.Action{}
		}
		return v.key(ev)
	case ui.MouseEvent:
		return v.mouse(ev.Mouse)
	}
	return ui.Action{}
}

func (v *ImageViewer) key(ev ui.Event) ui.Action {
	x, y := v.middle()
	cw, ch := float64(v.geom.CellW), float64(v.geom.CellH)
	switch {
	case ev.Is("+", "="):
		return v.zoomTo(v.scale()*ZoomStep, x, y)
	case ev.Is("-", "_"):
		return v.zoomTo(v.scale()/ZoomStep, x, y)
	case ev.Is("0"):
		return v.zoomTo(0, x, y)
	case ev.Is("f"):
		return v.zoomTo(v.geom.FillScale(), x, y)
	case ev.Is("1"):
		return v.zoomTo(1, x, y)
	case ev.Is("left", "h"):
		return v.pan(-4*cw, 0)
	case ev.Is("right", "l"):
		return v.pan(4*cw, 0)
	case ev.Is("up", "k"):
		return v.pan(0, -2*ch)
	case ev.Is("down", "j"):
		return v.pan(0, 2*ch)
	}
	return ui.Action{}
}

func (v *ImageViewer) mouse(m ui.Mouse) ui.Action {
	over := inside(v.area, m.X, m.Y)
	switch {
	case m.Action == ui.Wheel && over && (m.Button == ui.WheelUp || m.Button == ui.WheelDown):
		if m.Button == ui.WheelUp {
			return v.zoomTo(v.scale()*ZoomWheel, m.X, m.Y)
		}
		return v.zoomTo(v.scale()/ZoomWheel, m.X, m.Y)
	case m.Action == ui.Press && m.Button == ui.Left && over && m.Count == 2:
		v.Zoom.Release()
		if v.Zoom.Zoomed() {
			return v.zoomTo(0, m.X, m.Y)
		}
		target := 1.0
		if fit := v.geom.FitScale(); fit >= 1 {
			target = fit * ZoomStep * ZoomStep
		}
		return v.zoomTo(target, m.X, m.Y)
	case m.Action == ui.Press && m.Button == ui.Left && over:
		if v.Zoom.Zoomed() {
			v.Zoom.Press(m.X, m.Y)
		}
		return ui.Action{Kind: ui.Handled}
	case m.Action == ui.Motion && v.Zoom.Dragging():
		v.geom.DragTo(&v.Zoom, m.X, m.Y)
		v.anim.on, v.shown = false, v.Zoom
		return ui.Action{Kind: ui.Handled}
	case m.Action == ui.Release && v.Zoom.Dragging():
		v.Zoom.Release()
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

// Draw draws the picture in r at its zoom.
func (v *ImageViewer) Draw(f *ui.Frame, r cell.Rect) {
	v.box, v.area = cell.Rect{}, cell.Rect{}
	if r.Empty() || r.Intersect(f.ClipRect()).Empty() {
		return
	}
	v.sync()
	im := &v.im
	if im.serial == 0 {
		im.serial = imageSerial.Add(1)
	}
	v.now, v.smooth = f.Now, f.Motion == motion.Full
	v.area = r
	f.FillSlot(r, slotViewer, 0)
	defer v.report(f, r)
	if f.Depth() == token.NoColor || !im.config() {
		v.hitRegion(f, r, hit.CursorDefault)
		im.drawAlt(f, r)
		return
	}
	v.box = r
	cw, ch := f.CellSize()
	geom := ZoomBox{PicW: float64(im.w), PicH: float64(im.h), Cols: r.W, Rows: r.H, CellW: cw, CellH: ch}
	if geom != v.geom {
		v.geom, v.anim.on = geom, false
	}
	switch {
	case v.Zoom.Dragging():
		v.hitRegion(f, r, hit.CursorGrabbing)
	case v.Zoom.Zoomed():
		v.hitRegion(f, r, hit.CursorGrab)
	default:
		v.hitRegion(f, r, hit.CursorZoomIn)
	}
	z := v.current(f)
	v.shown = z
	v.hole = v.chip(f, r, &z)
	defer v.drawChip(f)
	if f.Graphics == ui.GraphicsPixels {
		frame := im.frameAt(f, im.timing)
		pic := im.pixels(frame)
		if pic == nil {
			im.drawAlt(f, r)
			return
		}
		f.Keep(v)
		bx, by := float64(r.W*cw)/2, float64(r.H*ch)/2
		if v.anim.on {
			bx, by = v.anim.from.still(v.anim.to)
		}
		var p ui.Picture
		for i, c := range v.copies(pic, frame) {
			at := v.geom.placeAt(v.pos, c.ZoomCopy, bx, by)
			if i == 0 {
				p = ui.Picture{Rect: cell.Rect{X: r.X + at.X, Y: r.Y + at.Y, W: at.Cols, H: at.Rows}, Clip: r,
					Image: c.img, Src: at.Src, Key: c.key, Fit: ui.FitStretch}
				continue
			}
			p.Else = append(p.Else, ui.PictureCopy{Image: c.img, Key: c.key, Src: at.Src})
		}
		v.place(f, p)
		return
	}
	view := v.geom.ViewOf(&z)
	dst := cell.Rect{X: r.X + view.X, Y: r.Y + view.Y, W: view.Cols, H: view.Rows}
	src := image.Rect(int(view.SrcX), int(view.SrcY),
		min(im.w, int(math.Ceil(view.SrcX+view.SrcW))), min(im.h, int(math.Ceil(view.SrcY+view.SrcH))))
	if src.Empty() {
		return
	}
	frame := im.peekFrame(f, im.timing)
	if !im.encode(f, frame, dst, src) {
		im.drawAlt(f, r)
		return
	}
	f.Keep(v)
	im.drawCells(f, im.frameAt(f, im.timing), dst, r)
}

const (
	viewerCopyPixels = 8 << 20
	viewerCopySide   = 8192
)

func (v *ImageViewer) copies(pic image.Image, frame int) []viewerCopy {
	if len(v.whole) > 0 && v.whole[0].frame != frame {
		v.whole, v.detail, v.rested = nil, viewerCopy{}, viewerCopy{}
	}
	s := v.pos.s
	if v.anim.on {
		s = max(v.anim.from.s, v.anim.to.s)
	}
	level := copyLevel(s)
	first := v.wholeCopy(pic, frame, level)
	if first.level > level && !v.anim.on {
		first = v.partCopy(pic, frame, level)
	}
	out := append(make([]viewerCopy, 0, 3), first)
	for _, c := range [2]viewerCopy{v.rested, v.wholeCopy(pic, frame, copyLevel(v.geom.FitScale()))} {
		if c.key != first.key && v.shows(&c) && (len(out) == 1 || out[1].key != c.key) {
			out = append(out, c)
		}
	}
	if !v.anim.on {
		v.rested = first
	}
	return out
}

func copyLevel(s float64) int {
	level := 0
	for level < 16 && 0.5/float64(int(1)<<level) >= s {
		level++
	}
	return level
}

func (v *ImageViewer) copyMargin(level int) int {
	return int(math.Ceil(float64(max(v.geom.CellW, v.geom.CellH))/v.geom.FitScale()/float64(int(1)<<level))) + 1
}

func spareMargin(need int) int { return 1 << bits.Len(uint(need+need/2)) }

func (v *ImageViewer) shows(c *viewerCopy) bool {
	x0, y0, x1, y1 := v.geom.seen(v.pos)
	return c.img != nil && c.Margin >= v.copyMargin(c.level) && x0 >= c.X && y0 >= c.Y && x1 <= c.X+c.SpanW && y1 <= c.Y+c.SpanH
}

func (v *ImageViewer) wholeCopy(pic image.Image, frame, level int) viewerCopy {
	all := image.Rect(0, 0, v.im.w, v.im.h)
	for !v.copyFits(all, level) {
		level++
	}
	finer := -1
	for i := range v.whole {
		switch c := &v.whole[i]; {
		case c.Margin < v.copyMargin(c.level):
		case c.level == level:
			return *c
		case c.level == level-1:
			finer = i
		}
	}
	if finer >= 0 {
		return v.whole[finer]
	}
	v.whole = slices.DeleteFunc(v.whole, func(c viewerCopy) bool { return c.level == level })
	v.whole = append(v.whole, v.newCopy(pic, frame, all, level, spareMargin(v.copyMargin(level))))
	return v.whole[len(v.whole)-1]
}

func (v *ImageViewer) partCopy(pic image.Image, frame, level int) viewerCopy {
	x0, y0, x1, y1 := v.geom.seen(v.pos)
	part := func(grow float64) image.Rectangle {
		w, h := (x1-x0)*grow, (y1-y0)*grow
		return image.Rect(int(max(x0-w, 0)), int(max(y0-h, 0)), min(int(math.Ceil(x1+w)), v.im.w), min(int(math.Ceil(y1+h)), v.im.h))
	}
	grow := 0.5
	for !v.copyFits(part(grow), level) {
		if grow > 0.1 {
			grow /= 2
			continue
		}
		level++
	}
	if v.detail.level != level || !v.shows(&v.detail) {
		v.detail = v.newCopy(pic, frame, part(grow), level, v.copyMargin(level))
	}
	return v.detail
}

func (v *ImageViewer) copyFits(r image.Rectangle, level int) bool {
	m := 2 * spareMargin(v.copyMargin(level))
	w, h := r.Dx()>>level+m, r.Dy()>>level+m
	return level >= 16 || w <= viewerCopySide && h <= viewerCopySide && w*h <= viewerCopyPixels
}

func (v *ImageViewer) newCopy(pic image.Image, frame int, r image.Rectangle, level, margin int) viewerCopy {
	n := 1 << level
	w, h := (r.Dx()+n-1)/n, (r.Dy()+n-1)/n
	return viewerCopy{
		ZoomCopy: ZoomCopy{X: float64(r.Min.X), Y: float64(r.Min.Y), SpanW: float64(w * n), SpanH: float64(h * n), W: w, H: h, Margin: margin},
		key:      v.im.key(frame, r) + ".copy." + strconv.Itoa(level) + "." + strconv.Itoa(margin),
		img:      &copyImage{pic: pic, part: r.Add(pic.Bounds().Min), w: w, h: h, level: level, margin: margin},
		level:    level, frame: frame,
	}
}

func (c *copyImage) ColorModel() color.Model { return color.RGBAModel }

func (c *copyImage) Bounds() image.Rectangle {
	return image.Rect(0, 0, c.w+2*c.margin, c.h+2*c.margin)
}

func (c *copyImage) At(x, y int) color.Color { return c.kept().At(x, y) }

func (c *copyImage) SubImage(r image.Rectangle) image.Image { return c.kept().SubImage(r) }

func (c *copyImage) kept() *image.RGBA {
	c.once.Do(func() {
		if c.img = c.RGBA(); c.img == nil {
			c.img = image.NewRGBA(c.Bounds())
		}
	})
	return c.img
}

func (c *copyImage) RGBA() *image.RGBA {
	n, m := 1<<c.level, c.margin
	pic := loaded(c.pic)
	if pic == nil {
		return nil
	}
	from := c.part.Min.Sub(c.pic.Bounds().Min).Add(pic.Bounds().Min)
	full := image.NewRGBA(c.Bounds())
	if n == 1 {
		draw.Draw(full, image.Rect(m, m, m+c.w, m+c.h), pic, from, draw.Src)
		RepeatEdge(full, image.Rect(m, m, m+c.w, m+c.h))
		return full
	}
	band := image.NewRGBA(image.Rect(0, 0, c.w*n, n))
	for y := range c.h {
		clear(band.Pix)
		rows := min(n, c.part.Dy()-y*n)
		draw.Draw(band, image.Rect(0, 0, c.part.Dx(), rows), pic, from.Add(image.Pt(0, y*n)), draw.Src)
		out := full.Pix[full.PixOffset(m, m+y):]
		for x := range c.w {
			var sum [4]int
			for yy := range n {
				for i, p := range band.Pix[yy*band.Stride+x*n*4:][:n*4] {
					sum[i&3] += int(p)
				}
			}
			count := rows * min(n, c.part.Dx()-x*n)
			for i := range sum {
				out[x*4+i] = uint8((sum[i] + count/2) / count)
			}
		}
	}
	RepeatEdge(full, image.Rect(m, m, m+c.w, m+c.h))
	return full
}

func (v *ImageViewer) hitRegion(f *ui.Frame, r cell.Rect, cur hit.Cursor) {
	if v.ID != 0 {
		f.Region(hit.Region{ID: v.ID, Rect: r, Kind: hit.Handle, Cursor: cur, Focusable: true})
	}
}

func (v *ImageViewer) chip(f *ui.Frame, r cell.Rect, z *Zoom) cell.Rect {
	if v.NoReadout {
		return cell.Rect{}
	}
	v.chipText = v.readoutCached(z)
	w := BadgeWidth(f, v.chipText)
	if v.chipText == "" || r.W < w+4 || r.H < 3 {
		return cell.Rect{}
	}
	return cell.Rect{X: r.X + r.W - w - 1, Y: r.Y + r.H - 2, W: w, H: 1}
}

func (v *ImageViewer) drawChip(f *ui.Frame) {
	if v.hole.Empty() {
		return
	}
	tone := ui.Neutral
	if v.Focused {
		tone = ui.Accent
	}
	Badge(f, v.hole.X, v.hole.Y, v.chipText, tone)
}

func (v *ImageViewer) place(f *ui.Frame, p ui.Picture) {
	c := p.Rect.Intersect(p.Clip)
	if v.hole.Intersect(c).Empty() {
		f.Picture(p)
		return
	}
	h := v.hole.Intersect(c)
	for _, part := range [...]cell.Rect{
		{X: c.X, Y: c.Y, W: c.W, H: h.Y - c.Y},
		{X: c.X, Y: h.Y, W: h.X - c.X, H: c.Y + c.H - h.Y},
		{X: h.X + h.W, Y: h.Y, W: c.X + c.W - h.X - h.W, H: c.Y + c.H - h.Y},
		{X: h.X, Y: h.Y + h.H, W: h.W, H: c.Y + c.H - h.Y - h.H},
	} {
		if part.W > 0 && part.H > 0 {
			p.Clip = part
			f.Picture(p)
		}
	}
}

func (v *ImageViewer) report(f *ui.Frame, r cell.Rect) {
	if !f.Reporting() {
		return
	}
	nd := ui.Node{ID: v.ID, Name: v.Name, Kind: "image", Label: v.im.altText(), Value: v.Readout(), Rect: r,
		Acts: ui.CanPress, Cursor: -1}
	if v.Focused {
		nd.Flags |= ui.NodeFocused
	}
	if v.im.err != nil {
		nd.Value = v.im.err.Error()
	}
	f.Report(&nd)
}
