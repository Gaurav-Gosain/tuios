package appui

import (
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestHostChangedReadsTheHosts: news about a linked machine makes the phone read
// the machines only, and every list while its lists are old.
func TestHostChangedReadsTheHosts(t *testing.T) {
	m := NewMobileModel(nil, nil)
	ev := dc.Event{Type: dc.EventHostChanged, Host: "mac"}
	m.Apply(dc.Event{Type: dc.WatchUp})
	if got := m.Apply(ev); got != AllLists {
		t.Errorf("lists read with old lists: %b, want all", got)
	}
	m.mu.Lock()
	m.st.Read = m.st.Opened
	m.mu.Unlock()
	if got := m.Apply(ev); got != ListHosts {
		t.Errorf("lists read: %b, want the hosts", got)
	}
}
