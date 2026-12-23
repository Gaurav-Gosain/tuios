package app

import (
	"image"
	"image/color"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/ui/token"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"tuios.dev/ui"
)

const (
	contextMenuMinWidth = 16
	contextMenuMaxWidth = 36
	contextMenuGap      = 2
)

func (cm *ContextMenu) menuTitle() string { return printableTitle(cm.Title) }

func (m *OS) contextMenuWidth(cm *ContextMenu) int {
	widest := lipgloss.Width(cm.menuTitle()) + 2
	for _, it := range cm.Items {
		if it.Sep {
			continue
		}
		w := lipgloss.Width(contextMenuRowLeft(it, &m.Settings)) + lipgloss.Width(it.Hint)
		if it.Hint != "" {
			w += contextMenuGap
		}
		if w > widest {
			widest = w
		}
	}
	if menuLook().Select == token.SelectBar {
		widest += 2
	}
	widest = max(min(widest, contextMenuMaxWidth), contextMenuMinWidth)
	return m.panelWidth(widest)
}

func contextMenuRowLeft(it ContextMenuItem, s *config.Settings) string {
	icon := ""
	if it.Icon != "" && !s.NerdFontsOff() {
		icon = it.Icon + " "
	}
	return "  " + icon + it.Label
}

func (m *OS) renderContextMenu() (string, overlay.Geometry) {
	cm := m.ContextMenu
	if cm == nil {
		return "", overlay.Geometry{}
	}

	pal := m.overlayUI()
	bg := pal.Surface
	width := m.contextMenuWidth(cm)

	start, visible := m.contextMenuRows(cm)
	cm.ScrollFrom = start

	lines := make([]string, 0, visible)
	for i := start; i < start+visible; i++ {
		it := cm.Items[i]
		if it.Sep {
			lines = append(lines, overlay.Rule(width, bg, pal))
			continue
		}
		lines = append(lines, m.contextMenuRow(it, i == cm.List.Cursor, width, bg, pal))
	}

	return m.kitLinesPanel("context-menu", cm.menuTitle(), width, lines, nil, "")
}

func (m *OS) contextMenuRows(cm *ContextMenu) (start, visible int) {
	count := len(cm.Items)
	if m.GetRenderHeight() <= 0 {
		return 0, count
	}
	visible = m.contextMenuVisible(count)
	cm.List.Scroll = listnav.Scroll(cm.List.Scroll, cm.List.Cursor, count, visible)
	return cm.List.Scroll, visible
}

func (m *OS) contextMenuVisible(count int) int {
	rh := m.GetRenderHeight()
	if rh <= 0 {
		return count
	}
	return min(count, max(rh-kitpanel.Chrome(true, false, false, false, kitpanel.Boxed(m.overlayUI())), 1))
}

