package app

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

const (
	navigatorWidth      = 160
	navigatorRowsWanted = 40
	navigatorListMin    = 28
	navigatorListMax    = 64
	navigatorPreviewMin = 24
	navigatorChrome     = 5
	navigatorListTop    = 4
	navigatorMarginRows = 1
)

func (m *OS) navigatorHints() []overlay.Hint {
	if m.navGrid() && !m.navigator.searching {
		return []overlay.Hint{{Key: "arrows", Label: "move"}, {Key: overlay.EnterGlyph, Label: "go"}, {Key: "/", Label: "search"}, {Key: "v", Label: "layout"}, {Key: "esc", Label: "close"}}
	}
	if m.navigator.searching {
		return []overlay.Hint{
			{Key: overlay.EnterGlyph, Label: "go"},
			{Key: hintListMove, Label: "move"},
			{Key: "esc", Label: "stop search"},
		}
	}
	hints := []overlay.Hint{
		{Key: overlay.EnterGlyph, Label: "go"},
		{Key: "/", Label: "search"},
		{Key: hintListMoveLetters, Label: "move"},
	}
	if !m.navFlat() {
		hints = append(hints, overlay.Hint{Key: "h/l", Label: "fold"})
	}
	hints = append(hints,
		overlay.Hint{Key: navigatorMenuKey, Label: "menu"},
		overlay.Hint{Key: "m", Label: "mark"},
	)
	if m.navigator.mark != nil {
		hints = append(hints, overlay.Hint{Key: "p", Label: "move here"})
	}
	if len(m.navigator.undo) > 0 {
		hints = append(hints, overlay.Hint{Key: "u", Label: "undo"})
	}
	hints = append(hints,
		overlay.Hint{Key: "x", Label: "close row"},
		overlay.Hint{Key: "0-9", Label: "jump"},
		overlay.Hint{Key: "v", Label: "layout"},
	)
	label := "close"
	if m.navigator.mark != nil {
		label = "unmark"
	}
	return append(hints, overlay.Hint{Key: "esc", Label: label})
}

func (m *OS) navigatorGeometry() (width, listW, previewW, lines int, hints []overlay.Hint) {
	width = m.panelWidth(navigatorWidth)
	lines, hints = m.kitPanelRows(navigatorRowsWanted, navigatorChrome+2*navigatorMarginRows, true, false, false, m.listHints(m.navigatorHints()))
	listW = max(width-2, 1)
	if width-5-navigatorListMin >= navigatorPreviewMin {
		listW = min(max(width*2/5, navigatorListMin), navigatorListMax)
		previewW = width - listW - 5
	}
	return width, listW, previewW, lines, hints
}

func (m *OS) navItemLines() int {
	if m.navCards() {
		return 2
	}
	return 1
}

func (m *OS) navigatorVisibleRows() int {
	if m.navGrid() {
		return m.gridSize(m.NavigatorRowCount()).capacity()
	}
	_, _, _, lines, _ := m.navigatorGeometry()
	return max(lines/m.navItemLines(), 1)
}

