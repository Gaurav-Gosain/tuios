package kit

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

func grid(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), uint8((x/40 + y/40) % 2 * 200), 255})
		}
	}
	return img
}

func viewerFrame(t testing.TB, lvl motion.Level) *ui.Frame {
	f := frame(t, 60, 20, token.TrueColor)
	f.CellW, f.CellH = 10, 20
	f.Graphics = ui.GraphicsPixels
	f.Motion = lvl
	return f
}

var viewerBox = cell.Rect{X: 5, Y: 2, W: 40, H: 15}

func wheelAt(x, y int, up bool) ui.Event {
	b := ui.WheelDown
	if up {
		b = ui.WheelUp
	}
	return ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: b, Action: ui.Wheel}}
}

func mouseAt(x, y int, a ui.MouseAction, count int) ui.Event {
	return ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: ui.Left, Action: a, Count: count}}
}

func TestZoomKeepsThePointUnderThePointer(t *testing.T) {
	b := ZoomBox{PicW: 1600, PicH: 900, Cols: 80, Rows: 24, CellW: 10, CellH: 20}
	var z Zoom
	ax, ay := 130.0, 210.0
	at := func() (x, y float64) {
		s, _, _ := b.Now(&z)
		v := b.ViewOf(&z)
		ox, oy := b.edge(s)
		return v.SrcX + (ax-ox)/s, v.SrcY + (ay-oy)/s
	}
	for range 6 {
		px, py := at()
		s, _, _ := b.Now(&z)
		if !b.ZoomAt(&z, s*ZoomWheel, ax, ay) {
			t.Fatal("a wheel step up did not zoom in")
		}
		qx, qy := at()
		if math.Abs(px-qx) > 0.5 || math.Abs(py-qy) > 0.5 {
			t.Fatalf("ASSERTION: the point under the pointer moved from %.1f,%.1f to %.1f,%.1f", px, py, qx, qy)
		}
	}
	for b.Wheel(&z, ax, ay, false) {
	}
	if z.Zoomed() {
		t.Fatalf("wheel steps down did not end at the fit: %+v", z)
	}
	if z.Scale = 3; b.Pan(&z, -1e6, -1e6) && (z.X != 0 || z.Y != 0) {
		t.Fatalf("a pan past the top left left the view outside the picture: %+v", z)
	}
	b.Pan(&z, 1e6, 1e6)
	if v := b.ViewOf(&z); math.Abs(v.SrcX+v.SrcW-b.PicW) > 1e-6 || math.Abs(v.SrcY+v.SrcH-b.PicH) > 1e-6 {
		t.Fatalf("a pan past the bottom right left the view outside the picture: %+v", v)
	}
}

// TestImageViewerAlwaysPlacesThePicture drives the viewer through wheel
// zooms with their motion, a drag, the keys, a double click, the fill and
// the fit, and draws a frame every 16 ms. Every frame must place exactly
// one picture with pixels and a box on screen: no step shows nothing.
//
// NEGATIVE CONTROL: with Draw skipping the picture while a zoom moves, the
// test fails at "frame N placed 0 pictures".
func TestImageViewerAlwaysPlacesThePicture(t *testing.T) {
	f := viewerFrame(t, motion.Full)
	v := &ImageViewer{ID: hit.Key("viewer"), Picture: grid(1600, 900), Focused: true}
	now := time.Unix(1000, 0)
	n := 0
	draw := func(frames int) {
		t.Helper()
		for range frames {
			now = now.Add(16 * time.Millisecond)
			next(f, now)
			v.Draw(f, viewerBox)
			f.End()
			n++
			pics := f.Pictures()
			if len(pics) == 0 {
				t.Fatalf("ASSERTION: frame %d placed 0 pictures, want 1", n)
			}
			for _, q := range pics[1:] {
				if q.Key != pics[0].Key || q.Rect != pics[0].Rect {
					t.Fatalf("ASSERTION: frame %d placed two different pictures: %+v and %+v", n, pics[0], q)
				}
			}
			p := pics[0]
			if p.Image == nil || p.Image.Bounds().Empty() || p.Clip.Empty() || p.Key == "" {
				t.Fatalf("ASSERTION: frame %d placed an empty picture: %+v", n, p)
			}
			if !inside(viewerBox, p.Clip.X, p.Clip.Y) {
				t.Fatalf("ASSERTION: frame %d shows the picture outside the viewer: %+v", n, p.Clip)
			}
		}
	}
	draw(1)
	cx, cy := viewerBox.X+12, viewerBox.Y+5
	for range 3 {
		v.Update(wheelAt(cx, cy, true))
		draw(3)
	}
	draw(12)
	v.Update(mouseAt(cx, cy, ui.Press, 1))
	for i := range 6 {
		v.Update(mouseAt(cx-i, cy-i/2, ui.Motion, 0))
		draw(1)
	}
	v.Update(mouseAt(cx-6, cy-3, ui.Release, 0))
	for _, k := range []string{"l", "j", "h", "k", "+", "-", "f", "1", "0"} {
		v.Update(ui.Key(k))
		draw(12)
	}
	v.Update(mouseAt(cx, cy, ui.Press, 2))
	draw(12)
	if !v.Zoom.Zoomed() {
		t.Fatal("a double click at the fit did not zoom in")
	}
	v.Update(mouseAt(cx, cy, ui.Press, 2))
	draw(12)
	if v.Zoom.Zoomed() {
		t.Fatal("a double click on a zoomed picture did not fit it again")
	}
}

