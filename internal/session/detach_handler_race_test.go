package session

import (
	"sync"
	"testing"
)

// TestMessagesFromAClientBeingDetachedReadItsSessionSafely sends input and resizes from a client
// while another client's attach detaches it.
//
// The detach clears the client's session on the attaching client's goroutine.
// The client's own message handlers read that field with no lock, so a
// message that arrived during the detach read a string another goroutine was
// writing.
//
// NEGATIVE CONTROL: with handleInput and handleResize reading cs.sessionID
// directly, the race detector reports the read against detachClientFrom.
func TestMessagesFromAClientBeingDetachedReadItsSessionSafely(t *testing.T) {
	if !raceEnabled {
		t.Skip("only the race detector sees an unlocked read")
	}
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "work")
	ptyID := sess.GetState().Windows[0].PTYID

	for range 40 {
		victim := attachTUI(t, sp, "work")
		stop := make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() {
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				_ = victim.ResizePTY(ptyID, 40+i%20, 20)
				_ = victim.WritePTY(ptyID, []byte{0})
			}
		})
		other := dialTUI(t, sp)
		other.DetachOthers = true
		if _, err := other.AttachSession("work", false, 80, 24); err != nil {
			t.Fatalf("attach: %v", err)
		}
		close(stop)
		wg.Wait()
		_ = victim.Close()
		_ = other.Close()
	}
}
