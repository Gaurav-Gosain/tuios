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
	styleTabName      = "Style"
	stylePreviewWidth = 36
	stylePreviewGap   = 2
)

var styleTokenPaths = []string{
	"style.border", "style.title", "style.padding",
	"style.selection", "style.separators", "style.keys",
}

func (m *OS) styleCategory() settingsCategory {
	items := []settingItem{m.stylePresetItem()}
	for _, p := range styleTokenPaths {
		item := m.registryItem(p)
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
	if !m.styleTabShown() {
		return m.placeOverlayPanel(layers, "settings", content, geo, rows)
	}
	rw := m.GetRenderWidth()
	x, y := m.overlayOrigin("settings", geo)
	pw := stylePreviewWidth
	if rw < geo.Width+stylePreviewGap+pw {
		return m.placeOverlayPanel(layers, "settings", content, geo, rows)
	}
	x = (rw - geo.Width - stylePreviewGap - pw) / 2
	z := m.overlayZ("settings")
	m.addOverlayPanel(overlayPanelHit{Kind: "settings", OriginX: x, OriginY: y, Z: z, Geo: geo, Rows: rows})
	layers = append(layers, lipgloss.NewLayer(content).X(x).Y(y).Z(z).ID("settings"))
	px, py := x+geo.Width+stylePreviewGap, y
	room := m.GetRenderHeight() - py
	for _, b := range m.stylePreviewBlocks(pw) {
		h := lipgloss.Height(b.content)
		if h > room {
			break
		}
		layers = append(layers, lipgloss.NewLayer(b.content).X(px).Y(py).Z(z).ID(b.id))
		py += h + 1
		room -= h + 1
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
