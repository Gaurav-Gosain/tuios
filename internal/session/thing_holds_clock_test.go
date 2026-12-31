package session

import (
	"testing"
	"time"
)

// TestAClockThatJumpsEndsNoHold: the wall clock of the machine goes one hour
// ahead, as after a sleep or a time sync, and one hour back. The holder keeps
// its hold, a caller waits on, and the numbers still rise.
//
// Negative control: with clock reading date, the jump ends the hold and the
// second caller gets it while the first still works.
func TestAClockThatJumpsEndsNoHold(t *testing.T) {
	d, sp := startTestDaemon(t)
	jump := func(by time.Duration) {
		d.holds.mu.Lock()
		defer d.holds.mu.Unlock()
		d.holds.things.ask = time.Millisecond
		d.holds.things.wall = func() time.Time { return time.Now().Add(by) }
	}
	jump(0)
	repo := "checkout:" + makeCheckout(t)
	one, two := thingCaller{t, sp, "pane-one"}, thingCaller{t, sp, "pane-two"}
	n := one.mustHold("request-01", repo)
	for _, by := range []time.Duration{time.Hour, -time.Hour} {
		jump(by)
		mustWaitThing(t, two.hold("request-02", true, repo), "pane-one", "the second caller after a jump of "+by.String())
		result(t, one.renew("request-01", n))
		if left := time.Until(time.Unix(0, d.thingRows()[0].ExpiresAt).Add(-by)); left < time.Minute || left > ThingTTL {
			t.Errorf("ASSERTION: after a jump of %s the hold ends in %s", by, left)
		}
	}
	result(t, one.release("request-01", n))
	if next := mustHave(t, two.hold("request-02", true, repo), "the second caller got no hold"); next <= n {
		t.Errorf("ASSERTION: the number went from %v to %v", n, next)
	}
}
