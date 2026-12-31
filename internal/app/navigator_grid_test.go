package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestNavigatorGrid(t *testing.T) {
	withSidebar(t, false, "left", 0)
	m := newNarrowOS(t, 92, 27)
	m.SessionName = "demo"
	m.CurrentWorkspace = 1
	m.Settings.SidebarEnabled = false
	m.FocusedWindow = 0
	write := func(i int, text string) {
		w := m.Windows[i]
		w.LockIO()
		_, _ = w.Terminal.Write([]byte(text))
		w.UnlockIO()
		w.HasNewOutput.Store(true)
	}
	for i, name := range []string{"server", "tests", "docs", "build"} {
		w := newTestWindow(t, fmt.Sprintf("pane-%d", i), 40, 10)
		w.CustomName = name
		w.Workspace = 1 + i/2
		m.Windows = append(m.Windows, w)
		write(i, []string{"Listening on :8080\r\nGET / 200", "go test ./...\r\n12 passed", "README.md\r\nGetting started", "Compiling 4/7"}[i])
	}
	m.navLayoutPick = config.NavigatorLayoutCards
	m.OpenNavigator()
	if !m.NavigatorOpen() {
		t.Fatal("closed")
	}
	screen := func() string {
		c := frameCanvas{Buffer: *m.kit.byID["navigator"].frame.Buf}
		return ansi.Strip(c.Render())
	}
	m.renderNavigator()
	t.Logf("Before\n%s", screen())
	m.NavigatorCycleLayout()
	_, _, hits := m.renderNavigator()
	after := screen()
	t.Logf("After\n%s", after)
	if len(hits) != 4 || hits[1].Rect.X0 <= hits[0].Rect.X0 || hits[2].Rect.Y0 <= hits[0].Rect.Y0 {
		t.Fatalf("grid hits: %+v", hits)
	}
	for _, s := range []string{"GET / 200", "12 passed", "Getting started", "Compiling 4/7", "w1", "w2"} {
		if !strings.Contains(after, s) {
			t.Errorf("missing %q", s)
		}
	}
	m.MarkTerminalsWithNewContent()
	write(3, "\r\nBuild complete")
	if !m.MarkTerminalsWithNewContent() {
		t.Error("hidden output did not request a redraw")
	}
	m.renderNavigator()
	if !strings.Contains(screen(), "Build complete") {
		t.Error("stale preview")
	}
	for _, k := range []string{"right", "down", "left", "up", "down"} {
		if !m.NavigatorGridArrow(k) {
			t.Error(k)
		}
	}
	m.NavigatorActivateSelected()
	if m.NavigatorOpen() || m.FocusedWindow != 2 || m.CurrentWorkspace != 2 || m.navigator.gridVisible != nil {
		t.Fatalf("Enter: workspace %d pane %d", m.CurrentWorkspace, m.FocusedWindow)
	}
	m.OpenNavigator()
	_, geo, hits := m.renderNavigator()
	m.hits.begin()
	m.addOverlayPanel(overlayPanelHit{Kind: "navigator", Geo: geo, Rows: hits})
	tile := hits[1].Rect
	if handled, _ := m.OverlayMouseClick((tile.X0+tile.X1)/2, (tile.Y0+tile.Y1)/2, false); !handled {
		t.Fatal("missed tile")
	}
	if m.NavigatorOpen() || m.FocusedWindow != 1 || m.CurrentWorkspace != 1 {
		t.Fatalf("click: workspace %d pane %d", m.CurrentWorkspace, m.FocusedWindow)
	}
	if m.NavigatorGridArrow("up") {
		t.Error("closed grid consumed an arrow")
	}
}

func TestNavigatorGridBounds(t *testing.T) {
	m := navTestOS(t)
	m.navigator.layout = navLayoutGrid
	m.privacy.on = true
	for _, w := range []int{24, 40, 80, 136} {
		m.Width, m.EffectiveWidth = w, w
		m.Height, m.EffectiveHeight = 14, 14
		n := m.NavigatorRowCount()
		m.NavigatorSelect(n - 1)
		_, _, hits := m.renderNavigator()
		if len(hits) == 0 || hits[len(hits)-1].Idx != n-1 {
			t.Fatalf("width %d: last tile unreachable", w)
		}
		for _, h := range hits {
			if h.Rect.X1 > w || h.Rect.Y1 > 14 {
				t.Fatalf("outside %d x 14: %+v", w, h.Rect)
			}
		}
	}
}
