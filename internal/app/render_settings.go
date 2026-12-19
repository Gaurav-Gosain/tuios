package app

import (
	"image/color"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/textedit"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
)

const (
	settingsMaxInnerWidth = 80
	settingsVisibleRows   = 7

	settingsDescLines = 2
)

var settingsHints = []overlay.Hint{
	{Key: hintListMove, Label: "move"},
	{Key: "←→", Label: "change"},
	{Key: "tab", Label: "section"},
	{Key: "/", Label: "search"},
	{Key: "esc", Label: "close"},
}

var settingsPageHints = []overlay.Hint{
	{Key: hintListMove, Label: "move"},
	{Key: "←→", Label: "change"},
	{Key: "enter", Label: "open"},
	{Key: "esc", Label: "back"},
}

var settingsSearchHints = []overlay.Hint{
	{Key: hintListMove, Label: "move"},
	{Key: "←→", Label: "change"},
	{Key: "tab", Label: "go to tab"},
	{Key: "esc", Label: "clear search"},
}

func (m *OS) currentSettingsHints() []overlay.Hint {
	if m.settingsSearch.open {
		return settingsSearchHints
	}
	if len(m.settingsPages) > 0 {
		return settingsPageHints
	}
	if m.onAgentsTab() {
		if m.agentsPage.action != "" {
			return agentsActionHints
		}
		return agentsHints
	}
	return settingsHints
}

type settingsControl struct {
	width    int
	stepless bool
}

func (m *OS) settingsLayout(cats []settingsCategory) (width, rows int, hints []overlay.Hint) {
	return m.listOverlayLayout(m.settingsOverlay(cats, nil))
}

func (m *OS) renderSettings() (string, overlay.Geometry, []overlayRowHit) {
	return m.renderSettingsWith(m.settingsCategories())
}

func (m *OS) settingsOverlay(cats []settingsCategory, controls map[int]settingsControl) listOverlay {
	m.SettingsCategory = clampInt(m.SettingsCategory, 0, len(cats)-1)
	searching := m.settingsSearch.open
	items := cats[m.SettingsCategory].Items
	var hits []settingsHit
	if searching {
		items, hits = m.settingsSearchRows(cats)
	}
	m.settingsList.Cursor = clampInt(m.settingsList.Cursor, 0, max(len(items)-1, 0))

	tabs := make([]string, len(cats))
	preferred := settingsVisibleRows
	for i, c := range cats {
		tabs[i] = c.Name
		preferred = max(preferred, len(c.Items))
	}
	activeTab := m.SettingsCategory
	if searching && len(hits) > 0 {
		activeTab = hits[m.settingsList.Cursor].cat
	}

	title := "Settings"
	if m.ConfigReadOnly {
		title = "Settings (this session only)"
	}
	if len(m.settingsPages) > 0 && !searching {
		title += " › " + m.settingsPagePath()
	}

	pal := m.overlayUI()
	cfg := listOverlay{
		Kind:         "settings",
		Title:        title,
		Width:        settingsMaxInnerWidth,
		MaxVisible:   preferred,
		Count:        len(items),
		Selected:     m.settingsList.Cursor,
		Scroll:       &m.settingsList.Scroll,
		Hints:        m.currentSettingsHints(),
		Tabs:         tabs,
		Tab:          activeTab,
		DetailStyled: true,
		RenderRow: func(i int, selected bool, bg color.Color, pal chromekit.Palette, width int) string {
			var extra settingsRowExtra
			if searching {
				extra.tag = cats[hits[i].cat].Name
				if hits[i].field == settingsFieldLabel {
					extra.match = hits[i].pos
				}
			}
			line, control, stepless := m.settingsRow(items[i], selected, bg, pal, width, extra)
			if controls != nil {
				controls[i] = settingsControl{width: lipgloss.Width(control), stepless: stepless}
			}
			return line
		},
		DetailFor: func(width int) []string {
			if searching {
				return m.settingsSearchDescription(items, hits, cats, width, settingsDescLines, pal)
			}
			desc := ""
			if len(items) > 0 {
				desc = joinSentences(items[m.settingsList.Cursor].Desc, m.settingsDefaultNote(items[m.settingsList.Cursor]))
			}
			return settingsDescription(desc, width, settingsDescLines, pal)
		},
	}
	if searching {
		cfg.Search = true
		cfg.QueryParts = m.settingsSearch.query.Parts
		cfg.Status = settingsMatchCount(m.settingsSearch.query.String(), len(hits))
		cfg.Placeholder = "name, key, value or description"
		cfg.EmptyMsg = "No settings match"
		if strings.TrimSpace(m.settingsSearch.query.String()) == "" {
			cfg.EmptyMsg = "Type to search every tab"
		}
		cfg.EmptyHint = overlay.Hint{Key: "esc", Label: "clear search"}
	}
	return cfg
}

