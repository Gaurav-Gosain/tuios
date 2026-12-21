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
	for range 6 {
		s0, _, _ := b.Now(&z)
		v0 := b.ViewOf(&z)
		px, py := v0.SrcX+ax/s0, v0.SrcY+ay/s0
		if !b.Wheel(&z, ax, ay, true) {
			t.Fatal("a wheel step up did not zoom in")
		}
		v1 := b.ViewOf(&z)
		ax += float64((v0.X - v1.X) * b.CellW)
		ay += float64((v0.Y - v1.Y) * b.CellH)
		qx, qy := v1.SrcX+ax/z.Scale, v1.SrcY+ay/z.Scale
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
	if moved.Rect.X != first.Rect.X-3 || moved.Rect.Y != first.Rect.Y-2 {
		t.Fatalf("ASSERTION: the drag did not move the picture with the pointer: %+v, then %+v", first.Rect, moved.Rect)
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
		fit := f.Pictures()[0].Rect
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
		if f.Pictures()[0].Rect == fit {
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
// scale the picture already sent and send no new one until the zoom rests.
func TestImageViewerZoomReusesThePicture(t *testing.T) {
	f := viewerFrame(t, motion.Full)
	v := &ImageViewer{Picture: grid(1600, 900)}
	v.Draw(f, viewerBox)
	f.End()
	rest := f.Pictures()[0]
	v.Update(wheelAt(viewerBox.X+20, viewerBox.Y+7, true))
	for i := range 3 {
		next(f, f.Now.Add(20*time.Millisecond))
		v.Draw(f, viewerBox)
		f.End()
		p := f.Pictures()[0]
		if p.Key != rest.Key {
			t.Fatalf("ASSERTION: frame %d of the zoom sent a new picture %q, want the sent %q", i, p.Key, rest.Key)
		}
		if i > 0 && p.Rect.W <= rest.Rect.W {
			t.Fatalf("frame %d of the zoom did not grow the picture: %+v", i, p.Rect)
		}
	}
	next(f, f.Now.Add(time.Second))
	v.Draw(f, viewerBox)
	f.End()
	if f.Pictures()[0].Rect.W <= rest.Rect.W {
		t.Fatal("the zoom did not end larger than the fit")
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
