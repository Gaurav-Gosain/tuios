package tea

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"strings"
	"testing"
	"time"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

func kittyDraw(h *Host, p ...ui.Picture) bt.Cmd {
	return h.Draw(time.Unix(1, 0), func(f *ui.Frame) {
		for _, q := range p {
			f.Picture(q)
		}
	})
}

func kittyHostFor(t *testing.T) *Host {
	t.Helper()
	t.Setenv("TMUX", "")
	t.Setenv("TERM", "xterm-kitty")
	h := NewHost(40, 20, theme())
	h.ImageSupport(bt.ImageSupportMsg{Protocol: bt.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	return h
}

func written(t *testing.T, cmd bt.Cmd) string {
	t.Helper()
	if cmd == nil {
		return ""
	}
	switch m := cmd().(type) {
	case nil:
		return ""
	case bt.BatchMsg:
		var out string
		for _, c := range m {
			out += written(t, c)
		}
		return out
	case bt.RawMsg:
		return fmt.Sprint(m.Msg)
	default:
		if s := reflect.ValueOf(m); s.Kind() == reflect.Slice && s.Type().Elem() == reflect.TypeFor[bt.Cmd]() {
			var out string
			for i := range s.Len() {
				out += written(t, s.Index(i).Interface().(bt.Cmd))
			}
			return out
		}
		t.Fatalf("the command gave %T, want a RawMsg", m)
		return ""
	}
}

// TestKittyStaysQuietForASmallChange changes one row beside a picture. One
// row cannot scroll, so nothing is written for the picture.
func TestKittyStaysQuietForASmallChange(t *testing.T) {
	h := kittyHostFor(t)
	pic := ui.Picture{Rect: cell.Rect{W: 20, H: 10}, Image: image.NewRGBA(image.Rect(0, 0, 400, 400)), Key: "p", Src: image.Rect(0, 0, 200, 200)}
	written(t, kittyDraw(h, pic))
	cmd := h.Draw(time.Unix(1, 0), func(f *ui.Frame) {
		f.Buf.SetString(24, 0, "x", 0)
		f.Picture(pic)
	})
	if cmd != nil {
		t.Fatal("ASSERTION: a one-row change wrote to the terminal")
	}
}

// TestKittySourceIsSentOnce moves the source of a picture. The first frame
// sends the picture and the later ones only the placement.
func TestKittySourceIsSentOnce(t *testing.T) {
	h := kittyHostFor(t)
	pic := ui.Picture{Rect: cell.Rect{X: 2, Y: 3, W: 20, H: 10}, Image: image.NewRGBA(image.Rect(0, 0, 400, 400)), Key: "p", Src: image.Rect(10, 20, 210, 220)}
	first := written(t, kittyDraw(h, pic))
	if strings.Count(first, "a=t") != 1 || !strings.Contains(first, "\x1b[4;3H\x1b_Ga=p") || !strings.Contains(first, "c=20,r=10,x=10,y=20,w=200,h=200") {
		t.Fatalf("ASSERTION: the first frame did not send and place the picture: %.300q", first)
	}
	if n := len(h.View().Images); n != 0 {
		t.Fatalf("Bubble Tea got %d images too", n)
	}
	pic.Src = pic.Src.Add(image.Pt(1, 0))
	next := written(t, kittyDraw(h, pic))
	if strings.Contains(next, "a=t") || !strings.Contains(next, "x=11,") || len(next) > 200 {
		t.Fatalf("ASSERTION: a move wrote %d bytes, want one placement: %.300q", len(next), next)
	}
	if cmd := kittyDraw(h, pic); cmd != nil {
		t.Fatal("ASSERTION: a frame with no change wrote to the terminal")
	}
	if gone := written(t, kittyDraw(h)); !strings.Contains(gone, "a=d,d=i") {
		t.Fatalf("ASSERTION: the picture stayed on screen after it left the frame: %q", gone)
	}
	if back := written(t, kittyDraw(h, pic)); strings.Contains(back, "a=t") || !strings.Contains(back, "a=p") {
		t.Fatalf("ASSERTION: the picture came back with %d bytes, want one placement: %.300q", len(back), back)
	}
}

// TestKittyMoveChangesTheView moves a picture and no text. The view must
// differ after each placement, or Bubble Tea stops its frame clock and the
// next move waits for it.
func TestKittyMoveChangesTheView(t *testing.T) {
	h := kittyHostFor(t)
	img := flatMark(100, 1)
	last := ""
	for x := range 4 {
		out := written(t, kittyDraw(h, still("p", img, cell.Rect{X: x, W: 10, H: 5})))
		if got := h.View().Content; got == last {
			t.Fatalf("ASSERTION: move %d wrote %d bytes and left the view as it was", x, len(out))
		} else {
			last = got
		}
	}
	kittyDraw(h, still("p", img, cell.Rect{X: 3, W: 10, H: 5}))
	if h.View().Content != last {
		t.Fatal("ASSERTION: a frame with no change gave a new view")
	}
}

// TestKittyFramesOutOfOrder runs the commands of two frames in the wrong
// order. The terminal must end with the newer frame.
func TestKittyFramesOutOfOrder(t *testing.T) {
	h := kittyHostFor(t)
	pic := ui.Picture{Rect: cell.Rect{W: 20, H: 10}, Image: image.NewRGBA(image.Rect(0, 0, 400, 400)), Key: "p", Src: image.Rect(0, 0, 200, 200)}
	written(t, kittyDraw(h, pic))
	pic.Src = image.Rect(1, 0, 201, 200)
	older := kittyDraw(h, pic)
	pic.Src = image.Rect(2, 0, 202, 200)
	newer := kittyDraw(h, pic)
	if out := written(t, newer); !strings.Contains(out, "x=2,") {
		t.Fatalf("the newer frame was not written: %q", out)
	}
	if out := written(t, older); out != "" {
		t.Fatalf("ASSERTION: the older frame was written over the newer one: %q", out)
	}
}

// TestKittyShowsAnotherCopyUntilReady moves to a sharper copy of a picture.
// Until it is encoded, the terminal keeps showing the copy it has, moved to
// where the frame wants it.
func TestKittyShowsAnotherCopyUntilReady(t *testing.T) {
	h := kittyHostFor(t)
	small, large := image.NewRGBA(image.Rect(0, 0, 100, 100)), image.NewRGBA(image.Rect(0, 0, 400, 400))
	pic := ui.Picture{Rect: cell.Rect{W: 20, H: 10}, Image: small, Key: "small", Src: image.Rect(0, 0, 100, 100)}
	written(t, kittyDraw(h, pic))
	pic = ui.Picture{Rect: pic.Rect, Image: large, Key: "large", Src: image.Rect(40, 0, 240, 200),
		Else: []ui.PictureCopy{{Image: small, Key: "small", Src: image.Rect(10, 0, 60, 50)}}}
	cmd := kittyDraw(h, pic)
	if out := h.kitty.String(); strings.Contains(out, "a=t") || !strings.Contains(out, "x=10,y=0,w=50,h=50") {
		t.Fatalf("ASSERTION: the frame did not move the copy on screen: %q", out)
	}
	if out := written(t, cmd); strings.Count(out, "a=t") != 1 || !strings.Contains(out, "x=40,y=0,w=200,h=200") || !strings.Contains(out, "a=d,d=i") {
		t.Fatalf("ASSERTION: the sharper copy did not replace the other one: %.300q", out)
	}
}

// TestKittyRedrawAfterAResize resizes the screen, which clears the
// terminal's placements. A terminal that still holds the picture gets only
// the placement. One that lost it, or that gives no answer, gets it again.
func TestKittyRedrawAfterAResize(t *testing.T) {
	for _, c := range []struct {
		name, answer string
		sends        int
	}{{"held", "OK", 0}, {"lost", "ENOENT:no such image", 1}, {"silent", "", 1}} {
		t.Run(c.name, func(t *testing.T) {
			h := kittyHostFor(t)
			pic := ui.Picture{Rect: cell.Rect{W: 20, H: 10}, Image: image.NewRGBA(image.Rect(0, 0, 400, 400)), Key: "p", Src: image.Rect(0, 0, 200, 200)}
			written(t, kittyDraw(h, pic))
			id := h.kitty.shown[0].id
			h.Resize(41, 20)
			if c.answer != "" {
				time.AfterFunc(kittyRedraw+20*time.Millisecond, func() { h.kitty.reply(id, c.answer) })
			}
			out := written(t, kittyDraw(h, pic))
			if n := strings.Count(out, "a=t"); n != c.sends || !strings.Contains(out, "a=p,C=1") {
				t.Fatalf("ASSERTION: the picture was sent %d times after a resize, want %d: %.300q", n, c.sends, out)
			}
			if len(h.kitty.shown) != 1 {
				t.Fatalf("ASSERTION: %d pictures are on screen after a resize, want 1", len(h.kitty.shown))
			}
		})
	}
}

// TestKittyQuitDeletesPictures quits with one picture on screen and one off
// it. Both leave the terminal's memory before the program ends.
func TestKittyQuitDeletesPictures(t *testing.T) {
	h := kittyHostFor(t)
	var ids []uint32
	for i := range 2 {
		written(t, kittyDraw(h, still(fmt.Sprint("p", i), flatMark(100, i), cell.Rect{W: 10, H: 5})))
		ids = append(ids, h.kitty.shown[0].id)
	}
	seq := reflect.ValueOf(h.Quit()())
	if seq.Kind() != reflect.Slice || seq.Len() != 2 {
		t.Fatalf("Quit gave %v, want the deletes and then the quit", seq)
	}
	raw := fmt.Sprint(seq.Index(0).Interface().(bt.Cmd)().(bt.RawMsg).Msg)
	for _, id := range ids {
		if !strings.Contains(raw, fmt.Sprintf("a=d,d=I,q=2,i=%d", id)) {
			t.Errorf("ASSERTION: the terminal keeps picture %d after the program ends: %q", id, raw)
		}
	}
	if _, ok := seq.Index(1).Interface().(bt.Cmd)().(bt.QuitMsg); !ok {
		t.Error("ASSERTION: the program does not quit")
	}
}

// TestKittyMemoryIsBounded shows more pictures than the terminal is asked to
// hold. The oldest ones are deleted.
func TestKittyMemoryIsBounded(t *testing.T) {
	h := kittyHostFor(t)
	deleted := 0
	for i := range kittyHeld + 40 {
		out := written(t, kittyDraw(h, still(fmt.Sprint("p", i), flatMark(16, i), cell.Rect{W: 2, H: 1})))
		deleted += strings.Count(out, "a=d,d=I")
	}
	if len(h.kitty.images) > kittyHeld || deleted != 40 {
		t.Fatalf("ASSERTION: the terminal holds %d pictures and %d were deleted, want at most %d and 40", len(h.kitty.images), deleted, kittyHeld)
	}
}

// TestNoisyPNGStaysClose encodes a photograph with see-through edges. Each
// colour stays within kittyStep, and the alpha is exact.
func TestNoisyPNGStaysClose(t *testing.T) {
	src := noisyPhoto(320, 240, 5)
	for x := range 320 {
		src.SetRGBA(x, 0, color.RGBA{})
	}
	got, err := png.Decode(bytes.NewReader(encodePNG(src)))
	if err != nil {
		t.Fatal(err)
	}
	for y := range 240 {
		for x := range 320 {
			w, g := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA), color.NRGBAModel.Convert(got.At(x, y)).(color.NRGBA)
			if w.A != g.A {
				t.Fatalf("ASSERTION: alpha at %d,%d is %d, want %d", x, y, g.A, w.A)
			}
			for _, d := range []int{int(w.R) - int(g.R), int(w.G) - int(g.G), int(w.B) - int(g.B)} {
				if w.A != 0 && (d > kittyStep || d < -kittyStep) {
					t.Fatalf("ASSERTION: the pixel at %d,%d is %v, want %v", x, y, g, w)
				}
			}
		}
	}
	if lossless := new(bytes.Buffer); png.Encode(lossless, src) == nil && len(encodePNG(src))*3 > lossless.Len()*2 {
		t.Fatalf("ASSERTION: the photograph takes %d bytes, want under two thirds of %d", len(encodePNG(src)), lossless.Len())
	}
}

// TestPlainPageSendsWhatItDrew draws text with no picture. The view is the
// plain encoding of the frame, and no command goes out.
func TestPlainPageSendsWhatItDrew(t *testing.T) {
	h := kittyHostFor(t)
	for step := range 5 {
		cmd := h.Draw(time.Unix(1, 0), func(f *ui.Frame) {
			for y := range 20 {
				f.Buf.SetString(0, y, fmt.Sprintf("row %d of step %d", y, step), 0)
			}
		})
		if cmd != nil {
			t.Fatal("ASSERTION: a page with no picture gave a command")
		}
		if want := string(Encode(nil, h.Frame.Buf)); h.View().Content != want {
			t.Fatalf("ASSERTION: the view of step %d differs from the plain encoding", step)
		}
	}
}

// TestSourceWithoutKitty gives Bubble Tea the source cut out of the picture
// on a terminal with no kitty placements, and inside tmux. A picture much
// larger than the screen is cut to the part in view.
func TestSourceWithoutKitty(t *testing.T) {
	src := image.Rect(100, 0, 300, 200)
	for _, c := range []struct {
		proto      bt.ImageProtocol
		tmux       string
		rect, clip cell.Rect
		cut        image.Rectangle
		at         cell.Rect
	}{
		{bt.ImageProtocolSixel, "", cell.Rect{W: 20, H: 10}, cell.Rect{X: 5, W: 10, H: 10}, src, cell.Rect{W: 20, H: 10}},
		{bt.ImageProtocolKitty, "/tmp/tmux", cell.Rect{W: 20, H: 10}, cell.Rect{X: 5, W: 10, H: 10}, src, cell.Rect{W: 20, H: 10}},
		{bt.ImageProtocolSixel, "", cell.Rect{X: -40, W: 200, H: 10}, cell.Rect{W: 40, H: 10}, image.Rect(140, 0, 180, 200), cell.Rect{W: 40, H: 10}},
	} {
		t.Setenv("TMUX", c.tmux)
		h := NewHost(40, 20, theme())
		h.ImageSupport(bt.ImageSupportMsg{Protocol: c.proto, CellWidth: 10, CellHeight: 20})
		kittyDraw(h, ui.Picture{Rect: c.rect, Clip: c.clip, Image: image.NewRGBA(image.Rect(0, 0, 400, 400)), Key: "p", Src: src})
		im := h.View().Images
		if len(im) != 1 || im[0].Image.Bounds() != c.cut || (cell.Rect{X: im[0].X, Y: im[0].Y, W: im[0].Width, H: im[0].Height}) != c.at {
			t.Fatalf("%v: the view has %+v", c.proto, im)
		}
	}
}

type lazyPhoto struct {
	image.Image
	ready chan struct{}
	img   *image.RGBA
}

func (l lazyPhoto) RGBA() *image.RGBA {
	<-l.ready
	return l.img
}

// TestLazyPictureWithoutKitty draws a picture that is not read yet on a
// sixel terminal. The frame has no picture until the read ends, and the read
// runs in a command.
func TestLazyPictureWithoutKitty(t *testing.T) {
	t.Setenv("TMUX", "")
	h := NewHost(40, 20, theme())
	h.ImageSupport(bt.ImageSupportMsg{Protocol: bt.ImageProtocolSixel, CellWidth: 10, CellHeight: 20})
	img := flatMark(100, 1)
	pic := lazyPhoto{image.Rect(0, 0, 100, 100), make(chan struct{}), img}
	cmd := kittyDraw(h, still("p", pic, cell.Rect{W: 10, H: 5}))
	if n := len(h.View().Images); n != 0 {
		t.Fatalf("ASSERTION: the view has %d pictures before the read", n)
	}
	close(pic.ready)
	written(t, cmd)
	if im := h.View().Images; len(im) != 1 || im[0].Image != image.Image(img) {
		t.Fatalf("ASSERTION: the view has %+v after the read, want the picture", im)
	}
	if kittyDraw(h, still("p", pic, cell.Rect{X: 1, W: 10, H: 5})) != nil {
		t.Fatal("ASSERTION: a move read the picture again")
	}
}