func (m *OS) contextMenuRow(it ContextMenuItem, selected bool, width int, bg color.Color, pal chromekit.Palette) string {
	st := chromekit.RowState{Cursor: selected && !it.Dim, Focused: true}
	rowBg := pal.Ground(st, bg)

	var ks token.State
	label, tone := "menu.label", ui.Neutral
	switch {
	case it.Dim:
		ks, label = token.Disabled, "menu.label.disabled"
	case it.Warn:
		label, tone = "menu.label.danger", ui.Danger
	}
	if st.Cursor {
		ks = token.Selected | token.Focused
	}
	labelColor := kitlook.SlotIn(pal, label, tone, ks, bg).Fg
	iconColor := kitlook.SlotIn(pal, "menu.icon", ui.Neutral, ks, bg).Fg
	if it.Dim || it.Warn {
		iconColor = labelColor
	}
	hintColor := kitlook.SlotIn(pal, "menu.key", ui.Neutral, ks, bg).Fg
	lk := menuLook()
	styled := lk != token.Look{}
	if styled {
		hintColor = pal.FgMute
		if !st.Cursor {
			iconColor = chromekit.MixColors(pal.FgDim, pal.FgMute, 0.5)
		}
		if it.Dim {
			labelColor, iconColor = pal.FgMute, pal.FgMute
		}
		if it.Warn {
			labelColor, iconColor = pal.Warn, pal.Warn
		}
	}

	marker := "  "
	if selected && !it.Dim {
		marker = chevron(&m.Settings) + " "
	}
	markerFg := pal.Accent
	switch lk.Select {
	case token.SelectFill, token.SelectPill:
		marker = "  "
	case token.SelectText:
		marker = " "
	case token.SelectBar:
		marker = "  "
		if selected && !it.Dim {
			marker = string(barGlyph(&m.Settings)) + " "
		}
	}
	if lk.Select == token.SelectText && st.Cursor {
		labelColor, iconColor = pal.Accent, pal.Accent
	}

	left := overlay.Style(rowBg).Foreground(markerFg).Bold(!styled).Render(marker)
	if it.Icon != "" && !m.Settings.NerdFontsOff() {
		left += overlay.Style(rowBg).Foreground(iconColor).Render(it.Icon + " ")
	}

	hintW := lipgloss.Width(it.Hint)
	if hintW > 0 {
		hintW += contextMenuGap
	}
	labelRoom := max(width-lipgloss.Width(left)-hintW, 1)
	left += overlay.Style(rowBg).
		Foreground(labelColor).
		Bold(selected && !it.Dim && !styled).
		Render(overlay.Truncate(it.Label, labelRoom))

	pad := ""
	switch lk.Select {
	case token.SelectFill, token.SelectText, token.SelectPill:
		pad = " "
	case token.SelectBar:
		pad = "  "
	}
	if it.Hint == "" {
		return pillRow(pal.Row(left, width, st, bg), lk.Select == token.SelectPill && st.Cursor, rowBg, bg)
	}
	hint := overlay.Style(rowBg).Foreground(hintColor).Render(it.Hint + pad)
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(hint), 1)
	return pillRow(pal.Row(left+overlay.Style(rowBg).Render(strings.Repeat(" ", gap))+hint, width, st, bg), lk.Select == token.SelectPill && st.Cursor, rowBg, bg)
}

func (m *OS) contextMenuOrigin(cm *ContextMenu, geo overlay.Geometry) (int, int) {
	screen := overlay.Rect{X1: m.GetRenderWidth(), Y1: m.GetRenderHeight()}
	x, y, _ := overlay.Place(overlay.PointRect(cm.AnchorX, cm.AnchorY), geo.Width, geo.Height, screen,
		overlay.Placement{Side: overlay.SideBelow, Gap: -1, FlipAlign: true})
	return x, y
}

func (m *OS) placeContextMenu(layers []*lipgloss.Layer) []*lipgloss.Layer {
	cm := m.ContextMenu
	if cm == nil {
		return layers
	}
	content, geo := m.renderContextMenu()
	if content == "" {
		return layers
	}
	m.anchorNavigatorMenu(cm)
	x, y := m.contextMenuOrigin(cm, geo)
	m.menuCaret = nil
	if row := cm.List.Cursor - cm.ScrollFrom; row >= 0 && row < geo.Height-geo.BodyY {
		m.menuCaret = &image.Point{X: x + geo.BodyX, Y: y + geo.BodyY + row}
	}

	z := config.ZIndexContextMenu
	hits := m.hits.put(hitMenu)
	cm.drawn = true
	hits.add(overlay.Rect{X0: x, Y0: y, X1: x + geo.Width, Y1: y + geo.Height}, z, -1)
	_, visible := m.contextMenuRows(cm)
	for i := range visible {
		row := y + geo.BodyY + i
		hits.add(overlay.Rect{X0: x, Y0: row, X1: x + geo.Width, Y1: row + 1}, z, cm.ScrollFrom+i)
	}

	return append(layers, lipgloss.NewLayer(content).
		X(x).Y(y).Z(z).ID("context-menu"))
}

func menuLook() token.Look { return chromekit.CurrentLook() }

func pillRow(row string, on bool, rowBg, bg color.Color) string {
	if !on || chromekit.UseASCII() {
		return row
	}
	w := ansi.StringWidth(row)
	if w < 3 {
		return row
	}
	c := overlay.Style(bg).Foreground(rowBg)
	return c.Render(string(capLeft)) + ansi.Cut(row, 1, w-1) + c.Render(string(capRight))
}

const (
	capLeft  = rune(0xe0b6)
	capRight = rune(0xe0b4)
)

func barGlyph(s *config.Settings) rune {
	if s.UseASCIIOnly {
		return '|'
	}
	return '▎'
}

func chevron(s *config.Settings) string {
	if s.UseASCIIOnly {
		return ">"
	}
	return "›"
}
