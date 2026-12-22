package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func portOfferOS(t *testing.T, mode string) (*OS, string) {
	t.Helper()
	win := newTestWindow(t, "far-pane-0001", 60, 10)
	win.Host = "far"
	m := newTestOS(win)
	m.UserConfig = config.DefaultConfig()
	m.UserConfig.Appearance.PortDetect = mode
	return m, win.ID
}

func seePort(m *OS, window string, port int, open bool) bool {
	return m.notePortSeen(session.PortSeenPayload{Window: window, Port: port, Addr: "0.0.0.0", Open: open}) != nil
}

// TestAutomaticForwardsOfAHostAreLimited: with port_detect = "forward" a
// machine that reports many open ports gets a limited number of local
// listeners. A port that closes makes room for the next one.
func TestAutomaticForwardsOfAHostAreLimited(t *testing.T) {
	m, w := portOfferOS(t, config.PortDetectForward)
	n := 0
	for p := range 100 {
		if seePort(m, w, 21000+p, true) {
			n++
		}
	}
	if n != portAutoMax {
		t.Errorf("100 open ports on one machine start %d forwards, want %d", n, portAutoMax)
	}
	seePort(m, w, 21000, false)
	if !seePort(m, w, 21200, true) {
		t.Error("a closed port did not make room for another forward")
	}
	if seePort(m, w, 21201, true) {
		t.Error("the limit is gone after one port closed")
	}
}

// TestPortOffersOfAHostAreLimited: a machine that opens many ports gets a
// limited number of messages in a minute, and one message that says so.
func TestPortOffersOfAHostAreLimited(t *testing.T) {
	m, w := portOfferOS(t, config.PortDetectOffer)
	for p := range 100 {
		seePort(m, w, 21000+p, true)
	}
	offers := 0
	for _, n := range m.Notifications {
		if isPortAsk(n.Target) {
			offers++
		}
	}
	if offers != portNoticeMax || len(m.Notifications) != portNoticeMax+1 {
		t.Errorf("100 open ports give %d offers and %d messages in all, want %d and %d", offers, len(m.Notifications), portNoticeMax, portNoticeMax+1)
	}
	c := m.portWatch.notices["far"]
	c.from = c.from.Add(-portNoticeSpan)
	m.Notifications = nil
	seePort(m, w, 22000, true)
	if len(m.Notifications) != 1 {
		t.Errorf("a port that opens a minute later gives %d messages, want 1", len(m.Notifications))
	}
}
