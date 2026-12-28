package session

import "time"

type waitClock struct {
	now   func() time.Time
	since func(time.Time) time.Duration
	after func(time.Duration, func()) *time.Timer
}

func (c *waitClock) Now() time.Time {
	if c == nil || c.now == nil {
		return time.Now()
	}
	return c.now()
}

func (c *waitClock) Since(at time.Time) time.Duration {
	if c == nil || c.since == nil {
		return time.Since(at)
	}
	return c.since(at)
}

func (c *waitClock) AfterFunc(wait time.Duration, f func()) *time.Timer {
	if c == nil || c.after == nil {
		return time.AfterFunc(wait, f)
	}
	return c.after(wait, f)
}
