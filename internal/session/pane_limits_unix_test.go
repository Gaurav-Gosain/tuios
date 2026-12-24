//go:build unix

package session

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestAPipeInARepositoryDelaysNobody: a pane starts in a folder where a pipe
// stands for .git/HEAD. The session starts, and the person is served at once.
func TestAPipeInARepositoryDelaysNobody(t *testing.T) {
	d, sp, a1, _, _ := scopeFixture(t)
	trap := t.TempDir()
	if err := os.Mkdir(filepath.Join(trap, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"HEAD", "commondir", "config"} {
		if err := syscall.Mkfifo(filepath.Join(trap, ".git", name), 0o600); err != nil {
			t.Skip(err)
		}
	}
	d.setApprovalPeer(func(cs *connState) (bool, string) { return cs.clientID == "new-session", a1 })
	ended := make(chan *verbError, 1)
	go func() {
		_, verr := callHandler(d, "new-session", map[string]any{"name": "trap", "cwd": trap, "command": []string{"sleep", "600"}})
		ended <- verr
	}()
	start := time.Now()
	result(t, callP(dialVerb(t, sp), t, "list-sessions", nil))
	if took := time.Since(start); took > birthWait/2*testDeadlineScale {
		t.Errorf("the person waited %s", took)
	}
	select {
	case verr := <-ended:
		if verr != nil {
			t.Error(verr)
		}
	case <-time.After(20 * time.Second * testDeadlineScale):
		t.Fatal("new-session waits on the pipe")
	}
}