func (m *OS) renderNavigator() (string, overlay.Geometry, []overlayRowHit) {
	pal := m.overlayUI()
	bg := pal.Surface
	nav := &m.navigator
	width, listW, previewW, lines, hints := m.navigatorGeometry()
	itemH := m.navItemLines()
	visible := max(lines/itemH, 1)
	rows := m.navigatorRows()
	if m.navGrid() && len(rows) > 0 && width >= 8 && lines >= 1 {
		return m.renderNavigatorGrid(rows, width, lines, hints)
	}
	nav.gridVisible = nil
	nav.list.Fit(len(rows), visible)

	m.navigatorSessionColors()

	list := make([]string, 0, lines)
	end := min(nav.list.Scroll+visible, len(rows))
	for i := nav.list.Scroll; i < end; i++ {
		st := chromekit.RowState{Cursor: i == nav.list.Cursor, Focused: !nav.searching}
		label := ""
		if !nav.searching {
			label = " "
			if key := navQuickKey(i - nav.list.Scroll); key != "" {
				label = key
			}
		}
		for _, l := range m.navigatorItem(rows[i], st, listW, label, pal) {
			list = append(list, pal.Row(l, listW, st, bg))
		}
	}
	if len(rows) == 0 {
		msg := "No pane matches"
		if !m.navSearch() {
			msg = "No sessions"
		}
		empty := overlay.Empty{Message: msg, Hint: overlay.Hint{Key: "esc", Label: "close"}}
		list = append(list, empty.Lines(listW, lines, bg, pal)...)
	}
	for len(list) < lines {
		list = append(list, overlay.PlainText(bg, strings.Repeat(" ", listW)))
	}
	list = list[:lines]
	footer := m.navigatorFooter()
	listBox := overlay.Box{
		Title: "Panes", Note: m.navigatorListNote(), Footer: footer,
		Width: listW, Lines: list, Active: !nav.searching,
	}.Render(bg, pal)

	body := []string{}
	body = append(body, overlay.Box{
		Title: "Search", Note: m.navigatorCount(rows),
		Width: width - 2, Lines: []string{m.navigatorSearchLine(width-2, bg, pal)},
		Active: nav.searching,
	}.Render(bg, pal)...)

	if previewW > 0 {
		var preview []string
		if len(rows) > 0 {
			preview = m.navigatorPreview(rows[nav.list.Cursor], previewW, lines, bg, pal)
			preview = m.navigatorLanding(preview, previewW, lines, bg, pal)
		}
		for len(preview) < lines {
			preview = append(preview, "")
		}
		previewBox := overlay.Box{Title: "Preview", Width: previewW, Lines: preview[:lines]}.Render(bg, pal)
		gap := overlay.PlainText(bg, " ")
		for i := range listBox {
			body = append(body, listBox[i]+gap+previewBox[i])
		}
	} else {
		body = append(body, listBox...)
	}

	content, geo := m.kitLinesPanel("navigator", "Navigator", width, body, hints, "")
	hits := make([]overlayRowHit, 0, end-nav.list.Scroll)
	for i := nav.list.Scroll; i < end; i++ {
		y := geo.BodyY + navigatorListTop + (i-nav.list.Scroll)*itemH
		hits = append(hits, overlayRowHit{
			Rect:  overlay.Rect{X0: 0, Y0: y, X1: geo.BodyX + 1 + listW, Y1: y + itemH},
			Idx:   i,
			Focus: i == nav.list.Cursor,
		})
	}
	return content, geo, hits
}

func (m *OS) navigatorListNote() string {
	if m.navSearch() {
		return "results"
	}
	return m.navigator.layout
}

func (m *OS) navigatorSessionColors() {
	names := make([]string, 0, len(m.navigator.sessions))
	for _, s := range m.navigator.sessions {
		if s.Host == "" {
			names = append(names, s.Name)
		}
	}
	m.refreshSessionColors(names)
}

func (m *OS) navigatorCount(rows []navRow) string {
	total := 0
	for _, s := range m.navigator.sessions {
		total += max(len(s.Panes), s.Count)
	}
	if !m.navSearch() {
		return fmt.Sprintf("%d/%d", total, total)
	}
	n := 0
	for _, r := range rows {
		if r.Kind == navRowPane {
			n++
		} else {
			n += m.navigator.sessions[r.Session].Count
		}
	}
	return fmt.Sprintf("%d/%d", n, total)
}

func (m *OS) navigatorSearchLine(width int, bg color.Color, pal *chromekit.Palette) string {
	nav := &m.navigator
	sigil := overlay.PlainText(bg, " ") + overlay.BoldText(bg, chromekit.Readable(pal.AccentBright, bg), true, chromekit.FieldSigil())
	room := max(width-3, 1)
	query := nav.list.Query.String()
	switch {
	case nav.searching && query == "":
		return sigil + overlay.Cursor(" ", bg, pal.Fg) + overlay.Text(bg, pal.FgMute, overlay.Truncate("Type a name, a folder, a command or screen text", max(room-1, 1)))
	case nav.searching:
		before, at, after := nav.list.Query.Parts()
		return sigil + overlay.FieldLine(before, at, after, room, bg, pal.Fg)
	case query != "":
		return sigil + overlay.Text(bg, pal.Fg, overlay.Truncate(query, room))
	}
	hint := "Press / to search names, folders, commands and screen text"
	if room < len(hint) {
		hint = "Press / to search panes"
	}
	return sigil + overlay.Text(bg, pal.FgMute, overlay.Truncate(hint, room))
}

