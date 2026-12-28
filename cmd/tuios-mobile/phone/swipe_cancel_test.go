package phone

import (
	"fmt"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestCancelSwipeCallbacks(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprint(reduced), func(t *testing.T) {
			var message, terminal int
			tt := ui.NewTester(func() {
				a := &App{swiped: ui.NewSignal("")}
				a.swipes("row", act{name: "Message", icon: "message-square", run: func() { message++ }}, act{name: "Terminal", icon: "terminal", run: func() { terminal++ }}, func() { ui.Box().Style(s.Width(s.Fill), s.Height(90)) })
			}, 402, 240)
			defer tt.Close()
			tt.SetReduceMotion(reduced)
			tt.Advance(time.Second)
			at := func(x float32) ui.Point { return ui.Point{X: x, Y: 45} }
			for _, how := range []string{"cancel", "cancel", "reverse", "release"} {
				tt.FingerDown(at(330))
				for i := 1; i <= 8; i++ {
					tt.FingerMove(at(330 - float32(i)*14))
				}
				tt.FingerMove(at(50))
				tt.Frame()
				if message+terminal != 0 {
					t.Fatal("action before release")
				}
				switch how {
				case "cancel":
					tt.FingerCancel()
				case "reverse":
					tt.FingerMove(at(280))
					tt.FingerUp(at(328))
				default:
					tt.FingerUp(at(50))
				}
				tt.Advance(time.Second)
				t.Logf("%s Message=%d Terminal=%d", how, message, terminal)
				if terminal != 0 || (how == "release" && message != 1) || (how != "release" && message != 0) {
					t.Fatal("wrong swipe action")
				}
			}
		})
	}
}
