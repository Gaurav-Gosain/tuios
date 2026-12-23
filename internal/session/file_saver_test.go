package session

import (
	"slices"
	"testing"
	"time"
)

func holdWrites(t *testing.T, f *fileSaver) (started <-chan struct{}, release func(), wrote func() []string) {
	t.Helper()
	f.wait()
	begin, open := make(chan struct{}, 16), make(chan struct{})
	var texts []string
	f.mu.Lock()
	f.write = func(_ string, data []byte) error {
		begin <- struct{}{}
		<-open
		texts = append(texts, string(data))
		return nil
	}
	f.mu.Unlock()
	released := false
	release = func() {
		if !released {
			released = true
			close(open)
		}
	}
	t.Cleanup(release)
	return begin, release, func() []string { f.wait(); return texts }
}

// TestASlowDiskDoesNotHoldTheAccessList: while the access file is being
// written to a disk that does not answer, panes ask, the person answers and
// the list is read.
func TestASlowDiskDoesNotHoldTheAccessList(t *testing.T) {
	f := newAccessFixture(t)
	first, second := f.pane("web", GrantRead), f.pane("api", GrantRead)
	started, _, _ := holdWrites(t, &f.d.access.file)
	id := f.open(first, "write")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the request was not saved")
	}
	if a, verr := f.d.answerAccess(id, "Always for this pane", "", "a test", nil); verr != nil || a == nil || !a.applied {
		t.Fatalf("the answer was not taken: %+v, %v", a, verr)
	}
	if !f.holds(first, GrantWrite) {
		t.Error("the pane does not hold what the person gave")
	}
	f.open(second, "write")
	if f.entry(second, "write") == nil {
		t.Error("the list does not show the second request")
	}
}

// TestASlowDiskDoesNotHoldTheSession: a change of an agent's state asks the
// dispatch settings while the session is locked, so a slow write of the
// settings must not hold them.
func TestASlowDiskDoesNotHoldTheSession(t *testing.T) {
	d, _ := startTestDaemon(t)
	started, _, _ := holdWrites(t, &d.dispatch.file)
	go d.dispatch.stopAll("a test")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the settings were not saved")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.dispatch.anyMode(DispatchPull, DispatchAuto)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the settings cannot be read while the disk is slow")
	}
}

// TestTheLastSaveWins: saves that arrive during a write become one write of
// the newest text, and a wait ends after it.
func TestTheLastSaveWins(t *testing.T) {
	var f fileSaver
	started, release, wrote := holdWrites(t, &f)
	f.save("x", []byte("1"))
	<-started
	f.save("x", []byte("2"))
	f.save("x", []byte("3"))
	release()
	if got := wrote(); !slices.Equal(got, []string{"1", "3"}) {
		t.Errorf("wrote %q, want the first text and the last", got)
	}
}