type navInks struct {
	ground                   color.Color
	fg, dim, mute, edge      color.Color
	command, current, accent color.Color
	hitFg                    color.Color
	hitUnderline             bool
}

func navRowInks(ground color.Color, pal *chromekit.Palette) navInks {
	return navInks{
		ground:       ground,
		fg:           chromekit.ReadableAt(pal.Fg, ground, chromekit.ContrastFloor),
		dim:          chromekit.ReadableAt(pal.FgDim, ground, chromekit.ContrastFloor),
		mute:         chromekit.ReadableAt(pal.FgMute, ground, chromekit.MarkFloor),
		edge:         chromekit.ReadableAt(pal.FgMute, ground, chromekit.MarkFloor),
		command:      theme.Readable(pal.Info, ground),
		current:      theme.Readable(pal.Success, ground),
		accent:       theme.Readable(pal.Accent, ground),
		hitFg:        theme.Readable(pal.AccentBright, ground),
		hitUnderline: pal.Depth == chromekit.Depth16,
	}
}

const (
	navCursorTint      = 0.22
	navCursorTintQuiet = 0.10
)

func navGround(st chromekit.RowState, pal *chromekit.Palette) color.Color {
	g := pal.Ground(st, pal.Surface)
	if pal.Depth == chromekit.Depth16 || !st.Cursor {
		return g
	}
	w := navCursorTint
	if !st.Focused {
		w = navCursorTintQuiet
	}
	c := chromekit.MixColors(g, pal.Accent, w)
	if pal.Depth == chromekit.Depth256 {
		c = chromekit.Apart256(c, pal.Surface)
	}
	return c
}

func (k *navInks) text(c color.Color, s string) string {
	return overlay.Text(k.ground, c, s)
}

func (k *navInks) bold(c color.Color, bold bool, s string) string {
	return overlay.BoldText(k.ground, c, bold, s)
}

func (k *navInks) italic(c color.Color, s string) string {
	return overlay.ItalicText(k.ground, c, s)
}

func (k *navInks) paint(fg color.Color, bold, italic bool, s string) string {
	if italic {
		return k.italic(fg, s)
	}
	if bold {
		return k.bold(fg, true, s)
	}
	return k.text(fg, s)
}

func (k *navInks) hitText(s string) string {
	if k.hitUnderline {
		return overlay.BoldStyle(k.ground, k.hitFg, true).Underline(true).Render(s)
	}
	return overlay.BoldText(k.ground, k.hitFg, true, s)
}

func (k *navInks) lit(text string, fg color.Color, bold, italic bool, match []int) string {
	if len(match) == 0 {
		return k.paint(fg, bold, italic, text)
	}
	var out, run strings.Builder
	hot := false
	flush := func() {
		if run.Len() == 0 {
			return
		}
		if hot {
			out.WriteString(k.hitText(run.String()))
		} else {
			out.WriteString(k.paint(fg, bold, italic, run.String()))
		}
		run.Reset()
	}
	mi := 0
	for i, r := range text {
		for mi < len(match) && match[mi] < i {
			mi++
		}
		on := mi < len(match) && match[mi] == i
		if on != hot {
			flush()
			hot = on
		}
		run.WriteRune(r)
	}
	flush()
	return out.String()
}

func (m *OS) navMatch(text string, whole bool) []int {
	if !m.navSearch() || text == "" {
		return nil
	}
	q := strings.TrimSpace(m.navigator.list.Query.String())
	if whole {
		lower := strings.ToLower(text)
		lq := strings.ToLower(q)
		if len(lower) != len(text) || lq == "" {
			return nil
		}
		var out []int
		for from := 0; ; {
			i := strings.Index(lower[from:], lq)
			if i < 0 {
				return out
			}
			for b := from + i; b < from+i+len(lq); b++ {
				out = append(out, b)
			}
			from += i + len(lq)
		}
	}
	if r, ok := fuzzy.Find(q, text); ok {
		return r.Positions
	}
	return nil
}