func TestImageViewerPanMovesOnePicture(t *testing.T) {
	f := viewerFrame(t, motion.Off)
	v := &ImageViewer{Picture: grid(1600, 900), Focused: true}
	v.Draw(f, viewerBox)
	v.Update(ui.Key("1"))
	next(f, f.Now.Add(time.Second))
	v.Draw(f, viewerBox)
	first := f.Pictures()[0]
	x, y := viewerBox.X+20, viewerBox.Y+7
	v.Update(mouseAt(x, y, ui.Press, 1))
	v.Update(mouseAt(x-3, y-2, ui.Motion, 0))
	next(f, f.Now.Add(time.Second))
	v.Draw(f, viewerBox)
	moved := f.Pictures()[0]
	if moved.Key != first.Key {
		t.Fatalf("ASSERTION: a drag of 3 cells sent a new picture: %q, then %q", first.Key, moved.Key)
	}
	if moved.Src != first.Src.Add(image.Pt(3*f.CellW, 2*f.CellH)) {
		t.Fatalf("ASSERTION: the drag did not move the picture with the pointer: %v, then %v", first.Src, moved.Src)
	}
	if moved.Clip != first.Clip {
		t.Fatalf("the drag moved the view box: %+v, then %+v", first.Clip, moved.Clip)
	}
}

func TestImageViewerMotion(t *testing.T) {
	for _, lvl := range []motion.Level{motion.Full, motion.Basic, motion.Off} {
		f := viewerFrame(t, lvl)
		v := &ImageViewer{Picture: grid(1600, 900), Focused: true}
		v.Draw(f, viewerBox)
		f.End()
		fit := f.Pictures()[0].Src
		v.Update(ui.Key("+"))
		next(f, f.Now.Add(16*time.Millisecond))
		v.Draw(f, viewerBox)
		f.End()
		next(f, f.Now.Add(40*time.Millisecond))
		v.Draw(f, viewerBox)
		_, _, wake := f.End()
		target := v.Zoom.Scale
		shown, _, _ := v.geom.Now(&v.shown)
		switch lvl {
		case motion.Full:
			if !wake || shown >= target || shown <= v.geom.FitScale() {
				t.Fatalf("ASSERTION: at full motion the first frame of a zoom is at %.3f, want between the fit %.3f and %.3f, and a wake", shown, v.geom.FitScale(), target)
			}
			next(f, f.Now.Add(time.Second))
			v.Draw(f, viewerBox)
			if s, _, _ := v.geom.Now(&v.shown); s != target {
				t.Fatalf("ASSERTION: the zoom did not end at its scale: %.3f, want %.3f", s, target)
			}
		default:
			if wake || shown != target {
				t.Fatalf("ASSERTION: at motion %s the zoom moved over frames: %.3f, want %.3f at once", lvl, shown, target)
			}
		}
		if f.Pictures()[0].Src == fit {
			t.Fatalf("at motion %s the zoom did not change the picture", lvl)
		}
	}
}

