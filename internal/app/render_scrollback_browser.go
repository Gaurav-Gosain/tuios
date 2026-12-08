package app

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/scrollback"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/textedit"
	"github.com/charmbracelet/x/ansi"
)

func (m *OS) renderScrollbackBrowser() string {
	browser := m.ScrollbackBrowser
	if browser == nil {
		return ""
	}

	w := m.GetRenderWidth()
	h := m.GetRenderHeight()
	geom, ok := m.browserGeometry(browser)
	if !ok {
		return ""
	}
	q := m.scrollbackCopySync()

	pal := m.overlayUI()
	accent := pal.AccentBright
	dimFg := pal.FgMute
	cursorRow := chromekit.RowState{Cursor: true, Focused: true}
	selBg := pal.Ground(cursorRow, pal.Surface)
	selFg := pal.Fg
	normalFg := pal.FgDim
	multiClr := pal.Success
	okClr := pal.Success
	failClr := pal.Warn
	searchBgColor := configInk(m.Settings.SearchBg)
	matchFg := configInk(m.Settings.MatchFg)
	matchBgColor := configInk(m.Settings.MatchBg)

	innerW, innerH := geom.innerW, geom.innerH
	paneH, leftW, rightW := geom.paneH, geom.leftW, geom.rightW

	title := styled(accent, true, "Scrollback browser")

	modes := []string{"Commands", "JSON", "Paths"}
	var tabs []string
	for i, name := range modes {
		if scrollback.BrowserMode(i) == browser.Mode {
			tabs = append(tabs, lipgloss.NewStyle().
				Bold(true).
				Foreground(matchFg).
				Background(accent).
				Padding(0, 1).
				Render(name))
		} else {
			tabs = append(tabs, lipgloss.NewStyle().
				Foreground(dimFg).
				Padding(0, 1).
				Render(name))
		}
	}

	methodStr := ""
	if browser.ParseMethod != "" {
		methodStr = styled(dimFg, false, " ("+browser.ParseMethod+")")
		if browser.MarkerCount > 0 {
			methodStr = styled(dimFg, false, fmt.Sprintf(" (%s, %d markers)", browser.ParseMethod, browser.MarkerCount))
		}
	}

	modeBadge := ""
	if q != nil {
		name, ground := " OUTPUT ", accent
		switch q.cm.SelectionState() {
		case terminal.CopyModeVisualChar:
			name, ground = " VISUAL ", matchBgColor
		case terminal.CopyModeVisualLine:
			name, ground = " VISUAL LINE ", matchBgColor
		case terminal.CopyModeVisualBlock:
			name, ground = " VISUAL BLOCK ", matchBgColor
		}
		modeBadge = " " + lipgloss.NewStyle().Bold(true).Foreground(matchFg).Background(ground).Render(name) + " "
	}

	headerStr := title + methodStr + modeBadge + "  " + strings.Join(tabs, "")
	switch {
	case q != nil && q.cm.State == terminal.CopyModeSearch:
		headerStr += "  " + searchFieldText(searchBgColor, browserSearchSign(&q.cm), &q.cm.Search)
	case q != nil && q.cm.SearchQuery() != "":
		matchInfo := ""
		if n := len(q.cm.SearchMatches); n > 0 {
			matchInfo = fmt.Sprintf(" [%d/%s]", q.cm.CurrentMatch+1, terminal.SearchMatchCount(n, m.Settings.SearchMaxMatches))
		}
		headerStr += "  " + styled(searchBgColor, false, browserSearchSign(&q.cm)+q.cm.SearchQuery()+matchInfo)
	case browser.SearchActive:
		headerStr += "  " + searchFieldText(searchBgColor, "/", &browser.Search)
	case browser.Search.String() != "":
		headerStr += "  " + styled(searchBgColor, false, "["+browser.Search.String()+"]")
	}

	lines := make([]string, 0, innerH)
	lines = append(lines, fitLine(headerStr, innerW))
	lines = append(lines, styled(dimFg, false, strings.Repeat("─", innerW)))

	browser.LayoutLeftW = leftW
	browser.LayoutRightW = rightW
	browser.LayoutPaneH = paneH

	leftLines := buildLeftPane(browser, leftW, paneH, selBg, selFg, normalFg, dimFg, multiClr)
	if sel := browser.SelectedIdx - browser.ScrollOffset; sel >= 0 && sel < len(leftLines) {
		leftLines[sel] = pal.Mark(leftLines[sel], cursorRow)
	}
	var drawn []string
	if q != nil {
		drawn = m.drawScrollbackCopy(q, pal.FgDim)
	}
	rightLines := buildRightPane(browser, rightW, paneH, dimFg, accent, okClr, failClr, q, drawn)

	sep := styled(dimFg, false, "│")
	for i := range paneH {
		l := safeIdx(leftLines, i, leftW)
		r := safeIdx(rightLines, i, rightW)
		lines = append(lines, l+" "+sep+" "+r)
	}

	lines = append(lines, styled(dimFg, false, strings.Repeat("─", innerW)))

	nav := m.listMoveKeys(true)
	var hints []browserHint
	if q != nil {
		hints = browserCopyHints(copyModeLegend(q.cm.State, m.copyModeExitKey()))
	} else {
		switch browser.Mode {
		case scrollback.ModeCommands:
			hints = []browserHint{
				{nav, "nav"},
				{"l", "output"},
				{"J/K", "scroll"},
				{"y", "copy"},
				{"c", "cmd"},
				{"Enter", "paste"},
				{"/", "search"},
				{"Tab", "mode"},
				{"q", "close"},
			}
		case scrollback.ModeJSON:
			hints = []browserHint{
				{nav, "nav"},
				{"l", "output"},
				{"y", "copy"},
				{"/", "search"},
				{"Tab", "mode"},
				{"q", "close"},
			}
		case scrollback.ModePaths:
			hints = []browserHint{
				{nav, "nav"},
				{"l", "output"},
				{"y", "copy"},
				{"Enter", "paste"},
				{"/", "search"},
				{"Tab", "mode"},
				{"q", "close"},
			}
		}
	}
	hints = slices.DeleteFunc(hints, func(h browserHint) bool { return h.key == "" })
	lines = append(lines, fitLine(browserFooterHints(hints, innerW, &m.Settings, pal, q == nil), innerW))

	for len(lines) < innerH {
		lines = append(lines, strings.Repeat(" ", innerW))
	}
	content := strings.Join(lines[:innerH], "\n")

	box := lipgloss.NewStyle().
		Padding(1, 2).
		Border(overlay.EdgeBorder()).
		BorderForeground(browserFrameInk(pal)).
		Render(content)

	result := lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)

	if browser.ShowHelp {
		result = overlayBrowserHelp(w, h, accent, dimFg, pal)
	}

	return result
}

