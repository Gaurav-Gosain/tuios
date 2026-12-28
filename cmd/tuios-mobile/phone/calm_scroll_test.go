package phone_test

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// calmTalk opens a conversation whose bars have all their parts: a plan under the
// name and messages that wait over the message box.
func calmTalk(t *testing.T, d device, scale float32, still bool) *rig {
	t.Helper()
	r := openBilling(t, d, scale, func(b *phonetest.Backend) {
		b.Talks["w4"] = appui.Page{Entries: phonetest.CountedTalk(60), Cursor: "c1"}
		b.Waiting = []phone.Queued{{ID: "q1", Preview: "Commit it when the tests pass.", State: "waiting"}}
	})
	r.SetReduceMotion(still)
	r.settle()
	return r
}

// lines are the places of the lines of the conversation in the window.
func (r *rig) lines() map[string]float32 {
	out := map[string]float32{}
	for _, x := range r.Texts() {
		if strings.HasPrefix(x, phonetest.Counted) {
			if at, ok := r.Find(x); ok {
				out[x] = at.Y
			}
		}
	}
	return out
}

// moved is how far the lines went between two frames. All of them go the same
// way, or the test fails.
func (r *rig) moved(what string, was, now map[string]float32) float32 {
	r.t.Helper()
	low, high, n := float32(math.Inf(1)), float32(math.Inf(-1)), 0
	for x, y := range now {
		if before, ok := was[x]; ok {
			low, high, n = min(low, y-before), max(high, y-before), n+1
		}
	}
	if n == 0 {
		r.t.Fatalf("%s: no line shows in both frames", what)
	}
	if high-low > 1 {
		r.t.Fatalf("%s: the lines went by %.1f to %.1f", what, low, high)
	}
	return low
}

func calmDevices() []device { return []device{thePhone, aTablet} }

func eachCalm(t *testing.T, fn func(t *testing.T, r *rig, d device)) {
	for _, d := range calmDevices() {
		for _, scale := range []float32{1, 1.3, 1.8} {
			for _, still := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%v/still %v", d.name, scale, still), func(t *testing.T) { fn(t, calmTalk(t, d, scale, still), d) })
			}
		}
	}
}

// TestScrollMovesOnlyTheText: between two frames of a scroll each line goes as far
// as the scroll, no more and no less, also while the bars get small or large and
// while the button to the end comes and goes.
func TestScrollMovesOnlyTheText(t *testing.T) {
	eachCalm(t, func(t *testing.T, r *rig, d device) {
		p := ui.Point{X: d.w * 0.6, Y: 420}
		small, button := map[bool]bool{}, map[bool]bool{r.named("Jump to the latest message"): true}
		step := func(dy float32) {
			was := r.lines()
			r.Scroll(p, 0, dy)
			now := r.lines()
			what := fmt.Sprintf("a scroll by %v, bars small %v", dy, r.a.Reading())
			end := !r.named("Jump to the latest message")
			if got := r.moved(what, was, now); (got < -dy-1 || got > -dy+1) && !(end && got <= 0 && got > -dy) {
				t.Fatalf("%s moved the text by %.1f", what, got)
			}
			for range 3 {
				r.Advance(16 * time.Millisecond)
				next := r.lines()
				if got := r.moved(what+", after it", now, next); got < -1 || got > 1 {
					t.Fatalf("%s: the text went on by %.1f", what, got)
				}
				now = next
			}
			small[r.a.Reading()], button[r.named("Jump to the latest message")] = true, true
		}
		for range 40 {
			step(-9)
		}
		for range 12 {
			step(9)
		}
		for range 12 {
			step(-9)
		}
		for i := 0; i < 80 && r.named("Jump to the latest message"); i++ {
			step(9)
		}
		if len(button) != 2 || d.w < 600 && len(small) != 2 {
			t.Fatalf("the test did not see each state: small %v, button %v", small, button)
		}
	})
}

// TestFlingMovesOnlyTheText: a text that a finger throws goes slower with each
// frame and never back.
func TestFlingMovesOnlyTheText(t *testing.T) {
	eachCalm(t, func(t *testing.T, r *rig, d device) {
		throw := func(from, by float32) {
			at := ui.Point{X: d.w * 0.6, Y: from}
			r.FingerDown(at)
			for range 5 {
				at.Y += by / 5
				r.FingerMove(at)
				r.Advance(8 * time.Millisecond)
			}
			r.FingerUp(at)
			was, last := r.lines(), float32(0)
			for i := range 90 {
				r.Advance(16 * time.Millisecond)
				now := r.lines()
				got := r.moved(fmt.Sprintf("frame %d of a throw by %v", i, by), was, now)
				if got*by < -1 || i > 1 && abs(got) > abs(last)+1.5 {
					t.Fatalf("frame %d of a throw by %v: the text went by %.1f after %.1f", i, by, got, last)
				}
				was, last = now, got
			}
		}
		throw(300, 160)
		throw(300, 160)
		throw(560, -160)
		throw(300, 160)
	})
}

func abs(x float32) float32 { return max(x, -x) }

// TestTouchMovesNothing: a touch on the text brings the bars back and leaves each
// line where it is.
func TestTouchMovesNothing(t *testing.T) {
	r := calmTalk(t, thePhone, 1, false)
	p := ui.Point{X: 200, Y: 420}
	for range 12 {
		r.Scroll(p, 0, -20)
	}
	r.settle()
	if !r.a.Reading() {
		t.Fatal("the bars did not get small")
	}
	was := r.lines()
	r.FingerDown(p)
	r.FingerUp(p)
	for range 40 {
		r.Advance(16 * time.Millisecond)
		if got := r.moved("a touch", was, r.lines()); got != 0 {
			t.Fatalf("a touch moved the text by %.1f", got)
		}
	}
	if r.a.Reading() {
		t.Fatal("a touch does not bring the bars back")
	}
}