func TestImageViewerDrawsBlocksOnACellsHost(t *testing.T) {
	f := frame(t, 60, 20, token.TrueColor)
	f.CellW, f.CellH = 10, 20
	v := &ImageViewer{Picture: grid(1600, 900)}
	v.Draw(f, viewerBox)
	if len(f.Pictures()) != 0 {
		t.Fatal("a cells host got a picture")
	}
	v.Update(wheelAt(viewerBox.X+20, viewerBox.Y+7, true))
	next(f, f.Now.Add(time.Second))
	v.Draw(f, viewerBox)
	glyphs := 0
	for y := viewerBox.Y; y < viewerBox.Y+viewerBox.H; y++ {
		for x := viewerBox.X; x < viewerBox.X+viewerBox.W; x++ {
			if c := f.Buf.At(x, y); c.Rune != 0 && c.Rune != ' ' {
				glyphs++
			}
		}
	}
	if glyphs < viewerBox.W*viewerBox.H/2 {
		t.Fatalf("ASSERTION: the zoomed picture drew %d glyph cells in a %dx%d box", glyphs, viewerBox.W, viewerBox.H)
	}
}

func TestImageViewerReadout(t *testing.T) {
	f := viewerFrame(t, motion.Off)
	v := &ImageViewer{Picture: grid(1600, 900), Focused: true}
	v.Draw(f, viewerBox)
	for _, c := range []struct{ key, want string }{
		{"", "Fit 25%"}, {"1", "1:1"}, {"f", "Fill 33%"}, {"0", "Fit 25%"}, {"+", "38%"},
	} {
		if c.key != "" {
			v.Update(ui.Key(c.key))
		}
		next(f, f.Now.Add(time.Second))
		v.Draw(f, viewerBox)
		if got := v.Readout(); got != c.want {
			t.Fatalf("after %q the readout is %q, want %q", c.key, got, c.want)
		}
		if !strings.Contains(f.Buf.String(), c.want) {
			t.Fatalf("after %q the corner does not show %q:\n%s", c.key, c.want, f.Buf.String())
		}
	}
}

// TestImageViewerKeepsTheReadoutClear zooms until the picture fills the box
// and checks that the picture fills the bottom row up to the readout chip,
// and that no picture covers the chip.
func TestImageViewerKeepsTheReadoutClear(t *testing.T) {
	f := viewerFrame(t, motion.Off)
	v := &ImageViewer{Picture: grid(1600, 900), Focused: true}
	v.Draw(f, viewerBox)
	for range 5 {
		v.Update(ui.Key("+"))
	}
	next(f, f.Now.Add(time.Second))
	v.Draw(f, viewerBox)
	f.End()
	chip := v.hole
	if chip.Empty() {
		t.Fatal("the zoomed viewer drew no readout chip")
	}
	bottom := viewerBox.Y + viewerBox.H - 1
	coversBottom := false
	for _, p := range f.Pictures() {
		if !p.Clip.Intersect(chip).Empty() {
			t.Fatalf("ASSERTION: a picture clipped to %+v covers the readout chip %+v", p.Clip, chip)
		}
		if p.Clip.Y+p.Clip.H-1 >= bottom && p.Clip.X == viewerBox.X {
			coversBottom = true
		}
	}
	if !coversBottom {
		t.Fatalf("ASSERTION: the zoomed picture stops short of the bottom row %d: %+v", bottom, f.Pictures())
	}
	if row := rowText(f, chip.Y); !strings.Contains(row, v.Readout()) {
		t.Fatalf("the chip row %q does not show %q", row, v.Readout())
	}
}

// TestImageViewerReadoutFollowsThePicture starts a zoom at full motion and
// checks that the chip shows the zoom on screen, not the zoom the motion
// ends at.
func TestImageViewerReadoutFollowsThePicture(t *testing.T) {
	f := viewerFrame(t, motion.Full)
	v := &ImageViewer{Picture: grid(1600, 900), Focused: true}
	v.Draw(f, viewerBox)
	f.End()
	v.Update(ui.Key("1"))
	next(f, f.Now.Add(16*time.Millisecond))
	v.Draw(f, viewerBox)
	f.End()
	if row := rowText(f, v.hole.Y); strings.Contains(row, "1:1") {
		t.Fatalf("ASSERTION: the first frame of a zoom to 1:1 already shows 1:1 over a smaller picture: %q", row)
	}
	next(f, f.Now.Add(time.Second))
	v.Draw(f, viewerBox)
	if row := rowText(f, v.hole.Y); !strings.Contains(row, "1:1") {
		t.Fatalf("the zoom ended without 1:1 on the chip: %q", row)
	}
}

