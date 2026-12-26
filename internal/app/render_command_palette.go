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

func (m *OS) paletteLayout() (width, rows int, hints []overlay.Hint) {
	width = m.panelWidth(m.paletteWantWidth())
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
	rows, hints = m.kitPanelRows(preferred, extra, true, false, false, m.listHints(m.paletteFooter()))
	return width, rows, hints
}

func paletteFieldRow(head int) int {
	if head == 0 {
		return 0
	}
	return head + 1
}

type paletteLine struct {
	item   int
	header string
}

func paletteLines(filtered []CommandPaletteItem, grouped bool) []paletteLine {
	lines := make([]paletteLine, 0, len(filtered)+16)
	for i, it := range filtered {
		if grouped && (i == 0 || it.Category != filtered[i-1].Category) {
			lines = append(lines, paletteLine{item: -1, header: it.Category})
		}
		lines = append(lines, paletteLine{item: i})
	}
	return lines
}

func paletteScroll(scroll int, lines []paletteLine, selected, visible int) int {
	n := len(lines)
	if visible <= 0 || n <= visible {
		return 0
	}
	row := -1
	for i, l := range lines {
		if l.item == selected {
			row = i
			break
		}
	}
	scroll = min(max(scroll, 0), n-visible)
	if row < 0 {
		return scroll
	}
	top := row
	if top > 0 && lines[top-1].item < 0 {
		top--
	}
	if top < scroll {
		scroll = top
	}
	if row >= scroll+visible {
		scroll = row - visible + 1
	}
	return min(max(scroll, 0), n-visible)
}

func (m *OS) paletteWantWidth() int {
	if m.fileSearch {
		return paletteInnerWidth
	}
	var items []CommandPaletteItem
	if req := m.prompt.req; req != nil {
		items = m.filteredPaletteItems()
	} else {
		items = m.allPaletteItems()
	}
	catW := 0
	for _, it := range items {
		catW = max(catW, lipgloss.Width(it.Category))
	}
	want := paletteInnerWidth
	kitRows := m.kitPaletteOn()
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

func paletteMetaWidth(filtered []CommandPaletteItem, grouped bool, width int) int {
	if grouped || width < paletteCategoryWidth {
		return 0
	}
	w := 0
	for _, it := range filtered {
		w = max(w, lipgloss.Width(it.Category))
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

	width, visible, hints := m.paletteLayout()
	list := paletteLines(filtered, grouped)
	m.paletteList.Scroll = paletteScroll(m.paletteList.Scroll, list, m.paletteList.Cursor, visible)
	metaW := paletteMetaWidth(filtered, grouped, width)

	var lines []string
	head := m.promptHead(width)
	for _, l := range head {
		lines = append(lines, overlay.BoldText(bg, pal.Fg, true, l))
	}

	count := ""
	if len(filtered) > 0 && len(list) > visible {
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
	}
	title := "Command Palette"
	if m.fileSearch {
		title = "Search files"
		if m.fileSearchTruncated {
			title = "Search files (partial)"
		}
	}
	if strings.HasPrefix(m.paletteList.Query.String(), ":") && m.prompt.req == nil {
		title = "Run a tuios command"
		visible = max(min(visible, len(list)), 1)
	}
	if m.kitPaletteOn() {
		return m.renderKitPalette(filtered, grouped, width, visible, hints, count, title, m.paletteEmpty(), pal)
	}
	before, at, after := m.paletteList.Query.Parts()
	fd := &kitpanel.Field{Before: before, At: at, After: after, Count: count, Idle: pal.Wait}
	req := m.prompt.req
	if req != nil {
		title = promptPanelTitle(req)
		fd.Hint = printableTitle(req.Placeholder)
	}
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
				if l.item < 0 {
					listLines = append(listLines, headerStyle.Render(overlay.Truncate(l.header, width)))
					continue
				}
				st := chromekit.RowState{Cursor: l.item == m.paletteList.Cursor && !pal.Wait, Focused: true}
				listLines = append(listLines, pal.Row(paletteRow(filtered[l.item], st.Cursor, pal, width, metaW), width, st, bg))
			}
		}
	}

	p := kitpanel.Panel{Title: title, Width: width, Body: body, Hints: hints, Boxed: kitpanel.Boxed(pal)}
	content, geo := m.drawKitPanel("palette", p, pal, func(f *ui.Frame, r kcell.Rect) {
		base := f.Style(kpSurface, 0)
		for i, l := range lines {
			kitpanel.Text(f, r.X, r.Y+i, r.W, l, base)
		}
		kitpanel.DrawField(f, kcell.Rect{X: r.X, Y: r.Y + fieldY, W: r.W, H: 1}, fd, pal)
		for i, l := range listLines {
			kitpanel.Text(f, r.X, r.Y+fieldY+2+i, r.W, l, base)
		}
	})

	var rows []overlayRowHit
	if len(filtered) > 0 && len(listLines) > 0 {
		for i, l := range list[start:end] {
			if l.item < 0 {
				continue
			}
			rowY := geo.BodyY + fieldY + 2 + i
			rows = append(rows, overlayRowHit{
				Rect:  overlay.Rect{X0: 0, Y0: rowY, X1: geo.Width, Y1: rowY + 1},
				Idx:   l.item,
				Focus: l.item == m.paletteList.Cursor,
			})
		}
	}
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
	var out, run strings.Builder
	hot := false
	flush := func() {
		if run.Len() == 0 {
			return
		}
		if hot {
			out.WriteString(hitStyle.Render(run.String()))
		} else {
			out.WriteString(nameStyle.Render(run.String()))
		}
		run.Reset()
	}

	mi := 0
	for i := 0; i < len(name); {
		for mi < len(match) && match[mi] < i {
			mi++
		}
		if i == glyphAt {
			flush()
			hot = false
			out.WriteString(overlay.BoldText(bg, glyphColor, true, glyph))
			i += len(glyph)
			continue
		}
		_, size := utf8.DecodeRuneInString(name[i:])
		lit := mi < len(match) && match[mi] == i
		if lit != hot {
			flush()
			hot = lit
		}
		run.WriteString(name[i : i+size])
		i += size
	}
	flush()
	return out.String()
}
