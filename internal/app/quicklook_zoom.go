package app

import (
	"context"
	"encoding/json"
	"image"
	"math"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	quickLookZoomMax      = 8.0
	quickLookZoomWheel    = 1.25
	quickLookZoomStep     = 1.5
	quickLookCropUnit     = 1 << 20
	quickLookZoomReadPx   = 4096
	quickLookZoomUploadPx = 4 << 20
	quickLookZoomTier     = 4
)

type picZoom struct {
	scale          float64
	ox, oy         float64
	drag           bool
	dragX, dragY   int
	dragOX, dragOY float64
	held           previewKey
	heldOK         bool
}

type quickLookZoom struct {
	picZoom
	sharpOut    bool
	sharpSeq    uint64
	sharpPx     int
	sharpCancel context.CancelFunc
}

type quickLookSharpMsg struct {
	target quickLookTarget
	page   int
	seq    uint64
	img    *composer.Image
}

func (ql *quickLookState) quickLookZoomReset() {
	if ql.zoom.sharpCancel != nil {
		ql.zoom.sharpCancel()
	}
	ql.zoom = quickLookZoom{sharpSeq: ql.zoom.sharpSeq}
}

// QuickLookZoomed reports whether the picture is zoomed in.
func (m *OS) QuickLookZoomed() bool { return m.quickLook.open && m.quickLook.zoom.scale > 0 }

func (m *OS) quickLookZoomable() bool {
	ql := &m.quickLook
	r := ql.res
	return ql.open && r != nil && r.img != nil && r.target == ql.target && ql.copy == nil && !ql.quickLookOffMain() &&
		(r.kind == "image" || r.kind == "pdf" || r.kind == "video") &&
		m.replyPreviewer().Mode() == composer.PreviewPixels
}

func quickLookBase(r *quickLookResult) (w, h float64) {
	if r.baseW > 0 && r.baseH > 0 {
		return float64(r.baseW), float64(r.baseH)
	}
	return float64(r.img.Width), float64(r.img.Height)
}

func quickLookSetBase(res *quickLookResult) {
	if res.img == nil {
		return
	}
	res.baseW, res.baseH = res.img.Width, res.img.Height
	if res.kind == "pdf" || res.width <= 0 || res.height <= 0 {
		return
	}
	own := float64(res.width) / float64(res.height)
	read := float64(res.img.Width) / float64(res.img.Height)
	if math.Abs(own-read) <= read/50 {
		res.baseW, res.baseH = res.width, res.height
	}
}

func quickLookCropRect(c image.Rectangle, w, h int) image.Rectangle {
	u := int64(quickLookCropUnit)
	x0, y0 := int(int64(c.Min.X)*int64(w)/u), int(int64(c.Min.Y)*int64(h)/u)
	x1, y1 := int((int64(c.Max.X)*int64(w)+u-1)/u), int((int64(c.Max.Y)*int64(h)+u-1)/u)
	x0, y0 = max(min(x0, w-1), 0), max(min(y0, h-1), 0)
	return image.Rect(x0, y0, max(min(x1, w), x0+1), max(min(y1, h), y0+1))
}

func (m *OS) quickLookCell() (cw, ch int) {
	cw, ch = m.hostCellSize()
	if cw <= 0 || ch <= 0 {
		return 8, 16
	}
	return cw, ch
}

type quickLookZoomGeom struct {
	availW, availH, cw, ch int
	bw, bh, fit, top       float64
}

type quickLookZoomView struct {
	x, y, cols, rows int
	crop             image.Rectangle
}

func (m *OS) quickLookZoomGeomAt(innerW, bodyH int) (quickLookZoomGeom, bool) {
	if !m.quickLookZoomable() {
		return quickLookZoomGeom{}, false
	}
	r := m.quickLook.res
	g := quickLookZoomGeom{}
	g.availW, g.availH = m.quickLookPicArea(innerW, bodyH)
	g.cw, g.ch = m.quickLookCell()
	g.bw, g.bh = quickLookBase(r)
	_, _, cols, rows := m.quickLookPicBox(r.img, innerW, bodyH)
	g.fit = min(float64(cols*g.cw)/g.bw, float64(rows*g.ch)/g.bh)
	g.top = quickLookZoomMax
	return g, g.fit > 0
}

