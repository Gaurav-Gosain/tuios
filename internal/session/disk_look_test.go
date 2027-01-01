package session

import (
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

func quick(t *testing.T, what string, limit time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("%s: no answer in %v", what, limit)
	}
}

// TestAFolderThatDoesNotAnswerHoldsNoCommand: a session stands in a folder on
// a drive that hangs, such as a network drive after the link is lost.
//
// The ways this can fail, written down first:
//   - a command that lists the sessions waits for the drive, and each does
//   - the periodic save of the session waits, so its state is not written
//   - the session loses its worktree while the drive does not answer
//   - the old answer stays when the drive answers again
func TestAFolderThatDoesNotAnswerHoldsNoCommand(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "work")
	dir := t.TempDir()
	if err := sess.mutateState(func(st *SessionState) error {
		st.Worktree = &WorktreeInfo{Info: worktree.Info{Path: dir, Branch: "main"}, Main: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	open := make(chan struct{})
	if sess.listingLook.run(time.Millisecond, func() { <-open }) {
		t.Fatal("the look is over")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	quick(t, "20 listings", 5*time.Second, func() {
		for range 20 {
			if got := sess.Info().Worktree; got == nil || got.Path != dir || got.Gone {
				t.Errorf("the worktree in the listing is %+v", got)
			}
		}
	})
	quick(t, "a command", 5*time.Second, func() {
		c := dialVerb(t, sp)
		if resp := c.call(t, `{"id":1,"verb":"hello"}`); resp["error"] != nil {
			t.Errorf("hello: %v", resp["error"])
		}
	})

	if sess.worktreeLook.run(time.Millisecond, func() { <-open }) {
		t.Fatal("the look is over")
	}
	quick(t, "20 saves", 10*time.Second, func() {
		for range 20 {
			sess.refreshWorktree(dir)
		}
	})
	if got := sess.Worktree(); got == nil || got.Branch != "main" {
		t.Errorf("the worktree is %+v while the drive does not answer", got)
	}
	close(open)
	waitUntil(t, func() bool {
		sess.refreshWorktree(dir)
		return sess.Worktree() == nil
	}, "the session sees that the folder is gone")
	if got := sess.Info().Worktree; got != nil {
		t.Errorf("the folder is gone and the listing has %+v", got)
	}
}

// TestADiskLookIsNeverOlderThanItsCaller: a caller that finds a look on its way
// waits for it and then takes its own.
func TestADiskLookIsNeverOlderThanItsCaller(t *testing.T) {
	var k diskLook
	var looks atomic.Int32
	open := make(chan struct{})
	first := make(chan bool, 1)
	go func() { first <- k.run(30*time.Second, func() { looks.Add(1); <-open }) }()
	waitUntil(t, func() bool { return looks.Load() == 1 }, "the first look runs")
	second := make(chan bool, 1)
	go func() { second <- k.run(30*time.Second, func() { looks.Add(1) }) }()
	select {
	case <-second:
		t.Fatal("the second caller did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	close(open)
	if !<-first || !<-second || looks.Load() != 2 {
		t.Errorf("%d looks ran, want 2", looks.Load())
	}
}
