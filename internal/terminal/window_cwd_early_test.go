package terminal

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// A shell can print its folder before anyone watches the pane.
func TestAnEarlyFolderReachesTheWatcher(t *testing.T) {
	w := NewDaemonWindow("early-cwd", "pane", 0, 0, 40, 10, 0, "pty-early-cwd", nil, config.DefaultScrollbackLines)
	if w == nil {
		t.Fatal("NewDaemonWindow returned nil")
	}
	t.Cleanup(w.Close)
	say := func(dir string) {
		w.LockIO()
		_, _ = w.Terminal.Write([]byte("\x1b]7;file://localhost" + dir + "\x1b\\"))
		w.UnlockIO()
	}
	say("/one")
	say("/two")
	var got []string
	w.WatchCwd(func(cwd string) { got = append(got, cwd) })
	say("/three")
	want := []string{"file://localhost/two", "file://localhost/three"}
	if !slices.Equal(got, want) {
		t.Fatalf("the watcher saw %q, want %q", got, want)
	}
}

func TestEarlyFolderSurvivesNilWatcher(t *testing.T) {
	w := NewDaemonWindow("early-cwd", "pane", 0, 0, 40, 10, 0, "pty-early-cwd", nil, config.DefaultScrollbackLines)
	t.Cleanup(w.Close)
	w.LockIO()
	_, _ = w.Terminal.Write([]byte("\x1b]7;file://localhost/one\x1b\\"))
	w.UnlockIO()
	w.WatchCwd(nil)
	var got string
	w.WatchCwd(func(cwd string) { got = cwd })
	if got != "file://localhost/one" {
		t.Fatalf("got %q", got)
	}
}