func browserItems(browser *scrollback.Browser) []string {
	var items []string
	switch browser.Mode {
	case scrollback.ModeCommands:
		for _, idx := range browser.FilteredIdx {
			items = append(items, browser.Blocks[idx].Command)
		}
	case scrollback.ModeJSON:
		for _, idx := range browser.FilteredJSON {
			jb := browser.JSONBlocks[idx]
			items = append(items, jb.Name+": "+firstLine(jb.Raw))
		}
	case scrollback.ModePaths:
		for _, idx := range browser.FilteredPaths {
			items = append(items, browser.PathBlocks[idx].Raw)
		}
	}
	return items
}

const (
	browserListMinWidth = 18
	browserListMaxShare = 40
)

func browserListWidth(items []string, innerW int) int {
	widest := 0
	for _, it := range items {
		if w := lipgloss.Width(strings.ReplaceAll(it, "\n", " ")); w > widest {
			widest = w
		}
	}
	want := widest + 3
	ceiling := max(innerW*browserListMaxShare/100, browserListMinWidth)
	return min(max(want, browserListMinWidth), ceiling)
}

func buildLeftPane(
	browser *scrollback.Browser, width, height int,
	selBg, selFg, normalFg, dimFg, multiClr color.Color,
) []string {
	items := browserItems(browser)

	out := make([]string, height)
	if len(items) == 0 {
		out[0] = fitLine(styled(dimFg, false, "(no items)"), width)
		for i := 1; i < height; i++ {
			out[i] = strings.Repeat(" ", width)
		}
		return out
	}

	vis := browser.ScrollOffset
	if browser.SelectedIdx >= vis+height {
		vis = browser.SelectedIdx - height + 1
	}
	if browser.SelectedIdx < vis {
		vis = browser.SelectedIdx
	}
	vis = max(vis, 0)
	browser.ScrollOffset = vis

	textW := width - 2
	for i := range height {
		idx := vis + i
		if idx >= len(items) {
			out[i] = strings.Repeat(" ", width)
			continue
		}

		text := strings.ReplaceAll(items[idx], "\n", " ")
		text = ansi.Truncate(text, textW, "…")

		if idx == browser.SelectedIdx {
			out[i] = styled(selFg, true, "> ") +
				lipgloss.NewStyle().Foreground(selFg).Bold(true).Background(selBg).
					Width(textW).Render(text)
		} else if browser.MultiSelect[idx] {
			out[i] = styled(multiClr, false, "* ") +
				fitLine(styled(normalFg, false, text), textW)
		} else {
			out[i] = "  " + fitLine(styled(normalFg, false, text), textW)
		}
	}
	return out
}

