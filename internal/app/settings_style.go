package app

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/charmbracelet/x/ansi"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
)

const (
	styleTabName = "Style"
)

var styleTokenPaths = []string{
	"style.border", "style.title", "style.padding",
	"style.selection", "style.separators", "style.keys",
}

func (m *OS) styleCategory() settingsCategory {
	items := []settingItem{m.stylePresetItem()}
	for _, p := range styleTokenPaths {
		item := m.registryItem(p)
		if !strings.HasSuffix(item.Desc, ".") {
			item.Desc += "."
		}
		value := item.value
		item.value = func(m *OS) string {
			if v := value(m); v != "" {
				return v
			}
			return "preset"
		}
		items = append(items, item)
	}
	return settingsCategory{Name: styleTabName, Items: items}
}

func (m *OS) stylePresetItem() settingItem {
	item := m.registryItem("style.preset")
	item.Desc = "Pick the look of menus, popups, dialogs, pickers and toasts."
	item.value = func(m *OS) string {
		if v := m.optionEffective("style.preset"); v != "" {
			return v
		}
		return config.DefaultStylePreset
	}
	item.adjust = func(m *OS, dir int) {
		m.setOption("style.preset", cycleEnum(config.StylePresets, item.value(m), dir))
		for _, p := range styleTokenPaths {
			if m.optionValue(p) != "" {
				m.setOption(p, "")
			}
		}
	}
	return item
}

func (m *OS) styleTabShown() bool {
	return m.ShowSettings && !m.settingsSearch.open && len(m.settingsPages) == 0 &&
		m.styleTab >= 0 && m.SettingsCategory == m.styleTab
}

func (m *OS) placeSettings(layers []*lipgloss.Layer, content string, geo overlay.Geometry, rows []overlayRowHit) []*lipgloss.Layer {
	layers = m.placeOverlayPanel(layers, "settings", content, geo, rows)
	if !m.styleTabShown() || len(rows) == 0 {
		return layers
	}
	_, visible, _ := m.settingsLayout(m.settingsCategories())
	top := rows[len(rows)-1].Rect.Y1 + 1
	room := rows[0].Rect.Y0 + visible - top
	x, y := m.overlayOrigin("settings", geo)
	return append(layers, m.stylePreviewLayers(x+geo.BodyX, y+top, geo.InnerWidth, room, m.overlayZ("settings")+1)...)
}

func (m *OS) stylePreviewLayers(x, y, width, room, z int) []*lipgloss.Layer {
	const gap = 2
	cw := (width - 3*gap) / 2
	if cw < 24 || room < 4 {
		return nil
	}
	blocks := m.stylePreviewBlocks(cw)
	grid := [][2]stylePreviewBlock{{blocks[0], blocks[1]}, {blocks[2], blocks[3]}}
	rowH := func(r [2]stylePreviewBlock) int {
		return max(lipgloss.Height(r[0].content), lipgloss.Height(r[1].content))
	}
	height := func(rows [][2]stylePreviewBlock) int {
		h := 1
		for _, r := range rows {
			h += rowH(r) + 1
		}
		return h
	}
	for len(grid) > 0 && height(grid) > room {
		grid = grid[:len(grid)-1]
	}
	if len(grid) == 0 {
		return nil
	}
	pal := m.overlayUI()
	line := overlay.Style(pal.Canvas).Render(strings.Repeat(" ", width))
	well := strings.TrimSuffix(strings.Repeat(line+"\n", height(grid)), "\n")
	layers := []*lipgloss.Layer{lipgloss.NewLayer(well).X(x).Y(y).Z(z).ID("style-preview")}
	cy := y + 1
	for _, r := range grid {
		for i, b := range r {
			dy := (rowH(r) - lipgloss.Height(b.content)) / 2
			layers = append(layers, lipgloss.NewLayer(b.content).X(x+gap+i*(cw+gap)).Y(cy+dy).Z(z+1).ID(b.id))
		}
		cy += rowH(r) + 1
	}
	return layers
}