// TestImageViewerZoomReusesThePicture checks that the frames of a zoom
// move the source over the picture already sent and send no new one.
func TestImageViewerZoomReusesThePicture(t *testing.T) {
	f := viewerFrame(t, motion.Full)
	v := &ImageViewer{Picture: grid(1600, 900)}
	v.Draw(f, viewerBox)
	f.End()
	rest := f.Pictures()[0]
	part := func(p ui.Picture) float64 { return float64(p.Src.Dx()) / float64(p.Image.Bounds().Dx()) }
	key := ""
	v.Update(wheelAt(viewerBox.X+20, viewerBox.Y+7, true))
	for i := range 3 {
		next(f, f.Now.Add(20*time.Millisecond))
		v.Draw(f, viewerBox)
		f.End()
		p := f.Pictures()[0]
		if i == 0 {
			key = p.Key
		}
		if p.Key != key {
			t.Fatalf("ASSERTION: frame %d of the zoom sent a new picture %q, want the sent %q", i, p.Key, key)
		}
		if len(p.Else) != 1 || p.Else[0].Key != rest.Key {
			t.Fatalf("ASSERTION: frame %d does not name the copy that is on screen: %+v", i, p.Else)
		}
		if part(p) >= part(rest) && i > 0 {
			t.Fatalf("frame %d of the zoom did not grow the picture: %v", i, p.Src)
		}
	}
	next(f, f.Now.Add(time.Second))
	v.Draw(f, viewerBox)
	f.End()
	if p := f.Pictures()[0]; p.Key != key || part(p) >= part(rest) {
		t.Fatal("the zoom did not end larger than the fit")
	}
}

// TestImageViewerResizeReusesThePicture draws the viewer in boxes of other
// sizes, as a resize of the window does, and scrolls it out of view twice.
// Each box places the picture that the first box sent.
func TestImageViewerResizeReusesThePicture(t *testing.T) {
	f := viewerFrame(t, motion.Off)
	v := &ImageViewer{Picture: grid(1600, 1067)}
	key := ""
	for i, r := range []cell.Rect{{W: 46, H: 17}, {W: 44, H: 17}, {W: 34, H: 13}, {W: 50, H: 19}, {W: 46, H: 17}} {
		next(f, f.Now.Add(time.Second))
		v.Draw(f, r)
		f.End()
		p := f.Pictures()[0]
		if i == 0 {
			key = p.Key
		}
		if p.Key != key {
			t.Fatalf("ASSERTION: a box of %d by %d sent a new picture %q, want the sent %q", r.W, r.H, p.Key, key)
		}
		if i == 0 || i == 3 {
			v.Release()
		}
	}
}

// TestImageViewerZoomOutShowsTheWholeView zooms in, drags, and wheels out
// ten notches. Every frame of the zoom out places a picture that covers the
// whole view, not the old zoomed part shrunk on an empty box.
func TestImageViewerZoomOutShowsTheWholeView(t *testing.T) {
	f := viewerFrame(t, motion.Off)
	v := &ImageViewer{Picture: grid(1600, 900), Focused: true}
	v.Draw(f, viewerBox)
	x, y := viewerBox.X+20, viewerBox.Y+7
	for range 8 {
		v.Update(wheelAt(x, y, true))
	}
	next(f, f.Now.Add(time.Second))
	v.Draw(f, viewerBox)
	v.Update(mouseAt(x, y, ui.Press, 1))
	v.Update(mouseAt(x+6, y+3, ui.Motion, 0))
	v.Update(mouseAt(x+6, y+3, ui.Release, 0))
	next(f, f.Now.Add(time.Second))
	v.Draw(f, viewerBox)
	f.End()
	f.Motion = motion.Full
	next(f, f.Now.Add(time.Second))
	v.Draw(f, viewerBox)
	f.End()
	for range 10 {
		v.Update(wheelAt(x, y, false))
	}
	for i := range 30 {
		next(f, f.Now.Add(16*time.Millisecond))
		v.Draw(f, viewerBox)
		f.End()
		z := v.shown
		view := v.geom.ViewOf(&z)
		dst := cell.Rect{X: viewerBox.X + view.X, Y: viewerBox.Y + view.Y, W: view.Cols, H: view.Rows}
		pics := f.Pictures()
		if len(pics) == 0 {
			t.Fatalf("frame %d of the zoom out placed no picture", i)
		}
		if p := pics[0].Rect; p.X > dst.X+1 || p.Y > dst.Y+1 || p.X+p.W < dst.X+dst.W-1 || p.Y+p.H < dst.Y+dst.H-1 {
			t.Fatalf("frame %d of the zoom out places the picture at %+v, which leaves part of the view %+v empty", i, p, dst)
		}
	}
}

