package main

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
)

var easeOut = ui.CubicBezier(0.2, 0.9, 0.3, 1)

var (
	motionQuick  = ui.Animation{Duration: 120 * time.Millisecond, Ease: easeOut}
	motionOut    = ui.Animation{Duration: 80 * time.Millisecond, Ease: easeOut}
	motionBase   = ui.Animation{Duration: 160 * time.Millisecond, Ease: easeOut}
	motionLayout = ui.Animation{Duration: 200 * time.Millisecond, Ease: easeOut}
)

var enterKeys = []ui.Keyframe{{At: 0, Value: 0}, {At: motionQuick.Duration, Value: 1, Ease: easeOut}}

var dialogInput func(ui.InputEvent)

func dialogMotion(backdrop, panel ui.Element, scrim ui.Color) {
	if dialogInput != nil {
		backdrop.ObserveInput(dialogInput)
	}
	backdrop.Transition(ui.ElementTransition{Animation: &motionQuick, Exit: &ui.Motion{Opacity: 0}})
	k := panel.Keyframes("in", enterKeys)
	backdrop.Background(scrim.Alpha(k))
	if k < 1 {
		panel.Cache().Opacity(k).Translate(0, -4*(1-k))
	}
}

func keepOverlay(c *ui.Context) { ui.Overlay(c, func() {}) }
