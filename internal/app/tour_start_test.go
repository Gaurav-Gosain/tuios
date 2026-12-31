package app

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func tourPress(m *OS, k tea.KeyPressMsg) bool {
	_, taken := m.TourInput(k)
	return taken
}

// TestTourWaitsForTheWelcomeQuestion holds the tour back while the first start
// asks how the person wants to work. The card lay on the question, and the tour
// took the keys that answer it.
func TestTourWaitsForTheWelcomeQuestion(t *testing.T) {
	m := tourOS(t)
	m.Windows, m.FocusedWindow = nil, -1
	m.welcomeAsk = true
	m.StartTour("start")
	m.syncTour()
	if m.tourShows() || tourPress(m, tea.KeyPressMsg{Code: '1', Text: "1"}) {
		t.Fatal("the tour is over the question, or it took the answer")
	}
	m.welcomeAsk = false
	m.syncTour()
	if !m.tourShows() || !tourPress(m, tea.KeyPressMsg{Code: tea.KeyEnter}) {
		t.Fatal("the tour did not come back after the answer")
	}
}

// TestTourOfferWaitsForItsTurn makes the offer after the other messages, in a
// length that fits, and starts the tour from it. The offer went up under the
// message about the welcome choice, and nobody saw it.
func TestTourOfferWaitsForItsTurn(t *testing.T) {
	for _, c := range []struct {
		width  int
		simple bool
		want   string
	}{
		{120, false, "New to tuios? Press Ctrl+p and type tour."},
		{80, false, "New? Press Ctrl+p, type tour."},
		{80, true, "New? Click for a tour."},
	} {
		m := tourOS(t)
		m.Width, m.Settings.Simple = c.width, c.simple
		m.Settings.NotificationDuration = time.Second
		m.ShowNotification("Simple controls are on.", "success", time.Minute)
		m.tourOffer = "start"
		m.offerTour()
		if len(m.Notifications) != 1 || m.tourOffer == "" {
			t.Fatal("the offer did not wait for the message before it")
		}
		m.Notifications = nil
		m.offerTour()
		if len(m.Notifications) != 1 || m.Notifications[0].Message != c.want {
			t.Fatalf("at %d columns the offer is %+v, want %q", c.width, m.Notifications, c.want)
		}
		if !m.JumpToNotification() || !m.tour.on || len(m.Notifications) != 0 {
			t.Error("the offer did not start the tour, or it stays while the tour runs")
		}
	}
}
