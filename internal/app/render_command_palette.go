package app

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
)

const (
	paletteInnerWidth = 64
	paletteMaxWidth   = 100
	paletteMaxVisible = 10

	paletteCategoryWidth = 46

	paletteCategorySessions = "Sessions"
)

var paletteHints = []overlay.Hint{
	{Key: hintListMove, Label: "move"},
	{Key: overlay.EnterGlyph, Label: "run"},
	{Key: PaletteKeybindToken, Label: "actions"},
	{Key: "@", Label: "state"},
	{Key: "esc", Label: "close"},
}

const (
	paletteActionsHint = 2
	paletteStateHint   = 3
)

func (m *OS) paletteFooter() []overlay.Hint {
	if m.prompt.req != nil {
		return m.promptFooter()
	}
	hints := slices.Clone(paletteHints)
	if !m.agentsSeen() {
		hints = slices.Delete(hints, paletteStateHint, paletteStateHint+1)
	}
	switch keybinds, _ := splitPaletteKeybinds(m.paletteList.Query.String()); {
	case m.fileSearch:
		hints = slices.Delete(hints, paletteActionsHint, paletteActionsHint+1)
	case keybinds:
		hints[paletteActionsHint] = overlay.Hint{Key: overlay.ShortKey(PaletteRebindKey), Label: "rebind"}
	}
	return hints
}

func (m *OS) paletteLayout(filtered []CommandPaletteItem) (width, rows int, hints []overlay.Hint) {
	width = m.panelWidth(m.paletteWantWidth(filtered))
	preferred := paletteMaxVisible
	if req := m.prompt.req; req != nil {
		preferred = min(paletteMaxVisible, max(len(req.Items), 1))
		if req.AllowOther {
			preferred = min(paletteMaxVisible, len(req.Items)+1)
		}
	}
	extra := paletteFieldRow(len(m.promptHead(width))) + 2
	if m.kitPaletteOn() {
		extra += 3
	}
	hints = m.paletteFooter()
	if len(filtered) == 0 && m.prompt.req == nil {
		hints = listRowHints(0, m.paletteList.Query.String())
	}
	rows, hints = m.kitPanelRows(preferred, extra, true, false, false, m.listHints(hints))
	return width, rows, hints
}

func paletteFieldRow(head int) int {
	if head == 0 {
		return 0
	}
	return head + 1
}

func (m *OS) paletteRows(items []CommandPaletteItem, grouped bool, visible int) []kit.PaletteRow {
	rows := m.kitPalette.rows[:0]
	selected := -1
	for i := range items {
		it := &items[i]
		if grouped && (i == 0 || it.Category != items[i-1].Category) {
			rows = append(rows, kit.PaletteRow{Item: -1, Header: it.Category})
		}
		if i == m.paletteList.Cursor {
			selected = len(rows)
		}
		rows = append(rows, kit.PaletteRow{Item: i, Match: it.Match})
	}
	m.kitPalette.rows = rows
	scroll := min(max(m.paletteList.Scroll, 0), max(len(rows)-visible, 0))
	if visible <= 0 {
		scroll = 0
	} else if selected >= 0 {
		top := selected
		if top > 0 && rows[top-1].Item < 0 {
			top--
		}
		scroll = max(min(scroll, top), selected-visible+1)
	}
	m.paletteList.Scroll = scroll
	return rows
}

func (m *OS) paletteWantWidth(items []CommandPaletteItem) int {
	if m.fileSearch {
		return paletteInnerWidth
	}
	if m.prompt.req == nil {
		items = m.allPaletteItems()
	} else if items == nil {
		items = m.promptRows()
	}
	kitRows := m.kitPaletteOn()
	catW := 0
	if !kitRows {
		catW = paletteCategoryColumns(items)
	}
	want := paletteInnerWidth
	for _, it := range items {
		if it.Setting || it.Keybind || it.Category == paletteCategorySessions {
			continue
		}
		if kitRows {
			want = max(want, kitPaletteRowWidth(it))
			continue
		}
		w := 2 + lipgloss.Width(printableTitle(it.Name)) + 1 + lipgloss.Width(it.Shortcut)
		if it.promptMark != promptMarkNone {
			w += 2
		}
		if catW > 0 {
			w += 2 + catW
		}
		want = max(want, w)
	}
	return min(want, paletteMaxWidth)
}

func paletteCategoryColumns(filtered []CommandPaletteItem) int {
	w := 0
	for i := range filtered {
		w = max(w, lipgloss.Width(filtered[i].Category))
	}
	return w
}

