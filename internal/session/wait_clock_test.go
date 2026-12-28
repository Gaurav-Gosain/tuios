package session

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type clockStep struct {
	at time.Time
	by time.Duration
}

type clockWait struct {
	timer *time.Timer
	due   time.Time
}

type stepClock struct {
	mu    sync.Mutex
	steps []clockStep
	waits []*clockWait
}

func newStepClock(d *Daemon, sessions ...*Session) *stepClock {
	c := &stepClock{}
	c.use(d, sessions...)
	return c
}

func (c *stepClock) use(d *Daemon, sessions ...*Session) {
	d.clock = &waitClock{since: c.since, after: c.after}
	d.childWaits.clock = d.clock
	for _, s := range sessions {
		s.idle.clock = d.clock
	}
}

func (c *stepClock) since(at time.Time) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	age := time.Since(at)
	for _, s := range c.steps {
		if s.at.After(at) {
			age += s.by
		}
	}
	return age
}

func (c *stepClock) after(wait time.Duration, f func()) *time.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	w := &clockWait{timer: time.AfterFunc(wait, f), due: time.Now().Add(wait)}
	c.waits = append(c.waits, w)
	return w.timer
}

func (c *stepClock) step(by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	c.steps = append(c.steps, clockStep{at: now, by: by})
	kept := c.waits[:0]
	for _, w := range c.waits {
		if !w.timer.Stop() {
			continue
		}
		w.due = w.due.Add(-by)
		w.timer.Reset(max(w.due.Sub(now), 0))
		kept = append(kept, w)
	}
	c.waits = kept
}

// TestStepClockKeepsEveryWait holds the clock of the tests to the waits it
// steps over. A stepClock is the real clock, and a test that waits for seconds
// to pass steps over them. An age that began before a step grows by it, and a
// timer that runs at a step fires that much sooner. What starts after a step
// takes its full time. Nothing fires early, and a stopped timer stays stopped.
func TestStepClockKeepsEveryWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c stepClock
		began := time.Now()
		fired := make(map[string]time.Duration)
		var mu sync.Mutex
		note := func(name string) func() {
			return func() {
				mu.Lock()
				defer mu.Unlock()
				fired[name] = c.since(began)
			}
		}
		c.after(5*time.Second, note("early"))
		stopped := c.after(5*time.Second, note("stopped"))
		time.Sleep(time.Second)
		stopped.Stop()
		c.step(3 * time.Second)
		synctest.Wait()
		if len(fired) != 0 || c.since(began) != 4*time.Second {
			t.Fatalf("after %v: fired %v", c.since(began), fired)
		}
		c.after(5*time.Second, note("late"))
		if age := c.since(time.Now()); age != 0 {
			t.Errorf("what begins after a step is %v old", age)
		}
		c.step(time.Second)
		synctest.Wait()
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if len(fired) != 2 || fired["early"] != 5*time.Second || fired["late"] != 9*time.Second {
			t.Errorf("fired %v, want early at 5s and late at 9s", fired)
		}
	})
}

func TestSignInWaitsForTheFullInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var gate idleGate
		wait := func() time.Duration { return gate.signInWait("w", true, time.Now()) }
		if got := wait(); got != signInSettle {
			t.Fatalf("The first sign-in wait is %v. It must be %v.", got, signInSettle)
		}
		time.Sleep(signInSettle - time.Nanosecond)
		if got := wait(); got != time.Nanosecond {
			t.Fatalf("The sign-in wait has %v left. It must have 1 ns left.", got)
		}
		time.Sleep(time.Nanosecond)
		if got := wait(); got != 0 {
			t.Fatalf("The sign-in wait has %v left at the deadline.", got)
		}
	})
}

func TestAnUnreadPromptWaitsForTheFullInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var d Daemon
		w := WindowState{AgentStateAt: time.Now().UnixNano()}
		time.Sleep(childUnreadAfter - time.Nanosecond)
		if !d.promptUnsettled(w) {
			t.Fatal("The prompt settled before the deadline.")
		}
		time.Sleep(time.Nanosecond)
		if d.promptUnsettled(w) {
			t.Fatal("The prompt is still unsettled at the deadline.")
		}
	})
}
