package motion

import (
	"math"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

const ms = time.Millisecond

func rk4(x, v, k, c, t float64) (float64, float64) {
	const h = 1e-5
	f := func(x, v float64) (float64, float64) { return v, -k*x - c*v }
	for n := int(math.Round(t / h)); n > 0; n-- {
		a1, b1 := f(x, v)
		a2, b2 := f(x+h/2*a1, v+h/2*b1)
		a3, b3 := f(x+h/2*a2, v+h/2*b2)
		a4, b4 := f(x+h*a3, v+h*b3)
		x += h / 6 * (a1 + 2*a2 + 2*a3 + a4)
		v += h / 6 * (b1 + 2*b2 + 2*b3 + b4)
	}
	return x, v
}

func TestSpringRegimes(t *testing.T) {
	for _, tc := range []struct {
		name string
		k, c float64
	}{
		{"under", 380, 12},
		{"critical", 400, 40},
		{"over", 100, 60},
		{"snappy", Snappy.Stiffness, Snappy.Damping},
	} {
		for _, dt := range []float64{0.004, 0.05, 0.3} {
			x, v := advance(1, -2, tc.k, tc.c, dt)
			rx, rv := rk4(1, -2, tc.k, tc.c, dt)
			if math.Abs(x-rx) > 1e-6 || math.Abs(v-rv) > 1e-5 {
				t.Errorf("%s dt %.3f: closed form (%.7f, %.7f), numeric (%.7f, %.7f)", tc.name, dt, x, v, rx, rv)
			}
		}
	}
}

func TestSpringShape(t *testing.T) {
	peak := func(k, c float64) float64 {
		s := Spring{Pos: 0, Target: 1, Stiffness: k, Damping: c}
		hi := 0.0
		for range 200 {
			s.Step(5 * ms)
			hi = max(hi, s.Pos)
		}
		return hi
	}
	if p := peak(380, 12); p <= 1.01 {
		t.Errorf("an underdamped spring peaked at %.3f, want an overshoot", p)
	}
	for _, c := range []float64{39, 40, 41, 80} {
		if p := peak(400, c); p > 1+1e-9 {
			t.Errorf("damping %.0f: peaked at %.6f past the target", c, p)
		}
	}
}

// A long step and many short ones land on the same state: progress follows
// the wall clock, not the frame count.
func TestSpringStepSplit(t *testing.T) {
	a := Spring{Pos: 0, Target: 10, Stiffness: 380, Damping: 20}
	b := a
	a.Step(100 * ms)
	for range 10 {
		b.Step(10 * ms)
	}
	if math.Abs(a.Pos-b.Pos) > 1e-9 || math.Abs(a.Vel-b.Vel) > 1e-8 {
		t.Errorf("one step (%.9f, %.9f), ten steps (%.9f, %.9f)", a.Pos, a.Vel, b.Pos, b.Vel)
	}
}

func TestSpringRetargetKeepsVelocity(t *testing.T) {
	s := NewSpring(Snappy, 0)
	s.Target = 10
	s.Step(30 * ms)
	v := s.Vel
	s.Target = -5
	if s.Vel != v {
		t.Fatal("retarget changed the velocity")
	}
	s.Step(time.Nanosecond)
	if math.Abs(s.Vel-v) > 0.05*math.Abs(v) {
		t.Errorf("velocity jumped from %.3f to %.3f on retarget", v, s.Vel)
	}
}

func TestSpringSettles(t *testing.T) {
	for _, p := range []Spring{Snappy, Soft} {
		s := NewSpring(p, 0)
		s.Target = 1
		if _, ok := s.Next(t0); !ok {
			t.Fatal("a moving spring asked for no frame")
		}
		now := t0
		s.Update(now)
		for i := 0; !s.Settled(); i++ {
			if i > 120 {
				t.Fatalf("spring %+v not settled after 2 s", p)
			}
			now = now.Add(FrameFocused)
			s.Update(now)
		}
		if s.Pos != 1 || s.Vel != 0 {
			t.Errorf("settled at (%v, %v), want snapped to the target", s.Pos, s.Vel)
		}
		if _, ok := s.Next(now); ok {
			t.Error("a settled spring asks for frames")
		}
	}
}

func TestTween(t *testing.T) {
	tw := Tween{From: 10, To: 20, Start: t0.Add(50 * ms), Dur: 100 * ms, Ease: Linear}
	if v := tw.At(t0); v != 10 {
		t.Errorf("before start = %v", v)
	}
	if v := tw.At(t0.Add(100 * ms)); math.Abs(v-15) > 1e-9 {
		t.Errorf("half way = %v", v)
	}
	if v := tw.At(t0.Add(time.Second)); v != 20 || !tw.Done(t0.Add(150*ms)) {
		t.Errorf("end = %v", v)
	}
	if at, ok := tw.Next(t0); !ok || !at.Equal(tw.Start) {
		t.Errorf("Next while delayed = %v %v, want the start", at, ok)
	}
	if _, ok := tw.Next(t0.Add(200 * ms)); ok {
		t.Error("a done tween asks for frames")
	}
	for _, e := range []Ease{Linear, OutCubic, InOutCubic, OutQuart} {
		if e.At(0) != 0 || e.At(1) != 1 || e.At(-1) != 0 || e.At(2) != 1 {
			t.Errorf("ease %d does not run 0 to 1", e)
		}
		prev := 0.0
		for i := 1; i <= 100; i++ {
			v := e.At(float64(i) / 100)
			if v < prev {
				t.Errorf("ease %d goes back at %d%%", e, i)
			}
			prev = v
		}
	}
}

func TestPresence(t *testing.T) {
	p := Presence{Dur: 100 * ms, ExitDur: 100 * ms}
	if p.Visible(t0.Add(-ms)) {
		t.Fatal("a new presence is visible")
	}
	p.Show(t0)
	if v := p.Value(t0); v != 0 {
		t.Errorf("value at show = %v", v)
	}
	if v := p.Value(t0.Add(50 * ms)); math.Abs(v-0.5) > 1e-9 {
		t.Errorf("value half way in = %v", v)
	}
	p.Hide(t0.Add(51 * ms))
	if v := p.Value(t0.Add(51 * ms)); math.Abs(v-0.51) > 1e-9 {
		t.Errorf("hide half way jumped to %v", v)
	}
	if !p.Visible(t0.Add(76*ms)) || p.Shown(t0.Add(76*ms)) {
		t.Error("a leaving presence must be visible and not shown")
	}
	if v := p.Value(t0.Add(76 * ms)); math.Abs(v-0.26) > 1e-9 {
		t.Errorf("exit runs from where it was: %v, want 0.26", v)
	}
	if p.Visible(t0.Add(102 * ms)) {
		t.Error("visible after the exit ended")
	}
	if _, ok := p.Next(t0.Add(102 * ms)); ok {
		t.Error("a hidden presence asks for frames")
	}
}

// TestPresenceStaleClock hides with the clock of a frame already drawn, as
// an idle app does when it passes its last frame time to Close. The exit
// starts at the next frame, so it is drawn in full.
func TestPresenceStaleClock(t *testing.T) {
	p := Presence{Dur: 100 * ms, ExitDur: 100 * ms}
	p.Show(t0)
	if p.Value(t0.Add(time.Second)) != 1 {
		t.Fatal("not shown after the enter")
	}
	p.Hide(t0.Add(time.Second))
	late := t0.Add(6 * time.Second)
	if at, ok := p.Next(late); !ok || !at.Equal(late) {
		t.Fatalf("a pending exit wakes at %v %v, want now", at, ok)
	}
	if v := p.Value(late); v != 1 {
		t.Errorf("exit at its first frame = %v, want 1", v)
	}
	if v := p.Value(late.Add(50 * ms)); math.Abs(v-0.5) > 1e-9 {
		t.Errorf("exit half way = %v, want 0.5", v)
	}
	if p.Visible(late.Add(100 * ms)) {
		t.Error("visible after the exit")
	}
}

func TestPresenceShowFor(t *testing.T) {
	p := Presence{Dur: 100 * ms, ExitDur: 100 * ms}
	p.ShowFor(t0, time.Second)
	if at, ok := p.Next(t0.Add(500 * ms)); !ok || !at.Equal(t0.Add(time.Second)) {
		t.Errorf("idle toast wakes at %v %v, want its hide time only", at, ok)
	}
	if !p.Shown(t0.Add(999 * ms)) {
		t.Error("hidden before its time")
	}
	if v := p.Value(t0.Add(1050 * ms)); math.Abs(v-0.5) > 1e-9 {
		t.Errorf("exit half way = %v", v)
	}
	if p.Visible(t0.Add(1100 * ms)) {
		t.Error("visible after the timed exit")
	}
	q := Presence{}
	q.Show(t0)
	if q.Value(t0) != 1 {
		t.Error("a presence with no duration does not show at once")
	}
}

// TestPresenceExit checks the defaults: the exit takes two thirds of the
// enter, speeds up toward its end instead of trailing off, and a turn half
// way starts from the value on screen.
func TestPresenceExit(t *testing.T) {
	p := NewPresence(300 * ms)
	p.Show(t0)
	p.Hide(t0.Add(time.Second))
	if end := p.Settles(t0.Add(time.Second)); !end.Equal(t0.Add(1200 * ms)) {
		t.Errorf("exit ends at %v, want 200ms after the hide", end.Sub(t0))
	}
	prev, step := 1.0, 0.0
	for at := 1000 * ms; at <= 1200*ms; at += 10 * ms {
		v := p.Value(t0.Add(at))
		if d := prev - v; d < step-1e-9 {
			t.Fatalf("exit slows down at %v: step %v after %v", at, d, step)
		} else {
			step = d
		}
		prev = v
	}
	if p.Visible(t0.Add(1200 * ms)) {
		t.Error("visible after the exit")
	}

	q := NewPresence(300 * ms)
	q.Show(t0)
	for _, at := range []time.Duration{30 * ms, 90 * ms, 150 * ms, 240 * ms} {
		r := q
		before := r.Value(t0.Add(at))
		r.Hide(t0.Add(at))
		if after := r.Value(t0.Add(at)); math.Abs(after-before) > 1e-9 {
			t.Errorf("hide at %v jumps from %v to %v", at, before, after)
		}
		r.Show(t0.Add(at + 20*ms))
		mid := r.Value(t0.Add(at + 20*ms))
		if mid > before || mid < 0 {
			t.Errorf("show again at %v starts at %v, from %v", at+20*ms, mid, before)
		}
	}
}

func TestSequence(t *testing.T) {
	s := Sequence{Start: t0, Delay: 20 * ms, Stagger: 10 * ms, Dur: 100 * ms, N: 3}
	if v := s.At(2, t0.Add(40*ms)); v != 0 {
		t.Errorf("item 2 started early: %v", v)
	}
	if v := s.At(0, t0.Add(70*ms)); math.Abs(v-0.5) > 1e-9 {
		t.Errorf("item 0 half way = %v", v)
	}
	if !s.End().Equal(t0.Add(140*ms)) || s.Done(t0.Add(139*ms)) || !s.Done(t0.Add(140*ms)) {
		t.Errorf("end = %v", s.End())
	}
	if at, ok := s.Next(t0); !ok || !at.Equal(t0.Add(20*ms)) {
		t.Errorf("Next in the delay = %v %v", at, ok)
	}
}

func TestClock(t *testing.T) {
	var c Clock
	c.Begin(t0)
	if _, _, ok := c.End(); ok {
		t.Fatal("a draw with nothing moving asked for a frame")
	}
	c.Begin(t0)
	c.Wake(t0.Add(time.Second))
	c.Wake(t0)
	c.Wake(t0.Add(500 * ms))
	at, gen, ok := c.End()
	if !ok || !at.Equal(t0.Add(FrameFocused)) {
		t.Errorf("next frame %v %v, want one frame after now", at, ok)
	}
	if !c.Current(gen) {
		t.Error("the newest generation is stale")
	}
	c.Unfocused = true
	c.Begin(t0)
	c.Want(t0, true)
	at2, gen2, _ := c.End()
	if !at2.Equal(t0.Add(FrameUnfocused)) {
		t.Errorf("unfocused frame at %v", at2)
	}
	if c.Current(gen) || !c.Current(gen2) {
		t.Error("an old tick is still current")
	}
}

// A screen where everything has settled schedules nothing.
func TestIdleSchedulesNothing(t *testing.T) {
	s := NewSpring(Soft, 3)
	p := Presence{Dur: Fast}
	p.Show(t0)
	tw := Tween{Start: t0, Dur: Base}
	var c Clock
	c.Begin(t0.Add(time.Second))
	c.Want(s.Next(c.Now()))
	c.Want(p.Next(c.Now()))
	c.Want(tw.Next(c.Now()))
	if _, _, ok := c.End(); ok {
		t.Error("an idle screen asked for a frame")
	}
}

func TestLevel(t *testing.T) {
	if f := Full.Mover(0.3); f != (Frame{0.3, 0.3}) {
		t.Errorf("full = %+v", f)
	}
	if f := Basic.Mover(0.3); f != (Frame{1, 0.3}) {
		t.Errorf("basic = %+v, want a fade at the end position", f)
	}
	if f := Off.Mover(0.3); f != (Frame{1, 1}) {
		t.Errorf("off = %+v", f)
	}
	if Off.Dur(Base) != 0 || Basic.Dur(Base) != Base || Basic.Fade(0.4) != 0.4 || Off.Fade(0) != 1 {
		t.Error("durations or fades are wrong")
	}
	if Full.Mover(math.NaN()).Pos != 0 {
		t.Error("NaN progress leaks through")
	}
}