// TestZoomPlaceIsExact places views at many scales and positions and maps
// points of the screen through the placement. Each point must show the
// picture point the view has there, to one pixel of the copy, and to half a
// pixel at the anchor. The cells must cover the whole picture in the box.
//
// NEGATIVE CONTROL: with the edges of the picture rounded to whole cells, as
// ZoomView.X and ZoomView.Cols are, a letterboxed view is up to 10 px off
// and the test fails at "off at the anchor".
func TestZoomPlaceIsExact(t *testing.T) {
	const margin = 90
	b := ZoomBox{PicW: 1600, PicH: 900, Cols: 80, Rows: 24, CellW: 10, CellH: 22}
	c := ZoomCopy{W: 1600, H: 900, Margin: margin}
	z := Zoom{}
	for i := range 400 {
		if i > 0 {
			s := b.FitScale() * math.Pow(b.top()/b.FitScale(), float64(i)/400)
			z = Zoom{Scale: s, X: float64(i*37%1600) * 0.9, Y: float64(i*53%900) * 0.9}
		}
		s, _, _ := b.Now(&z)
		v := b.ViewOf(&z)
		ox, oy := b.edge(s)
		bx, by := 400.0+float64(i%7)*30, 260.0
		p := b.Place(&z, c, bx, by)
		if p.Src.Min.X < 0 || p.Src.Min.Y < 0 || p.Src.Max.X > 1600+2*margin || p.Src.Max.Y > 900+2*margin {
			t.Fatalf("ASSERTION: at scale %.3f the source %v leaves the copy", s, p.Src)
		}
		if float64(p.Y*b.CellH) > oy+1e-6 || float64((p.Y+p.Rows)*b.CellH) < float64(b.Rows*b.CellH)-oy-1e-6 || p.Cols != b.Cols && ox == 0 {
			t.Fatalf("ASSERTION: at scale %.3f the cells %+v do not cover the picture from row pixel %.1f", s, p, oy)
		}
		off := func(x, y float64) float64 {
			gx := float64(p.Src.Min.X-margin) + (x-float64(p.X*b.CellW))*float64(p.Src.Dx())/float64(p.Cols*b.CellW)
			gy := float64(p.Src.Min.Y-margin) + (y-float64(p.Y*b.CellH))*float64(p.Src.Dy())/float64(p.Rows*b.CellH)
			return max(math.Abs(gx-v.SrcX-(x-ox)/s), math.Abs(gy-v.SrcY-(y-oy)/s)) * s
		}
		if d := off(bx, by); d > max(0.5*s, 0.5) {
			t.Fatalf("ASSERTION: at scale %.3f the picture is %.1f px off at the anchor", s, d)
		}
		if d := max(off(0, 0), off(800, 528)); d > max(1.01*s, 1) {
			t.Fatalf("ASSERTION: at scale %.3f the picture is %.1f px off at a corner", s, d)
		}
	}
}

