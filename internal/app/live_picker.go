package app

import (
	"image/color"

	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const previewPickerRows = 10

var previewPickerHints = []overlay.Hint{
	{Key: "type", Label: "filter"},
	{Key: hintListMove, Label: "preview"},
	{Key: overlay.EnterGlyph, Label: "apply"},
	{Key: "esc", Label: "cancel"},
}

type livePickerPanel struct {
	Kind    string
	Title   string
	Items   []string
	List    *listnav.State
	Width   int
	Visible int
	Hints   []overlay.Hint
	Empty   string
	Row     func(id string, selected bool, bg color.Color, pal *chromekit.Palette, width int) string
	Footer  func(pal *chromekit.Palette, width int) []string
}

func (m *OS) livePickerOverlay(p livePickerPanel) *listOverlay {
	cfg := &listOverlay{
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
		RenderRow: func(i int, selected bool, bg color.Color, pal *chromekit.Palette, width int) string {
			return p.Row(p.Items[i], selected, bg, pal, width)
		},
	}
	if len(p.Items) == 0 && p.List.Query.String() != "" {
		cfg.EmptyHint = overlay.Hint{Key: "ctrl+u", Label: "clear the search"}
		cfg.Hints = []overlay.Hint{{Key: "type", Label: "filter"}, {Key: "esc", Label: "cancel"}}
	}
	if p.Footer != nil {
		cfg.DetailStyled = true
		cfg.DetailFor = func(width int) []string { return p.Footer(m.overlayUI(), width) }
	}
	return cfg
}

func (m *OS) livePickerRows(p livePickerPanel) int {
	_, rows, _ := m.listOverlayLayout(m.livePickerOverlay(p))
	return rows
}

func (m *OS) renderLivePicker(p livePickerPanel) (string, overlay.Geometry, []overlayRowHit) {
	p.List.Fit(len(p.Items), m.livePickerRows(p))
	return m.renderListOverlay(m.livePickerOverlay(p))
}

func (m *OS) placeLivePicker(layers []*lipgloss.Layer, p livePickerPanel) []*lipgloss.Layer {
	content, geo, rows := m.renderLivePicker(p)
	return m.placeOverlayPanel(layers, p.Kind, content, geo, rows)
}
