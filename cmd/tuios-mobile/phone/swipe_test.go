//go:build mygo0

package phone

import (
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type swipeRig struct {
	*safeRig
	x, y float32
}

func swipeInbox(t *testing.T, more ...dc.AttentionItem) *swipeRig {
	t.Helper()
	second := heldBash("r2", "make lint")
	second.Window, second.Name = "w2", "linter"
	r := &swipeRig{safeRig: safeApp(t, 393, 852, append([]dc.AttentionItem{heldBash("r1", "ls"), second}, more...)...)}
	r.a.SetTab(TabInbox)
	r.pass(time.Second)
	at, ok := r.tt.Find("linter")
	if !ok {
		t.Fatalf("no row to swipe: %q", r.tt.Texts())
	}
	r.x, r.y = at.X+20, at.Y+at.H/2
	return r
}

func (r *swipeRig) drag(fromX, fromY, toX, toY float32, steps int) {
	for i := 1; i <= steps; i++ {
		k := float32(i) / float32(steps)
		r.tick(16 * time.Millisecond)
		r.tt.FingerMove(r.x+fromX+(toX-fromX)*k, r.y+fromY+(toY-fromY)*k)
		r.tt.Frame()
	}
}

func (r *swipeRig) tick(d time.Duration) {
	r.now = r.now.Add(d)
	r.tt.Advance(d)
}

func (r *swipeRig) lift(x, y float32) {
	r.tt.FingerUp(r.x+x, r.y+y)
	r.pass(time.Second)
}

func (r *swipeRig) sent(t *testing.T, what string, want ...string) {
	t.Helper()
	time.Sleep(20 * time.Millisecond)
	r.pass(time.Second)
	got := r.b.sentAnswers()
	if len(got) != len(want) {
		t.Fatalf("%s: answers %+v, want %q", what, got, want)
	}
	for i := range want {
		if got[i].Decision != want[i] || got[i].Request != "r2" {
			t.Fatalf("%s: answers %+v, want %q for r2", what, got, want)
		}
	}
}

// TestSwipeNeverAnswersByAccident: speed answers nothing, and neither does a
// swipe that is short, that comes back or that the system takes.
func TestSwipeNeverAnswersByAccident(t *testing.T) {
	for _, way := range []float32{1, -1} {
		for name, swipe := range map[string]func(*testing.T, *swipeRig){
			"short flick": func(_ *testing.T, r *swipeRig) {
				r.drag(0, 0, way*60, 0, 3)
				r.lift(way*60, 0)
			},
			"long flick": func(_ *testing.T, r *swipeRig) {
				r.drag(0, 0, way*260, 0, 4)
				r.lift(way*260, 0)
			},
			"flick in one frame": func(_ *testing.T, r *swipeRig) {
				r.tt.FingerMove(r.x+way*260, r.y)
				r.lift(way*260, 0)
			},
			"slow and short": func(_ *testing.T, r *swipeRig) {
				r.drag(0, 0, way*(swipeMark-10), 0, 60)
				r.tick(time.Second)
				r.tt.Frame()
				r.lift(way*(swipeMark-10), 0)
			},
			"there and back": func(_ *testing.T, r *swipeRig) {
				r.drag(0, 0, way*(swipeMark+60), 0, 30)
				r.tick(time.Second)
				r.tt.Frame()
				r.drag(way*(swipeMark+60), 0, way*(swipeMark-20), 0, 10)
				r.lift(way*(swipeMark-20), 0)
			},
			"taken by the system": func(_ *testing.T, r *swipeRig) {
				r.drag(0, 0, way*(swipeMark+60), 0, 30)
				r.tick(time.Second)
				r.tt.Frame()
				r.tt.FingerCancel()
				r.pass(time.Second)
			},
			"a second finger": func(_ *testing.T, r *swipeRig) {
				r.drag(0, 0, way*(swipeMark+60), 0, 30)
				r.tick(time.Second)
				r.tt.Frame()
				r.tt.Finger(1).Down(r.x, r.y+4)
				r.tt.Frame()
				r.tt.Finger(1).Up(r.x, r.y+4)
				r.lift(way*(swipeMark+60), 0)
			},
			"the row goes away": func(_ *testing.T, r *swipeRig) {
				r.drag(0, 0, way*(swipeMark+60), 0, 30)
				r.tick(time.Second)
				r.tt.Frame()
				r.a.SetTab(TabAgents)
				frames(r.tt)
				r.lift(way*(swipeMark+60), 0)
				r.a.SetTab(TabInbox)
				r.pass(time.Second)
			},
			"a new request": func(_ *testing.T, r *swipeRig) {
				r.drag(0, 0, way*(swipeMark+60), 0, 30)
				r.tick(time.Second)
				r.tt.Frame()
				other := heldBash("r3", "make clean")
				other.Window, other.Name = "w2", "linter"
				r.b.items(heldBash("r1", "ls"), other)
				r.tt.Frame()
				r.lift(way*(swipeMark+60), 0)
			},
		} {
			side := "right "
			if way < 0 {
				side = "left "
			}
			t.Run(side+name, func(t *testing.T) {
				r := swipeInbox(t)
				if way < 0 {
					r.x += 250
				}
				r.tt.FingerDown(r.x, r.y)
				r.tt.Frame()
				swipe(t, r)
				r.sent(t, name)
				if r.a.sheet != nil {
					t.Fatal("the swipe opened the row")
				}
			})
		}
	}
}

// TestSwipePastTheMarkAnswers: the row says so once letting go answers, and
// then letting go answers once.
func TestSwipePastTheMarkAnswers(t *testing.T) {
	for _, c := range []struct {
		way           float32
		before, after string
		want          string
	}{{1, "Allow once", "Release to allow once", dc.DecideOnce}, {-1, "Reject", "Release to reject", dc.DecideDeny}} {
		r := swipeInbox(t)
		if c.way < 0 {
			r.x += 250
		}
		r.tt.FingerDown(r.x, r.y)
		r.tt.Frame()
		r.drag(0, 0, c.way*(swipeMark-10), 0, 20)
		if r.tt.HasText(c.after) {
			t.Fatalf("%q shows before the mark", c.after)
		}
		r.drag(c.way*(swipeMark-10), 0, c.way*(swipeMark+30), 0, 10)
		r.tick(swipeHold)
		r.tt.Frame()
		if !r.tt.HasText(c.after) {
			t.Fatalf("nothing says that letting go answers: %q", r.tt.Texts())
		}
		r.tick(swipeHold)
		r.tt.Frame()
		r.lift(c.way*(swipeMark+30), 0)
		r.sent(t, c.after, c.want)
	}
}

// TestDragOnARequestScrollsTheInbox: a slow drag down a row that can be swiped
// scrolls the list, and a slanted one answers nothing.
func TestDragOnARequestScrollsTheInbox(t *testing.T) {
	var more []dc.AttentionItem
	for i := range 20 {
		it := heldBash("m"+itoa(i), "echo "+itoa(i))
		it.Window, it.Name = "x"+itoa(i), "agent"+itoa(i)
		more = append(more, it)
	}
	for _, slant := range []float32{0, 90} {
		r := swipeInbox(t, more...)
		r.tt.FingerDown(r.x, r.y)
		r.tt.Frame()
		r.drag(0, 0, slant, -200, 60)
		at, ok := r.tt.Find("linter")
		if moved := r.y - (at.Y + at.H/2); ok && (moved < 170 || moved > 210) {
			t.Fatalf("a drag of 200 with %v to the side moved the list %v", slant, moved)
		}
		r.lift(slant, -200)
		r.sent(t, "a scroll")
	}
}

// TestQuickSwipeSaysWhatToDo: a swipe that is too short or too quick answers
// nothing and says what to do. One that comes back, that the system takes or
// that only touches the row says nothing.
func TestQuickSwipeSaysWhatToDo(t *testing.T) {
	const further, hold = ", pull further and hold.", ", hold a moment before you let go."
	for _, way := range []float32{1, -1} {
		do := "To allow"
		if way < 0 {
			do = "To reject"
		}
		for _, c := range []struct {
			name  string
			swipe func(r *swipeRig)
			want  string
		}{
			{"a short flick", func(r *swipeRig) { r.drag(0, 0, way*60, 0, 3); r.lift(way*60, 0) }, further},
			{"a slow short pull", func(r *swipeRig) { r.drag(0, 0, way*120, 0, 60); r.lift(way*120, 0) }, further},
			{"a long flick", func(r *swipeRig) { r.drag(0, 0, way*260, 0, 8); r.lift(way*260, 0) }, hold},
			{"a nudge", func(r *swipeRig) { r.drag(0, 0, way*30, 0, 30); r.lift(way*30, 0) }, ""},
			{"there and back", func(r *swipeRig) {
				r.drag(0, 0, way*200, 0, 30)
				r.tick(time.Second)
				r.tt.Frame()
				r.drag(way*200, 0, way*100, 0, 30)
				r.lift(way*100, 0)
			}, ""},
			{"taken", func(r *swipeRig) { r.drag(0, 0, way*100, 0, 5); r.tt.FingerCancel(); r.pass(time.Second) }, ""},
		} {
			r := swipeInbox(t)
			if way < 0 {
				r.x += 250
			}
			r.tt.FingerDown(r.x, r.y)
			r.tt.Frame()
			c.swipe(r)
			for _, words := range []string{further, hold} {
				if got := r.tt.HasText(do + words); got != (words == c.want) {
					t.Errorf("%s to %v: %q shows %v", c.name, way, do+words, got)
				}
			}
			r.sent(t, c.name)
		}
	}
}