func (m *OS) renderCommandPalette() (string, overlay.Geometry, []overlayRowHit) {
	items := m.allPaletteItems()
	filtered := m.filteredPaletteItems()
	if len(filtered) > 0 && filtered[0].Bind == "theme_picker" && m.paletteList.Query.String() != "" {
		filtered = slices.Clone(filtered)
		current := theme.CurrentThemeID()
		if current == "" {
			current = theme.NoneID
		}
		filtered[0].Name += "   " + printableTitle(current) + " (current)   ↑↓ preview"
	}
	grouped := paletteGrouped(m.paletteList.Query.String()) && !m.fileSearch && m.prompt.req == nil

	pal := m.dialogUI(dialogKindPrompt)
	bg := pal.Surface

	width, visible, hints := m.paletteLayout(filtered)
	list := m.paletteRows(filtered, grouped, visible)
	metaW := 0
	if !grouped && width >= paletteCategoryWidth {
		metaW = paletteCategoryColumns(filtered)
	}

	count := ""
	_, command := commandLineQuery(m.paletteList.Query.String())
	if command && !m.fileSearch && m.prompt.req == nil && len(filtered) > visible {
		count = fmt.Sprintf("%d commands", len(filtered))
	} else if len(filtered) > 0 && len(list) > visible {
		kind := "commands"
		switch {
		case m.fileSearch:
			kind = "files"
		case m.prompt.req != nil:
			kind = "items"
		}
		total := paletteReachable(items, m.paletteList.Query.String())
		if m.fileSearch || m.prompt.req != nil {
			total = len(items)
		}
		count = fmt.Sprintf("%d of %d %s", len(filtered), total, kind)
		if len(count)+ui.Width(m.paletteList.Query.String())+8 > width {
			count = ""
		}
	}
	title := "Command Palette"
	if _, only := helpQuery(m.paletteList.Query.String()); only && !m.fileSearch && m.prompt.req == nil {
		title = "Search the help"
	}
	if m.fileSearch {
		title = "Search files"
		if m.fileSearchTruncated {
			title = "Search files (partial)"
		}
	}
	if _, command := commandLineQuery(m.paletteList.Query.String()); command && !m.fileSearch && m.prompt.req == nil {
		title = "Run a tuios command"
		visible = max(min(visible, len(list)), 1)
	}
	if m.kitPaletteOn() {
		if len(hints) == 0 && len(filtered) > 0 {
			hints = paletteHints[1:2]
		}
		return m.renderKitPalette(filtered, metaW, width, visible, hints, count, title, m.paletteEmpty(), pal)
	}
	before, at, after := m.paletteList.Query.Parts()
	fd := &kitpanel.Field{Before: before, At: at, After: after, Count: count, Idle: pal.Wait}
	req := m.prompt.req
	if req != nil {
		title = promptPanelTitle(req)
		fd.Hint = printableTitle(req.Placeholder)
	}
	head := m.promptHead(width)
	fieldY := paletteFieldRow(len(head))
	body := fieldY + 1

	var listLines []string
	start := m.paletteList.Scroll
	end := min(start+visible, len(list))
	if req == nil || req.Kind != session.PromptInput {
		body += 1 + visible
		if len(filtered) == 0 {
			empty := overlay.Empty{Message: m.paletteEmpty(), Hint: overlay.Hint{Key: "esc", Label: "close"}}
			if req != nil {
				empty = overlay.Empty{Message: "No matching items", Hint: overlay.Hint{Key: "esc", Label: "cancel"}}
			}
			listLines = empty.Lines(width, visible, bg, pal)
		} else {
			headerStyle := overlay.BoldStyle(bg, pal.FgDim, true)
			if pal.Depth == chromekit.Depth16 {
				headerStyle = overlay.BoldStyle(bg, theme.Readable(pal.Accent, bg), true)
			}
			for _, l := range list[start:end] {
				if l.Item < 0 {
					listLines = append(listLines, headerStyle.Render(overlay.Truncate(l.Header, width)))
					continue
				}
				st := chromekit.RowState{Cursor: l.Item == m.paletteList.Cursor && !pal.Wait, Focused: true}
				listLines = append(listLines, pal.Row(paletteRow(filtered[l.Item], st.Cursor, pal, width, metaW), width, st, bg))
			}
		}
	}

	p := kitpanel.Panel{Title: title, Width: width, Body: body, Hints: hints, Boxed: kitpanel.Boxed(pal)}
	var rows []overlayRowHit
	content, geo := m.drawKitPanel("palette", p, pal, func(f *ui.Frame, r kcell.Rect) {
		base := f.Style(kpSurface, 0)
		for i, l := range head {
			kitpanel.Text(f, r.X, r.Y+i, r.W, overlay.BoldText(bg, pal.Fg, true, l), base)
		}
		kitpanel.DrawField(f, kcell.Rect{X: r.X, Y: r.Y + fieldY, W: r.W, H: 1}, fd, pal)
		for i, l := range listLines {
			y := r.Y + fieldY + 2 + i
			kitpanel.Text(f, r.X, y, r.W, l, base)
			if start+i < end && list[start+i].Item >= 0 {
				rows = append(rows, m.paletteHit(list[start+i].Item, y, f.Rect().W))
			}
		}
	})
	return content, geo, rows
}