type stylePreviewBlock struct{ id, content string }

func (m *OS) stylePreviewBlocks(width int) []stylePreviewBlock {
	return []stylePreviewBlock{
		{"style-menu", fitPreview(width, m.stylePreviewMenu)},
		{"style-picker", fitPreview(width, m.stylePreviewPicker)},
		{"style-dialog", fitPreview(width, m.stylePreviewDialog)},
		{"style-toast", m.stylePreviewToast(width)},
	}
}

func fitPreview(width int, draw func(inner int) string) string {
	inner := width - 4
	c := draw(inner)
	if d := width - lipgloss.Width(c); d != 0 {
		c = draw(inner + d)
	}
	return c
}

func (m *OS) stylePreviewMenu(inner int) string {
	pal := m.overlayUI()
	items := []ContextMenuItem{
		{Icon: glyphSplitV, Label: "Split right", Hint: "%"},
		{Icon: glyphSplitH, Label: "Split down", Hint: "\""},
		{Icon: glyphZoom, Label: "Zoom", Hint: "z"},
		{Icon: glyphRename, Label: "Rename", Hint: "r", Dim: true},
		{Sep: true},
		{Icon: glyphClose, Label: "Close pane", Hint: "x", Warn: true},
	}
	lines := make([]string, 0, len(items))
	for i, it := range items {
		if it.Sep {
			lines = append(lines, overlay.Rule(inner, pal.Surface, pal))
			continue
		}
		lines = append(lines, m.contextMenuRow(it, i == 0, inner, pal.Surface, pal))
	}
	content, _ := m.kitLinesPanel("style-menu", "Pane", inner, lines, nil, "")
	return content
}

func (m *OS) stylePreviewPicker(inner int) string {
	rows := []string{"api server", "notes", "build watch"}
	scroll := 0
	content, _, _ := m.renderListOverlay(listOverlay{
		Kind:         "style-picker",
		Title:        "Go to",
		Width:        inner,
		MaxVisible:   len(rows),
		Count:        len(rows),
		Selected:     0,
		Scroll:       &scroll,
		Tabs:         []string{"Panes", "Sessions"},
		HidePosition: true,
		Hints:        []overlay.Hint{{Key: overlay.EnterGlyph, Label: "go"}, {Key: "esc", Label: "close"}},
		RenderRow: func(i int, selected bool, bg color.Color, pal chromekit.Palette, w int) string {
			label := pal.FgDim
			if selected {
				label = pal.Fg
			}
			return listRowLine(w, listRowMarker(selected), rows[i], "", label, pal.FgMute, selected, bg, pal)
		},
	})
	return content
}

func (m *OS) stylePreviewDialog(inner int) string {
	pal := m.overlayUI()
	lines := []string{overlay.Style(pal.Surface).Foreground(pal.FgDim).Render("The shell in this pane stops.")}
	hints := []overlay.Hint{{Key: overlay.EnterGlyph, Label: "close"}, {Key: "esc", Label: "cancel"}}
	content, _ := m.kitLinesPanel("style-dialog", "Close pane?", inner, lines, hints, "")
	return content
}

func (m *OS) stylePreviewToast(width int) string {
	pal := m.overlayUI()
	block := kitlook.Block(pal, pal.Canvas, !m.Settings.NerdFontsOff(), width+2, 4, func(f *ui.Frame) {
		t := kit.Toasts{Width: width}
		t.Push(f.Now, kit.Toast{Tone: ui.Success, Title: "Style saved", Body: "Menus use the new style.", For: -1})
		t.Draw(f, kcell.Rect{W: width + 2, H: 4})
	})
	rows := strings.SplitN(block, "\n", 3)[:2]
	for i, r := range rows {
		rows[i] = ansi.Truncate(r, width, "")
	}
	return strings.Join(rows, "\n")
}