func (m *OS) navTreeGlyphs() (branch, last, pipe, blank string) {
	branch, last = m.Settings.GetRailTreeBranch(), m.Settings.GetRailTreeLast()
	w := lipgloss.Width(branch)
	line := "│"
	if r := []rune(branch); len(r) > 0 {
		switch r[0] {
		case '├', '└':
		case '┣', '┗':
			line = "┃"
		default:
			line = "|"
		}
	}
	if chromekit.UseASCII() {
		line = "|"
	}
	pipe = line + strings.Repeat(" ", max(w-1, 0))
	blank = strings.Repeat(" ", w)
	return branch, last, pipe, blank
}

func navTreePlace(s *navSession, r navRow) (wsLast, paneLast bool) {
	ws := s.workspaces()
	wsLast = len(ws) > 0 && ws[len(ws)-1] == r.Workspace
	if r.Kind != navRowPane {
		return wsLast, false
	}
	paneLast = true
	for pi := r.Pane + 1; pi < len(s.Panes); pi++ {
		if s.Panes[pi].Workspace == r.Workspace {
			paneLast = false
			break
		}
	}
	return wsLast, paneLast
}

const navQuickKeys = "1234567890"

func navQuickKey(i int) string {
	if i < 0 || i >= len(navQuickKeys) {
		return ""
	}
	return navQuickKeys[i : i+1]
}

func navQuickRow(key string) int {
	if len(key) != 1 {
		return -1
	}
	return strings.Index(navQuickKeys, key)
}

func (m *OS) navigatorItem(r navRow, st chromekit.RowState, width int, label string, pal *chromekit.Palette) []string {
	k := navRowInks(navGround(st, pal), pal)
	bar := k.text(k.accent, " ")
	if st.Cursor {
		bar = k.text(k.accent, m.Settings.GetRailFocusMark())
	}
	if label != "" {
		bar += k.text(k.mute, label)
	}
	bar += k.text(k.fg, " ")
	s := &m.navigator.sessions[r.Session]
	switch {
	case r.Kind == navRowSession:
		left, right := m.navSessionSpans(s, &k)
		if m.navCards() {
			return []string{
				navSpans(width, bar+left, "", &k),
				navSpans(width, bar+k.text(k.mute, m.navSessionFacts(s)), "", &k),
			}
		}
		return []string{navSpans(width, bar+left, right, &k)}
	case r.Kind == navRowWorkspace:
		branch, last, _, _ := m.navTreeGlyphs()
		wsLast, _ := navTreePlace(s, r)
		guide := branch
		if wsLast {
			guide = last
		}
		n := 0
		for _, p := range s.Panes {
			if p.Workspace == r.Workspace {
				n++
			}
		}
		left := k.text(k.edge, guide) + m.navWorkspaceLabel(s, r.Workspace, &k)
		count := k.text(k.mute, strconv.Itoa(n))
		if m.navMarkedRow(r) {
			count = k.bold(k.accent, true, "marked ") + count
		}
		return []string{navSpans(width, bar+left, count, &k)}
	}

	p := &s.Panes[r.Pane]
	lead := ""
	if !m.navFlat() {
		branch, last, pipe, blank := m.navTreeGlyphs()
		wsLast, paneLast := navTreePlace(s, r)
		outer, inner := pipe, branch
		if wsLast {
			outer = blank
		}
		if paneLast {
			inner = last
		}
		lead = k.text(k.edge, outer+inner)
	}
	name, byFolder := m.navPaneName(s, p, st.Cursor, &k)
	right := ""
	switch {
	case r.Snippet != "":
		snip := overlay.Truncate(printableTitle(r.Snippet), max(width/2, 8))
		right = k.lit(snip, k.dim, false, true, m.navMatch(snip, true))
	case p.Focused && s.Current:
		right = k.text(k.current, "current")
	}
	if m.navMarkedRow(r) {
		right = k.bold(k.accent, true, "marked")
	}
	folder := ""
	if p.Cwd != "" && !byFolder {
		folder = k.text(k.mute, "  "+printableTitle(navFolder(p.Cwd)))
	}
	if m.navCards() {
		second := k.text(k.fg, "  ") + m.navBreadcrumb(s, p.Workspace, &k) + folder
		return []string{
			navSpans(width, bar+name, right, &k),
			navSpans(width, bar+second, "", &k),
		}
	}
	left := bar + lead + name
	if m.navFlat() {
		left += k.text(k.mute, "  ") + m.navBreadcrumb(s, p.Workspace, &k)
	} else {
		left += folder
	}
	return []string{navSpans(width, left, right, &k)}
}

