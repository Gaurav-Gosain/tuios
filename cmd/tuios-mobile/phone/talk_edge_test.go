package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestQuietMessageEdge(t *testing.T) {
	for _, d := range []struct {
		name string
		w, h float32
	}{{"phone", 393, 852}, {"tablet", 1024, 768}} {
		t.Run(d.name, func(t *testing.T) {
			r := openTalk(t, 100, d.w, d.h, func(b *talkBack) {
				for i := 0; i < len(b.entries); i += 2 {
					b.entries[i].Role = "user"
				}
			})
			above, _ := r.AccessNamed("Previous message of mine")
			below, _ := r.AccessNamed("Next message of mine")
			x := int(above.Bounds.X + above.Bounds.W - 11)
			top, bottom := int(above.Bounds.Y), int(below.Bounds.Y+below.Bounds.H)
			check := func(when string, least, most int) {
				t.Helper()
				pic := r.Image()
				if most == 0 {
					thumb := 0
					for y := top; y < bottom; y++ {
						if pic.RGBAAt(x+8, y).B > 50 {
							thumb++
						}
					}
					if thumb < 15 || thumb > bottom-top-20 {
						t.Errorf("%s: the scroll thumb covers %d pixels", when, thumb)
					}
				}
				n, lit := 0, false
				for y := top; y < bottom; y++ {
					on := pic.RGBAAt(x, y).B > 90
					if on && !lit {
						n++
					}
					lit = on
				}
				if n < least || n > most {
					t.Errorf("%s: %d marks at x=%d, want %d to %d", when, n, x, least, most)
				}
			}
			check("opening", 0, 0)
			r.Scroll(ui.Point{X: d.w * .73, Y: 320}, 0, -320)
			r.Advance(200 * time.Millisecond)
			check("reading", 2, 5)
			r.Advance(time.Second)
			check("after scrolling", 0, 0)
			p := above.Bounds.Center()
			r.FingerDown(p)
			r.Advance(1300 * time.Millisecond)
			check("holding", 20, 50)
			if !r.HasText("Message 13 of 50") || !r.HasText(lineOf(25)) {
				t.Fatalf("missing message preview: %q", r.Texts())
			}
			r.FingerUp(p)
			r.Advance(400 * time.Millisecond)
			check("released", 1, 50)
			r.Advance(time.Second)
			check("at rest", 0, 0)
		})
	}
}

func TestEndHoldsAfterTouchScroll(t *testing.T) {
	for _, d := range []struct {
		name string
		w, h float32
	}{{"phone", 393, 852}, {"tablet", 1024, 768}} {
		t.Run(d.name, func(t *testing.T) {
			r := openTalk(t, 100, d.w, d.h)
			c := r.talk()
			atEnd := func() bool { return ui.Untrack(c.list.AtEnd) }
			p := ui.Point{X: d.w * .74, Y: d.h * .42}
			r.FingerDown(p)
			for range 15 {
				p.Y += 16
				r.FingerMove(p)
			}
			r.FingerUp(p)
			r.Advance(350 * time.Millisecond)
			if atEnd() || !r.HasText("Latest") {
				t.Fatal("the first swipe did not leave the end")
			}
			p.Y = d.h * .62
			r.FingerDown(p)
			for range 16 {
				p.Y -= 21
				r.FingerMove(p)
			}
			r.FingerUp(p)
			for i := 0; i < 30 && !atEnd(); i++ {
				r.Frame()
			}
			for i := range 150 {
				r.Frame()
				if _, ok := r.AccessNamed("Jump to the latest message"); ok || !atEnd() {
					t.Fatalf("left the end after %d frames", i)
				}
				if i > 20 && r.HasText("Latest") {
					t.Fatalf("Latest still visible after %d frames", i)
				}
			}
			r.Scroll(ui.Point{X: d.w * .74, Y: 320}, 0, -40)
			r.settle()
			if atEnd() || !r.HasText("Latest") {
				t.Fatal("a deliberate scroll away from the end was ignored")
			}
			r.tap("Jump to the latest message")
			last, ok := r.Find(lineOf(100))
			if !ok || !atEnd() {
				t.Fatal("Latest did not return to the last message")
			}
			for i := range 90 {
				r.Frame()
				if box, ok := r.Find(lineOf(100)); !ok || box.Y != last.Y || !atEnd() || r.HasText("Latest") {
					t.Fatalf("frame %d: last message moved from %v to %v", i, last, box)
				}
			}
		})
	}
}

func TestLatestStopsTouchMomentum(t *testing.T) {
	for _, d := range []struct {
		name string
		w, h float32
	}{{"phone", 393, 852}, {"tablet", 1024, 768}} {
		t.Run(d.name, func(t *testing.T) {
			r := openTalk(t, 300, d.w, d.h)
			c := r.talk()
			p := ui.Point{X: d.w * .74, Y: d.h * .42}
			r.FingerDown(p)
			for range 15 {
				p.Y += 16
				r.FingerMove(p)
			}
			r.FingerUp(p)
			for range 20 {
				r.Frame()
			}
			if err := r.Click("Jump to the latest message"); err != nil {
				t.Fatal(err)
			}
			for i := range 120 {
				r.Frame()
				if !ui.Untrack(c.list.AtEnd) || i > 20 && r.HasText("Latest") {
					t.Fatalf("left the end on frame %d", i)
				}
			}
			r.Scroll(p, 0, -160)
			r.settle()
			if ui.Untrack(c.list.AtEnd) || !r.HasText("Latest") {
				t.Fatal("the next wheel scroll had no effect")
			}
		})
	}
}
