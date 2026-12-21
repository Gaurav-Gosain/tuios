package kit

import (
	"image"
	"math"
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

	im       Image
	synced   bool
	box      cell.Rect
	area     cell.Rect
	hole     cell.Rect
	chipText string
	geom     ZoomBox
	shown    Zoom
	anim     viewerAnim
	region   viewerRegion
	now      time.Time
	smooth   bool
}

type viewerAnim struct {
	on     bool
	from   Zoom
	s0, s1 float64
	x, y   int
	start  time.Time
}

type viewerRegion struct {
	key        string
	scale      float64
	x0, y0     float64
	cols, rows int
	src        image.Rectangle
	frame      int
}

// Set changes the picture to data, path or img, the first one set, and
// goes back to the fit.
func (v *ImageViewer) Set(data []byte, path string, img image.Image) {
	v.Data, v.Path, v.Picture = data, path, img
	v.im.Set(data, path, img)
	v.synced = true
	v.Zoom, v.shown, v.anim, v.region = Zoom{}, Zoom{}, viewerAnim{}, viewerRegion{}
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
	v.region = viewerRegion{}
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
	switch {
	case s <= 0:
		return "Fit " + ZoomPercent(v.geom.FitScale())
	case math.Abs(s-1) < 1e-3:
		return "1:1"
	case math.Abs(s-v.geom.FillScale()) < 1e-3:
		return "Fill " + ZoomPercent(s)
	}
	return ZoomPercent(s)
}

func (v *ImageViewer) current(f *ui.Frame) Zoom {
	a := &v.anim
	if !a.on {
		return v.Zoom
	}
	if a.start.IsZero() {
		a.start = f.Now
	}
	tw := motion.Tween{From: 0, To: 1, Start: a.start, Dur: motion.Fast, Ease: motion.OutCubic}
	if !v.smooth || tw.Done(f.Now) || a.s0 <= 0 || a.s1 <= 0 {
		a.on = false
		return v.Zoom
	}
	p := tw.At(f.Now)
	s := math.Exp(math.Log(a.s0) + (math.Log(a.s1)-math.Log(a.s0))*p)
	z := a.from
	ax, ay := v.anchor(&z, a.x, a.y)
	if !v.geom.ZoomTo(&z, s, ax, ay) {
		z = Zoom{}
	}
	f.Wake(f.Now)
	return z
}

func (v *ImageViewer) anchor(z *Zoom, x, y int) (ax, ay float64) {
	view := v.geom.ViewOf(z)
	cx := min(max(x-v.box.X-view.X, 0), max(view.Cols-1, 0))
	cy := min(max(y-v.box.Y-view.Y, 0), max(view.Rows-1, 0))
	return (float64(cx) + 0.5) * float64(v.geom.CellW), (float64(cy) + 0.5) * float64(v.geom.CellH)
}

func (v *ImageViewer) middle() (x, y int) {
	view := v.geom.ViewOf(&v.shown)
	return v.box.X + view.X + view.Cols/2, v.box.Y + view.Y + view.Rows/2
}

func (v *ImageViewer) zoomTo(s float64, x, y int) ui.Action {
	if !v.geom.Ok() {
		return ui.Action{}
	}
	from := v.shown
	s0, _, _ := v.geom.Now(&from)
	ax, ay := v.anchor(&v.Zoom, x, y)
	v.geom.ZoomTo(&v.Zoom, s, ax, ay)
	s1, _, _ := v.geom.Now(&v.Zoom)
	v.anim = viewerAnim{on: v.smooth && s0 != s1, from: from, s0: s0, s1: s1, x: x, y: y}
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
	v.geom = ZoomBox{PicW: float64(im.w), PicH: float64(im.h), Cols: r.W, Rows: r.H, CellW: cw, CellH: ch}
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
	view := v.geom.ViewOf(&z)
	dst := cell.Rect{X: r.X + view.X, Y: r.Y + view.Y, W: view.Cols, H: view.Rows}
	src := image.Rect(int(view.SrcX), int(view.SrcY),
		min(im.w, int(math.Ceil(view.SrcX+view.SrcW))), min(im.h, int(math.Ceil(view.SrcY+view.SrcH))))
	if src.Empty() {
		return
	}
	if f.Graphics == ui.GraphicsPixels {
		c := im.decode()
		if c == nil {
			im.drawAlt(f, r)
			return
		}
		im.timing = c
		f.Keep(v)
		frame := im.frameAt(f, c)
		s, _, _ := v.geom.Now(&z)
		if v.anim.on {
			if !v.scaleRegion(f, c.frames[frame], frame, s, view, src, dst, r) {
				v.place(f, ui.Picture{Rect: dst, Clip: r, Image: crop(c.frames[frame], src), Key: im.key(frame, src), Fit: ui.FitStretch})
			}
		} else {
			v.placeRegion(f, c.frames[frame], frame, s, view, dst, r)
		}
	} else {
		if !im.encode(f, dst, src) {
			im.drawAlt(f, r)
			return
		}
		f.Keep(v)
		im.drawCells(f, im.frameAt(f, im.timing), dst, r)
	}
}

