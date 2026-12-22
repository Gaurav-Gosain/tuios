package tea

import (
	"bytes"
	"fmt"
	"image"
	"regexp"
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
	switch m := cmd().(type) {
	case bt.BatchMsg:
		var out string
		for _, c := range m {
			out += written(t, c)
		}
		return out
	case bt.RawMsg:
		if _, ok := m.Msg.(kittyAgain); ok {
			return ""
		}
		return fmt.Sprint(m.Msg)
	default:
		t.Fatalf("the command gave %T, want a RawMsg", m)
		return ""
	}
}

type scroller struct {
	h     *Host
	at    int
	steps int
	pic   ui.Picture
}

type scrollStep struct{}

func (s *scroller) next() bt.Cmd {
	return bt.Tick(20*time.Millisecond, func(time.Time) bt.Msg { return scrollStep{} })
}

func (s *scroller) draw() bt.Cmd {
	return s.h.Draw(time.Unix(1, 0), func(f *ui.Frame) {
		f.Buf.SetString(24, 0, "top", 0)
		f.Buf.SetString(24, 19, "bottom", 0)
		for y := 1; y < 19; y++ {
			f.Buf.SetString(24, y, fmt.Sprintf("%016x", uint64(s.at+y+1)*0x9e3779b97f4a7c15), 0)
		}
		f.Picture(s.pic)
	})
}

func (s *scroller) Init() bt.Cmd { return bt.Batch(s.draw(), s.next()) }

func (s *scroller) Update(m bt.Msg) (bt.Model, bt.Cmd) {
	if _, ok := m.(scrollStep); !ok {
		return s, nil
	}
	if s.steps == 0 {
		return s, bt.Tick(300*time.Millisecond, func(time.Time) bt.Msg { return bt.Quit() })
	}
	s.steps--
	s.at++
	return s, bt.Batch(s.draw(), s.next())
}

func (s *scroller) View() bt.View { return s.h.View() }

// TestKittyPictureStaysBesideAScroll scrolls the text beside a still
// picture. Bubble Tea scrolls the whole rows, and a kitty terminal moves the
// picture with them. The picture must be placed again after the last scroll.
func TestKittyPictureStaysBesideAScroll(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("TERM", "xterm-kitty")
	h := NewHost(40, 20, theme())
	h.ImageSupport(bt.ImageSupportMsg{Protocol: bt.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	s := &scroller{h: h, steps: 6, pic: ui.Picture{Rect: cell.Rect{W: 20, H: 10},
		Image: image.NewRGBA(image.Rect(0, 0, 400, 400)), Key: "p", Src: image.Rect(0, 0, 200, 200)}}
	var out bytes.Buffer
	p := bt.NewProgram(s, bt.WithInput(nil), bt.WithOutput(&out), bt.WithWindowSize(40, 20),
		bt.WithEnvironment([]string{"TERM=xterm-kitty", "COLORTERM=truecolor"}))
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	scrolls := regexp.MustCompile("\x1b\\[[0-9;]*[rSTLM]|\x1bM").FindAllStringIndex(out.String(), -1)
	if len(scrolls) == 0 {
		t.Fatalf("Bubble Tea did not scroll: %q", out.String()[strings.LastIndex(out.String(), "m=0;"):])
	}
	last := scrolls[len(scrolls)-1][0]
	if placed := strings.LastIndex(out.String(), "a=p,"); placed < last {
		t.Fatalf("ASSERTION: the picture was placed at byte %d, before the scroll at byte %d", placed, last)
	}
	if n := strings.Count(out.String(), "a=t,"); n != 1 {
		t.Fatalf("ASSERTION: the picture was sent %d times, want 1", n)
	}
}

// TestKittyStaysQuietForASmallChange changes one row beside a picture. One
// row cannot scroll, so nothing is written for the picture.
func TestKittyStaysQuietForASmallChange(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("TERM", "xterm-kitty")
	h := NewHost(40, 20, theme())
	h.ImageSupport(bt.ImageSupportMsg{Protocol: bt.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	pic := ui.Picture{Rect: cell.Rect{W: 20, H: 10}, Image: image.NewRGBA(image.Rect(0, 0, 400, 400)), Key: "p", Src: image.Rect(0, 0, 200, 200)}
	written(t, kittyDraw(h, pic))
	h.kitty.changedAt = time.Time{}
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
