//go:build mygo0

package phone

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

func scrollPhone(t *testing.T, mode string) (*typedPane, *ui.Tester) {
	t.Helper()
	b := &tilesBackend{panes: map[string]*typedPane{}}
	a := New(b, Hooks{}, Settings{})
	a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "one", Title: "one"}, false)
	tt := ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{Dark: true})
	frames(tt)
	p := b.panes["one"]
	_, _ = p.t.Write([]byte(strings.Repeat("history\r\n", 100) + mode))
	frames(tt)
	return p, tt
}

func TestSwipeArrows(t *testing.T) {
	p, tt := scrollPhone(t, "\x1b[?1049h")
	p.t.Latch(termview.ModCtrl)
	tt.FingerDown(120, 200)
	for i := 1; i <= 6; i++ {
		tt.FingerMove(120, 200+float32(i)*9)
		tt.Frame()
	}
	tt.FingerUp(120, 254)
	frames(tt)
	if p.got != strings.Repeat("\x1b[A", 3) || p.t.Latched() != termview.ModCtrl {
		t.Fatalf("input %q, latch %v", p.got, p.t.Latched())
	}
	p.got = ""
	tt.Scroll(120, 220, 0, 36)
	frames(tt)
	if p.got != "\x1b[B\x1b[B" {
		t.Fatalf("wheel sent %q", p.got)
	}
}

func TestSwipeMouse(t *testing.T) {
	b, tt := tablet(t)
	p := b.panes["two"]
	_, _ = p.t.Write([]byte("\x1b[?1049h\x1b[?1000h\x1b[?1006h"))
	frames(tt)
	x, y := tile(t, tt, "two")
	tt.FingerDown(x, y)
	tt.FingerMove(x, y+62)
	tt.Frame()
	tt.Advance(time.Second)
	tt.FingerMove(x, y+8)
	tt.Frame()
	tt.FingerUp(x, y+8)
	tt.Advance(time.Second)
	frames(tt)
	b.want(t, "", "\x1b[<64;6;6M\x1b[<65;6;3M", "")
}

func TestSwipeHistory(t *testing.T) {
	p, tt := scrollPhone(t, "")
	tt.FingerDown(120, 200)
	for i := 1; i <= 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(120, 200+float32(i)*18)
		tt.Frame()
	}
	if p.t.Offset() != 3 {
		t.Fatalf("drag moved %d rows", p.t.Offset())
	}
	tt.FingerUp(120, 254)
	tt.Advance(200 * time.Millisecond)
	if p.t.Offset() <= 3 || p.got != "" {
		t.Fatalf("after flick offset %d, input %q", p.t.Offset(), p.got)
	}
	tt.FingerDown(120, 254)
	pos := p.t.Offset()
	tt.Advance(150 * time.Millisecond)
	if p.t.Offset() != pos {
		t.Fatal("touch did not stop the flick")
	}
	tt.FingerCancel()
}

func TestSwipeStops(t *testing.T) {
	for _, stop := range []string{"selection", "mode", "pinch", "cancel"} {
		t.Run(stop, func(t *testing.T) {
			p, tt := scrollPhone(t, "\x1b[?1049h")
			tt.FingerDown(120, 200)
			tt.Frame()
			tt.FingerMove(120, 213)
			tt.Frame()
			switch stop {
			case "selection":
				p.t.Select(p.t.PointAt(0, 0))
			case "mode":
				_, _ = p.t.Write([]byte("\x1b[?1000h\x1b[?1006h"))
			case "pinch":
				tt.Finger(1).Down(180, 200)
				tt.Frame()
				tt.Finger(1).Up(180, 200)
			case "cancel":
				tt.FingerCancel()
			}
			tt.Frame()
			tt.FingerMove(120, 260)
			tt.Frame()
			tt.FingerUp(120, 260)
			tt.Advance(time.Second)
			if p.got != "" {
				t.Fatalf("sent %q after %s", p.got, stop)
			}
		})
	}
}

func TestSwipeMomentum(t *testing.T) {
	p, tt := scrollPhone(t, "\x1b[?1049h")
	tt.FingerDown(120, 200)
	for i := 1; i <= 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(120, 200+float32(i)*36)
		tt.Frame()
	}
	tt.FingerUp(120, 308)
	tt.Advance(time.Second)
	if n := strings.Count(p.got, "\x1b[A"); n <= 12 || n > 30 {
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

type sizingPane struct {
	artPane
	cols, rows, uses int
}

func (p *sizingPane) Fit(cols, rows int) { p.cols, p.rows = cols, rows }

func (p *sizingPane) Used() { p.uses++ }

// TestPaneFitsThisDevice: with the setting on, a pane asks for the size of its
// room, less with the keyboard open. It says that it is used when it opens and
// at a touch, and not when it only shows. A pane that no longer shows asks for
// nothing.
func TestPaneFitsThisDevice(t *testing.T) {
	a := New(&artBackend{}, Hooks{}, Settings{FitPanes: true})
	r := Route{Kind: routePane, Machine: "m", Session: "web", Window: "console"}
	p := &sizingPane{artPane: artPane{termview.New(160, 40, termview.Palette{}, nil)}}
	a.panes[r.key()] = p
	a.Open(r, false)
	tt := ui.NewTester(a.View, 1280, 800)
	frames(tt)
	cols, rows := p.cols, p.rows
	if cols < 100 || rows < 30 || p.uses != 1 {
		t.Fatalf("opened: %d by %d, used %d times", cols, rows, p.uses)
	}
	p.t.Resize(cols, rows)
	tt.SetInsets(0, 0, 300, 0)
	frames(tt)
	if p.cols != cols || rows-p.rows < 14 || p.uses != 1 {
		t.Fatalf("the keyboard: %d by %d, used %d times", p.cols, p.rows, p.uses)
	}
	tt.SetInsets(0, 0, 0, 0)
	frames(tt)
	tt.FingerDown(800, 300)
	tt.FingerUp(800, 300)
	frames(tt)
	if p.cols != cols || p.rows != rows || p.uses != 2 {
		t.Fatalf("a touch: %d by %d, used %d times", p.cols, p.rows, p.uses)
	}
	a.Open(Route{Kind: routeTalk, Machine: "m", Session: "web", Window: "console"}, false)
	frames(tt)
	if p.cols != 0 || p.rows != 0 {
		t.Fatalf("hidden: %d by %d", p.cols, p.rows)
	}
}

func TestPhoneKeepsWidePaneSizeUntilAsked(t *testing.T) {
	a := New(&artBackend{}, Hooks{}, Settings{})
	r := Route{Kind: routePane, Machine: "m", Session: "web", Window: "console"}
	p := &sizingPane{artPane: artPane{termview.New(160, 40, termview.Palette{}, nil)}}
	a.panes[r.key()] = p
	a.Open(r, false)
	tt := ui.NewTester(a.View, 390, 844)
	frames(tt)
	if p.cols != 0 || p.rows != 0 {
		t.Fatal("automatic resize")
	}
	click(t, tt, "Pane menu")
	click(t, tt, "Resize pane to fit this device")
	if p.cols < 35 || p.cols > 50 || p.rows < 6 {
		t.Fatal(p.cols, p.rows)
	}
	click(t, tt, "Pane menu")
	click(t, tt, "Stop resizing the pane")
	if p.cols != 0 || p.rows != 0 {
		t.Fatal("size request is still active")
	}
}