func (m *OS) kitPaletteOn() bool {
	return m.prompt.req == nil && !m.overlayUI().Framed
}

func (m *OS) paletteEmpty() string {
	if m.fileSearch {
		switch {
		case m.fileSearchScanning:
			return "Searching files..."
		case m.fileSearchErr != "":
			return m.fileSearchErr
		}
		return "No matching files"
	}
	if keybinds, rest := splitPaletteKeybinds(m.paletteList.Query.String()); keybinds {
		return keybindPaletteHint(rest)
	}
	if q, only := helpQuery(m.paletteList.Query.String()); only {
		return helpEmpty(q)
	}
	return "No matching commands"
}

func paletteRow(item CommandPaletteItem, selected bool, pal *chromekit.Palette, width, metaW int) string {
	bg := pal.Ground(chromekit.RowState{Cursor: selected, Focused: true}, pal.Surface)
	nameColor := pal.FgDim
	switch {
	case pal.Wait:
		nameColor = pal.FgMute
	case selected:
		nameColor = pal.Fg
	}

	right := ""
	rightW := 0
	if item.Shortcut != "" {
		right = overlay.Text(bg, pal.FgDim, item.Shortcut)
		rightW = lipgloss.Width(item.Shortcut)
	}
	if metaW > 0 {
		cat := overlay.Truncate(item.Category, metaW)
		right += overlay.PlainText(bg, "  ") +
			overlay.Text(bg, pal.FgMute, cat) +
			overlay.PlainText(bg, strings.Repeat(" ", metaW-lipgloss.Width(cat)))
		rightW += 2 + metaW
	}

	marker := "  "
	if selected {
		marker = chromekit.Sigil()
	}
	mark, markW := "", 0
	if item.promptMark != promptMarkNone {
		on, off := promptMarks()
		text, ink := off+" ", pal.FgMute
		if item.promptMark == promptMarkOn {
			text, ink = on+" ", theme.Readable(pal.Accent, bg)
		}
		mark, markW = overlay.BoldText(bg, ink, true, text), lipgloss.Width(text)
	}
	name := overlay.Truncate(printableTitle(item.Name), max(width-2-markW-rightW-kitColumnGap, 1))
	left := overlay.BoldText(bg, theme.Readable(pal.Accent, bg), true, marker) + mark +
		paletteRowName(name, item.AgentState, item.AgentSeen, item.AgentSubagents, item.Match, bg, nameColor, selected, pal)

	gap := max(width-lipgloss.Width(left)-rightW, kitColumnGap)
	return left + overlay.PlainText(bg, strings.Repeat(" ", gap)) + right
}

func paletteRowName(name, agentState string, doneSeen bool, running int, match []int, bg, nameColor color.Color, selected bool, pal *chromekit.Palette) string {
	nameStyle := overlay.BoldStyle(bg, nameColor, selected)
	glyph, glyphColor := agentMark(agentState, doneSeen, running, pal)
	glyphAt := -1
	if glyph != "" {
		glyphAt = strings.Index(name, glyph)
	}
	if glyphAt < 0 && len(match) == 0 {
		return nameStyle.Render(name)
	}

	hitStyle := overlay.BoldStyle(bg, theme.Readable(pal.Accent, bg), true).Underline(pal.Depth == chromekit.Depth16)
	var out strings.Builder
	for i, mi := 0, 0; i < len(name); {
		if i == glyphAt {
			out.WriteString(overlay.BoldText(bg, glyphColor, true, glyph))
			i += len(glyph)
			continue
		}
		for mi < len(match) && match[mi] < i {
			mi++
		}
		start := i
		hot := mi < len(match) && match[mi] == i
		for i < len(name) && i != glyphAt && (mi < len(match) && match[mi] == i) == hot {
			_, n := utf8.DecodeRuneInString(name[i:])
			i += n
			for mi < len(match) && match[mi] < i {
				mi++
			}
		}
		if hot {
			out.WriteString(hitStyle.Render(name[start:i]))
		} else {
			out.WriteString(nameStyle.Render(name[start:i]))
		}
	}
	return out.String()
}
