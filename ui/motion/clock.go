package motion

import "time"

// Frame intervals: 60 frames a second in a focused terminal, 20 in one
// without focus.
const (
	FrameFocused   = time.Second / 60
	FrameUnfocused = time.Second / 20
)

// Clock collects the next deadline of everything that moves during one
// draw, and tags it with a generation so the host can drop stale ticks.
//
// A draw calls Begin, then Wake for each moving value (or Want with the
// value's Next), then End. End reports the one time the host should wake,
// or nothing. In Bubble Tea that is one tea.Tick carrying the generation; a
// tick whose generation is not Current is ignored.
type Clock struct {
	// Unfocused lowers the frame rate to FrameUnfocused.
	Unfocused bool

	now  time.Time
	due  time.Time
	want bool
	gen  uint64
}

// Begin starts a draw at now.
func (c *Clock) Begin(now time.Time) {
	c.now, c.want, c.due = now, false, time.Time{}
}

// Now is the time Begin set. Every value drawn in one frame reads one time.
func (c *Clock) Now() time.Time { return c.now }

// Interval is the frame interval for the focus state.
func (c *Clock) Interval() time.Duration {
	if c.Unfocused {
		return FrameUnfocused
	}
	return FrameFocused
}

// Wake asks for a frame at at. The earliest request wins, and no request
// lands sooner than one frame after now.
func (c *Clock) Wake(at time.Time) {
	if floor := c.now.Add(c.Interval()); at.Before(floor) {
		at = floor
	}
	if !c.want || at.Before(c.due) {
		c.due, c.want = at, true
	}
}

// Want passes on a value's Next: c.Want(spring.Next(c.Now())).
func (c *Clock) Want(at time.Time, ok bool) {
	if ok {
		c.Wake(at)
	}
}

// End finishes a draw. It reports the time of the next frame and its
// generation, or ok false when nothing moves. Every End makes the
// generations before it stale.
func (c *Clock) End() (at time.Time, gen uint64, ok bool) {
	c.gen++
	if !c.want {
		return time.Time{}, c.gen, false
	}
	return c.due, c.gen, true
}

// Current reports whether a tick of generation gen is still wanted.
func (c *Clock) Current(gen uint64) bool { return gen == c.gen }