func browserSearchSign(cm *terminal.CopyMode) string {
	if cm.SearchBackward {
		return "?"
	}
	return "/"
}

func browserCopyHints(legend []overlay.Hint) []browserHint {
	out := make([]browserHint, 0, len(legend))
	for _, pr := range []overlay.HintPriority{overlay.HintEssential, overlay.HintNormal, overlay.HintOptional} {
		for _, h := range legend {
			if h.Priority == pr {
				out = append(out, browserHint{h.Key, h.Label})
			}
		}
	}
	return out
}

func buildRightPane(
	browser *scrollback.Browser, width, height int,
	dimFg, accent, okClr, failClr color.Color, q *scrollbackCopy, drawn []string,
) []string {
	out := make([]string, height)
	empty := strings.Repeat(" ", width)

	headerText := ""
	styledPreview := ""
	plainPreview := ""

	switch browser.Mode {
	case scrollback.ModeCommands:
		if cmd := browser.SelectedCommand(); cmd != nil {
			headerText = "$ " + cmd.Command
			if cmd.ExitCode >= 0 {
				c := okClr
				if cmd.ExitCode != 0 {
					c = failClr
				}
				headerText += lipgloss.NewStyle().Foreground(c).
					Render(fmt.Sprintf(" [%d]", cmd.ExitCode))
			}
			styledPreview = cmd.StyledOutput
			plainPreview = cmd.Output
		}
	case scrollback.ModeJSON:
		if jb := browser.SelectedJSON(); jb != nil {
			headerText = "JSON: " + jb.Name
			plainPreview = jb.Pretty
		}
	case scrollback.ModePaths:
		if pb := browser.SelectedPath(); pb != nil {
			if pb.IsURL {
				headerText = "URL"
			} else {
				headerText = "Path"
			}
			if pb.Line > 0 {
				headerText += fmt.Sprintf(" (line %d", pb.Line)
				if pb.Col > 0 {
					headerText += fmt.Sprintf(", col %d", pb.Col)
				}
				headerText += ")"
			}
			plainPreview = pb.Raw
		}
	}

	if headerText == "" && styledPreview == "" && plainPreview == "" {
		out[0] = fitLine(styled(dimFg, false, "(select a command)"), width)
		for i := 1; i < height; i++ {
			out[i] = empty
		}
		return out
	}

	out[0] = fitLine(styled(accent, true, ansi.Truncate(headerText, width, "…")), width)

	preview := styledPreview
	if preview == "" {
		preview = plainPreview
	}

	previewLines := strings.Split(preview, "\n")

	availH := height - 1
	browser.LastPaneHeight = height

	if q != nil {
		for i := range availH {
			if i < len(drawn) {
				out[i+1] = fitLine(drawn[i], width)
			} else {
				out[i+1] = empty
			}
		}
		if len(q.rows) > q.h {
			line, total := q.lineOf()
			ind := styled(dimFg, false, fmt.Sprintf("ln %d/%d", line, total))
			if indW := ansi.StringWidth(ind); indW < width {
				out[height-1] = strings.Repeat(" ", width-indW) + ind
			}
		}
		return out
	}

	scroll := max(min(browser.PreviewScroll, len(previewLines)-availH), 0)
	for i := range availH {
		pIdx := scroll + i
		if pIdx >= len(previewLines) {
			out[i+1] = empty
			continue
		}
		out[i+1] = padANSI(ansi.Truncate(previewLines[pIdx], width, ""), width)
	}
	if len(previewLines) > availH {
		ind := styled(dimFg, false, fmt.Sprintf("(%d/%d)", scroll+1, len(previewLines)))
		if indW := ansi.StringWidth(ind); indW < width {
			out[height-1] = strings.Repeat(" ", width-indW) + ind
		}
	}

	return out
}

