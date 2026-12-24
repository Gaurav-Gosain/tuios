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

// TestViewerInUseSizesThePane: with no desktop, the device that a person used
// last sizes the pane, also when another one shows it larger. When it leaves,
// the other one has the pane. A viewer that follows does not say that it is in
// use, so beside one the pane keeps the largest size.
func TestViewerInUseSizesThePane(t *testing.T) {
	phone := paneLease{width: 44, height: 20, fit: true, yield: true, owner: "phone"}
	tablet := paneLease{width: 107, height: 37, fit: true, yield: true, owner: "tablet"}
	follow := paneLease{width: 90, height: 50, fit: true}
	both := map[string]paneLease{"a": phone, "b": tablet}
	for _, c := range []struct {
		name, used string
		leases     map[string]paneLease
		w, h       int
	}{
		{"nobody touched one", "", both, 107, 37},
		{"the phone in use", "phone", both, 44, 20},
		{"the tablet in use", "tablet", both, 107, 37},
		{"the phone left", "phone", map[string]paneLease{"b": tablet}, 107, 37},
		{"a follower beside the phone", "phone", map[string]paneLease{"a": phone, "c": follow}, 90, 50},
	} {
		for _, zoomed := range []bool{false, true} {
			p := &PTY{zoomed: zoomed, leases: c.leases, leadOwner: c.used}
			p.noClients.Store(true)
			if w, h := p.leasedSizeLocked(147, 38); w != c.w || h != c.h {
				t.Errorf("%s, zoomed %v: the pane is %dx%d, want %dx%d", c.name, zoomed, w, h, c.w, c.h)
			}
		}
	}
}
