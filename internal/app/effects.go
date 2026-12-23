package app

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type effect struct {
	name       string
	besidePane bool
	held       bool
	paintOnly  bool
}

const (
	effectWindowAnim = iota
	effectScreenSaver
	effectOverlayFade
	effectCopySweep
	effectShimmer
	effectSpotlight
	effectHints
	effectPaneLabels
	effectCelebration
	effectKeepAwake
	effectThemeTransition
	effectInspectOutline
	effectWorkspaceSlide
)

var effects = [...]effect{
	effectWindowAnim:      {name: "window animation"},
	effectScreenSaver:     {name: "screen saver", held: true},
	effectOverlayFade:     {name: "overlay fade", paintOnly: true},
	effectCopySweep:       {name: "copy sweep", besidePane: true},
	effectShimmer:         {name: "shimmer", besidePane: true, held: true},
	effectSpotlight:       {name: "spotlight", held: true},
	effectHints:           {name: "hints", held: true},
	effectPaneLabels:      {name: "pane labels", held: true},
	effectCelebration:     {name: "celebration"},
	effectKeepAwake:       {name: "keep awake"},
	effectThemeTransition: {name: "theme transition"},
	effectInspectOutline:  {name: "inspect outline"},
	effectWorkspaceSlide:  {name: "workspace slide"},
}

func (m *OS) effectLive(i int) bool {
	switch i {
	case effectWindowAnim:
		return len(m.Animations) > 0
	case effectScreenSaver:
		return m.screensaver.active
	case effectOverlayFade:
		return m.motion.fading > 0 || m.motion.exiting > 0
	case effectCopySweep:
		return m.copyFlash != nil
	case effectShimmer:
		return m.shimmerActive()
	case effectSpotlight:
		return m.spotlight.on
	case effectHints:
		return m.hints != nil
	case effectPaneLabels:
		return m.paneLabels != nil
	case effectCelebration:
		return m.celebration.active()
	case effectKeepAwake:
		return m.keepAwake.anim.active
	case effectThemeTransition:
		return m.themeFx.running()
	case effectInspectOutline:
		return m.inspectOutlineLive()
	case effectWorkspaceSlide:
		return m.wsSlide.running()
	}
	return false
}

func (m *OS) effectEvery(i int) (time.Duration, bool) {
	switch i {
	case effectScreenSaver:
		return m.saverFrameEvery(), true
	case effectOverlayFade:
		return m.fadeStep(), true
	case effectCopySweep:
		return config.OverlayFadeFrame, true
	case effectShimmer:
		return config.ShimmerFrame, true
	case effectCelebration:
		return m.celebrateEvery(), true
	case effectKeepAwake:
		return m.awakeAnimEvery(), true
	case effectThemeTransition:
		return m.themeTransitionFrame(), true
	case effectWorkspaceSlide:
		return m.slideFrameInterval(), true
	}
	return 0, false
}

func (m *OS) effectStep(i int, now time.Time) (bool, tea.Cmd) {
	switch i {
	case effectScreenSaver:
		return m.stepScreensaver(now)
	case effectOverlayFade:
		m.retireFades(now)
		m.retireExits(now)
		return true, nil
	case effectCopySweep:
		return m.markCopyFlashPane(), nil
	case effectShimmer:
		return !m.shimmerCovered(now), nil
	case effectCelebration:
		return m.stepCelebration(now)
	case effectKeepAwake:
		return m.stepAwakeAnim(now)
	case effectThemeTransition:
		return m.expireThemeTransition(now), nil
	case effectWorkspaceSlide:
		return m.expireWorkspaceSlide(now), nil
	}
	return false, nil
}

func (m *OS) effectDraw(i int, c *frameCanvas, now time.Time) {
	switch i {
	case effectSpotlight:
		if !m.screensaver.active {
			m.applySpotlight(c)
		}
	case effectCelebration:
		m.celebration.draw(c)
	case effectKeepAwake:
		m.keepAwake.anim.draw(m, c)
	case effectThemeTransition:
		m.applyThemeTransition(c, now)
	case effectInspectOutline:
		m.drawInspectOutline(c, now)
	}
}

func (m *OS) anyEffectLive() bool {
	for i := range effects {
		if !effects[i].besidePane && m.effectLive(i) {
			return true
		}
	}
	return false
}

func (m *OS) drawEffects(c *frameCanvas, now time.Time) {
	for i := range effects {
		if m.effectLive(i) {
			m.effectDraw(i, c, now)
		}
	}
}