func (m *OS) navSessionSpans(s *navSession, k *navInks) (left, right string) {
	tint := k.fg
	if c := m.sessionTint(navTintKey(s), k.ground); c != nil {
		tint = c
	}
	title := printableTitle(s.Title)
	left = k.lit(title, tint, true, false, m.navMatch(title, false))
	if s.Host != "" {
		left += k.text(k.mute, " @ ") + k.text(k.dim, printableTitle(s.Host))
	}
	switch {
	case s.Note != "":
		right = k.italic(k.mute, s.Note)
	case s.Current:
		right = k.text(k.current, "current") + k.text(k.mute, "  "+navCountText(s))
	default:
		right = k.text(k.mute, navCountText(s))
	}
	return left, right
}

func (m *OS) navSessionFacts(s *navSession) string {
	if s.Note != "" {
		return "  " + s.Note
	}
	return "  " + navPaneWords(s)
}

func navCountText(s *navSession) string {
	if s.Scratch == 0 {
		return strconv.Itoa(s.Count)
	}
	return strconv.Itoa(s.Count) + " + " + strconv.Itoa(s.Scratch) + " scratch"
}

func navPaneWords(s *navSession) string {
	switch {
	case s.Scratch == 0:
		return plural.Count(s.Count, "pane")
	case s.Count == 0:
		return plural.Count(s.Scratch, "scratch pane")
	}
	return plural.Count(s.Count, "pane") + " + " + strconv.Itoa(s.Scratch) + " scratch"
}

func (m *OS) navWorkspaceLabel(s *navSession, ws int, k *navInks) string {
	out := k.text(k.mute, "workspace ") + k.bold(k.dim, true, strconv.Itoa(m.workspaceDisplayNumber(ws)))
	if name := printableTitle(s.WorkspaceNames[ws]); name != "" {
		out += k.text(k.mute, " · ") + k.text(k.dim, name)
	}
	return out
}

func navPaneLabel(p *navPane) (label string, byFolder, quiet bool) {
	name := printableTitle(p.Name)
	if name != "" && !isDefaultTitle(p.Name, p.ID) {
		return name, false, false
	}
	if t := printableTitle(p.Title); t != "" && !isDefaultTitle(p.Title, p.ID) {
		return t, false, false
	}
	if p.Cwd != "" {
		return printableTitle(navFolder(p.Cwd)), true, false
	}
	if name == "" {
		name = "pane"
	}
	return name, false, true
}

func navPaneCommand(s *navSession, p *navPane) string {
	if p.Harness != "" {
		return printableTitle(harness.BundledCommand(p.Harness))
	}
	cmd := printableTitle(p.Command)
	if cmd == "" && p.AgentState == "" {
		cmd = printableTitle(s.Shell)
	}
	if cmd == "ssh" {
		if host := navSSHTarget(p.Cmdline); host != "" {
			cmd += " " + printableTitle(host)
		}
	}
	return cmd
}

func navSSHTarget(cmdline string) string {
	f := strings.Fields(cmdline)
	if len(f) == 0 || filepath.Base(f[0]) != "ssh" {
		return ""
	}
	const valued = "BbcDEeFIiJLlmOopQRSWw"
	for i := 1; i < len(f); i++ {
		a := f[i]
		if strings.HasPrefix(a, "-") {
			if len(a) == 2 && strings.ContainsRune(valued, rune(a[1])) {
				i++
			}
			continue
		}
		if at := strings.LastIndex(a, "@"); at >= 0 {
			a = a[at+1:]
		}
		return a
	}
	return ""
}

