package app

import (
	"image/color"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

type livePickerPanel struct {
	Kind    string
	Title   string
	Items   []string
	List    *listnav.State
	Width   int
	Visible int
	Hints   []overlay.Hint
	Empty   string
	Row     func(id string, selected bool, bg color.Color, pal chromekit.Palette, width int) string
	Footer  func(pal chromekit.Palette, width int) []string
}

func (m *OS) livePickerOverlay(p livePickerPanel) listOverlay {
	cfg := listOverlay{
		Kind:       p.Kind,
		Title:      p.Title,
		Width:      p.Width,
		MaxVisible: p.Visible,
		Search:     true,
		QueryParts: p.List.Query.Parts,
		Count:      len(p.Items),
		Selected:   p.List.Cursor,
		Scroll:     &p.List.Scroll,
		EmptyMsg:   p.Empty,
		Hints:      p.Hints,
		Marked:     true,
		RenderRow: func(i int, selected bool, bg color.Color, pal chromekit.Palette, width int) string {
			return p.Row(p.Items[i], selected, bg, pal, width)
		},
	}
	if p.Footer != nil {
		cfg.DetailStyled = true
		cfg.DetailFor = func(width int) []string { return p.Footer(m.overlayUI(), width) }
	}
	return cfg
}

func (m *OS) livePickerLayout(p livePickerPanel) (width, rows int, hints []overlay.Hint) {
	return m.listOverlayLayout(m.livePickerOverlay(p))
}

func (m *OS) renderLivePicker(p livePickerPanel) (string, overlay.Geometry, []overlayRowHit) {
	_, visible, _ := m.livePickerLayout(p)
	p.List.Fit(len(p.Items), visible)
	return m.renderListOverlay(m.livePickerOverlay(p))
}
