package behavior

import "time"

// DoubleClick is the default most time between the presses of one double
// or triple click.
const DoubleClick = 400 * time.Millisecond

// Clicks counts presses into clicks: a press near the last one, inside the
// window, is its second or third click, and a fourth starts again at one.
// Near is the same row and at most one column off, so a hand that shakes
// by one cell still makes a double click.
//
// Every part of the kit, ui/tea and tuios itself count clicks with it, so a
// double click means the same thing everywhere. The zero value has seen no
// press.
type Clicks struct {
	// At is the time of the last press, X and Y its cell, and N the count it
	// made: 1, 2 or 3. N is 0 before the first press.
	At   time.Time
	X, Y int
	N    int
}

// Press counts a press at x, y at now and returns its count: 1, 2 or 3.
// window is the most time between two presses of one click. Zero or less
// is DoubleClick.
func (c *Clicks) Press(x, y int, now time.Time, window time.Duration) int {
	if window <= 0 {
		window = DoubleClick
	}
	near := c.N > 0 && y == c.Y && x-c.X <= 1 && c.X-x <= 1
	if near && c.N < 3 && now.Sub(c.At) <= window {
		c.N++
	} else {
		c.N = 1
	}
	c.At, c.X, c.Y = now, x, y
	return c.N
}

// Reset forgets the last press, so the next one is a single click.
func (c *Clicks) Reset() { *c = Clicks{} }

// Drag is a held press that may move: where it went down, whether the button
// is still down, and whether the pointer left the cell it went down on.
// It holds no time and starts no timer: a part acts on the motion events it
// gets, and a pointer held still past an edge waits for the next one.
type Drag struct {
	// Held says the button is down after a press the part took.
	Held bool
	// Moved says the pointer left the cell of the press while held.
	Moved bool
	// X and Y are the cell of the press.
	X, Y int
}

// Press starts a drag at x, y.
func (d *Drag) Press(x, y int) { *d = Drag{Held: true, X: x, Y: y} }

// Move follows the pointer to x, y. It reports whether the drag is held and
// the pointer is off the cell of the press or was off it before, so a part
// skips the motion events of a plain click.
func (d *Drag) Move(x, y int) bool {
	if !d.Held {
		return false
	}
	if !d.Moved && x == d.X && y == d.Y {
		return false
	}
	d.Moved = true
	return true
}

// Release ends the drag. It reports whether one was held.
func (d *Drag) Release() bool {
	held := d.Held
	d.Held = false
	return held
}

// Edge says where v lies against the span [lo, hi): -1 before it, 1 at or
// past its end, 0 inside. A drag past the top or the left edge of a view
// scrolls it one step back for each motion event, and past the bottom or
// the right one step on.
func Edge(v, lo, hi int) int {
	switch {
	case v < lo:
		return -1
	case v >= hi:
		return 1
	}
	return 0
}
