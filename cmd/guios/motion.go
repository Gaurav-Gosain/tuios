package main

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
)

var easeOut = ui.CubicBezier(0.2, 0.9, 0.3, 1)

var (
	motionQuick  = ui.Animation{Duration: 120 * time.Millisecond, Ease: easeOut}
	motionBase   = ui.Animation{Duration: 160 * time.Millisecond, Ease: easeOut}
	motionLayout = ui.Animation{Duration: 200 * time.Millisecond, Ease: easeOut}
	motionOpen   = ui.Animation{Duration: 180 * time.Millisecond, Ease: easeOut}
	motionFocus  = ui.Animation{Duration: 160 * time.Millisecond, Ease: easeOut}
)

const riseBy = 6

var motionStill bool

func (a *App) stillWindow(c *ui.Context) bool {
	still := a.calm || a.set.ReduceMotion
	if still {
		c.DisableAnimations()
	}
	return still
}

var enterKeys = []ui.Keyframe{{At: 0, Value: 0}, {At: motionOpen.Duration, Value: 1, Ease: easeOut}}

func dialogMotion(backdrop, panel ui.Element, scrim ui.Color) {
	backdrop.Transition(ui.ElementTransition{Animation: &motionOpen, Exit: &ui.Motion{Opacity: 0, Y: riseBy}})
	k := float32(1)
	if !motionStill {
		k = panel.Keyframes("in", enterKeys)
	}
	backdrop.Background(scrim.Alpha(k)).Shadow(0, 0, 0, riseBy, scrim.Alpha(k))
	if k < 1 {
		panel.Cache().Opacity(k).Translate(0, riseBy*(1-k))
	}
}

func openMotion() ui.ElementTransition {
	return ui.ElementTransition{
		Animation: &motionOpen,
		Enter:     &ui.Motion{Y: riseBy, Opacity: 0},
		Exit:      &ui.Motion{Y: riseBy, Opacity: 0},
	}
}

func keepOverlay(c *ui.Context) { ui.Overlay(c, func() {}) }
