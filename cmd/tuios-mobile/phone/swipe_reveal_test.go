package phone_test

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

func TestSwipeReveal(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		for _, action := range []string{"early", "split", "Message", "Terminal"} {
			t.Run(fmt.Sprintf("%s/reduced=%t", action, reduced), phone.WithWorkers(func(t *testing.T) {
				r := open(t, aPhone, sleeping)
				r.SetScale(2)
				r.SetReduceMotion(reduced)
				r.settle()
				b := r.starts("dark-mode, ").Bounds
				at := func(x float32) ui.Point { return ui.Point{X: x, Y: b.Center().Y} }
				r.drag(at(330), at(218), 8)
				r.FingerUp(at(218))
				point := at(365)
				early := action == "early" || action == "split"
				if early {
					if action == "early" {
						r.Frame()
					}
					if reduced {
						r.settle()
					}
					if !reduced && r.named("Message") {
						t.Error("Message is accessible before reveal")
					}
				} else {
					r.settle()
					n := r.starts(action)
					if n.Bounds.W < 44 || n.Bounds.H < 44 {
						t.Error(n.Bounds)
					}
					point = n.Bounds.Center()
				}
				r.FingerDown(point)
				r.FingerUp(point)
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
				t.Logf("Message reads=%d Terminal opens=%d actions=%v", m, p, r.b.Acts())
				if early && !reduced {
					if m+p != 0 || r.named("Back") {
						t.Error("early tap opened a page")
					}
				} else if action == "Terminal" {
					if p == 0 || m != 0 || !r.named("Keyboard") {
						t.Error("wrong terminal destination")
					}
				} else if m != 1 || p != 0 {
					t.Error("wrong message destination")
				}
			}))
		}
	}
}
