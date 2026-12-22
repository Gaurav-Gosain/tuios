package session

import (
	"strings"
	"testing"
	"time"
)

// TestAPaneReattachedAfterAGapGetsItsOutputOnce: a pane on another machine
// prints more than that machine keeps while the link is down. The first
// reattach brings what was kept. The pane then prints nothing, so the next
// reattaches must bring nothing.
func TestAPaneReattachedAfterAGapGetsItsOutputOnce(t *testing.T) {
	_, socketPath := startTestDaemon(t)
	fed := &droppableFederation{socketFederation: socketFederation{socketPath: socketPath}}
	p := openTestPane(t, fed, hostedPaneSpec{Width: 80, Height: 24, Resumable: true, Command: []string{"/bin/sh", "-c", "stty -echo; echo ready; read a; sleep 1; head -c 200000 /dev/zero | tr '\\0' x; echo flood-end; sleep 60"}})
	r := drainPane(p)
	await := func(text string) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second * testDeadlineScale)
		for !strings.Contains(r.text(), text) {
			if time.Now().After(deadline) {
				t.Fatalf("the pane never showed %q", text)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	bounce := func(away time.Duration) int {
		fed.drop()
		time.Sleep(away)
		fed.mu.Lock()
		fed.down = false
		fed.mu.Unlock()
		await("flood-end")
		time.Sleep(1500 * time.Millisecond)
		return len(r.text())
	}
	await("ready")
	if _, err := p.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	first := bounce(3 * time.Second)
	if first < hostedRingSize || first > 2*hostedRingSize {
		t.Fatalf("the first reattach left %d bytes, so the output did not pass what the machine keeps", first)
	}
	for i := range 3 {
		if n := bounce(300 * time.Millisecond); n != first {
			t.Fatalf("reattach %d brought %d bytes the pane already had", i+2, n-first)
		}
	}
}
