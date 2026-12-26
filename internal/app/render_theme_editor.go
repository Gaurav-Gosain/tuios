package app

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
)

const themeEditorWidth = 56

const (
	themeEditorLabelW  = 17
	themeEditorSourceW = 19
	themeEditorHexW    = 8
)

var themeEditorHints = []overlay.Hint{
	{Key: overlay.EnterGlyph, Label: "pick"},
	{Key: "e", Label: "type"},
	{Key: "x", Label: "reset"},
	{Key: "f", Label: "fix contrast", Priority: overlay.HintOptional},
	{Key: "u", Label: "undo"},
	{Key: "^s", Label: "save"},
	{Key: "tab", Label: "next tab", Priority: overlay.HintOptional},
	{Key: "space", Label: "hide", Priority: overlay.HintOptional},
	{Key: "esc", Label: "close"},
}

var themeEditorTypingHints = []overlay.Hint{
	{Key: overlay.EnterGlyph, Label: "use"},
	{Key: "tab", Label: "complete"},
	{Key: "esc", Label: "cancel"},
}

type themeEditorLine struct {
	heading string
	row     int
}

func themeEditorLines(rows []themeEditorRow) []themeEditorLine {
	var out []themeEditorLine
	group := ""
	for i, r := range rows {
		if r.group != group {
			if group != "" {
				out = append(out, themeEditorLine{row: -1})
			}
			group = r.group
			out = append(out, themeEditorLine{heading: group, row: -1})
		}
		out = append(out, themeEditorLine{row: i})
	}
	return out
}

func (m *OS) themeEditorPlace() (x, y, w, h int) {
	rw, rh := m.GetRenderWidth(), m.GetRenderHeight()
	inner := m.panelWidth(themeEditorWidth)
	w = min(inner+2*chromekit.DefaultPanelPadding, rw)
	r := m.viewReserve()
	y = min(r.Top, max(rh-1, 0))
	h = max(rh-r.Top-r.Bottom, 1)
	switch {
	case m.GetRightMargin() > 0 && m.PaneLeft() == 0:
		x = 0
	case m.PaneLeft() > 0 && m.GetRightMargin() == 0:
		x = max(rw-w, 0)
	default:
		x = max(rw-w-m.GetRightMargin(), 0)
	}
	return x, y, w, h
}

func (m *OS) renderThemeEditor() *lipgloss.Layer {
	st := &m.themeEditor
	pal := m.overlayUI()
	x, y, w, h := m.themeEditorPlace()
	z := m.overlayZ("themeeditor")
	if st.hidden {
		chip := overlay.Chip(" Theme editor: press space to show it ", pal.Accent, pal.PillFg)
		return lipgloss.NewLayer(chip).X(x).Y(y).Z(z).ID("themeeditor")
	}

	inner := max(w-2*chromekit.DefaultPanelPadding, 10)
	hints := themeEditorHints
	if st.typingOn {
		hints = themeEditorTypingHints
	}
	hints = m.listHints(hints)
	boxed := kitpanel.Boxed(pal)
	notes := m.themeEditorNotes(inner, pal)
	bodyRows := max(h-kitpanel.Chrome(true, false, true, len(hints) > 0, boxed), 1)
	listRows := max(bodyRows-len(notes), 1)

	rows := m.themeEditorRows()
	lines := themeEditorLines(rows)
	cursorLine := 0
	for i, l := range lines {
		if l.row == st.lists[st.tab].Cursor {
			cursorLine = i
		}
	}
	scroll := &st.lists[st.tab].Scroll
	if cursorLine < *scroll {
		*scroll = cursorLine
		if *scroll > 0 && lines[*scroll-1].heading != "" {
			*scroll--
		}
	}
	if cursorLine >= *scroll+listRows {
		*scroll = cursorLine - listRows + 1
	}
	*scroll = max(0, min(*scroll, max(len(lines)-listRows, 0)))

	var body []string
	var hits []overlayRowHit
	for i := *scroll; i < len(lines) && len(body) < listRows; i++ {
		l := lines[i]
		switch {
		case l.heading != "":
			body = append(body, themeEditorInk(pal.Surface, pal.FgDim, l.heading, true))
		case l.row < 0:
			body = append(body, "")
		default:
			hits = append(hits, overlayRowHit{Idx: l.row, Focus: l.row == st.lists[st.tab].Cursor})
			hits[len(hits)-1].Rect.Y0 = len(body)
			body = append(body, m.themeEditorRowLine(rows[l.row], l.row == st.lists[st.tab].Cursor, inner, pal))
		}
	}
	body = append(body, make([]string, max(listRows-len(body), 0))...)
	body = append(body, notes...)

	title := "Edit theme: " + st.draft.ID
	if m.themeEditorDirty() {
		title += " *"
	}
	p := kitpanel.Panel{Title: title, Width: inner, Body: bodyRows, Hints: hints, Boxed: boxed, Tabs: themeEditorTabs[:], Tab: st.tab}
	content, geo := m.drawKitPanel("themeeditor", p, pal, func(f *ui.Frame, r kcell.Rect) {
		base := f.Style(kpSurface, 0)
		for i, l := range body {
			kitpanel.Text(f, r.X, r.Y+i, r.W, l, base)
		}
	})
	for i := range hits {
		y0 := geo.BodyY + hits[i].Rect.Y0
		hits[i].Rect = overlay.Rect{X0: geo.BodyX, Y0: y0, X1: geo.BodyX + inner, Y1: y0 + 1}
	}
	m.addOverlayPanel(overlayPanelHit{Kind: "themeeditor", OriginX: x, OriginY: y, Z: z, Geo: geo, Rows: hits})
	return lipgloss.NewLayer(content).X(x).Y(y).Z(z).ID("themeeditor")
}

