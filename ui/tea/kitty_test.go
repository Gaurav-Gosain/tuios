package tea

import (
	"fmt"
	"image"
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

func written(t *testing.T, cmd bt.Cmd) string {
	t.Helper()
	if cmd == nil {
		return ""
	}
	raw, ok := cmd().(bt.RawMsg)
	if !ok {
		t.Fatalf("the command gave %T, want a RawMsg", cmd())
	}
	return fmt.Sprint(raw.Msg)
}

// TestKittySourceIsSentOnce moves the source of a picture. The first frame
// sends the picture and the later ones only the placement.
func TestKittySourceIsSentOnce(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("TERM", "xterm-kitty")
	h := NewHost(40, 20, theme())
	h.ImageSupport(bt.ImageSupportMsg{Protocol: bt.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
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
	if gone := written(t, kittyDraw(h)); !strings.Contains(gone, "a=d,d=I") {
		t.Fatalf("ASSERTION: the picture stayed in the terminal after it left the screen: %q", gone)
	}
}

// TestKittyFramesOutOfOrder runs the commands of two frames in the wrong
// order. The terminal must end with the newer frame.
func TestKittyFramesOutOfOrder(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("TERM", "xterm-kitty")
	h := NewHost(40, 20, theme())
	h.ImageSupport(bt.ImageSupportMsg{Protocol: bt.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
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
	t.Setenv("TMUX", "")
	t.Setenv("TERM", "xterm-kitty")
	h := NewHost(40, 20, theme())
	h.ImageSupport(bt.ImageSupportMsg{Protocol: bt.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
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
// terminal's pictures. The next frame sends the picture again.
func TestKittyRedrawAfterAResize(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("TERM", "xterm-kitty")
	h := NewHost(40, 20, theme())
	h.ImageSupport(bt.ImageSupportMsg{Protocol: bt.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	pic := ui.Picture{Rect: cell.Rect{W: 20, H: 10}, Image: image.NewRGBA(image.Rect(0, 0, 400, 400)), Key: "p", Src: image.Rect(0, 0, 200, 200)}
	written(t, kittyDraw(h, pic))
	h.Resize(41, 20)
	if out := written(t, kittyDraw(h, pic)); strings.Count(out, "a=t") != 1 || !strings.Contains(out, "a=p") {
		t.Fatalf("ASSERTION: the picture was not sent again after a resize: %.200q", out)
	}
}

// TestSourceWithoutKitty gives Bubble Tea the source cut out of the picture
// on a terminal with no kitty placements, and inside tmux.
func TestSourceWithoutKitty(t *testing.T) {
	for _, c := range []struct {
		proto bt.ImageProtocol
		tmux  string
	}{{bt.ImageProtocolSixel, ""}, {bt.ImageProtocolKitty, "/tmp/tmux"}} {
		t.Setenv("TMUX", c.tmux)
		h := NewHost(40, 20, theme())
		h.ImageSupport(bt.ImageSupportMsg{Protocol: c.proto, CellWidth: 10, CellHeight: 20})
		kittyDraw(h, ui.Picture{Rect: cell.Rect{W: 20, H: 10}, Clip: cell.Rect{X: 5, W: 10, H: 10},
			Image: image.NewRGBA(image.Rect(0, 0, 400, 400)), Key: "p", Src: image.Rect(100, 0, 300, 200)})
		im := h.View().Images
		if len(im) != 1 || im[0].Image.Bounds() != image.Rect(150, 0, 250, 200) || im[0].X != 5 || im[0].Width != 10 {
			t.Fatalf("%v: the view has %+v", c.proto, im)
		}
	}
}
