package phone

import (
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type agentMark struct {
	bg, fg ui.Color
	brand  string
	scale  float32
	ring   bool
}

func markOf(harness string) agentMark {
	h := strings.ToLower(harness)
	switch {
	case strings.Contains(h, "claude"):
		return agentMark{bg: ui.Hex("#d97757"), fg: ui.Hex("#ffffff"), brand: "claude", scale: 0.66}
	case strings.Contains(h, "codex"), strings.Contains(h, "openai"):
		return agentMark{bg: ui.Hex("#ffffff"), fg: ui.Hex("#0c0c0e"), brand: "openai", scale: 0.62, ring: true}
	case strings.Contains(h, "gemini"):
		return agentMark{bg: ui.Hex("#1d2433"), fg: ui.Hex("#8ab4ff"), brand: "googlegemini", scale: 0.62}
	}
	return agentMark{bg: ui.Hex("#2a2a2e"), fg: ui.Hex("#e6e6e9"), scale: 0.6}
}

// Tile is an agent's tile: its brand mark on the brand colour, with the
// state dot at the top right when dot is set. ring is the colour the dot
// sits in, the surface under the tile.
func (s *Style) Tile(c *ui.Context, harness string, size float32, dot *ui.Color, ring ui.Color) ui.Element {
	m := markOf(harness)
	return ui.Box(c).Size(size, size).Shrink(0).Children(func() {
		ui.Box(c).Size(size, size).Radius(appui.TileRadius(size)).Background(m.bg).Center().Children(func() {
			g := size * m.scale
			if m.brand != "" {
				if svg := brand(m.brand); svg != nil {
					ui.Icon(c, svg).Size(g, g).TextColor(m.fg)
				}
			} else {
				Icon(c, "terminal", g, m.fg)
			}
		})
		if m.ring {
			ui.Box(c).Absolute().Top(0).Left(0).Size(size, size).Radius(appui.TileRadius(size)).Border(1, ui.RGBA(0, 0, 0, 0.10))
		}
		if dot != nil {
			d := appui.StateDot(size)
			ui.Box(c).Absolute().Top(-3).Right(-3).Size(d+4, d+4).Radius((d + 4) / 2).Background(ring).Center().Children(func() {
				ui.Box(c).Size(d, d).Radius(d / 2).Background(*dot)
			})
		}
	})
}

// StateColor is the dot of a state, or nil for none.
func (s *Style) StateColor(state string, item *dc.AttentionItem) *ui.Color {
	switch {
	case state == dc.AgentErrored || (item != nil && item.Kind == dc.AttentionErrored):
		return &s.Err
	case state == dc.AgentNeedsInput || item != nil:
		return &s.Need
	}
	return nil
}

const (
	btnPrimary = iota
	btnSecondary
	btnDanger
	btnGhost
)

// Pill is a full pill button, h tall.
func (s *Style) Pill(c *ui.Context, label string, kind int, h float32) ui.Element {
	f := s.Type.Button
	if h >= 50 {
		f.Size = 17
	}
	return s.pill(c, label, kind, f, false).Height(h).Radius(h / 2).PaddingX(20)
}

func (s *Style) pill(c *ui.Context, label string, kind int, f appui.Font, wrap bool) ui.Element {
	bg, fg := s.PrimBg, s.PrimFg
	switch kind {
	case btnSecondary:
		bg, fg = s.Fill2, s.Text
	case btnDanger:
		bg, fg = ui.Color{}, s.Err
	case btnGhost:
		bg, fg = ui.Color{}, s.Text2
	}
	b := ui.ButtonBase(c).Background(bg).Center().Children(func() {
		t := s.Txt(c, label, f, fg)
		if wrap {
			t.Wrap().TextAlign(ui.Center)
		} else {
			t.SingleLine()
		}
	})
	if b.Pressed() {
		b.Opacity(0.8)
	}
	return b.Label(label)
}

// WrapPill is a pill whose label goes to a second line when it does not fit.
func (s *Style) WrapPill(c *ui.Context, label string, kind int) ui.Element {
	return s.pill(c, label, kind, s.Type.Button, true).MinHeight(48).Radius(24).Padding(12, 20)
}

// IconButton is a bare round icon button.
func (s *Style) IconButton(c *ui.Context, name, label string, size float32, filled bool) ui.Element {
	return s.iconFace(c, ui.ButtonBase(c), name, label, size, filled)
}

func (s *Style) iconFace(c *ui.Context, b ui.Element, name, label string, size float32, filled bool) ui.Element {
	b.Size(size, size).Radius(size / 2).Center().Label(label).Children(func() {
		Icon(c, name, size*0.45, s.Text2)
	})
	switch {
	case b.Pressed():
		b.Background(s.Fill2)
	case filled:
		b.Background(s.Fill)
	}
	return b
}

func (s *Style) iconLook(c *ui.Context, name, label string) func(ui.Element) {
	return func(b ui.Element) { s.iconFace(c, b, name, label, 48, true) }
}

// Section is a section label with its count in text3: "Working 2".
func (s *Style) Section(c *ui.Context, label string, n int) ui.Element {
	return ui.Row(c).Gap(6).Padding(24, 0, 8, 0).Children(func() {
		s.Txt(c, label, s.Type.Section, s.Text2)
		if n > 0 {
			s.Txt(c, itoa(n), s.Type.Section, s.Text3).FontFeatures("tnum")
		}
	})
}

// Hairline is a 1 dp line, inset from the left by inset.
func (s *Style) Hairline(c *ui.Context, inset float32) ui.Element {
	return ui.Box(c).Height(1).MarginLeft(inset).Background(s.Line).Shrink(0)
}

func meta(session, machine string) string {
	switch {
	case session == "":
		return machine
	case machine == "":
		return session
	}
	return session + " · " + machine
}