func (m *OS) renderSettingsWith(cats []settingsCategory) (string, overlay.Geometry, []overlayRowHit) {
	if len(cats) == 0 {
		return "", overlay.Geometry{}, nil
	}
	controls := map[int]settingsControl{}
	content, geo, rows := m.renderListOverlay(m.settingsOverlay(cats, controls))
	right := geo.BodyX + geo.InnerWidth - 1
	if theme.Depth() == chromekit.Depth16 {
		right++
	}
	for i := range rows {
		c, ok := controls[rows[i].Idx]
		if !ok {
			continue
		}
		y := rows[i].Rect.Y0
		x := right - c.width
		if c.stepless {
			rows[i].Inc = overlay.Rect{X0: x, Y0: y, X1: right, Y1: y + 1}
			continue
		}
		rows[i].Dec = overlay.Rect{X0: x, Y0: y, X1: x + 2, Y1: y + 1}
		rows[i].Inc = overlay.Rect{X0: right - 2, Y0: y, X1: right, Y1: y + 1}
	}
	return content, geo, rows
}

func settingsDescription(desc string, width, n int, pal chromekit.Palette) []string {
	return describeLines(desc, "", width, n, pal)
}

func describeLines(desc, indent string, width, n int, pal chromekit.Palette) []string {
	style := overlay.Style(pal.Surface).Foreground(pal.FgDim).Italic(true)
	avail := width - len(indent)
	wrapped := wrapPlain(desc, avail)
	out := make([]string, 0, n)
	for i := range n {
		text := ""
		switch {
		case i == n-1 && len(wrapped) > n:
			text = overlay.Truncate(strings.Join(wrapped[i:], " "), avail)
		case i < len(wrapped):
			text = wrapped[i]
		}
		out = append(out, style.Render(indent+text))
	}
	return out
}

func (m *OS) settingsRow(item settingItem, selected bool, bg color.Color, pal chromekit.Palette, width int, extra ...settingsRowExtra) (string, string, bool) {
	var ex settingsRowExtra
	if len(extra) > 0 {
		ex = extra[0]
	}
	marker := "  "
	if selected {
		marker = "› "
	}

	stepless := item.Control == controlBool || item.Control == controlColor || item.Control == controlStatus
	var control string
	switch item.Control {
	case controlStatus:
		ink := pal.FgDim
		if item.ink != nil {
			ink = item.ink(pal)
		}
		control = overlay.Style(bg).Foreground(theme.ReadableAt(ink, bg, theme.ContrastFloor)).Bold(selected).
			Render(overlay.Truncate(item.value(m), max(width/2, 6)))
	case controlBool:
		control = overlay.Toggle(item.boolVal(m), selected, bg, pal)
	case controlString:
		control = m.settingsStringControl(item, selected, bg, pal, width)
	case controlColor:
		control = m.settingsColorControl(item, selected, bg, pal, width)
	default:
		if selected && m.SettingsEditingNumber() {
			control = m.settingsNumberEditor(item, bg, pal, width)
			break
		}
		control = overlay.Cycler(overlay.Truncate(item.value(m), max(width/2, 6)), selected, bg, pal)
		if item.meter != nil {
			control = settingsMeter(item.meter(m), selected, bg, pal) + control
		}
	}

	labelColor := pal.Fg
	if !selected {
		labelColor = pal.FgDim
	}
	avail := max(width-lipgloss.Width(control)-2-kitColumnGap, 1)
	changed := ""
	if m.settingDiffers(item) {
		changed = " •"
		if chromekit.UseASCII() {
			changed = " *"
		}
		avail = max(avail-lipgloss.Width(changed), 1)
	}
	tag := ""
	if ex.tag != "" {
		tag = "  " + ex.tag
		if lipgloss.Width(item.Label)+lipgloss.Width(tag) > avail {
			tag = ""
		}
	}
	aside := ""
	if item.Aside != "" && ex.tag == "" {
		aside = "  " + item.Aside
		if lipgloss.Width(item.Label)+lipgloss.Width(aside) > avail {
			aside = ""
		}
	}
	label := overlay.Truncate(item.Label, avail)
	left := overlay.Style(bg).Foreground(theme.ReadableAt(pal.Accent, bg, theme.MarkFloor)).Bold(true).Render(marker) +
		launcherRowName(label, ex.match, bg, labelColor, selected, pal)
	if changed != "" {
		left += overlay.Style(bg).Foreground(theme.ReadableAt(pal.Accent, bg, theme.MarkFloor)).Render(changed)
	}
	if tag != "" {
		left += overlay.Style(bg).Foreground(pal.FgMute).Render(tag)
	}
	if aside != "" {
		left += overlay.Style(bg).Foreground(pal.FgDim).Render(aside)
	}

	gap := max(width-lipgloss.Width(left)-lipgloss.Width(control), kitColumnGap)
	return left + overlay.Style(bg).Render(strings.Repeat(" ", gap)) + control, control, stepless
}

const settingsNumberEditorCells = 14

