package session

import (
	"slices"
	"testing"
)

// TestListingCannotDropAJustCreatedSession pins the no-regression rule: a
// listing answered from a snapshot taken before a session was created is an
// older picture than the cache holds, so it may not remove that session. A
// listing requested afterwards is authoritative and may.
func TestListingCannotDropAJustCreatedSession(t *testing.T) {
	c := NewTUIClient()
	c.UpdateSessionCache([]SessionInfo{{Name: "origin"}})

	stamp := c.listingStamp()
	c.NoteSession("spawned")
	c.applySessionListing([]SessionInfo{{Name: "origin"}}, stamp, 1)

	if names := c.AvailableSessionNames(); !slices.Contains(names, "spawned") {
		t.Fatalf("an in-flight listing dropped a session created after it was sent: %v", names)
	}

	c.applySessionListing([]SessionInfo{{Name: "origin"}}, c.listingStamp(), 2)
	if names := c.AvailableSessionNames(); slices.Contains(names, "spawned") {
		t.Fatalf("a current listing failed to drop a gone session: %v", names)
	}
}

// TestAnOlderListingCannotReplaceANewerOne: two listing round trips can end in
// either order, because each applies its answer after it lets go of the
// connection. A refresh answered before a session order was set, and applied
// after the refresh answered after it, put the old order back on the rail.
// TestSessionOrderTakesQuickMoves then read the rows of the old order and
// dragged the wrong sessions.
//
// The answer to the later request is applied first here, then the answer to
// the earlier one. The cache must keep the later order.
//
// Negative control: without the request id check in applySessionListing the
// cache ends on the older order and this fails.
func TestAnOlderListingCannotReplaceANewerOne(t *testing.T) {
	c := NewTUIClient()
	listing := func(names ...string) []SessionInfo {
		out := make([]SessionInfo, 0, len(names))
		for i, n := range names {
			out = append(out, SessionInfo{Name: n, Rank: i + 1})
		}
		return out
	}
	older := listing("bravo", "alpha", "charlie", "delta")
	newer := listing("bravo", "charlie", "delta", "alpha")

	c.applySessionListing(newer, c.listingStamp(), 2)
	c.applySessionListing(older, c.listingStamp(), 1)

	if got, want := c.AvailableSessionNames(), []string{"bravo", "charlie", "delta", "alpha"}; !slices.Equal(got, want) {
		t.Fatalf("the answer to an earlier request replaced a later one: the cache lists %v, want %v", got, want)
	}
}
