package phone

import (
	"errors"
	"testing"
	"time"
)

// TestBoardReadsAgain: a failed read of the cards is tried again after a wait
// and at once when the board opens again.
func TestBoardReadsAgain(t *testing.T) {
	r := newSendRig(t, nil)
	a := r.a
	calls := 0
	r.b.call = func(string, any) error { calls++; return errors.New("timeout") }
	read := func(want int, when string) {
		t.Helper()
		a.readTasks()
		if t := a.tasks.by["devbox"]; t.loading {
			(<-a.pending)()
		}
		if calls != want {
			t.Fatalf("%s: %d reads, want %d", when, calls, want)
		}
	}
	a.tasks.shown = 1
	read(1, "open")
	read(1, "at once")
	if a.tasksRead() {
		t.Error("a failed read counts as a read")
	}
	r.now = r.now.Add(6 * time.Second)
	read(2, "after 6 seconds")
	read(2, "at once again")
	a.freshTasks()
	read(3, "the board opens again")
	r.b.call = func(string, any) error { calls++; return nil }
	r.now = r.now.Add(2 * time.Minute)
	read(4, "after the last failure")
	r.now = r.now.Add(2 * time.Minute)
	read(4, "after a good read")
	if !a.tasksRead() || a.tasks.by["devbox"].why != "" {
		t.Errorf("the board has %+v", a.tasks.by["devbox"])
	}
}
