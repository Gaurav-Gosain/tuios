package app

import (
	"image"
	"image/color"
	"strconv"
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

func (it ContextMenuItem) rightColumn(s *config.Settings) string {
	if it.detail != "" {
		return it.detail
	}
	if _, ok := config.MenuNameOf(it.Action); !ok {
		return it.Hint
	}
	arrow := glyphSubmenu
	if s.NerdFontsOff() {
		arrow = ">"
	}
	if it.Hint != "" {
		return it.Hint + "  " + arrow
	}
	return arrow
}

func (m *OS) contextMenuWidth(cm *ContextMenu) int {
	widest := lipgloss.Width(cm.menuTitle()) + 2
	for _, it := range cm.Items {
		if it.Sep {
			continue
		}
		hint := it.rightColumn(&m.Settings)
		w := lipgloss.Width(contextMenuRowLeft(it, &m.Settings)) + lipgloss.Width(hint)
		if hint != "" {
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
	return "  " + it.iconColumn(s) + it.Label
}

func (it ContextMenuItem) iconColumn(s *config.Settings) string {
	if it.Action == moveToNew {
		if s.NerdFontsOff() {
			return "+  "
		}
		return glyphNew + "  "
	}
	if it.Icon != "" && !s.NerdFontsOff() {
		return it.Icon + " "
	}
	return ""
}

func (m *OS) renderContextMenu() (string, overlay.Geometry) {
	return m.renderMenuPanel(m.ContextMenu, "context-menu")
}

func (m *OS) renderMenuPanel(cm *ContextMenu, id string) (string, overlay.Geometry) {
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
		it.Hint = it.rightColumn(&m.Settings)
		if it.Sep {
			lines = append(lines, overlay.Rule(width, bg, pal))
			continue
		}
		lines = append(lines, m.contextMenuRow(it, i == cm.List.Cursor, width, bg, pal))
	}

	return m.kitLinesPanel(id, cm.menuTitle(), width, lines, nil, "")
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

func (m *OS) contextMenuRow(it ContextMenuItem, selected bool, width int, bg color.Color, pal *chromekit.Palette) string {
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

	if _, ok := config.MenuNameOf(it.Action); ok && st.Cursor {
		hintColor = pal.Accent
	}
	left := overlay.BoldText(rowBg, markerFg, !styled, marker)
	if it.swatch != 0 {
		iconColor = accentColor(it.swatch)
	}
	if icon := it.iconColumn(&m.Settings); icon != "" {
		left += overlay.Text(rowBg, iconColor, icon)
	}

	hintW := lipgloss.Width(it.Hint)
	if hintW > 0 {
		hintW += contextMenuGap
	}
	labelRoom := max(width-lipgloss.Width(left)-hintW, 1)
	left += overlay.BoldText(rowBg,
		labelColor,
		selected && !it.Dim && !styled,
		overlay.Truncate(it.Label, labelRoom))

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
	hint := overlay.Text(rowBg, hintColor, it.Hint+pad)
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(hint), 1)
	return pillRow(pal.Row(left+overlay.PlainText(rowBg, strings.Repeat(" ", gap))+hint, width, st, bg), lk.Select == token.SelectPill && st.Cursor, rowBg, bg)
}

func (m *OS) contextMenuOrigin(cm *ContextMenu, geo overlay.Geometry) (int, int) {
	screen := overlay.Rect{X1: m.GetRenderWidth(), Y1: m.GetRenderHeight()}
	x, y, _ := overlay.Place(overlay.PointRect(cm.AnchorX, cm.AnchorY), geo.Width, geo.Height, screen,
		overlay.Placement{Side: overlay.SideBelow, Gap: -1, FlipAlign: true})
	return x, y
}

func (m *OS) placeContextMenu(layers []*lipgloss.Layer) []*lipgloss.Layer {
	leaf := m.ContextMenu
	if leaf == nil {
		return layers
	}
	var path [menuDepthMax + 1]*ContextMenu
	for cm := leaf; cm != nil; cm = cm.parent {
		path[cm.depth] = cm
		cm.drawn = false
	}
	m.anchorNavigatorMenu(path[0])
	m.menuCaret = nil
	hits := m.hits.put(hitMenu)
	base := len(layers)
	var x, y, right, selected, direction int
	for depth, cm := range path[:leaf.depth+1] {
		id := "context-menu"
		if depth > 0 {
			id += "-" + strconv.Itoa(depth)
		}
		content, geo := m.renderMenuPanel(cm, id)
		if content == "" {
			return layers
		}
		switch {
		case depth > 0 && direction >= 0 && right+geo.Width <= m.GetRenderWidth():
			x, direction = right, 1
		case depth > 0 && direction <= 0 && x >= geo.Width:
			x, direction = x-geo.Width, -1
		default:
			direction = 0
			layers = layers[:base]
			hits.hits = hits.hits[:0]
			x, y = m.contextMenuOrigin(cm, geo)
		}
		if direction != 0 {
			y = clampInt(selected-geo.BodyY, 0, max(0, m.GetRenderHeight()-geo.Height))
		}
		right = x + geo.Width
		selected = y + geo.BodyY + cm.List.Cursor - cm.ScrollFrom
		if cm == leaf && cm.List.Cursor >= 0 {
			m.menuCaret = &image.Point{X: x + geo.BodyX, Y: selected}
		}
		z := config.ZIndexContextMenu
		cm.drawn = true
		hits.addPart(overlay.Rect{X0: x, Y0: y, X1: x + geo.Width, Y1: y + geo.Height}, z, depth, -1, partBody)
		for i := range m.contextMenuVisible(len(cm.Items)) {
			row := y + geo.BodyY + i
			hits.addPart(overlay.Rect{X0: x, Y0: row, X1: x + geo.Width, Y1: row + 1}, z, depth, cm.ScrollFrom+i, partRow)
		}
		layers = append(layers, lipgloss.NewLayer(content).X(x).Y(y).Z(z).ID(id))
	}
	return layers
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
	c := overlay.ColorStyle(bg, rowBg)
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
