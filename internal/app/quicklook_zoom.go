package app

import (
	"context"
	"encoding/json"
	"image"
	"math"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"tuios.dev/ui/kit"
)

const (
	quickLookZoomReadPx   = 4096
	quickLookZoomUploadPx = 4 << 20
	quickLookZoomTier     = 4
)

type picZoom struct {
	kit.Zoom
	held   previewKey
	heldOK bool

	atX, atY float64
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
func (m *OS) QuickLookZoomed() bool { return m.quickLook.open && m.quickLook.zoom.Scale > 0 }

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

func (m *OS) quickLookCell() (cw, ch int) {
	cw, ch = m.hostCellSize()
	if cw <= 0 || ch <= 0 {
		return 8, 16
	}
	return cw, ch
}

type quickLookZoomGeom struct {
	kit.ZoomBox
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
	var g quickLookZoomGeom
	g.Cols, g.Rows = m.quickLookPicArea(innerW, bodyH)
	g.CellW, g.CellH = m.quickLookCell()
	g.PicW, g.PicH = quickLookBase(r)
	_, _, cols, rows := m.quickLookPicBox(r.img, innerW, bodyH)
	g.Fit = min(float64(cols*g.CellW)/g.PicW, float64(rows*g.CellH)/g.PicH)
	g.Max = kit.ZoomMax
	return g, g.Fit > 0
}

func (m *OS) quickLookZoomGeomNow() (quickLookZoomGeom, bool) {
	innerW, bodyH := m.quickLookSize()
	return m.quickLookZoomGeomAt(innerW, bodyH)
}

func (g quickLookZoomGeom) view(s, ox, oy float64) (v quickLookZoomView, cx, cy float64) {
	kv := g.View(s, ox, oy)
	return quickLookZoomView{x: 1 + kv.X, y: 1 + kv.Y, cols: kv.Cols, rows: kv.Rows}, kv.SrcX, kv.SrcY
}

func (g quickLookZoomGeom) place(z *picZoom, pic *previewPicture) quickLookZoomView {
	if pic == nil || pic.w <= 0 || pic.h <= 0 {
		v, _, _ := g.view(z.Scale, z.X, z.Y)
		return v
	}
	p := g.Place(&z.Zoom, kit.ZoomCopy{W: pic.w, H: pic.h, Margin: pic.margin}, z.atX, z.atY)
	return quickLookZoomView{x: 1 + p.X, y: 1 + p.Y, cols: p.Cols, rows: p.Rows, crop: p.Src}
}

func (g quickLookZoomGeom) wheel(z *picZoom, bx, by float64, up bool) bool {
	s, _, _ := g.Now(&z.Zoom)
	if up {
		s *= kit.ZoomWheel
	} else {
		s /= kit.ZoomWheel
	}
	z.atX, z.atY = bx, by
	return g.ZoomAt(&z.Zoom, s, bx, by)
}

func (g quickLookZoomGeom) act(z *picZoom, act string) (ok, fit bool) {
	ax, ay := g.Center(&z.Zoom)
	z.atX, z.atY = float64(g.Cols*g.CellW)/2, float64(g.Rows*g.CellH)/2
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
		return true, !g.Step(&z.Zoom, true)
	case "zoom_out":
		return true, !g.Step(&z.Zoom, false)
	case "zoom_fit":
		return true, true
	case "zoom_actual":
		return true, !g.ZoomTo(&z.Zoom, 1, ax, ay)
	default:
		return false, false
	}
	return g.Pan(&z.Zoom, dx, dy), false
}

func zoomLabel(s float64) string {
	if s <= 0 {
		return "zoom"
	}
	return "zoom " + kit.ZoomPercent(s)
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
	return m.quickLook.zoom.Scale > 0 && m.QuickLookZoom(act)
}

func (m *OS) quickLookOnPicture(g quickLookZoomGeom, x, y int) (bx, by float64, ok bool) {
	pic := m.quickLook.pic
	if !pic.ok || x < pic.x || x >= pic.x+pic.cols || y < pic.y || y >= pic.y+pic.rows {
		return 0, 0, false
	}
	return (float64(x-pic.x+pic.inX) + 0.5) * float64(g.CellW), (float64(y-pic.y+pic.inY) + 0.5) * float64(g.CellH), true
}

func (m *OS) quickLookZoomWheel(x, y int, up bool) bool {
	g, ok := m.quickLookZoomGeomNow()
	if !ok {
		return false
	}
	bx, by, on := m.quickLookOnPicture(g, x, y)
	if !on {
		return false
	}
	ql := &m.quickLook
	if !g.wheel(&ql.zoom.picZoom, bx, by, up) {
		m.quickLookZoomFit()
		return true
	}
	ql.inside = true
	return true
}

func (m *OS) quickLookPanPress(x, y int) bool {
	ql := &m.quickLook
	g, ok := m.quickLookZoomGeomNow()
	if !ok || ql.zoom.Scale <= 0 {
		return false
	}
	if _, _, on := m.quickLookOnPicture(g, x, y); !on {
		return false
	}
	ql.zoom.Press(x, y)
	return true
}

func (m *OS) quickLookPanDrag(x, y int) bool {
	ql := &m.quickLook
	z := &ql.zoom
	if !ql.open || !z.Dragging() {
		return false
	}
	g, ok := m.quickLookZoomGeomNow()
	if !ok || z.Scale <= 0 {
		z.Release()
		return false
	}
	g.DragTo(&z.Zoom, x, y)
	return true
}

func (m *OS) quickLookZoomHints(h []overlay.Hint, t config.Table) []overlay.Hint {
	reg := m.KeybindRegistry
	in, out := reg.Keys(t, "zoom_in"), reg.Keys(t, "zoom_out")
	if len(in) == 0 || len(out) == 0 {
		return h
	}
	s := m.quickLook.zoom.Scale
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
	fitW := float64(cols * g.CellW)
	need := min(s*g.PicW, float64(img.Width))
	z := 1
	for fitW*float64(z) < need*0.99 && fitW*float64(z) < float64(img.Width) {
		z *= quickLookZoomTier
	}
	if z > 1 {
		k.zoom = z
	}
	return k
}

func (m *OS) quickLookZoomPic(g quickLookZoomGeom, r *quickLookResult, cols, rows int) quickLookPic {
	z := &m.quickLook.zoom
	k := pixelsKey(r.img, cols, rows)
	if z.heldOK && z.held.sum == k.sum {
		k = z.held
	}
	pic := m.quickLookKeepShown(r, quickLookPic{ok: true, key: k})
	p := m.replyPreviewer()
	p.mu.Lock()
	v := g.place(&z.picZoom, p.pics[pic.key])
	p.mu.Unlock()
	pic.x, pic.y, pic.cols, pic.rows, pic.crop = v.x, v.y, v.cols, v.rows, v.crop
	pic.inX, pic.inY = v.x-1, v.y-1
	return pic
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
	if ql.zoom.Scale <= 0 {
		return nil
	}
	g, ok := m.quickLookZoomGeomAt(innerW, bodyH)
	if !ok {
		return nil
	}
	r := ql.res
	_, _, cols, rows := m.quickLookPicBox(r.img, innerW, bodyH)
	want := quickLookZoomKey(g, ql.zoom.Scale, r.img, cols, rows)
	want.edged = true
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
	long := max(g.PicW, g.PicH)
	have := max(r.img.Width, r.img.Height)
	need := int(math.Ceil(z.Scale * long))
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
	if !ql.open || z.Scale <= 0 || r == nil || r.img == nil || msg.img == nil || msg.target != ql.target ||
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
