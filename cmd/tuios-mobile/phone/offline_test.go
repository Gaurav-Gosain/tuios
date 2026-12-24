//go:build mygo0

package phone

import (
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type awayBackend struct {
	tilesBackend
	away  atomic.Bool
	asked atomic.Int32
	late  atomic.Int32
}

type awayPane struct {
	Pane
	b *awayBackend
}

func (p awayPane) Err() string {
	if p.b.away.Load() {
		return Offline
	}
	return ""
}

func (p awayPane) Unsent() (int, int) { return 0, int(p.b.late.Load()) }

func (p awayPane) DropUnsent() { p.b.late.Store(0) }

func (p awayPane) SendUnsent() { p.b.late.Store(0) }

func (b *awayBackend) OpenPane(m, s, w string, redraw func()) Pane {
	return awayPane{b.tilesBackend.OpenPane(m, s, w, redraw), b}
}

func (b *awayBackend) Snapshot() Snapshot {
	st := dc.TransportStatus{State: dc.TransportUp}
	if b.away.Load() {
		st = dc.TransportStatus{State: dc.TransportDown, Text: "Not connected"}
	}
	m := Machine{Name: "m", Status: st}
	m.State.Sessions = []dc.SessionRow{{Name: "s", ID: "s"}}
	return Snapshot{Machines: []Machine{m}}
}

func (b *awayBackend) Windows(m, s string) ([]dc.WindowRow, error) {
	b.asked.Add(1)
	if b.away.Load() {
		return nil, errors.New("m is not connected")
	}
	return b.tilesBackend.Windows(m, s)
}

func awayApp(t *testing.T, r Route, w, h int, want string) (*awayBackend, *App, *ui.Tester) {
	t.Helper()
	b := &awayBackend{tilesBackend: tilesBackend{panes: map[string]*typedPane{}}}
	a := New(b, Hooks{}, Settings{FitPanes: true})
	a.SetTab(TabSessions)
	a.Open(r, false)
	tt := ui.NewTesterWith(a.View, w, h, ui.TesterOptions{Dark: true})
	for end := time.Now().Add(10 * time.Second); !tt.HasText(want); tt.Frame() {
		if time.Now().After(end) {
			t.Fatalf("no %q: %q", want, tt.Texts())
		}
		time.Sleep(time.Millisecond)
	}
	return b, a, tt
}

func goAway(t *testing.T, b *awayBackend, a *App, tt *ui.Tester) {
	t.Helper()
	b.away.Store(true)
	asked := b.asked.Load()
	a.listGen++
	for end := time.Now().Add(10 * time.Second); b.asked.Load() == asked; tt.Frame() {
		if time.Now().After(end) {
			t.Fatal("the app did not read the panes again")
		}
		time.Sleep(time.Millisecond)
	}
	for range 20 {
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
}

// TestALostLinkKeepsThePanes: while the machine is offline, the tiles of a
// tablet and the pane list of a phone stay, with words that say so.
func TestALostLinkKeepsThePanes(t *testing.T) {
	r := Route{Kind: routeSession, Machine: "m", Session: "s", Title: "s"}
	b, a, tt := awayApp(t, r, 1280, 800, "three")
	goAway(t, b, a, tt)
	for _, want := range []string{"one", "two", "three", "Offline. Retrying.", "Not connected"} {
		if !tt.HasText(want) {
			t.Errorf("a tablet does not show %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("This session has no panes.") {
		t.Errorf("a tablet says that there are no panes: %q", tt.Texts())
	}
	b, a, tt = awayApp(t, r, 393, 852, "three")
	goAway(t, b, a, tt)
	for _, want := range []string{"one", "two", "three", "m is offline. The app connects again."} {
		if !tt.HasText(want) {
			t.Errorf("a phone does not show %q: %q", want, tt.Texts())
		}
	}
}

// TestAPhoneOnItsSideShowsTheTerminal: with the keyboard open the terminal
// keeps rows and all of the width. Without it, Back shows the list again.
func TestAPhoneOnItsSideShowsTheTerminal(t *testing.T) {
	for _, r := range []Route{
		{Kind: routePane, Machine: "m", Session: "s", Window: "one", Title: "one"},
		{Kind: routeSession, Machine: "m", Session: "s", Title: "s"},
	} {
		_, a, tt := awayApp(t, r, 852, 393, "one")
		tt.SetInsets(24, 0, 16, 0)
		tt.Frame()
		if tt.HasText("New session") || tt.HasText("Sessions") {
			t.Errorf("the list is beside the pane: %q", tt.Texts())
		}
		a.focusTerm = Route{Machine: "m", Session: "s", Window: "one"}.key()
		a.typing = a.focusTerm
		tt.SetInsets(24, 0, 210, 0)
		for range 4 {
			tt.Frame()
		}
		if on, _ := tt.TextInputActive(); !on || a.shown.ps.fitRows < 4 || a.shown.ps.fitCols < 80 {
			t.Errorf("typing: %v in %d columns and %d rows: %q", on, a.shown.ps.fitCols, a.shown.ps.fitRows, tt.Texts())
		}
		tt.SetInsets(24, 0, 16, 0)
		tt.Frame()
		if !a.Back() {
			t.Error("Back did nothing")
		}
		tt.Frame()
		if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "Sessions") }) {
			t.Errorf("Back does not show the list: %q", tt.Texts())
		}
	}
}

// TestUnsentTextKeepsTheKeyboard: Discard and Send now take one tap, and the
// keyboard stays open.
func TestUnsentTextKeepsTheKeyboard(t *testing.T) {
	for _, size := range [][2]int{{852, 393}, {393, 852}} {
		for _, label := range []string{"Discard", "Send now"} {
			r := Route{Kind: routePane, Machine: "m", Session: "s", Window: "one", Title: "one"}
			b, a, tt := awayApp(t, r, size[0], size[1], "one")
			b.late.Store(4)
			a.focusTerm, a.typing = r.key(), r.key()
			low, open := float32(0), false
			frame := func() {
				tt.Frame()
				if on, _ := tt.TextInputActive(); on != open {
					if open = on; on {
						low = 210
					} else {
						low = 16
					}
					tt.SetInsets(24, 0, low, 0)
				}
			}
			for range 6 {
				frame()
			}
			at, ok := tt.Find(label)
			if !ok || !open {
				t.Fatalf("%v: no %s with the keyboard open (%v): %q", size, label, open, tt.Texts())
			}
			tt.FingerDown(at.X+at.W/2, at.Y+at.H/2)
			for range 4 {
				frame()
			}
			tt.FingerUp(at.X+at.W/2, at.Y+at.H/2)
			for range 4 {
				frame()
			}
			if n := b.late.Load(); n != 0 || !open {
				t.Errorf("%v: after %s, %d bytes are left and the keyboard is open: %v", size, label, n, open)
			}
		}
	}
}
