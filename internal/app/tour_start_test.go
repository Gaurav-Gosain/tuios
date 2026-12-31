package app

import (
	"testing"
	"time"
)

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
