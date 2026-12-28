package phone_test

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestFadingConversationPress(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		for _, label := range []string{"Plan, ", "1 message waits"} {
			for _, mode := range []string{"hidden", "return", "during", "short"} {
				t.Run(fmt.Sprintf("%s/%s/reduced=%t", label, mode, reduced), func(t *testing.T) {
					r := calmTalk(t, aPhone, 1, reduced)
					r.SetScale(2)
					r.SetReduceMotion(reduced)
					r.settle()
					n := r.starts(label)
					at := n.Bounds.Center()
					scroll := func(y float32) { r.Scroll(ui.Point{X: 200, Y: 430}, 0, y) }
					if mode == "hidden" || mode == "return" {
						r.FingerDown(at)
					}
					scroll(-48)
					r.settle()
					if mode == "during" {
						for _, d := range []float32{15, -1, 15} {
							scroll(d)
						}
					}
					if mode == "short" {
						scroll(48)
						r.settle()
					}
					alpha, p, w := r.a.BarVisibility()
					t.Logf("alpha=%g accessible=%t plan=%t waiting=%t", alpha, r.named(n.Name), p, w)
					if mode != "short" && mode != "during" && alpha != 0 {
						t.Fatal("bars did not hide")
					}
					if alpha == 0 && r.named(n.Name) {
						t.Error("invisible button is accessible")
					}
					if mode == "during" || mode == "short" {
						r.FingerDown(at)
						r.settle()
					}
					if mode == "return" {
						scroll(48)
						r.settle()
						if !r.named(n.Name) {
							t.Fatal("bar did not return")
						}
					}
					r.FingerUp(at)
					r.settle()
					_, p, w = r.a.BarVisibility()
					t.Logf("after release plan=%t waiting=%t actions=%v", p, w, r.b.Acts())
					if len(r.b.Acts()) > 0 || p != (mode == "short" && label == "Plan, ") || w != (mode == "short" && label != "Plan, ") {
						t.Fatal("wrong action on release")
					}
					if mode != "short" {
						scroll(48)
						r.settle()
						r.ClickAt(r.starts(label).Bounds.Center())
						r.settle()
						_, p, w = r.a.BarVisibility()
						if p != (label == "Plan, ") || w != (label != "Plan, ") {
							t.Fatal("wrong fresh tap")
						}
					}
					if !r.back() {
						t.Fatal("Back did not dismiss the sheet")
					}
				})
			}
		}
	}
}
