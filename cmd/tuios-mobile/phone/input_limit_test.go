package phone

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

type fullPane struct {
	artPane
	err  error
	late int
}

func (p *fullPane) Refusal() error     { return p.err }
func (p *fullPane) Unsent() (int, int) { return 0, p.late }
func (p *fullPane) DropUnsent()        { p.err, p.late = nil, 0 }

func TestInputLimitWarning(t *testing.T) {
	for _, n := range []int{0, 5120} {
		p := &fullPane{artPane{termview.New(40, 12, termview.Palette{}, nil)}, ErrInputFull, n}
		_, tt := openWith(t, inShells("one"), onePane("one"), p, 320, 640, 1)
		tt.SetClipboard("test")
		if !tt.HasText(ErrInputFull.Error()) {
			t.Fatalf("no warning: %q", tt.Texts())
		}
		if n == 0 {
			if tt.HasText("Send now") {
				t.Error("offered to send empty input")
			}
			press(t, tt, "OK")
		} else {
			if !tt.HasText("Your typing waits for you (5 KB). Check the pane before you send.") {
				t.Errorf("missing count: %q", tt.Texts())
			}
			press(t, tt, "Discard")
		}
		if p.err != nil || p.late != 0 || tt.HasText(ErrInputFull.Error()) {
			t.Error("warning did not clear")
		}
	}
}