func (m *OS) themeEditorNotes(width int, pal *chromekit.Palette) []string {
	st := &m.themeEditor
	var out []string
	note := func(s string, ink color.Color) {
		out = append(out, themeEditorInk(pal.Surface, ink, overlay.Truncate(s, width), false))
	}
	if st.err != nil {
		note("! "+st.err.Error(), pal.Warn)
	}
	switch st.tab {
	case themeEditorTabPane:
		note("Programs in panes use these colours.", pal.FgMute)
	case themeEditorTabQuick:
		note("The rest of the chrome follows these colours.", pal.FgMute)
	}
	if clash := m.themeEditorClash256(); clash != "" {
		note("! "+clash, pal.Warn)
	}
	if row, ok := m.themeEditorRowAt(); ok {
		if floor, ground := m.themeEditorFloor(row); floor > 0 && ground != nil {
			if c := m.themeEditorColour(row); c != nil && themeEditorRatio(c, ground) < floor {
				note("! Press f to fix contrast.", pal.Warn)
			}
		}
		if line := m.themeEditorSpecimen(row, width, pal); line != "" {
			out = append(out, line)
		}
	}
	if !st.live {
		note("This client shows the colours here only.", pal.FgMute)
	}
	if st.typingOn {
		before, at, after := st.typing.Parts()
		field := themeEditorInk(pal.Card, pal.Fg, " ", false) +
			overlay.FieldLine(before, at, after, max(lipgloss.Width(before+at+after)+1, 1), pal.Card, pal.Fg) +
			themeEditorInk(pal.Card, pal.Fg, " ", false)
		out = append(out, themeEditorInk(pal.Surface, pal.FgDim, "Value: ", false)+field)
	}
	return out
}

func (m *OS) themeEditorRowLine(row themeEditorRow, cursor bool, width int, pal *chromekit.Palette) string {
	st := chromekit.RowState{Cursor: cursor, Focused: true}
	ground := pal.Ground(st, pal.Surface)
	marker := "  "
	labelInk := pal.FgDim
	if cursor {
		marker, labelInk = "› ", pal.Fg
	}
	c := m.themeEditorColour(row)
	swatchBg, hex := ground, "none"
	switch {
	case row.dark:
		hex = "no"
		if st := &m.themeEditor; st.resolved != nil && st.resolved.Dark {
			hex = "yes"
		}
	case c != nil && !chromekit.IsNoColor(c):
		swatchBg, hex = c, chromekit.Hex(toRGBA(c))
	}
	label := overlay.Truncate(row.label, themeEditorLabelW-1)
	source := overlay.Truncate(m.themeEditorSource(row), themeEditorSourceW-1)

	var b strings.Builder
	b.WriteString(themeEditorInk(ground, labelInk, marker+fitLine(label, themeEditorLabelW), false))
	b.WriteString(themeEditorInk(swatchBg, nil, "  ", false))
	b.WriteString(themeEditorInk(ground, nil, " ", false))
	b.WriteString(themeEditorInk(ground, pal.FgMute, fitLine(source, themeEditorSourceW), false))
	b.WriteString(themeEditorInk(ground, pal.FgDim, fitLine(hex, themeEditorHexW), false))
	if floor, on := m.themeEditorFloor(row); floor > 0 && on != nil && c != nil && !chromekit.IsNoColor(c) {
		ratio := themeEditorRatio(c, on)
		badge := fmt.Sprintf("%.1f:1", ratio)
		if ratio >= 10 {
			badge = fmt.Sprintf("%.0f:1", ratio)
		}
		if ratio < floor {
			b.WriteString(themeEditorInk(ground, pal.Warn, "! "+badge, true))
		} else {
			b.WriteString(themeEditorInk(ground, pal.FgMute, "  "+badge, false))
		}
	}
	return pal.Row(b.String(), width, st, pal.Surface)
}

//go:noinline
func themeEditorInk(ground, ink color.Color, s string, bold bool) string {
	st := overlay.Style(ground)
	if ink != nil {
		st = st.Foreground(ink)
	}
	if bold {
		st = st.Bold(true)
	}
	return st.Render(s)
}

func (m *OS) themeEditorSpecimen(row themeEditorRow, width int, pal *chromekit.Palette) string {
	if row.fixed || row.dark || row.pane >= 0 {
		return ""
	}
	switch row.role {
	case theme.RoleSurface, theme.RoleCanvas, theme.RolePanel, theme.RoleCard,
		theme.RoleDockGround, theme.RoleRailGround, theme.RoleRule:
		return ""
	}
	c := m.themeEditorColour(row)
	if c == nil || chromekit.IsNoColor(c) {
		return ""
	}
	chip := overlay.Chip(" "+strings.ToLower(row.label)+" ", c, theme.ContrastText(c))
	return themeEditorInk(pal.Surface, pal.FgMute, "Sample ", false) + chip
}

func (m *OS) themeEditorClash256() string {
	if theme.Depth() != chromekit.Depth256 || m.themeEditor.resolved == nil {
		return ""
	}
	type seenAt struct {
		label string
		rgb   color.RGBA
	}
	seen := map[color.RGBA]seenAt{}
	for _, r := range themeEditorRoleRows {
		switch r.role {
		case theme.RoleSuccess, theme.RoleWarning, theme.RoleError, theme.RoleInfo:
		default:
			continue
		}
		c := m.themeEditorColour(r)
		if c == nil {
			continue
		}
		rgb, key := toRGBA(c), toRGBA(chromekit.To256(c))
		if other, ok := seen[key]; ok && other.rgb != rgb {
			return other.label + " and " + r.label + " look the same at 256 colours."
		}
		seen[key] = seenAt{r.label, rgb}
	}
	return ""
}
