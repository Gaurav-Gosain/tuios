package session

import (
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/framecache"
)

func saveTestFrame(t *testing.T, host, name string) func() bool {
	t.Helper()
	framecache.Save(framecache.Dir(), host, name, []byte("export TOKEN=hunter2"), func() bool { return true })
	there := func() bool {
		_, err := os.Stat(framecache.Path(host, name))
		return err == nil
	}
	if !there() {
		t.Fatal("no screen was saved")
	}
	return there
}

// TestKilledSessionLeavesNoSavedScreen: the daemon deletes the last screen a
// client saved for a session with the session, also when no client runs.
func TestKilledSessionLeavesNoSavedScreen(t *testing.T) {
	m := NewManager()
	if _, err := m.CreateSession("frame-kill", nil, 80, 24); err != nil {
		t.Fatal(err)
	}
	there := saveTestFrame(t, federation.LocalHostName, "frame-kill")
	far := saveTestFrame(t, "build", "frame-kill")
	if err := m.DeleteSession("frame-kill"); err != nil {
		t.Fatal(err)
	}
	if there() {
		t.Error("the screen of the killed session is still on disk")
	}
	if !far() {
		t.Error("the screen of a session with the same name on another host is gone")
	}
}

// TestHistoryOffDeletesSavedScreensAtStart: a daemon that starts with
// persist_scrollback = false deletes the saved screens with the history.
func TestHistoryOffDeletesSavedScreensAtStart(t *testing.T) {
	there := saveTestFrame(t, "build", "frame-off")
	off := false
	d := &Daemon{manager: NewManager()}
	d.manager.SetHistoryPolicy(ResolveHistoryPolicy(&off, 0, 0))
	d.dropHistoryWhenOff()
	if there() {
		t.Error("the saved screen is still on disk")
	}
}
