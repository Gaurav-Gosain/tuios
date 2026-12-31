package app

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type effect struct {
	name       string
	live       func(m *OS) bool
	draw       func(m *OS, c *frameCanvas, now time.Time)
	every      func(m *OS) time.Duration
	step       func(m *OS, now time.Time) (redraw bool, cmd tea.Cmd)
	besidePane bool
	held       bool
	paintOnly  bool
}

var effects = [...]effect{
	{name: "window animation", live: func(m *OS) bool { return len(m.Animations) > 0 }},
	{
		name: "screen saver", live: func(m *OS) bool { return m.screensaver.active }, held: true,
		every: (*OS).saverFrameEvery, step: (*OS).stepScreensaver,
	},
	{
		name: "overlay fade", live: func(m *OS) bool { return m.motion.fading > 0 || m.motion.exiting > 0 }, paintOnly: true,
		every: (*OS).fadeStep,
		step: func(m *OS, now time.Time) (bool, tea.Cmd) {
			m.retireFades(now)
			m.retireExits(now)
			return true, nil
		},
	},
	{
		name: "copy sweep", live: func(m *OS) bool { return m.copyFlash != nil }, besidePane: true,
		every: func(*OS) time.Duration { return config.OverlayFadeFrame },
		step:  func(m *OS, _ time.Time) (bool, tea.Cmd) { return m.markCopyFlashPane(), nil },
	},
	{
		name: "shimmer", live: (*OS).shimmerActive, besidePane: true, held: true,
		every: func(*OS) time.Duration { return config.ShimmerFrame },
		step:  func(m *OS, now time.Time) (bool, tea.Cmd) { return !m.shimmerCovered(now), nil },
	},
	{
		name: "spotlight", live: func(m *OS) bool { return m.spotlight.on }, held: true,
		draw: func(m *OS, c *frameCanvas, _ time.Time) {
			if !m.screensaver.active {
				m.applySpotlight(c)
			}
		},
	},
	{name: "hints", live: func(m *OS) bool { return m.hints != nil }, held: true},
	{name: "pane labels", live: func(m *OS) bool { return m.paneLabels != nil }, held: true},
	{
		name: "crew map", live: (*OS).crewMoves,
		every: func(*OS) time.Duration { return crewMotionStep }, step: (*OS).stepCrewMotion,
	},
	{
		name: "celebration", live: func(m *OS) bool { return m.celebration.active() },
		draw:  func(m *OS, c *frameCanvas, _ time.Time) { m.celebration.draw(c) },
		every: (*OS).celebrateEvery, step: (*OS).stepCelebration,
	},
	{
		name: "keep awake", live: func(m *OS) bool { return m.keepAwake.anim.active },
		draw:  func(m *OS, c *frameCanvas, _ time.Time) { m.keepAwake.anim.draw(m, c) },
		every: (*OS).awakeAnimEvery, step: (*OS).stepAwakeAnim,
	},
	{
		name: "theme transition", live: func(m *OS) bool { return m.themeFx.running() },
		draw:  func(m *OS, c *frameCanvas, now time.Time) { m.applyThemeTransition(c, now) },
		every: (*OS).themeTransitionFrame,
		step:  func(m *OS, now time.Time) (bool, tea.Cmd) { return m.expireThemeTransition(now), nil },
	},
	{
		name: "inspect outline", live: (*OS).inspectOutlineLive,
		draw: (*OS).drawInspectOutline,
	},
	{name: "tour", live: (*OS).tourShows, draw: (*OS).drawTour, held: true},
	{
		name: "tour motion", live: (*OS).tourMoves, paintOnly: true,
		every: (*OS).tourEvery, step: (*OS).stepTour,
	},
	{
		name: "workspace slide", live: func(m *OS) bool { return m.wsSlide.running() },
		every: (*OS).slideFrameInterval,
		step:  func(m *OS, now time.Time) (bool, tea.Cmd) { return m.expireWorkspaceSlide(now), nil },
	},
}

func (m *OS) anyEffectLive() bool {
	for i := range effects {
		if !effects[i].besidePane && effects[i].live(m) {
			return true
		}
	}
	return false
}

func (m *OS) drawEffects(c *frameCanvas, now time.Time) {
	for i := range effects {
		if e := &effects[i]; e.draw != nil && e.live(m) {
			e.draw(m, c, now)
		}
	}
}