func overlayBrowserHelp(w, h int, accent, dimFg color.Color, pal chromekit.Palette) string {
	titleText := "Keys"
	helpLines := []string{
		"j k  \u2191\u2193     Navigate commands",
		"l  \u2192        Copy mode on the output",
		"J K          Scroll preview",
		"g G          Go to top/bottom",
		"Ctrl+d/u     Page down/up",
		"",
		"y            Copy output",
		"c            Copy command",
		"Enter        Paste command to terminal",
		"Space        Multi-select",
		"/            Search",
		"",
		"Tab  1 2 3   Switch mode",
		"q  esc       Close browser",
		"?            Toggle this help",
	}

	maxLineW := 0
	for _, l := range helpLines {
		if lw := len([]rune(l)); lw > maxLineW {
			maxLineW = lw
		}
	}
	modalW := min(maxLineW+6, w-10)
	modalH := min(len(helpLines)+4, h-6)

	title := styled(accent, true, titleText)
	separator := styled(dimFg, false, strings.Repeat("─", modalW-4))
	dismissHint := styled(dimFg, false, "Press ? or esc to close")

	var modalLines []string
	modalLines = append(modalLines, fitLine(title, modalW-4))
	modalLines = append(modalLines, separator)

	contentH := modalH - 4
	for i, l := range helpLines {
		if i >= contentH {
			break
		}
		if l == "" {
			modalLines = append(modalLines, strings.Repeat(" ", modalW-4))
		} else {
			modalLines = append(modalLines, fitLine(styled(pal.FgDim, false, l), modalW-4))
		}
	}

	for len(modalLines) < modalH-2 {
		modalLines = append(modalLines, strings.Repeat(" ", modalW-4))
	}
	modalLines = append(modalLines, fitLine(dismissHint, modalW-4))

	modalContent := strings.Join(modalLines, "\n")
	modal := lipgloss.NewStyle().
		Padding(1, 2).
		Border(overlay.EdgeBorder()).
		BorderForeground(browserFrameInk(pal)).
		Render(modalContent)

	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, modal)
}

type browserHint struct {
	key  string
	desc string
}

func browserFrameInk(pal chromekit.Palette) color.Color {
	if !isNilColor(pal.Frame) {
		return pal.Frame
	}
	return pal.AccentBright
}

func browserFooterHints(hints []browserHint, maxWidth int, s *config.Settings, pal chromekit.Palette, help bool) string {
	pillBg := pal.Card
	pillFg := pal.Fg
	descFg := pal.FgMute

	pillLeft := s.GetWindowPillLeft()
	pillRight := s.GetWindowPillRight()

	renderHint := func(h browserHint) string {
		left := lipgloss.NewStyle().Foreground(pillBg).Render(pillLeft)
		key := lipgloss.NewStyle().Background(pillBg).Foreground(pillFg).Render(" " + h.key + " ")
		right := lipgloss.NewStyle().Foreground(pillBg).Render(pillRight)
		desc := lipgloss.NewStyle().Foreground(descFg).Render(" " + h.desc)
		return left + key + right + desc
	}

	moreIndicator := renderHint(browserHint{"?", "help"})
	moreW := ansi.StringWidth(moreIndicator)

	var parts []string
	totalW := 0
	truncated := false
	for i, h := range hints {
		part := renderHint(h)
		partW := ansi.StringWidth(part)
		sep := 0
		if i > 0 {
			sep = 2
		}

		needed := totalW + sep + partW
		if needed+2+moreW > maxWidth {
			truncated = true
			break
		}

		parts = append(parts, part)
		totalW = needed
	}

	if help && (truncated || totalW+2+moreW <= maxWidth) {
		parts = append(parts, moreIndicator)
	}

	return strings.Join(parts, "  ")
}

func styled(c color.Color, bold bool, text string) string {
	s := lipgloss.NewStyle().Foreground(c)
	if bold {
		s = s.Bold(true)
	}
	return s.Render(text)
}

func fitLine(s string, width int) string {
	w := ansi.StringWidth(s)
	if w > width {
		return ansi.Truncate(s, width, "")
	}
	if w < width {
		return s + strings.Repeat(" ", width-w)
	}
	return s
}

func padANSI(s string, width int) string {
	w := ansi.StringWidth(s)
	if w < width {
		return s + "\x1b[0m" + strings.Repeat(" ", width-w)
	}
	return s + "\x1b[0m"
}

func safeIdx(lines []string, i, width int) string {
	if i < len(lines) {
		return lines[i]
	}
	return strings.Repeat(" ", width)
}

func firstLine(s string) string {
	if before, _, ok := strings.Cut(s, "\n"); ok {
		return before
	}
	return s
}

func searchFieldText(c color.Color, prefix string, l *textedit.Line) string {
	before, at, after := l.Parts()
	if at == "" {
		at = " "
	}
	return styled(c, true, prefix+before) +
		lipgloss.NewStyle().Foreground(c).Reverse(true).Render(at) +
		styled(c, true, after)
}
