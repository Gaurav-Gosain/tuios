package app

import (
	"image/color"
	"testing"
	"time"

	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// TestAThemeTransitionEndsAndLetsTheClockLapse. The transition is nothing but
// frames, so the ways it goes wrong are quiet ones: a transition that never
// ends keeps the motion clock at the frame rate on an idle screen for good,
// and one that ends without dropping the kept frame holds a screen of cells.
// Motion none must start nothing at all.
//
// The frames also have to keep to the clock's rate. A timer armed for a
// whole interval after each frame was handled ran slow by the handling time:
// at full screen the circle went out every 17.1 to 17.5 ms, and a 60 Hz
// recording showed held frames.
//
// Negative controls: making the transition's step report no frame fails the
// "still runs" check, and dropping t.old = nil from end fails the "kept
// frame" check. Counting the next frame from now instead of from the last
// due, in nextDue, fails the grid checks. Dropping its quarter interval bound
// fails the stall check.
func TestAThemeTransitionEndsAndLetsTheClockLapse(t *testing.T) {
	prev := theme.CurrentThemeID()
	t.Cleanup(func() { _ = theme.Initialize(prev) })

	m := sidebarTestOS(t, 80, 24, "left")
	m.Settings.Motion = config.MotionFull
	m.Settings.ThemeTransition = config.ThemeTransitionCircle
	_ = theme.Initialize("catppuccin_latte")
	m.motionCmd()
	m.composeView()
	idle := motionEvery(m)

	m.applyTheme("tokyonight")
	m.motionCmd()
	if got := motionEvery(m); got != m.themeTransitionFrame() {
		t.Fatalf("a theme change asks the motion clock for a frame every %v, want %v", got, m.themeTransitionFrame())
	}
	m.composeView()
	if m.themeFx.old == nil || m.themeFx.pending {
		t.Fatal("the first frame after the change did not keep the old one")
	}

	m.renderSkipped = true
	dueNow(m)
	m.handleMotionFrame(motionFrameMsg{gen: m.motion.gen})
	if m.renderSkipped {
		t.Error("a motion frame during the transition was skipped")
	}

	frame := m.themeTransitionFrame()
	late := time.Now().Add(-frame / 2)
	i := effectIndex("theme transition")
	m.motion.due[i] = late
	m.handleMotionFrame(motionFrameMsg{gen: m.motion.gen})
	if want := late.Add(frame); !m.motion.due[i].Equal(want) {
		t.Errorf("a frame handled %v late put the next one at %v past the last, want %v",
			frame/2, m.motion.due[i].Sub(late), frame)
	}
	start := time.Now()
	at := start.Add(frame)
	n := 0
	for at.Before(start.Add(time.Second)) {
		n++
		at = nextDue(at, at.Add(4*time.Millisecond), frame)
	}
	if rate := int(time.Second / frame); n < rate-1 {
		t.Errorf("frames handled 4 ms late came %d times a second, want %d", n, rate)
	}
	stalled := at.Add(time.Second)
	for k := range 3 {
		next := nextDue(at, stalled, frame)
		if wait := next.Sub(stalled); wait != frame {
			t.Fatalf("frame %d after a one second stall waits %v, want %v", k, wait, frame)
		}
		at, stalled = next, next
	}
	m.themeFx.start = time.Now().Add(-time.Hour)
	m.renderSkipped = true
	dueNow(m)
	m.handleMotionFrame(motionFrameMsg{gen: m.motion.gen})
	if m.renderSkipped {
		t.Error("the frame that ends the transition was skipped, so the old theme stays on the screen")
	}
	if got := motionEvery(m); got != idle {
		t.Errorf("the motion clock runs every %v after the transition, want %v as before it", got, idle)
	}
	if m.themeFx.old != nil {
		t.Error("the kept frame outlived the transition")
	}

	m.Settings.Motion = config.MotionNone
	m.applyTheme("catppuccin_latte")
	m.motionCmd()
	if m.themeFx.running() {
		t.Error("motion none started a theme transition")
	}
}

// TestASoftThemeCircleFinishesEveryStep. The soft edge is drawn only at
// truecolor, which the suite's other tests never run at, and its loop skips
// the inner circle by jumping over it. A row the inner circle does not reach
// once made that jump land on itself, so the first frame of a truecolor circle
// looped for good and froze the client.
//
// Negative control: making the skip test "x == ilo" with ilo = ihi set to the
// middle of the row, as it was, hangs at the third step.
func TestASoftThemeCircleFinishesEveryStep(t *testing.T) {
	m := sidebarTestOS(t, 80, 24, "left")
	m.themeFx.style, m.themeFx.soft = config.ThemeTransitionCircle, true
	m.themeFx.old = newTestCanvas(80, 24)
	canvas := newTestCanvas(80, 24)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 101 {
			m.themeCircle(canvas, float64(i)/100)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a soft theme circle did not finish its frame")
	}
}

func TestThemeBlendStyleMatchesReference(t *testing.T) {
	refMix := func(a, b color.Color, level uint8) color.Color {
		if level == 0 {
			return a
		}
		if level >= themeMixLevels {
			return b
		}
		if isNilColor(a) || isNilColor(b) {
			if level < themeMixLevels/2 {
				return a
			}
			return b
		}
		pa, pb := packColor8(a), packColor8(b)
		if pa == pb {
			return b
		}
		c := chromekit.MixColors(a, b, float64(level)/themeMixLevels)
		if pc := packColor8(c); pc == pb {
			return b
		} else if pc == pa {
			return a
		}
		return c
	}

	colors := []kcell.Color{
		kcell.Default,
		kcell.ANSI(1),
		kcell.ANSI(12),
		kcell.Index(196),
		kcell.Index(236),
		kcell.RGB(30, 30, 46),
		kcell.RGB(205, 214, 244),
		kcell.RGB(128, 0, 0),
	}
	tab := kcell.NewTable()
	var ids []uint16
	for _, fg := range colors {
		for _, bg := range colors {
			ids = append(ids, tab.Style(kcell.Style{Fg: fg, Bg: bg}))
		}
	}
	m := &OS{}
	for _, os := range ids[:16] {
		for _, ns := range ids[:16] {
			o, n := tab.StyleOf(os), tab.StyleOf(ns)
			for _, l := range []uint8{0, 1, 7, 15, 16, 24, 31, themeMixLevels} {
				got := tab.StyleOf(m.themeBlendStyle(tab, os, ns, l))
				ink := uint8(min(max(int(l)*5-themeMixLevels*2, 0), themeMixLevels))
				want := n
				if l < themeMixLevels/2 {
					want = o
				}
				want.Fg = cellconv.Color(refMix(cellconv.ToColor(o.Fg), cellconv.ToColor(n.Fg), ink))
				want.Bg = cellconv.Color(refMix(cellconv.ToColor(o.Bg), cellconv.ToColor(n.Bg), l))
				if got != want {
					t.Fatalf("os=%+v ns=%+v l=%d: got %+v, want %+v", o, n, l, got, want)
				}
			}
		}
	}
}
