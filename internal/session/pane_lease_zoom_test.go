package session

import (
	"testing"
)

// TestYieldViewerLeavesAZoomedPane: a viewer that yields gives way to a person
// at the desktop. Zoom must not give it the pane, neither alone nor beside a
// viewer that follows.
func TestYieldViewerLeavesAZoomedPane(t *testing.T) {
	phone := paneLease{width: 44, height: 20, fit: true, yield: true, owner: "phone"}
	wide := paneLease{width: 120, height: 25, fit: true, yield: true, owner: "wide"}
	follow := paneLease{width: 48, height: 50, fit: true, owner: "follow"}
	for _, c := range []struct {
		name     string
		detached bool
		leases   map[string]paneLease
		w, h     int
	}{
		{"an idle phone", false, map[string]paneLease{"a": phone}, 147, 38},
		{"a follower beside an idle phone", false, map[string]paneLease{"a": wide, "b": follow}, 48, 50},
		{"a phone with no desktop", true, map[string]paneLease{"a": phone}, 44, 20},
	} {
		p := &PTY{zoomed: true, leases: c.leases}
		p.noClients.Store(c.detached)
		if w, h := p.leasedSizeLocked(147, 38); w != c.w || h != c.h {
			t.Errorf("%s: the zoomed pane is %dx%d, want %dx%d", c.name, w, h, c.w, c.h)
		}
	}
}
