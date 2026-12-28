package phone

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

func scrollPhone(t *testing.T, mode string) (*typedPane, *fingerRig) {
	t.Helper()
	p := &typedPane{artPane: artPane{termview.New(40, 24, TermPalette(true), nil)}}
	_, _ = p.t.Write([]byte(strings.Repeat("history\r\n", 100) + mode))
	return p, fingerApp(t, p)
}

// TestSwipeArrows: a drag in a full-screen program that takes no mouse sends
// arrows, and a held Ctrl key stays held.
func TestSwipeArrows(t *testing.T) {
	p, f := scrollPhone(t, "\x1b[?1049h")
	p.t.Latch(termview.ModCtrl)
	f.down()
	f.drag(0, 3*f.cell(), 6)
	f.rest()
	f.up()
	if p.got != strings.Repeat("\x1b[A", 3) || p.t.Latched() != termview.ModCtrl {
		t.Fatalf("input %q, latch %v", p.got, p.t.Latched())
	}
	p.got = ""
	f.tt.Advance(2 * time.Second)
	f.tt.Scroll(ui.Point{X: 120, Y: 300}, 0, 36)
	frames(f.tt)
	if got := strings.ReplaceAll(p.got, "\x1b[B", ""); got != "" || p.got == "" {
		t.Fatalf("wheel sent %q", p.got)
	}
}

// TestSwipeStops: a swipe ends when text is chosen, when the program changes
// its mode and when the system takes the touch. A second finger ends it too.
func TestSwipeStops(t *testing.T) {
	for _, stop := range []string{"selection", "mode", "cancel"} {
		t.Run(stop, func(t *testing.T) {
			p, f := scrollPhone(t, "\x1b[?1049h")
			f.down()
			f.drag(0, 13, 1)
			switch stop {
			case "selection":
				p.t.Select(p.t.PointAt(0, 0))
			case "mode":
				_, _ = p.t.Write([]byte("\x1b[?1000h\x1b[?1006h"))
			case "cancel":
				finger{f.tt, 1}.send(ui.TouchCanceled, f.x, f.y)
			}
			frames(f.tt)
			p.got = ""
			if stop != "cancel" {
				f.drag(0, 47, 3)
				f.up()
			}
			f.tt.Advance(time.Second)
			if strings.Contains(p.got, "\x1b[A") {
				t.Fatalf("sent %q after %s", p.got, stop)
			}
		})
	}
}

// TestSwipeMomentum: a flick goes on after the finger lifts, and ends.
func TestSwipeMomentum(t *testing.T) {
	p, f := scrollPhone(t, "\x1b[?1049h")
	f.down()
	f.drag(0, 108, 3)
	f.up()
	f.rest()
	f.rest()
	if n := strings.Count(p.got, "\x1b[A"); n <= 6 || n > 60 {
		t.Fatalf("six rows and a flick sent %d arrows", n)
	}
}

func TestWidePaneFollowsCursorWithoutLosingManualPan(t *testing.T) {
	ps := paneState{cellW: 8}
	f := termview.Frame{Cols: 150, Cursor: &termview.Cursor{X: 120, Y: 1}}
	ps.followCursor(f, 352)
	if !ps.overflowX || ps.panX != 616 {
		t.Fatal(ps.panX)
	}
	ps.panX = 120
	ps.followCursor(f, 352)
	if ps.panX != 120 {
		t.Fatal("a redraw lost the reading position")
	}
	f.Cursor.X++
	ps.followCursor(f, 352)
	if ps.panX != 624 {
		t.Fatal(ps.panX)
	}
	f.Cursor.X = 0
	ps.followCursor(f, 352)
	if ps.panX != 0 {
		t.Fatal("the prompt is out of view")
	}
}