func (m *OS) settingsNumberEditor(item settingItem, bg color.Color, pal chromekit.Palette, width int) string {
	lo, hi, ok := m.SettingsEditNumberRange()
	if !ok {
		return overlay.Cycler(m.settingsEdit.String(), true, bg, pal)
	}
	value, typed := m.SettingsEditNumberValue()
	if !typed {
		value = clampInt(settingsNumberOf(item.value(m)), lo, hi)
	}

	field := settingsCaretText(&m.settingsEdit, width)

	bracket := overlay.Style(bg).Foreground(pal.AccentBright)
	ends := overlay.Style(bg).Foreground(pal.FgMute)
	body := bracket.Render("[ ") +
		overlay.Style(bg).Foreground(pal.Fg).Render(field) +
		bracket.Render(" ]")

	slider := settingsNumberSlider(value, lo, hi, bg, pal)
	full := ends.Render(strconv.Itoa(lo)+" ") + slider + ends.Render(" "+strconv.Itoa(hi)+" ") + body
	if lipgloss.Width(full) <= max(width-6, 8) {
		return full
	}
	if compact := slider + " " + body; lipgloss.Width(compact) <= max(width-6, 8) {
		return compact
	}
	return body
}

func settingsNumberSlider(value, lo, hi int, bg color.Color, pal chromekit.Palette) string {
	track, thumb := settingsMeterGlyphs()
	handle := "\u25cf"
	if chromekit.UseASCII() {
		handle = "#"
	}
	at := 0
	if hi > lo {
		at = int(float64(value-lo)/float64(hi-lo)*float64(settingsNumberEditorCells-1) + 0.5)
	}
	at = clampInt(at, 0, settingsNumberEditorCells-1)

	var b strings.Builder
	for i := range settingsNumberEditorCells {
		switch {
		case i == at:
			b.WriteString(overlay.Style(bg).Foreground(pal.AccentBright).Render(handle))
		case i < at:
			b.WriteString(overlay.Style(bg).Foreground(pal.Accent).Render(track))
		default:
			b.WriteString(overlay.Style(bg).Foreground(pal.FgMute).Render(thumb))
		}
	}
	return b.String()
}

func (m *OS) settingsColorControl(item settingItem, selected bool, bg color.Color, pal chromekit.Palette, width int) string {
	val := item.value(m)
	unset := val == item.Unset

	fg := pal.Fg
	if !selected || unset {
		fg = pal.FgDim
	}
	text := overlay.Truncate(val, min(20, max(width/2, 6)))

	bracketColor := pal.FgMute
	if selected {
		bracketColor = pal.AccentBright
	}
	bracket := overlay.Style(bg).Foreground(bracketColor)

	out := bracket.Render("[ ")
	if item.swatch != nil {
		out += colorSwatch(item.swatch(bg, &m.Settings), bg) + overlay.Style(bg).Render(" ")
	}
	return out + overlay.Style(bg).Foreground(fg).Italic(unset).Render(text) + bracket.Render(" ]")
}

func (m *OS) settingsStringControl(item settingItem, selected bool, bg color.Color, pal chromekit.Palette, width int) string {
	editing := m.SettingsEditing && selected
	val := item.value(m)
	if editing {
		val = m.settingsEdit.String()
	}

	fg := pal.Fg
	if !selected {
		fg = pal.FgDim
	}
	text, italic := val, false
	if val == "" && !editing {
		text, italic, fg = item.Unset, true, pal.FgDim
	}
	if editing {
		text = settingsCaretText(&m.settingsEdit, min(30, max(width/2, 6)))
	} else {
		text = overlay.Truncate(text, min(30, max(width/2, 6)))
	}

	bracketColor := pal.FgMute
	if selected {
		bracketColor = pal.AccentBright
	}
	bracket := overlay.Style(bg).Foreground(bracketColor)
	return bracket.Render("[ ") +
		overlay.Style(bg).Foreground(fg).Italic(italic).Render(text) +
		bracket.Render(" ]")
}

const settingsMeterCells = 6

func settingsMeter(fraction float64, selected bool, bg color.Color, pal chromekit.Palette) string {
	if math.IsNaN(fraction) {
		fraction = 0
	}
	fraction = min(max(fraction, 0), 1)
	filled := min(max(int(fraction*float64(settingsMeterCells)+0.5), 0), settingsMeterCells)
	if filled == 0 && fraction > 0 {
		filled = 1
	}

	on, off := settingsMeterGlyphs()
	inkOn, inkOff := pal.Accent, pal.FgMute
	if !selected {
		inkOn = pal.FgDim
	}
	return overlay.Style(bg).Foreground(inkOn).Render(strings.Repeat(on, filled)) +
		overlay.Style(bg).Foreground(inkOff).Render(strings.Repeat(off, settingsMeterCells-filled)) +
		overlay.Style(bg).Render(" ")
}

func settingsMeterGlyphs() (on, off string) {
	if chromekit.UseASCII() {
		return "=", "-"
	}
	return "\u2501", "\u2500"
}

func settingsCaretText(l *textedit.Line, room int) string {
	bar := "▏"
	if chromekit.UseASCII() {
		bar = "_"
	}
	before, at, after := l.Parts()
	for before != "" && ansi.StringWidth(before)+1 > room {
		_, size := utf8.DecodeRuneInString(before)
		before = before[size:]
	}
	rest := ansi.Truncate(at+after, max(room-ansi.StringWidth(before)-1, 0), "")
	return before + bar + rest
}