// TestImageViewerZoomHoldsThePointer wheels in and out at 60 frames a second
// with notches that overlap the motion, and maps the pointer through every
// placement. It must stay on one picture point while the zoom is free, the
// last notch out must go straight to the fit, and the frames share a few
// copies.
//
// NEGATIVE CONTROL: with placements rounded to cells the pointer moves
// 10.8 px. With each frame kept against the edges of the box by View, the
// picture is 7.6 px beside the straight way to the fit.
func TestImageViewerZoomHoldsThePointer(t *testing.T) {
	f := viewerFrame(t, motion.Full)
	v := &ImageViewer{Picture: grid(1600, 900)}
	now := time.Unix(1000, 0)
	draw := func() (_, _, _, _ float64, key string) {
		now = now.Add(time.Second / 60)
		next(f, now)
		v.Draw(f, viewerBox)
		f.End()
		p := f.Pictures()[0]
		c := p.Image.(*copyImage)
		sx := float64(p.Rect.W*f.CellW) / float64(p.Src.Dx())
		sy := float64(p.Rect.H*f.CellH) / float64(p.Src.Dy())
		return sx / float64(int(1)<<c.level), sy / float64(int(1)<<c.level), float64(p.Rect.X*f.CellW) - float64(p.Src.Min.X-c.margin)*sx,
			float64(p.Rect.Y*f.CellH) - float64(p.Src.Min.Y-c.margin)*sy, p.Key
	}
	mx, my := viewerBox.X+17, viewerBox.Y+7
	px, py := (float64(mx)+0.5)*float64(f.CellW), (float64(my)+0.5)*float64(f.CellH)
	s, sy, ox, oy, key := draw()
	sent := map[string]bool{key: true}
	ax, ay := (px-ox)/s, (py-oy)/sy
	for i := range 40 {
		if i%2 == 0 && i < 12 {
			v.Update(wheelAt(mx, my, true))
		}
		s, sy, ox, oy, k := draw()
		sent[k] = true
		if d := math.Hypot(ax*s+ox-px, ay*sy+oy-py); d > 3 {
			t.Fatalf("ASSERTION: frame %d of the zoom in, at scale %.2f, is %.1f px off at the pointer", i, s, d)
		}
	}
	v.Update(mouseAt(mx, my, ui.Press, 1))
	v.Update(mouseAt(mx+12, my+5, ui.Motion, 0))
	v.Update(mouseAt(mx+12, my+5, ui.Release, 0))
	draw()
	var at [][4]float64
	for i := range 50 {
		if i%2 == 0 && i < 14 {
			v.Update(wheelAt(viewerBox.X+36, viewerBox.Y+13, false))
		}
		s, sy, ox, oy, k := draw()
		sent[k] = true
		at = append(at, [4]float64{s, ox, sy, oy})
	}
	if len(sent) > 3 {
		t.Fatalf("ASSERTION: the zoom in and out used %d copies of the picture, want at most one for each power of two of its size", len(sent))
	}
	if v.Zoom.Zoomed() {
		t.Fatal("the zoom out did not end at the fit")
	}
	from, to := at[11], at[len(at)-1]
	for i, p := range at[12:] {
		for a := range 2 {
			s, o := p[a*2], p[a*2+1]
			line := to[a*2+1] + (from[a*2+1]-to[a*2+1])*(s-to[a*2])/(from[a*2]-to[a*2])
			if math.Abs(o-line) > 2 {
				t.Fatalf("ASSERTION: the zoom out slides: %d frames after the last notch the picture is %.1f px beside the straight way to the fit", i, o-line)
			}
		}
	}
}

// TestImageViewerSendsAPartOfAHugePicture zooms into a picture too large to
// send whole. At rest the viewer sends the part in view at full size.
func TestImageViewerSendsAPartOfAHugePicture(t *testing.T) {
	f := viewerFrame(t, motion.Off)
	v := &ImageViewer{Picture: grid(6000, 4000), Focused: true}
	v.Draw(f, viewerBox)
	f.End()
	whole := f.Pictures()[0]
	v.Update(ui.Key("1"))
	next(f, f.Now.Add(time.Second))
	v.Draw(f, viewerBox)
	f.End()
	p := f.Pictures()[0]
	if p.Key == whole.Key || p.Src.Dx() != viewerBox.W*f.CellW {
		t.Fatalf("ASSERTION: at 1:1 the view shows %d pixels of %s, want %d of a sharper part", p.Src.Dx(), p.Key, viewerBox.W*f.CellW)
	}
	for _, q := range []ui.Picture{whole, p} {
		if b := q.Image.Bounds(); b.Dx()*b.Dy() > viewerCopyPixels {
			t.Fatalf("ASSERTION: a copy has %v pixels", b)
		}
	}
}

// TestImageViewerCopyRepeatsItsEdge checks the margin of a copy: the pixels
// beside the picture repeat its edge, so a terminal that smooths over the
// source rectangle keeps the edge sharp, and the rest of the margin is clear.
func TestImageViewerCopyRepeatsItsEdge(t *testing.T) {
	for _, level := range []int{0, 1} {
		c := &copyImage{pic: grid(80, 60), part: image.Rect(0, 0, 80, 60), w: 80 >> level, h: 60 >> level, level: level, margin: 5}
		img := c.RGBA()
		in := image.Rect(5, 5, 5+c.w, 5+c.h)
		for y := range img.Rect.Dy() {
			for x := range img.Rect.Dx() {
				var want color.RGBA
				if image.Pt(x, y).In(in.Inset(-1)) {
					want = img.RGBAAt(min(max(x, in.Min.X), in.Max.X-1), min(max(y, in.Min.Y), in.Max.Y-1))
				}
				if got := img.RGBAAt(x, y); got != want {
					t.Fatalf("level %d: pixel %d,%d is %v, want %v", level, x, y, got, want)
				}
			}
		}
	}
}