func (m *OS) navPaneName(s *navSession, p *navPane, selected bool, k *navInks) (string, bool) {
	mark := k.text(k.fg, strings.Repeat(" ", agentMarkLead()))
	if glyph, c := agentMark(p.AgentState, p.DoneSeen, p.Subagents, theme.UIPtr()); glyph != "" {
		mark = k.bold(theme.Readable(c, k.ground), sidebarAttention(p.AgentState), glyph) + k.text(k.fg, agentMarkGap(glyph))
	}
	label, byFolder, quiet := navPaneLabel(p)
	ink := k.fg
	if quiet {
		ink = k.mute
	}
	out := mark + k.lit(label, ink, selected && !quiet, false, m.navMatch(label, false))
	if cmd := navPaneCommand(s, p); cmd != "" && !strings.EqualFold(cmd, label) {
		out += k.text(k.edge, " │ ") + k.lit(cmd, k.command, false, false, m.navMatch(cmd, false))
	}
	return out, byFolder
}

func (m *OS) navBreadcrumb(s *navSession, ws int, k *navInks) string {
	tint := k.dim
	if c := m.sessionTint(navTintKey(s), k.ground); c != nil {
		tint = c
	}
	title := printableTitle(s.Title)
	out := k.lit(title, tint, false, false, m.navMatch(title, false))
	if s.Host != "" {
		out += k.text(k.mute, " @ ") + k.text(k.dim, printableTitle(s.Host))
	}
	label := printableTitle(s.workspaceLabel(ws, m.Settings.WorkspaceIndexOffset))
	return out + k.text(k.mute, " › ") + k.lit(label, k.mute, false, false, m.navMatch(label, false))
}

func navSpans(width int, left, right string, k *navInks) string {
	rw := lipgloss.Width(right)
	if rw > 0 && rw > width/2 {
		right = ansi.Truncate(right, width/2, chromekit.Ellipsis())
		rw = lipgloss.Width(right)
	}
	avail := width - rw - 1
	if rw == 0 {
		avail = width
	}
	if lipgloss.Width(left) > avail {
		ell := k.text(k.mute, chromekit.Ellipsis())
		left = ansi.Truncate(left, max(avail-lipgloss.Width(ell), 0), "") + ell
	}
	gap := max(width-lipgloss.Width(left)-rw, 0)
	return left + k.text(k.fg, strings.Repeat(" ", gap)) + right
}

