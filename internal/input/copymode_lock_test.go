package input

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func newCopyModeWindow(t testing.TB, id string) *terminal.Window {
	t.Helper()

	ptyDataChan := make(chan struct{}, 1)
	drainDone := make(chan struct{})
	go func() {
		for {
			select {
			case <-ptyDataChan:
			case <-drainDone:
				return
			}
		}
	}()
	t.Cleanup(func() { close(drainDone) })

	win := terminal.NewDaemonWindow(id, "copymode", 0, 0, 80, 24, 0, "pty-"+id, ptyDataChan, config.DefaultScrollbackLines)
	if win == nil {
		t.Fatal("NewDaemonWindow returned nil")
	}
	t.Cleanup(func() { win.Close() })

	win.WriteOutput([]byte("alpha beta gamma delta\r\nsecond line of text here\r\nthird line\r\n"))
	win.EnterCopyMode()
	if win.CopyMode == nil || !win.CopyMode.Active {
		t.Fatal("EnterCopyMode did not activate copy mode")
	}
	return win
}

func key(s string) tea.KeyPressMsg {
	if len(s) == 1 {
		return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
	}
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}

// TestCopyModeKeyAgainstConcurrentPTYWriter drives the interleaving the
// narrowing is about: a copy-mode key handler walking the cell buffer while
// the PTY writer mutates it under the exclusive lock.
//
// Run with -race. It covers two things at once: that the traversal is properly
// synchronized against the writer (a missing lock shows up as a data race on
// the emulator cell buffer), and that neither side starves (a handler that
// took the lock reentrantly, or held it across a blocking effect, wedges here
// and the test never finishes).
func TestCopyModeKeyAgainstConcurrentPTYWriter(t *testing.T) {
	win := newCopyModeWindow(t, "copymode-lock-0002")
	o := &app.OS{Settings: config.Global, Mode: app.WindowManagementMode}

	var wg sync.WaitGroup

	wg.Go(func() {
		for range 50 {
			win.WriteOutputAsync([]byte("output from the shell\r\n"))
		}
	})

	keys := []string{"j", "k", "h", "l", "w", "b", "e", "0", "$"}
	for i := range 200 {
		HandleCopyModeKey(key(keys[i%len(keys)]), o, win)
		if win.CopyMode == nil || !win.CopyMode.Active {
			win.EnterCopyMode()
		}
	}

	wg.Wait()
}

func rollingHistory(t *testing.T) *terminal.Window {
	t.Helper()
	w := newCopyModeWindow(t, "rolling")
	if _, ok := w.Terminal.ScrollbackBase(); !ok {
		t.Skip("history has no row numbers")
	}
	w.SetScrollbackMaxLines(50)
	for i := range 100 {
		w.WriteOutput(fmt.Appendf(nil, "row-%03d\r\n", i))
	}
	return w
}

func TestCopyWithOutputBeforeEnter(t *testing.T) {
	for _, busy := range []bool{false, true} {
		for _, y := range []int{19, 30} {
			t.Run(fmt.Sprintf("busy=%t/row=%d", busy, y), func(t *testing.T) {
				w := rollingHistory(t)
				cm := w.CopyMode
				cm.State = terminal.CopyModeVisualLine
				cm.VisualStart = terminal.Position{Y: y}
				cm.VisualEnd = terminal.Position{X: 6, Y: y + 2}
				cm.ScrollOffset = w.ScrollbackLen() - y
				w.ScrollbackOffset = cm.ScrollOffset
				w.RecordScrollAnchor()
				want, _ := takeSelection(cm, w)
				if want == "" {
					t.Fatal("empty selection")
				}
				if !busy {
					w.ApplyScrollAnchor()
				}
				w.LockIO()
				_, err := w.Terminal.Write([]byte(strings.Repeat("new\r\n", 20)))
				if busy {
					w.ApplyScrollAnchor()
				}
				w.UnlockIO()
				if err != nil {
					t.Fatal(err)
				}
				fx := &copyModeEffects{}
				dispatchCopyModeKey(key("enter"), config.ActionCopyModeExit, w, fx, &config.Settings{})
				if y < 20 {
					if fx.setClipboard || fx.read != nil {
						t.Fatalf("expired selection copied %q", fx.clipboard)
					}
				} else if !fx.setClipboard || fx.clipboard != want {
					t.Fatalf("copied %q, want %q", fx.clipboard, want)
				}
			})
		}
	}
}

func TestCopyMarkWhileFollowingOutput(t *testing.T) {
	w := rollingHistory(t)
	cm := w.CopyMode
	cm.ScrollOffset, w.ScrollbackOffset, cm.CursorY = 20, 20, 2
	w.RecordScrollAnchor()
	mark := func(jump bool) {
		fx := &copyModeEffects{}
		armMark(cm, jump, fx)
		takeMarkChar("a", cm, w, fx, &config.Settings{})
	}
	row := func() int { return w.TopRowNumber() - cm.ScrollOffset + cm.CursorY }
	mark(false)
	want := row()
	cm.ScrollOffset, w.ScrollbackOffset = 0, 0
	w.RecordScrollAnchor()
	w.WriteOutput([]byte(strings.Repeat("new\r\n", 20)))
	w.ApplyScrollAnchor()
	if w.ScrollbackOffset != 0 {
		t.Fatal("the mark stopped the pane from following output")
	}
	mark(true)
	if row() != want {
		t.Fatalf("jumped to row %d, want %d", row(), want)
	}
	w.RecordScrollAnchor()
	cm.ScrollOffset, w.ScrollbackOffset = 0, 0
	w.RecordScrollAnchor()
	w.WriteOutput([]byte(strings.Repeat("new\r\n", 20)))
	mark(true)
	if _, ok := cm.Marks['a']; ok {
		t.Fatal("the mark outlived its row")
	}
}

func TestCopySelectionStartsOnTheRowsUsedByTheKey(t *testing.T) {
	w := rollingHistory(t)
	cm := w.CopyMode
	cm.CursorY = 2
	dispatchCopyModeKey(key("V"), config.ActionCopyModeSelectLine, w, &copyModeEffects{}, &config.Settings{})
	want, _ := takeSelection(cm, w)
	if want == "" {
		t.Fatal("empty selection")
	}
	w.WriteOutput([]byte(strings.Repeat("new\r\n", 20)))
	w.RecordScrollAnchor()
	if got, _ := windowSelection(w); got != want {
		t.Fatalf("copied %q, want %q", got, want)
	}
	w.WriteOutput([]byte(strings.Repeat("new\r\n", 50)))
	if got, read := windowSelection(w); got != "" || read != nil || w.HasSelection() {
		t.Fatalf("expired selection copied %q", got)
	}
}
