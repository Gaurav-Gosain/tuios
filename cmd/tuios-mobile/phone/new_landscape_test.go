package phone_test

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func TestNewLandscape(t *testing.T) {
	d := device{"side", 640, 320, 24, 0, 16, 0}
	for _, scale := range []float32{1, 1.8} {
		for _, installed := range []bool{true, false} {
			t.Run(fmt.Sprintf("%g/installed=%t", scale, installed), func(t *testing.T) {
				r := openNew(t, d, func(b *phonetest.Backend) {
					if !installed {
						has := b.On["agent-readiness"]
						b.On["agent-readiness"] = func(m string, p map[string]any) (any, error) {
							if m == "devbox" {
								return map[string]any{}, nil
							}
							return has(m, p)
						}
					}
				})
				r.SetScale(2)
				r.SetPreferences(ui.Preferences{TextScale: scale})
				who := "Agent: Claude"
				if installed {
					r.shows("web")
				} else {
					r.shows("No agent program is installed on devbox.")
					who = "Choose another machine"
				}
				r.typing(210)
				r.Type("Run tests")
				r.settle()
				field := r.starts(newField)
				caret, active := r.TextCaret()
				if !active || field.Value != "Run tests" || caret.Y < field.Bounds.Y-1 || caret.Y+caret.H > field.Bounds.Y+field.Bounds.H+1 {
					t.Errorf("caret %v field %v", caret, field.Bounds)
				}
				for _, label := range []string{newField, "Close", who, "More", "Start"} {
					n := r.starts(label)
					b := n.Bounds
					t.Logf("%s %v", label, b)
					if b.H < 44 || b.W < 44 || b.X < 0 || b.X+b.W > d.w || b.Y < d.top || b.Y+b.H > 110 {
						t.Errorf("clipped %s", label)
					}
				}
				r.tap(who)
				r.tap("Back to the text")
				if n := r.starts(newField); n.Value != "Run tests" {
					t.Error("draft changed")
				}
				if !r.back() {
					t.Error("Back ignored")
				}
			})
		}
	}
}