func (m *OS) navigatorPreview(r navRow, width, height int, bg color.Color, pal *chromekit.Palette) []string {
	s := &m.navigator.sessions[r.Session]
	k := navRowInks(bg, pal)
	pad := k.text(k.fg, " ")
	line := func(text string, ink color.Color) string {
		return pad + k.text(ink, overlay.Truncate(text, max(width-2, 1)))
	}
	var out []string
	if r.Kind != navRowPane {
		left, right := m.navSessionSpans(s, &k)
		if r.Kind == navRowWorkspace {
			left += k.text(k.mute, " › ") + m.navWorkspaceLabel(s, r.Workspace, &k)
		}
		out = append(out, pad+navSpans(width-2, left, right, &k), pad+overlay.DashRule(width-2, bg, pal))
		if s.Note != "" {
			out = append(out, line(s.Note+".", pal.FgDim))
		}
		if len(s.Panes) == 0 && s.Note == "" {
			if m.navigator.loading {
				out = append(out, line("Reading its panes…", pal.FgMute))
			} else {
				out = append(out, line(navPaneWords(s)+".", pal.FgDim))
			}
		}
		for _, ws := range s.workspaces() {
			if r.Kind == navRowWorkspace && ws != r.Workspace {
				continue
			}
			if len(out) >= height {
				break
			}
			if r.Kind == navRowSession {
				out = append(out, pad+navSpans(width-2, m.navWorkspaceLabel(s, ws, &k), "", &k))
			}
			for pi, p := range s.Panes {
				if p.Workspace != ws || len(out) >= height {
					continue
				}
				item := m.navigatorPreviewPane(navRow{Kind: navRowPane, Session: r.Session, Workspace: ws, Pane: pi}, width-2, pal)
				out = append(out, pad+item)
			}
		}
		return out
	}

	p := &s.Panes[r.Pane]
	head, _ := m.navPaneName(s, p, true, &k)
	out = append(out, pad+navSpans(width-2, head, m.navBreadcrumb(s, p.Workspace, &k), &k))
	where := ""
	if p.Cwd != "" {
		where = printableTitle(navShortPath(p.Cwd))
	}
	facts := ""
	if p.Focused && s.Current {
		facts = k.text(k.current, "current")
	}
	out = append(out, pad+navSpans(width-2, k.text(k.mute, strings.Repeat(" ", agentMarkLead())+where), facts, &k))
	out = append(out, pad+overlay.DashRule(width-2, bg, pal))

	room := height - len(out)
	screen := m.navigatorScreen(s, p, width-2, room)
	if len(screen) == 0 {
		msg := "Nothing on the screen yet."
		switch {
		case p.TextSkipped:
			msg = fmt.Sprintf("Not read. The navigator reads the screens of the first %d panes.", navMaxCapturesInForce())
		case m.navigator.loading && !s.Current:
			msg = "Reading the screen…"
		}
		return append(out, line(msg, pal.FgMute))
	}
	for len(screen) < room {
		screen = append(screen, navScreenLine("", width-2))
	}
	for _, l := range screen {
		out = append(out, pad+l+pad)
	}
	return out
}

func (m *OS) navigatorPreviewPane(r navRow, width int, pal *chromekit.Palette) string {
	s := &m.navigator.sessions[r.Session]
	p := &s.Panes[r.Pane]
	k := navRowInks(pal.Surface, pal)
	branch, last, _, _ := m.navTreeGlyphs()
	_, paneLast := navTreePlace(s, r)
	guide := branch
	if paneLast {
		guide = last
	}
	name, byFolder := m.navPaneName(s, p, false, &k)
	left := k.text(k.edge, guide) + name
	if p.Cwd != "" && !byFolder {
		left += k.text(k.mute, "  "+printableTitle(navFolder(p.Cwd)))
	}
	right := ""
	if p.Focused && s.Current {
		right = k.text(k.current, "current")
	}
	return navSpans(width, left, right, &k)
}

func (m *OS) navigatorScreen(s *navSession, p *navPane, width, rows int) []string {
	if rows <= 0 {
		return nil
	}
	if m.privacy.on {
		return []string{navScreenLine("Privacy is on", width)}
	}
	if s.Current {
		if i := m.windowIndexByID(p.ID); i >= 0 {
			w := m.Windows[i]
			if w.Terminal != nil && w.TryRLockIO() {
				body := pipCells(w.Terminal, width, min(rows, w.Terminal.Height()))
				w.RUnlockIO()
				lines := strings.Split(body, "\n")
				for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[len(lines)-1])) == "" {
					lines = lines[:len(lines)-1]
				}
				for i, l := range lines {
					lines[i] = navScreenLine(l, width)
				}
				return lines
			}
		}
	}
	text := p.Styled
	if len(text) == 0 {
		text = p.Text
	}
	if len(text) > rows {
		text = text[len(text)-rows:]
	}
	out := make([]string, len(text))
	for i, t := range text {
		out[i] = navScreenLine(t, width)
	}
	return out
}

func navTintKey(s *navSession) string {
	if s.Host == "" {
		return s.Name
	}
	return hostNodeID(s.Host) + ":" + s.Name
}

func navFolder(p string) string {
	p = navShortPath(p)
	parts := strings.Split(strings.TrimSuffix(p, "/"), "/")
	if len(parts) <= 3 {
		return p
	}
	return chromekit.Ellipsis() + "/" + strings.Join(parts[len(parts)-2:], "/")
}

func navShortPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(p, strings.TrimSuffix(home, "/")+"/"); ok {
		return "~/" + rest
	}
	return p
}
