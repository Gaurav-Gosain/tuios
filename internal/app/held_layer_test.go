package app

import (
	"image/color"
	"io"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// TestHeldLayerFollowsEveryInput holds a held layer to the layer a fresh build
// gives, after a change of each input alone and with no change at all.
func TestHeldLayerFollowsEveryInput(t *testing.T) {
	type in struct {
		id, content string
		x, y, z     int
	}
	steps := []in{
		{"a", "one", 0, 0, 0},
		{"a", "one", 0, 0, 0},
		{"a", "one\nlonger", 0, 0, 0},
		{"a", "one\nlonger", 4, 0, 0},
		{"a", "one\nlonger", 4, 5, 0},
		{"a", "one\nlonger", 4, 5, 6},
		{"b", "one\nlonger", 4, 5, 6},
		{"a", "one", 0, 0, 0},
	}
	var h heldLayer
	for i, s := range steps {
		got := h.layer(s.id, s.content, s.x, s.y, s.z)
		want := lipgloss.NewLayer(s.content).X(s.x).Y(s.y).Z(s.z).ID(s.id)
		if got.GetID() != want.GetID() || got.GetContent() != want.GetContent() ||
			got.GetX() != want.GetX() || got.GetY() != want.GetY() || got.GetZ() != want.GetZ() ||
			got.Width() != want.Width() || got.Height() != want.Height() {
			t.Fatalf("step %d: got %+v, want %+v", i, got, want)
		}
	}
	if a, b := h.layer("a", "one", 0, 0, 0), h.layer("a", "one", 0, 0, 0); a != b {
		t.Fatal("an unchanged layer was built again")
	}
}

// TestCachedPillMatchesLipgloss holds the cached mode pill, caps and dots to
// the bytes lipgloss writes for the same style.
func TestCachedPillMatchesLipgloss(t *testing.T) {
	for _, fg := range []color.Color{color.RGBA{1, 2, 3, 255}, lipgloss.Color("4"), lipgloss.Color("201")} {
		for _, text := range []string{" ", " N ", "▌", "●", " 漢字 "} {
			if got, want := sgrFg(fg, text), coloredText(fg, text); got != want {
				t.Errorf("sgrFg(%v, %q) = %q, want %q", fg, text, got, want)
			}
			bg := color.RGBA{9, 8, 7, 255}
			got := sgrRun(sgrStyle{fg: fg, bg: bg, bold: true}, text, "", 0, "")
			want := lipgloss.NewStyle().Background(bg).Foreground(fg).Bold(true).Render(text)
			if got != want {
				t.Errorf("sgrRun(%v, %q) = %q, want %q", fg, text, got, want)
			}
		}
	}
}

// TestHeldBarsMatchAFreshBuild compares the dock and rail layers a client
// keeps between frames with the ones it builds when nothing is kept, while
// the mode, the prefix, a name, the size and the hover state change.
func TestHeldBarsMatchAFreshBuild(t *testing.T) {
	m := keyPaneOS(t, io.Discard)
	keyFrame(m)
	steps := []func(){
		func() {},
		func() { m.Mode = WindowManagementMode },
		func() { m.PrefixActive = true },
		func() { m.PrefixActive = false },
		func() { m.Windows[0].CustomName = "renamed" },
		func() { m.keepAwake.known = true },
		func() { m.hoverHelp.on = true },
		func() { m.hoverHelp.on = false },
		func() { m.SessionName = "other" },
		func() { m.Update(tea.WindowSizeMsg{Width: 120, Height: 40}) },
		func() { m.Mode = TerminalMode },
	}
	for i, step := range steps {
		step()
		m.renderSkipped = false
		keyFrame(m)
		dock, rail := m.renderDock(), m.renderSidebar()
		m.dockLayer, m.railLayer = heldLayer{}, heldLayer{}
		m.sidebarCache.invalidate()
		for _, l := range []struct {
			name      string
			got, want *lipgloss.Layer
		}{{"dock", dock, m.renderDock()}, {"rail", rail, m.renderSidebar()}} {
			if (l.got == nil) != (l.want == nil) {
				t.Fatalf("step %d: %s kept %v, fresh %v", i, l.name, l.got, l.want)
			}
			if l.got == nil {
				continue
			}
			if l.got.GetContent() != l.want.GetContent() || l.got.GetX() != l.want.GetX() || l.got.GetY() != l.want.GetY() ||
				l.got.Width() != l.want.Width() || l.got.Height() != l.want.Height() {
				t.Fatalf("step %d: %s kept %q, fresh %q", i, l.name, l.got.GetContent(), l.want.GetContent())
			}
		}
	}
}
