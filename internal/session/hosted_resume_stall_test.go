package session

import (
	"net"
	"testing"
	"time"
)

func waitOutputStuck(t *testing.T, hp *hostedPane) {
	t.Helper()
	deadline := time.Now().Add(paneBudget)
	for held := 0; held < 20; time.Sleep(10 * time.Millisecond) {
		if hp.out.TryLock() {
			hp.out.Unlock()
			held = 0
		} else {
			held++
		}
		if time.Now().After(deadline) {
			t.Fatal("the pane's output never got stuck on the connection that reads nothing")
		}
	}
}

// TestAReattachReplacesAConnectionThatStoppedReading: the old connection of a
// hosted pane is open and reads nothing, as after a network change, while the
// pane prints. The reattach must still get its answer and the output.
func TestAReattachReplacesAConnectionThatStoppedReading(t *testing.T) {
	d, socketPath := startTestDaemon(t)
	stalled := dialVerb(t, socketPath)
	opened := result(t, callVerb(t, stalled, "open-pane", map[string]any{"width": 80, "height": 24, "resumable": true, "command": []string{"yes"}}))
	id, _ := opened["pane"].(string)
	hp := d.lookupHostedPane(id)
	if hp == nil {
		t.Fatalf("no pane %q", id)
	}
	waitOutputStuck(t, hp)

	c := dialVerb(t, socketPath)
	got := result(t, callVerb(t, c, "open-pane", map[string]any{"resume": map[string]any{"pane": id, "token": opened["resume_token"], "offset": 0}}))
	if got["resumed"] != true {
		t.Fatalf("the reattach was answered with %v", got)
	}
	_ = c.conn.SetReadDeadline(time.Now().Add(paneBudget))
	if _, err := c.r.ReadByte(); err != nil {
		t.Fatalf("no output after the reattach: %v", err)
	}
}

// TestAReattachReplacesAStalledReplay: the connection that stopped reading is
// one that was itself being reattached and still had the replay to take.
func TestAReattachReplacesAStalledReplay(t *testing.T) {
	hp := &hostedPane{ring: []byte("missed output"), outSeq: 13, grace: time.Minute}
	hp.startOnce.Do(func() {})
	defer func() {
		hp.connMu.Lock()
		defer hp.connMu.Unlock()
		if hp.orphan != nil {
			hp.orphan.Stop()
		}
	}()
	near, far := net.Pipe()
	defer func() { _ = near.Close(); _ = far.Close() }()
	go hp.attach(near, 0)
	waitOutputStuck(t, hp)

	near2, far2 := net.Pipe()
	defer func() { _ = near2.Close(); _ = far2.Close() }()
	go hp.attach(near2, 0)
	_ = far2.SetReadDeadline(time.Now().Add(paneBudget))
	buf := make([]byte, 64)
	n, err := far2.Read(buf)
	if err != nil || string(buf[:n]) != "missed output" {
		t.Fatalf("the second reattach got %q, %v", buf[:n], err)
	}
}
