package trpserver

import "testing"

// TestTheWaitingRoomFollowsTheMemory: 1024 clients that wait to sign in can
// cost 100 MB, which is too much for a small machine.
func TestTheWaitingRoomFollowsTheMemory(t *testing.T) {
	const gib = 1 << 30
	for memory, want := range map[int64]int{0: 512, 256 << 20: 256, gib: 256, 2 * gib: 512, 4 * gib: 1024, 64 * gib: 1024} {
		if got := pendingFor(memory); got != want {
			t.Errorf("ASSERTION: with %d MiB, %d clients may wait, want %d", memory>>20, got, want)
		}
	}
}
