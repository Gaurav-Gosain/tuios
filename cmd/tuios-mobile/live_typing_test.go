package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

type typist struct {
	*live
	open    bool
	changes int
}

func (y *typist) frame() {
	y.tt.Advance(16 * time.Millisecond)
	y.tt.Frame()
	if on, _ := y.tt.TextInputActive(); on != y.open {
		y.open = on
		y.changes++
		low := float32(0)
		if on {
			low = 300
		}
		y.tt.SetInsets(0, 0, low, 0)
	}
}

func (y *typist) wait(what string, ok func() bool) {
	y.t.Helper()
	for end := time.Now().Add(liveWait); !ok(); time.Sleep(4 * time.Millisecond) {
		if time.Now().After(end) {
			y.shot("failed")
			y.t.Fatalf("never: %s. The screen: %q", what, y.tt.Texts())
		}
		y.frame()
	}
}

func (y *typist) pass(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(4 * time.Millisecond) {
		y.frame()
	}
}

func (y *typist) opens(what string) {
	y.t.Helper()
	if y.changes != 0 || !y.open {
		y.shot("keyboard")
		y.t.Fatalf("%s: the keyboard is open: %v, after %d changes. Want it open, with no change", what, y.open, y.changes)
	}
}

// lands types a word and gives the pane that got it. That pane must be on the
// screen.
func (y *typist) lands(word string) string {
	y.t.Helper()
	y.tt.Type("echo " + word)
	y.tt.Key(0, ui.KeyEnter)
	id, name := "", ""
	y.wait("a pane gets "+word, func() bool {
		ws, err := y.b.Windows(y.machine, liveSession)
		if err != nil {
			y.t.Fatal(err)
		}
		for _, w := range ws {
			if text, err := y.cli("capture-pane", w.ID, "-s", liveSession, "--scrollback"); err == nil && strings.Contains(text, "\n"+word) {
				id, name = w.ID, w.DisplayName
			}
		}
		return id != ""
	})
	y.wait(name+" is on the screen", func() bool { return y.on("Terminal " + name) })
	return id
}

// TestTheKeyboardStaysWithThePanes types in a pane whose shell then ends, in a
// pane that another device closes, and in the one after it. The keyboard stays
// open without a tap, and the text lands in a pane that shows.
func TestTheKeyboardStaysWithThePanes(t *testing.T) {
	for kind, size := range map[string][2]float32{"phone": {393, 852}, "tablet": {1280, 800}} {
		t.Run(kind, func(t *testing.T) {
			y := &typist{live: startLive(t, size[0], size[1])}
			alpha := y.newPane("alpha", 0)
			y.newPane("beta", 0)
			y.newPane("gamma", 0)
			ws, err := y.b.Windows(y.machine, liveSession)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range ws {
				if !slices.Contains([]string{"alpha", "beta", "gamma"}, w.DisplayName) {
					y.must("close-window", w.ID, "-s", liveSession)
				}
			}
			y.show(alpha, "alpha")
			at, _ := y.tt.AccessNamed("Terminal alpha")
			tap := func() {
				press(y.tt, ui.TouchBegan, at.Bounds.X+60, at.Bounds.Y+at.Bounds.H/2)
				y.frame()
				press(y.tt, ui.TouchEnded, at.Bounds.X+60, at.Bounds.Y+at.Bounds.H/2)
				y.frame()
			}
			tap()
			if !y.open {
				tap()
			}
			y.wait("the keyboard opens", func() bool { return y.open })
			y.pass(900 * time.Millisecond)
			y.changes = 0
			if got := y.lands("first"); got != alpha {
				t.Fatalf("the text went to %s, not to alpha", got)
			}
			y.tt.Key(ui.Ctrl, ui.KeyD)
			y.wait("alpha ends", func() bool { return !y.listed(alpha) })
			y.pass(900 * time.Millisecond)
			y.opens("the shell ended")
			next := y.lands("second")
			y.must("close-window", next, "-s", liveSession)
			y.pass(900 * time.Millisecond)
			y.opens("another device closed the pane")
			y.lands("third")
			y.shot("last")
			y.opens("typing in the last pane")
		})
	}
}
