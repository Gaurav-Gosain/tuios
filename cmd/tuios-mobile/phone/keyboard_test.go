//go:build mygo0

package phone

import (
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type tilesBackend struct {
	artBackend
	panes   map[string]*typedPane
	stopped bool
}

type typedPane struct {
	artPane
	got string
}

func (p *typedPane) Send(b []byte) { p.got += string(b) }

func (b *tilesBackend) Windows(string, string) ([]dc.WindowRow, error) {
	return []dc.WindowRow{{ID: "one", Title: "one"}, {ID: "two", Title: "two"}, {ID: "three", Title: "three"}}, nil
}

func (b *tilesBackend) Layout(string, string) (*Tree, error) { return nil, errors.New("none") }

func (b *tilesBackend) OpenPane(_, _, window string, _ func()) Pane {
	p := &typedPane{artPane: artPane{termview.New(40, 12, termview.Palette{}, nil)}}
	b.panes[window] = p
	return p
}

func tablet(t *testing.T) (*tilesBackend, *ui.Tester) {
	t.Helper()
	b := &tilesBackend{panes: map[string]*typedPane{}}
	a := New(b, Hooks{}, Settings{})
	a.Open(Route{Kind: routeSession, Machine: "m", Session: "s", Title: "s"}, false)
	var tt *ui.Tester
	tt = ui.NewTesterWith(func(c *ui.Context) {
		if tt != nil {
			if on, _ := tt.TextInputActive(); !on {
				b.stopped = true
			}
		}
		a.View(c)
	}, 1280, 800, ui.TesterOptions{Dark: true})
	for end := time.Now().Add(10 * time.Second); !tt.HasText("three") || len(b.panes) < 3; tt.Frame() {
		if time.Now().After(end) {
			t.Fatalf("the session does not show its three panes: %q", tt.Texts())
		}
		time.Sleep(time.Millisecond)
	}
	return b, tt
}

func tile(t *testing.T, tt *ui.Tester, title string) (float32, float32) {
	t.Helper()
	r, ok := tt.Find(title)
	if !ok {
		t.Fatalf("no pane %q: %q", title, tt.Texts())
	}
	return r.X + 20, r.Y + r.H + 66
}

func tap(t *testing.T, tt *ui.Tester, title string) {
	t.Helper()
	x, y := tile(t, tt, title)
	tt.FingerDown(x, y)
	tt.FingerUp(x, y)
	frames(tt)
}

func typeInto(t *testing.T, tt *ui.Tester, title string) {
	t.Helper()
	tap(t, tt, title)
	tap(t, tt, title)
}

// TestTapOnAnotherPaneOnlyChoosesIt: the first tap on another pane chooses it
// and leaves the keyboard closed. A tap on the chosen pane opens it.
func TestTapOnAnotherPaneOnlyChoosesIt(t *testing.T) {
	b, tt := tablet(t)
	tap(t, tt, "two")
	if on, _ := tt.TextInputActive(); on {
		t.Fatal("the first tap on another pane opens the keyboard")
	}
	tt.Key(0, ui.KeyEnter)
	frames(tt)
	b.want(t, "", "\r", "")
	tap(t, tt, "two")
	if on, _ := tt.TextInputActive(); !on {
		t.Fatal("a tap on the chosen pane does not open the keyboard")
	}
	tt.Type("ls")
	b.want(t, "", "\rls", "")
}

func frames(tt *ui.Tester) {
	for range 4 {
		tt.Frame()
	}
}

func (b *tilesBackend) want(t *testing.T, one, two, three string) {
	t.Helper()
	if g := b.panes; g["one"].got != one || g["two"].got != two || g["three"].got != three {
		t.Fatalf("the panes got %q, %q, %q, want %q, %q, %q", g["one"].got, g["two"].got, g["three"].got, one, two, three)
	}
}

// TestTapOnPaneOpensTheKeyboard: the system opens its on-screen keyboard
// only for an element that takes text, so a tap on a pane must make it one.
func TestTapOnPaneOpensTheKeyboard(t *testing.T) {
	b, tt := tablet(t)
	if on, _ := tt.TextInputActive(); on {
		t.Fatal("the keyboard shows before a tap")
	}
	typeInto(t, tt, "two")
	if on, _ := tt.TextInputActive(); !on {
		t.Fatal("a tap on a pane does not open the keyboard")
	}
	tt.Type("ls")
	b.want(t, "", "ls", "")
}

// TestTapOpensTheKeyboardAgain: the system opens its keyboard only as an
// element starts to take text. A person who closed the keyboard leaves the
// pane taking text, so the next tap must stop that for a frame.
func TestTapOpensTheKeyboardAgain(t *testing.T) {
	open := map[string]func(*ui.Tester, float32, float32){
		"tap": func(tt *ui.Tester, x, y float32) {
			tt.FingerDown(x, y)
			tt.FingerUp(x, y)
		},
		"button": func(tt *ui.Tester, _, _ float32) {
			if err := tt.Click("Keyboard"); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, again := range open {
		t.Run(name, func(t *testing.T) {
			b, tt := tablet(t)
			x, y := tile(t, tt, "two")
			tt.FingerDown(x, y)
			tt.FingerUp(x, y)
			frames(tt)
			tt.SetInsets(0, 0, 300, 0)
			frames(tt)
			tt.SetInsets(0, 0, 0, 0)
			frames(tt)
			b.stopped = false
			x, y = tile(t, tt, "two")
			again(tt, x, y)
			frames(tt)
			if on, _ := tt.TextInputActive(); !on || !b.stopped {
				t.Fatalf("takes text: %v, stopped before: %v, want both", on, b.stopped)
			}
			tt.Type("ls")
			b.want(t, "", "ls", "")
		})
	}
}

// TestEnterKeepsTheKeyboardAway: Enter on a focused element counts as a click,
// but only a tap may open the keyboard.
func TestEnterKeepsTheKeyboardAway(t *testing.T) {
	b, tt := tablet(t)
	x, y := tile(t, tt, "two")
	tt.FingerDown(x, y)
	tt.FingerUp(x, y)
	frames(tt)
	tt.SetSize(800, 1280)
	frames(tt)
	tt.SetSize(1280, 800)
	frames(tt)
	if on, _ := tt.TextInputActive(); on {
		t.Fatal("the pane takes text after a turn with the keyboard closed")
	}
	tt.Key(0, ui.KeyEnter)
	frames(tt)
	b.want(t, "", "\r", "")
	if on, _ := tt.TextInputActive(); on {
		t.Fatal("Enter opens the keyboard")
	}
}

// TestScrollOnPaneKeepsTheKeyboardAway: a finger that scrolls the history
// must not cover it with the keyboard.
func TestScrollOnPaneKeepsTheKeyboardAway(t *testing.T) {
	_, tt := tablet(t)
	x, y := tile(t, tt, "two")
	tt.FingerDown(x, y)
	for i := range 10 {
		tt.FingerMove(x, y+float32(10*i))
	}
	tt.FingerUp(x, y+90)
	frames(tt)
	if on, _ := tt.TextInputActive(); on {
		t.Fatal("a scroll on a pane opens the keyboard")
	}
}

// TestRotationKeepsThePaneFocused: portrait draws one pane where landscape
// draws tiles, so the terminal is another element. Text typed after the turn
// must still reach the pane.
func TestRotationKeepsThePaneFocused(t *testing.T) {
	b, tt := tablet(t)
	x, y := tile(t, tt, "two")
	tt.FingerDown(x, y)
	tt.FingerUp(x, y)
	frames(tt)
	tt.SetSize(800, 1280)
	frames(tt)
	tt.Type("a")
	b.want(t, "", "a", "")
	tt.SetSize(1280, 800)
	frames(tt)
	tt.Type("b")
	b.want(t, "", "ab", "")
}

// TestLayoutChangesKeepTheKeyboard: the open keyboard leaves less room, so the
// tiles are laid out again. That and a turn must not close the keyboard.
func TestLayoutChangesKeepTheKeyboard(t *testing.T) {
	b, tt := tablet(t)
	typeInto(t, tt, "two")
	tt.SetInsets(0, 0, 300, 0)
	frames(tt)
	if on, _ := tt.TextInputActive(); !on {
		t.Fatal("the keyboard closes as soon as it is open")
	}
	b.stopped = false
	tt.SetSize(800, 1280)
	frames(tt)
	if on, _ := tt.TextInputActive(); !on || b.stopped {
		t.Fatal("a turn closes the keyboard")
	}
	tt.Type("a")
	b.want(t, "", "a", "")
	tt.SetSize(1280, 800)
	frames(tt)
	if on, _ := tt.TextInputActive(); !on || b.stopped {
		t.Fatal("the turn back closes the keyboard")
	}
	tt.Type("b")
	b.want(t, "", "ab", "")
}

// TestKeyboardButtonTypesIntoTheChosenPane: with tiles, the Keyboard button
// must open the keyboard for the chosen pane and not for the first one.
func TestKeyboardButtonTypesIntoTheChosenPane(t *testing.T) {
	b, tt := tablet(t)
	x, y := tile(t, tt, "two")
	tt.FingerDown(x, y)
	tt.FingerUp(x, y)
	frames(tt)
	if err := tt.Click("Keyboard"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if on, _ := tt.TextInputActive(); !on {
		t.Fatal("the Keyboard button does not open the keyboard")
	}
	tt.Type("ls")
	b.want(t, "", "ls", "")
}

type waitingWindows struct {
	tilesBackend
	ready chan struct{}
}

func (b *waitingWindows) Windows(m, s string) ([]dc.WindowRow, error) {
	<-b.ready
	return b.tilesBackend.Windows(m, s)
}

func TestSessionShowsProgressWhileThePaneListLoads(t *testing.T) {
	for _, w := range []int{390, 1280} {
		b := &waitingWindows{tilesBackend: tilesBackend{panes: map[string]*typedPane{}}, ready: make(chan struct{})}
		a := New(b, Hooks{}, Settings{})
		a.SetTab(TabSessions)
		a.Open(Route{Kind: routeSession, Machine: "m", Session: "web", Title: "web"}, false)
		tt := ui.NewTester(a.View, w, 800)
		frames(tt)
		visible := tt.HasText("Loading panes")
		close(b.ready)
		if !visible {
			t.Fatalf("width %d: %v", w, tt.Texts())
		}
		waitFor(t, tt, "one")
		if tt.HasText("Loading panes") {
			t.Fatal(tt.Texts())
		}
	}
}