func (m *OS) quickLookZoomGeomNow() (quickLookZoomGeom, bool) {
	innerW, bodyH := m.quickLookSize()
	return m.quickLookZoomGeomAt(innerW, bodyH)
}

func quickLookZoomSpan(base float64, room, cell int, s float64) (cells int, span float64) {
	if px := base * s; px <= float64(room*cell) {
		return max(min(int(px/float64(cell)+0.5), room), 1), base
	}
	return room, float64(room*cell) / s
}

func (g quickLookZoomGeom) view(s, ox, oy float64) (v quickLookZoomView, cx, cy float64) {
	cols, sw := quickLookZoomSpan(g.bw, g.availW, g.cw, s)
	rows, sh := quickLookZoomSpan(g.bh, g.availH, g.ch, s)
	cx = max(min(ox, g.bw-sw), 0)
	cy = max(min(oy, g.bh-sh), 0)
	v.cols, v.rows = cols, rows
	v.x, v.y = 1+(g.availW-cols)/2, 1+(g.availH-rows)/2
	u := float64(quickLookCropUnit)
	v.crop = image.Rect(int(cx/g.bw*u+0.5), int(cy/g.bh*u+0.5), int((cx+sw)/g.bw*u+0.5), int((cy+sh)/g.bh*u+0.5))
	return v, cx, cy
}

func (g quickLookZoomGeom) now(z *picZoom) (s, ox, oy float64) {
	if z.scale <= 0 {
		return g.fit, 0, 0
	}
	return z.scale, z.ox, z.oy
}

func (g quickLookZoomGeom) zoomTo(z *picZoom, s, ax, ay float64) bool {
	s = min(s, g.top)
	if s <= g.fit*1.001 {
		return false
	}
	old, ox, oy := g.now(z)
	was, ox, oy := g.view(old, ox, oy)
	bx, by := ox+ax/old, oy+ay/old
	next, _, _ := g.view(s, 0, 0)
	ax += float64((was.x - next.x) * g.cw)
	ay += float64((was.y - next.y) * g.ch)
	z.scale = s
	_, z.ox, z.oy = g.view(s, bx-ax/s, by-ay/s)
	return true
}

func (g quickLookZoomGeom) act(z *picZoom, act string) (ok, fit bool) {
	s, ox, oy := g.now(z)
	v, _, _ := g.view(s, ox, oy)
	ax, ay := float64(v.cols*g.cw)/2, float64(v.rows*g.ch)/2
	dx, dy := 0.0, 0.0
	switch act {
	case "line_down":
		dy = ay / 4
	case "line_up":
		dy = -ay / 4
	case "column_left":
		dx = -ax / 4
	case "column_right":
		dx = ax / 4
	case "zoom_in":
		return true, !g.zoomTo(z, s*quickLookZoomStep, ax, ay)
	case "zoom_out":
		return true, !g.zoomTo(z, s/quickLookZoomStep, ax, ay)
	case "zoom_fit":
		return true, true
	case "zoom_actual":
		return true, !g.zoomTo(z, 1, ax, ay)
	default:
		return false, false
	}
	if z.scale <= 0 {
		return false, false
	}
	_, z.ox, z.oy = g.view(s, ox+dx/s, oy+dy/s)
	return true, false
}

func (g quickLookZoomGeom) wheel(z *picZoom, ax, ay float64, up bool) bool {
	s, _, _ := g.now(z)
	if up {
		s *= quickLookZoomWheel
	} else {
		s /= quickLookZoomWheel
	}
	return g.zoomTo(z, s, ax, ay)
}

func (z *picZoom) press(x, y int) {
	z.drag, z.dragX, z.dragY, z.dragOX, z.dragOY = true, x, y, z.ox, z.oy
}

func (g quickLookZoomGeom) dragTo(z *picZoom, x, y int) {
	dx, dy := float64((x-z.dragX)*g.cw)/z.scale, float64((y-z.dragY)*g.ch)/z.scale
	_, z.ox, z.oy = g.view(z.scale, z.dragOX-dx, z.dragOY-dy)
}

func zoomLabel(s float64) string {
	if s <= 0 {
		return "zoom"
	}
	return "zoom " + strconv.Itoa(int(math.Round(s*100))) + "%"
}

