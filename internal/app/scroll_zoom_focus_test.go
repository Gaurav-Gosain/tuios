package app

import (
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestScrollingZoomKeepsColumnWidthsOnFocus(t *testing.T) {
	m, wins := camOS(t, config.LayoutModeScrolling, 95)
	cfg := config.DefaultConfig()
	if err := toml.Unmarshal([]byte("appearance.scroll_zoom_follows_focus = false"), cfg); err != nil {
		t.Fatal(err)
	}
	config.ApplyAppearanceConfig(cfg, &m.Settings)
	m.TileAllWindows()
	m.CompleteAllAnimations()
	plain := wins[0].Width
	zoomAndSettle(m, 0)
	wide := wins[0].Width
	if wide <= plain {
		t.Fatalf("zoom changed the first column from %d to %d", plain, wide)
	}
	for _, w := range wins {
		w.DaemonResizeFunc = func(width, height int) error {
			t.Errorf("focus resized pane %s to %dx%d", w.ID, width, height)
			return nil
		}
	}
	m.ScrollingFocusRight()
	m.CompleteAllAnimations()
	if m.GetFocusedWindow() != wins[1] || wins[1].X < m.PaneLeft() || wins[1].X+wins[1].Width > m.PaneLeft()+m.PaneWidth() {
		t.Fatal("the second column did not take focus in view")
	}
	if !wins[0].Zoomed || wins[1].Zoomed || wins[0].Width != wide || wins[1].Width != plain {
		t.Fatalf("zoom moved on focus: widths %d and %d, want %d and %d", wins[0].Width, wins[1].Width, wide, plain)
	}
	m.ScrollingFocusLeft()
	m.CompleteAllAnimations()
	for _, w := range wins {
		w.DaemonResizeFunc = nil
	}
	m.ToggleZoom()
	m.CompleteAllAnimations()
	if m.zoomedWindow() != nil || wins[0].Width != plain {
		t.Fatalf("the first column did not return to width %d", plain)
	}
}

func TestScrollingZoomOptionLeavesOtherZoomsAlone(t *testing.T) {
	for _, tc := range []struct {
		mode string
		size int
	}{
		{config.LayoutModeBSP, 95},
		{config.LayoutModeMasterStack, 95},
		{config.LayoutModeScrolling, 100},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			m, wins := camOS(t, tc.mode, tc.size)
			m.Settings.ScrollZoomFollowsFocus = false
			zoomAndSettle(m, 0)
			m.FocusWindow(1)
			m.CompleteAllAnimations()
			if wins[0].Zoomed || !wins[1].Zoomed {
				t.Fatal("the zoom did not follow focus")
			}
		})
	}
}
