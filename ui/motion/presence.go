package motion

import "time"

// Presence is a 0 to 1 value for a thing that comes and goes: a toast, a
// dialog, a tooltip. It stays visible until its exit motion ends, so the host
// keeps drawing it while it leaves. Showing or hiding half way through turns
// it around from where it is.
type Presence struct {
	// Dur is the time of a full enter or exit. Zero shows and hides at once.
	Dur  time.Duration
	Ease Ease

	from, to float64
	start    time.Time
	hideAt   time.Time
	seen     time.Time
	pending  bool
}

// Show starts the enter motion at now.
func (p *Presence) Show(now time.Time) {
	p.hideAt = time.Time{}
	p.retarget(now, 1, true)
}

// ShowFor shows the thing at now and hides it after d.
func (p *Presence) ShowFor(now time.Time, d time.Duration) {
	p.Show(now)
	p.hideAt = now.Add(d)
}

// Hide starts the exit motion at now.
func (p *Presence) Hide(now time.Time) {
	p.hideAt = time.Time{}
	p.retarget(now, 0, true)
}

func (p *Presence) retarget(now time.Time, to float64, anchor bool) {
	if p.to == to && !p.start.IsZero() {
		return
	}
	cur := p.raw(now)
	p.from, p.to, p.start = cur, to, now
	p.pending = anchor && !p.seen.IsZero() && !now.After(p.seen)
}

func (p *Presence) settle(now time.Time) {
	if p.pending && now.After(p.start) {
		p.start, p.pending = now, false
	}
	if !p.hideAt.IsZero() && !now.Before(p.hideAt) {
		at := p.hideAt
		p.hideAt = time.Time{}
		p.retarget(at, 0, false)
	}
	if now.After(p.seen) {
		p.seen = now
	}
}

func (p *Presence) raw(now time.Time) float64 {
	if p.start.IsZero() {
		return p.to
	}
	if p.pending {
		return p.from
	}
	span := p.to - p.from
	if span == 0 {
		return p.to
	}
	full := float64(p.Dur) * abs(span)
	if full <= 0 {
		return p.to
	}
	k := float64(now.Sub(p.start)) / full
	if k >= 1 {
		return p.to
	}
	return p.from + span*max(k, 0)
}

// Drawn records that a frame drew the thing at now, for a presence made
// between frames. A motion asked to start at or before now then starts at
// the next frame that reads it.
func (p *Presence) Drawn(now time.Time) {
	if now.After(p.seen) {
		p.seen = now
	}
}

// Settles is when the current motion reaches its end: the time Value
// stops changing. It is the zero time before the first Show or Hide.
func (p *Presence) Settles(now time.Time) time.Time {
	p.settle(now)
	if p.start.IsZero() {
		return time.Time{}
	}
	if p.pending {
		return now.Add(time.Duration(float64(p.Dur) * abs(p.to-p.from)))
	}
	return p.start.Add(time.Duration(float64(p.Dur) * abs(p.to-p.from)))
}

// Value is the eased presence at now: 0 hidden, 1 fully shown.
func (p *Presence) Value(now time.Time) float64 {
	p.settle(now)
	r := p.raw(now)
	if p.to >= p.from {
		return p.Ease.At(r)
	}
	return 1 - p.Ease.At(1-r)
}

// Visible reports whether the thing must be drawn at now: shown, entering or
// leaving.
func (p *Presence) Visible(now time.Time) bool {
	p.settle(now)
	return p.to > 0 || p.raw(now) > 0
}

// Shown reports whether the thing is shown or entering, as opposed to
// leaving or gone.
func (p *Presence) Shown(now time.Time) bool {
	p.settle(now)
	return p.to > 0
}

// Next is when the presence needs its next frame: now while it moves, the
// hide time while a timed one waits.
func (p *Presence) Next(now time.Time) (time.Time, bool) {
	p.settle(now)
	if r := p.raw(now); r != p.to || p.pending {
		return now, true
	}
	if !p.hideAt.IsZero() {
		return p.hideAt, true
	}
	return time.Time{}, false
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}