func (m *OS) quickLookZoomFit() {
	m.quickLook.quickLookZoomEnd()
}

func (ql *quickLookState) quickLookZoomEnd() {
	ql.quickLookZoomReset()
	if !ql.free && !quickLookMoves(ql.res) {
		ql.inside = false
	}
}

// QuickLookZoom runs a zoom key: zoom_in, zoom_out, zoom_fit or zoom_actual,
// around the middle of the view, or a line or column key that moves a zoomed
// view. It reports false where the picture cannot zoom or the key does
// nothing, so the key goes on.
func (m *OS) QuickLookZoom(act string) bool {
	g, ok := m.quickLookZoomGeomNow()
	if !ok {
		return false
	}
	ql := &m.quickLook
	ok, fit := g.act(&ql.zoom.picZoom, act)
	switch {
	case !ok:
		return false
	case fit:
		m.quickLookZoomFit()
	default:
		ql.inside = true
	}
	return true
}

// QuickLookPan moves the zoomed view by an eighth of it for a key that moves
// a line or a column. It reports false when the picture is not zoomed.
func (m *OS) QuickLookPan(act string) bool {
	return m.quickLook.zoom.scale > 0 && m.QuickLookZoom(act)
}

func (m *OS) quickLookOnPicture(g quickLookZoomGeom, x, y int) (ax, ay float64, ok bool) {
	pic := m.quickLook.pic
	if !pic.ok || x < pic.x || x >= pic.x+pic.cols || y < pic.y || y >= pic.y+pic.rows {
		return 0, 0, false
	}
	return (float64(x-pic.x) + 0.5) * float64(g.cw), (float64(y-pic.y) + 0.5) * float64(g.ch), true
}

func (m *OS) quickLookZoomWheel(x, y int, up bool) bool {
	g, ok := m.quickLookZoomGeomNow()
	if !ok {
		return false
	}
	ax, ay, on := m.quickLookOnPicture(g, x, y)
	if !on {
		return false
	}
	ql := &m.quickLook
	if !g.wheel(&ql.zoom.picZoom, ax, ay, up) {
		m.quickLookZoomFit()
		return true
	}
	ql.inside = true
	return true
}

func (m *OS) quickLookPanPress(x, y int) bool {
	ql := &m.quickLook
	g, ok := m.quickLookZoomGeomNow()
	if !ok || ql.zoom.scale <= 0 {
		return false
	}
	if _, _, on := m.quickLookOnPicture(g, x, y); !on {
		return false
	}
	ql.zoom.press(x, y)
	return true
}

func (m *OS) quickLookPanDrag(x, y int) bool {
	ql := &m.quickLook
	z := &ql.zoom
	if !ql.open || !z.drag {
		return false
	}
	g, ok := m.quickLookZoomGeomNow()
	if !ok || z.scale <= 0 {
		z.drag = false
		return false
	}
	g.dragTo(&z.picZoom, x, y)
	return true
}

func (m *OS) quickLookZoomHints(h []overlay.Hint, t config.Table) []overlay.Hint {
	reg := m.KeybindRegistry
	in, out := reg.Keys(t, "zoom_in"), reg.Keys(t, "zoom_out")
	if len(in) == 0 || len(out) == 0 {
		return h
	}
	s := m.quickLook.zoom.scale
	h = append(h, overlay.Hint{Key: in[0] + " " + out[0], Label: zoomLabel(s)})
	if s <= 0 {
		return h
	}
	if k := reg.Keys(t, "zoom_fit"); len(k) > 0 {
		h = append(h, overlay.Hint{Key: k[0], Label: "fit"})
	}
	return h
}

func quickLookZoomKey(g quickLookZoomGeom, s float64, img *composer.Image, cols, rows int) previewKey {
	k := pixelsKey(img, cols, rows)
	fitW := float64(cols * g.cw)
	need := min(s*g.bw, float64(img.Width))
	z := 1
	for fitW*float64(z) < need*0.99 && fitW*float64(z) < float64(img.Width) {
		z *= quickLookZoomTier
	}
	if z > 1 {
		k.zoom = z
	}
	return k
}

