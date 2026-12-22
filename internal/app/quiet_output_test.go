package app

import (
	"image"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestMarqueeStillWithoutMotion: a hovered rail title that overflows does not
// scroll under motion = none, calm mode or screen reader mode. Negative
// control: drop the MotionAllows check from sidebarMarquee.
func TestMarqueeStillWithoutMotion(t *testing.T) {
	long := strings.Repeat("overflowing title ", 4)
	for name, set := range map[string]func(*config.Settings){
		"motion none":   func(s *config.Settings) { s.Motion = config.MotionNone },
		"calm":          func(s *config.Settings) { s.Calm = true },
		"screen reader": func(s *config.Settings) { s.ScreenReader = true },
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestOS(newTestWindow(t, "probe-0001", 40, 10))
			m.Settings.Motion = config.MotionFull
			m.Settings.SidebarMarquee = true
			set(&m.Settings)
			m.sidebarMarquee("row", long, 10, true)
			if m.SidebarMarqueeActive() {
				t.Fatal("the hovered title started to scroll")
			}
		})
	}
}

// TestScreensaverWaitsForMotion: neither the idle timer nor the key starts
// the screen saver under motion = none. Negative control: drop the
// MotionAllows check from StartScreensaverNow.
func TestScreensaverWaitsForMotion(t *testing.T) {
	win := newTestWindow(t, "probe-0001", 60, 18)
	m := newTestOS(win)
	m.Width, m.Height = 60, 18
	m.EffectiveWidth, m.EffectiveHeight = 60, 18
	m.UserConfig = enabledScreensaverConfig(t, 10)
	m.Settings.Motion = config.MotionNone
	m.StartScreensaverNow()
	if m.screensaver.active {
		t.Fatal("the screen saver started with motion = none")
	}
}

// TestScreenReaderHidesClock: screen reader mode drops the dock clock, whose
// text changes every minute and would be read each time. Negative control:
// drop the ScreenReader term from dockCustomCell.
func TestScreenReaderHidesClock(t *testing.T) {
	m := newTestOS(newTestWindow(t, "probe-0001", 40, 10))
	m.Settings.ShowClock = true
	if m.dockCustomCell(config.DockComponentClock) == "" {
		t.Fatal("the clock is empty with screen reader mode off; the test proves nothing")
	}
	m.Settings.ScreenReader = true
	if got := m.dockCustomCell(config.DockComponentClock); got != "" {
		t.Fatalf("the dock clock shows %q in screen reader mode", got)
	}
}

// TestCaretStillWithoutMotion: the caret of a menu or a field does not blink
// under motion = none or calm mode, as the pane cursor does not. Negative
// control: drop the defer from viewCursor.
func TestCaretStillWithoutMotion(t *testing.T) {
	for name, set := range map[string]func(*config.Settings){
		"motion none": func(s *config.Settings) { s.Motion = config.MotionNone },
		"calm":        func(s *config.Settings) { s.Calm = true },
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestOS(newTestWindow(t, "probe-0001", 40, 10))
			m.Settings.Motion = config.MotionFull
			m.cursorPark = &cursorPark{}
			m.ContextMenu = &ContextMenu{}
			m.menuCaret = &image.Point{X: 3, Y: 4}
			if cur, _ := m.viewCursor(); cur == nil || !cur.Blink {
				t.Fatalf("with full motion the caret is %+v; the test proves nothing", cur)
			}
			set(&m.Settings)
			if cur, _ := m.viewCursor(); cur == nil || cur.Blink {
				t.Fatalf("the caret blinks: %+v", cur)
			}
		})
	}
}
