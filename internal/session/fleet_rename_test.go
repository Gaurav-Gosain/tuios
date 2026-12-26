package session

import (
	"testing"
	"time"
)

func TestFleetRenameDuringListing(t *testing.T) {
	f := newHostFleet(&Daemon{events: newEventHub()})
	h := &fleetHost{name: "remote", events: fleetEventsLive}
	f.hosts[h.name] = h
	name := func(s string) []remoteSessionListRow {
		return []remoteSessionListRow{{remoteSessionRow: remoteSessionRow{Name: s}}}
	}
	before, _ := f.gens(h.name)
	f.storeSessionsIfGen(h.name, name("before"), before)
	if _, ok := f.liveSessions(h.name); !ok {
		t.Fatal("The initial listing is missing.")
	}
	f.note(h, fleetEvent{Type: EventSessionClosed, Session: "before"})
	f.note(h, fleetEvent{Type: EventSessionCreated, Session: "after"})
	f.mu.Lock()
	h.refreshTimer.Stop()
	h.refreshTimer = nil
	f.mu.Unlock()
	if _, ok := f.liveSessions(h.name); ok {
		t.Fatal("The old listing is still live during the rename.")
	}
	after, _ := f.gens(h.name)
	f.storeSessionsIfGen(h.name, name("after"), after)
	f.storeSessionsIfGen(h.name, name("before"), before)
	if rows, ok := f.liveSessions(h.name); !ok || len(rows) != 1 || rows[0].Name != "after" {
		t.Fatalf("A delayed reply replaced the new name. Got %v", rows)
	}
	f.mu.Lock()
	h.sessionsAt = time.Now().Add(-2 * time.Second)
	f.mu.Unlock()
	if _, ok := f.liveSessions(h.name); ok {
		t.Fatal("The old listing survived a missed rename for two seconds.")
	}
}