func (v *ImageViewer) scaleRegion(f *ui.Frame, pic image.Image, frame int, s float64, view ZoomView, src image.Rectangle, dst, clip cell.Rect) bool {
	g := &v.region
	if g.key == "" || g.src.Empty() || g.frame != frame {
		return false
	}
	if !src.In(g.src) {
		*g = viewerRegion{key: "region", src: image.Rect(0, 0, v.im.w, v.im.h), frame: frame}
	}
	cw, ch := float64(v.geom.CellW), float64(v.geom.CellH)
	x0 := float64(dst.X) + (float64(g.src.Min.X)-view.SrcX)*s/cw
	y0 := float64(dst.Y) + (float64(g.src.Min.Y)-view.SrcY)*s/ch
	x1 := float64(dst.X) + (float64(g.src.Max.X)-view.SrcX)*s/cw
	y1 := float64(dst.Y) + (float64(g.src.Max.Y)-view.SrcY)*s/ch
	rect := cell.Rect{X: int(math.Round(x0)), Y: int(math.Round(y0))}
	rect.W, rect.H = int(math.Round(x1))-rect.X, int(math.Round(y1))-rect.Y
	if rect.W <= 0 || rect.H <= 0 || rect.W > maxScaledCells || rect.H > maxScaledCells {
		return false
	}
	v.place(f, ui.Picture{Rect: rect, Clip: dst.Intersect(clip), Image: crop(pic, g.src), Key: v.im.key(frame, g.src), Fit: ui.FitStretch})
	return true
}

const maxScaledCells = 280

func (v *ImageViewer) placeRegion(f *ui.Frame, pic image.Image, frame int, s float64, view ZoomView, dst, clip cell.Rect) {
	g := &v.region
	cw, ch := float64(v.geom.CellW), float64(v.geom.CellH)
	cx := int(math.Round((view.SrcX - g.x0) * s / cw))
	cy := int(math.Round((view.SrcY - g.y0) * s / ch))
	if g.key == "" || g.scale != s || cx < 0 || cy < 0 || cx+view.Cols > g.cols || cy+view.Rows > g.rows {
		*g = v.newRegion(s, view)
		g.frame = frame
		cx = int(math.Round((view.SrcX - g.x0) * s / cw))
		cy = int(math.Round((view.SrcY - g.y0) * s / ch))
	}
	key := v.im.key(frame, g.src)
	v.place(f, ui.Picture{Rect: cell.Rect{X: dst.X - cx, Y: dst.Y - cy, W: g.cols, H: g.rows}, Clip: dst.Intersect(clip),
		Image: crop(pic, g.src), Key: key, Fit: ui.FitStretch})
}

func (v *ImageViewer) newRegion(s float64, view ZoomView) viewerRegion {
	b := v.geom
	cw, ch := float64(b.CellW), float64(b.CellH)
	left := min(view.Cols/2, int(view.SrcX*s/cw))
	top := min(view.Rows/2, int(view.SrcY*s/ch))
	right := min(view.Cols/2, int((b.PicW-view.SrcX-view.SrcW)*s/cw))
	bottom := min(view.Rows/2, int((b.PicH-view.SrcY-view.SrcH)*s/ch))
	g := viewerRegion{scale: s, cols: view.Cols + left + right, rows: view.Rows + top + bottom}
	g.x0 = view.SrcX - float64(left)*cw/s
	g.y0 = view.SrcY - float64(top)*ch/s
	x1 := g.x0 + float64(g.cols)*cw/s
	y1 := g.y0 + float64(g.rows)*ch/s
	if view.SrcW >= b.PicW {
		g.x0, x1 = 0, b.PicW
	}
	if view.SrcH >= b.PicH {
		g.y0, y1 = 0, b.PicH
	}
	g.src = image.Rect(max(int(g.x0), 0), max(int(g.y0), 0),
		min(int(math.Ceil(x1)), v.im.w), min(int(math.Ceil(y1)), v.im.h))
	g.key = "region"
	return g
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
	v.chipText = v.readoutOf(z)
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
		{X: c.X, Y: h.Y + h.H, W: c.W, H: c.Y + c.H - h.Y - h.H},
		{X: c.X, Y: h.Y, W: h.X - c.X, H: h.H},
		{X: h.X + h.W, Y: h.Y, W: c.X + c.W - h.X - h.W, H: h.H},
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