func (m *OS) quickLookZoomPic(img *composer.Image, cols, rows int, v quickLookZoomView) quickLookPic {
	z := &m.quickLook.zoom
	k := pixelsKey(img, cols, rows)
	if z.heldOK && z.held.sum == k.sum {
		k = z.held
	}
	return quickLookPic{ok: true, key: k, x: v.x, y: v.y, cols: v.cols, rows: v.rows, crop: v.crop}
}

type quickLookShown struct {
	key    previewKey
	target quickLookTarget
	page   int
	ok     bool
}

func (m *OS) quickLookKeepShown(r *quickLookResult, pic quickLookPic) quickLookPic {
	ql := &m.quickLook
	p := m.replyPreviewer()
	if p.ready(pic.key) {
		ql.shown = quickLookShown{key: pic.key, target: r.target, page: r.page, ok: true}
		return pic
	}
	s := ql.shown
	if s.ok && s.target == r.target && s.page == r.page && ql.playOf() == nil && p.ready(s.key) {
		pic.key = s.key
	}
	return pic
}

func (m *OS) quickLookZoomPrepare(innerW, bodyH int) tea.Cmd {
	ql := &m.quickLook
	if ql.zoom.scale <= 0 {
		return nil
	}
	g, ok := m.quickLookZoomGeomAt(innerW, bodyH)
	if !ok {
		return nil
	}
	r := ql.res
	_, _, cols, rows := m.quickLookPicBox(r.img, innerW, bodyH)
	want := quickLookZoomKey(g, ql.zoom.scale, r.img, cols, rows)
	p := m.replyPreviewer()
	p.mu.Lock()
	if pic := p.pics[want]; pic != nil && len(pic.png) > 0 {
		ql.zoom.held, ql.zoom.heldOK = want, true
	}
	p.mu.Unlock()
	return tea.Batch(m.prepareKey(r.img, want, m.overlayUI().Canvas), m.quickLookSharpRead(g))
}

func (m *OS) quickLookSharpRead(g quickLookZoomGeom) tea.Cmd {
	ql := &m.quickLook
	r, z := ql.res, &ql.zoom
	if z.sharpOut || (r.kind != "image" && r.kind != "pdf") {
		return nil
	}
	long := max(g.bw, g.bh)
	have := max(r.img.Width, r.img.Height)
	need := int(math.Ceil(z.scale * long))
	need = min((need+511)/512*512, quickLookZoomReadPx)
	if r.kind == "image" {
		need = min(need, int(long))
	}
	if need <= have*9/8 || need <= z.sharpPx {
		return nil
	}
	t, page, paged := ql.target, r.page, quickLookPaged(r)
	var call func(host, verb string, params map[string]any) (json.RawMessage, error)
	if t.host != "" {
		call = m.verbOnHostCaller()
	}
	want := session.PreviewWant{MaxPx: need}
	if paged {
		want.Page, want.PagesKnown = page, true
	}
	ascii := chromekit.UseASCII()
	ctx, cancel := context.WithTimeout(context.Background(), quickLookTimeout)
	z.sharpSeq++
	z.sharpOut, z.sharpPx, z.sharpCancel = true, need, cancel
	seq := z.sharpSeq
	return func() tea.Msg {
		defer cancel()
		raw, err := quickLookWantReply(ctx, call, t, want)
		msg := quickLookSharpMsg{target: t, page: page, seq: seq}
		if err == nil {
			msg.img = quickLookDecode(t, raw, nil, ascii).img
		}
		return msg
	}
}

func (m *OS) applyQuickLookSharp(msg quickLookSharpMsg) {
	ql := &m.quickLook
	z := &ql.zoom
	if !z.sharpOut || msg.seq != z.sharpSeq {
		return
	}
	z.sharpOut, z.sharpCancel = false, nil
	r := ql.res
	if !ql.open || z.scale <= 0 || r == nil || r.img == nil || msg.img == nil || msg.target != ql.target ||
		(quickLookPaged(r) && r.page != msg.page) || msg.img.Width <= r.img.Width {
		return
	}
	read := float64(r.img.Width) / float64(r.img.Height)
	if math.Abs(float64(msg.img.Width)/float64(msg.img.Height)-read) > read/50 {
		return
	}
	msg.img.Name = r.img.Name
	r.img = msg.img
}
