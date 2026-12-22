package session

import (
	"testing"
	"time"
)

// TestASwitchWaitsForTheQueuedStatePush: a client pushes the state of the
// session it is on while one of its actions still runs, then switches to an
// empty session. The push must land in the session it was sent from.
func TestASwitchWaitsForTheQueuedStatePush(t *testing.T) {
	d, sp := startTestDaemon(t)
	src := makeSessionWithWindow(t, d, "src")
	dst, err := d.manager.CreateSession("dst", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c := dialTUI(t, sp)
	st, err := c.AttachSession("src", false, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.StartReadLoop()
	var cs *connState
	d.clientsMu.RLock()
	for _, cs = range d.clients {
	}
	d.clientsMu.RUnlock()

	release := make(chan struct{})
	cs.runIntent(func() { <-release })
	st.Windows[0].CustomName = "pushed"
	if err := c.UpdateState(st); err != nil {
		t.Fatal(err)
	}
	switched := make(chan error, 1)
	go func() {
		_, err := c.SwitchSession("dst", 80, 24)
		switched <- err
	}()
	early := false
	select {
	case err = <-switched:
		early = true
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if !early {
		err = <-switched
	}
	if err != nil {
		t.Fatalf("switch: %v", err)
	}
	drained := make(chan struct{})
	cs.runIntent(func() { close(drained) })
	<-drained

	if got := dst.GetState().Windows; len(got) != 0 {
		t.Errorf("the empty session has %d windows of the session the client left", len(got))
	}
	if got := src.GetState().Windows; len(got) != 1 || got[0].CustomName != "pushed" {
		t.Errorf("the session the client left did not get its push: %+v", got)
	}
}
