package phone_test

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

func TestCancelSwipeOnHome(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		for _, end := range []float32{98, 166, 328} {
			for _, cancel := range []bool{false, true} {
				t.Run(fmt.Sprintf("reduced=%t/end=%g/cancel=%t", reduced, end, cancel), phone.WithWorkers(func(t *testing.T) {
					ticks := 0
					r := openWith(t, aPhone, phone.Hooks{Feel: func(f phone.Feel) {
						if f == phone.FeelStep {
							ticks++
						}
					}}, sleeping)
					r.SetScale(2)
					r.SetReduceMotion(reduced)
					r.settle()
					b := r.starts("dark-mode, ").Bounds
					at := func(x float32) ui.Point { return ui.Point{X: x, Y: b.Center().Y} }
					check := func(want int) {
						t.Helper()
						for range 5 {
							synctest.Wait()
							r.settle()
						}
						var m, p int
						for _, c := range r.b.Calls() {
							if strings.HasPrefix(c, "transcript ") {
								m++
							}
							if strings.HasPrefix(c, "open-pane ") {
								p++
							}
						}
						t.Logf("transcript=%d pane=%d ticks=%d actions=%v", m, p, ticks, r.b.Acts())
						if m != want || p != 0 || len(r.b.Acts()) != 0 {
							t.Fatal("unexpected backend action")
						}
					}
					r.drag(at(330), at(218), 8)
					r.Frame()
					r.FingerCancel()
					r.FingerDown(at(46))
					r.FingerMove(at(98))
					if end >= 166 {
						r.FingerMove(at(166))
					}
					if end == 328 {
						r.FingerMove(at(328))
					}
					r.Frame()
					if cancel {
						r.FingerCancel()
					} else {
						r.FingerUp(at(end))
					}
					r.settle()
					check(0)
					if got := r.starts("dark-mode, ").Bounds; got != b || ticks != 0 {
						t.Errorf("after return %v want %v, ticks %d", got, b, ticks)
					}
					full := func() { r.drag(at(330), at(218), 8); r.FingerMove(at(50)); r.Frame() }
					full()
					r.FingerCancel()
					r.settle()
					check(0)
					full()
					r.FingerUp(at(50))
					check(1)
					if !r.back() {
						t.Error("Back did not close the conversation")
					}
				}))
			}
		}
	}
}
