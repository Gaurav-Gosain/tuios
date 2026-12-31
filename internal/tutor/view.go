package tutor

import (
	"image/color"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/learn/lessons"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// View draws the screen on show.
func (m *Model) View() tea.View {
	m.hits = m.hits[:0]
	if m.w <= 0 || m.h <= 0 {
		return tea.NewView("")
	}
	if m.tooSmall() {
		s := m.styles()
		return m.full([]string{
			s.titleText("Make the window bigger"),
			"",
			"The tutor needs at least " + itoa(stripCols) + " by " + itoa(stripRows) + ".",
			"This window is " + itoa(m.w) + " by " + itoa(m.h) + ".",
			"Your lesson waits here.",
		}, nil, "q leave")
	}
	switch m.scr {
	case scrNested:
		s := m.styles()
		return m.full([]string{
			s.titleText("tuios tutor"),
			"",
			"You are inside tuios. The outer tuios takes ctrl+b.",
			"Press ctrl+b then enter to give every key to the tutor.",
			"F12 gives the keys back.",
		}, []row{{label: "Start", do: func() tea.Cmd { m.scr, m.sel = scrMenu, 0; return nil }}}, "enter start    q leave")
	case scrMenu:
		s := m.styles()
		lines := []string{
			s.titleText("tuios tutor"),
			"",
			"Learn tuios by doing it. The shell, the files and the agents here are a practice copy. Nothing on your computer changes.",
		}
		if m.saveErr != "" {
			lines = append(lines, "", s.paint(s.warn, m.saveErr))
		}
		return m.full(lines, m.rows(), "enter start    up and down choose    q leave")
	case scrPause:
		s := m.styles()
		title := "Paused"
		if m.track != nil {
			title = m.track.Title + ", paused"
		}
		return m.full([]string{s.titleText(title), "", "The lesson waits. Pick what to do next."}, m.rows(), "enter choose    esc back to the lesson    q leave")
	case scrFinish:
		return m.finishView()
	}
	return m.lessonView()
}

type styles struct {
	pal                               *chromekit.Palette
	ground                            color.Color
	title, text, dim, mute, warn, key color.Color
}

func (m *Model) styles() styles { return stylesOn(theme.UIPtr(), chromekit.NoColor) }

func (m *Model) cardStyles() styles {
	pal := theme.UIPtr()
	g := pal.Surface
	if pal.Depth == chromekit.Depth16 {
		g = chromekit.NoColor
	}
	return stylesOn(pal, g)
}

func stylesOn(pal *chromekit.Palette, g color.Color) styles {
	return styles{
		pal:    pal,
		ground: g,
		title:  chromekit.Readable(pal.Accent, g),
		text:   chromekit.Readable(pal.Fg, g),
		dim:    chromekit.Readable(pal.FgDim, g),
		mute:   chromekit.Readable(pal.FgMute, g),
		warn:   chromekit.Readable(pal.Warning, g),
		key:    chromekit.Readable(pal.AccentBright, g),
	}
}

func (s *styles) paint(c color.Color, text string) string {
	return overlay.Text(s.ground, c, text)
}

func (s *styles) bold(c color.Color, bold bool, text string) string {
	return overlay.BoldText(s.ground, c, bold, text)
}

func (s *styles) titleText(text string) string {
	return overlay.BoldText(s.ground, s.title, true, text)
}

func (s *styles) keyText(text string) string {
	return overlay.BoldText(s.ground, s.key, true, text)
}

func (m *Model) lessonView() tea.View {
	v := m.tour.View()
	th := m.tourHeight()
	lines := strings.SplitN(v.Content, "\n", th+1)
	for len(lines) < th {
		lines = append(lines, "")
	}
	lines = lines[:th]
	var card []string
	if m.cardRows() == 4 {
		card = m.card(th)
	} else {
		card = m.strip(th)
	}
	v.Content = strings.Join(lines, "\n") + "\n" + strings.Join(card, "\n")
	return v
}

type lessonState struct {
	phase                 string
	shown, total, pressed int
	level                 int
	nudge                 string
	waiting               bool
	results               []string
	step                  *lessons.Step
	explainer             bool
	booting               bool
	hasLesson             bool
	noWindow, altB        bool
}

func (m *Model) lessonState() lessonState {
	st := m.lessons.State()
	ls := lessonState{}
	ls.phase, _ = st["phase"].(string)
	ls.shown, _ = st["shown"].(int)
	ls.total, _ = st["total"].(int)
	ls.pressed, _ = st["pressed"].(int)
	ls.level, _ = st["level"].(int)
	ls.nudge, _ = st["nudge"].(string)
	ls.waiting, _ = st["waiting"].(bool)
	ls.noWindow, _ = st["noWindow"].(bool)
	ls.altB, _ = st["altBlocked"].(bool)
	if rs, ok := st["results"].([]any); ok {
		for _, r := range rs {
			s, _ := r.(string)
			ls.results = append(ls.results, s)
		}
	}
	ls.booting = ls.phase == "booting" || ls.phase == ""
	if m.track != nil {
		ls.total = len(m.track.Steps)
		ls.step = m.lessonStep()
		ls.hasLesson = ls.step != nil && !ls.booting
		ls.explainer = ls.step != nil && ls.step.Explainer != nil
	}
	return ls
}

func (m *Model) card(y int) []string {
	s := m.cardStyles()
	ls := m.lessonState()
	w := m.w

	head := " " + m.track.Title + "  "
	if ls.hasLesson {
		head += itoa(ls.shown+1) + " of " + itoa(ls.total) + "  "
	}
	row1 := s.titleText(head) + m.bar(ls, w-ansi.StringWidth(head)-1) + s.paint(s.text, " ")

	title, caps := "Getting the screen ready", ""
	if ls.hasLesson {
		title = ls.step.Title
		caps = m.keycaps(ls)
	}
	row2 := m.spread(s.bold(s.text, true, " "+title), caps+s.paint(s.text, "  "), w)

	row3 := s.paint(s.dim, " "+m.noteLine(ls))

	buttons, x := m.buttons(ls, y+3)
	row4 := m.spread(buttons, m.coachText(&s, w-x-4)+s.paint(s.text, " "), w)

	return []string{
		chromekit.Fill(ansi.Truncate(row1, w, ""), w, s.ground),
		chromekit.Fill(ansi.Truncate(row2, w, ""), w, s.ground),
		chromekit.Fill(ansi.Truncate(row3, w, "…"), w, s.ground),
		chromekit.Fill(ansi.Truncate(row4, w, ""), w, s.ground),
	}
}

func (m *Model) strip(y int) []string {
	s := m.cardStyles()
	ls := m.lessonState()
	w := m.w
	head := " " + m.track.Title
	if ls.hasLesson {
		head = " " + itoa(ls.shown+1) + "/" + itoa(ls.total) + " " + ls.step.Title
	}
	caps := ""
	if ls.hasLesson {
		caps = m.keycaps(ls)
	}
	menu := s.keyText("F2") + s.paint(s.dim, " menu ")
	right := menu
	if caps != "" {
		right = caps + s.paint(s.text, "  ") + menu
	}
	room := w - lipgloss.Width(right) - 1
	m.hits = append(m.hits, hit{y: y, x0: w - lipgloss.Width(menu), x1: w, do: func() tea.Cmd { m.openPause(); return nil }})
	row1 := m.spread(s.bold(s.text, true, ansi.Truncate(head, max(room, 4), "…")), right, w)
	line := m.noteLine(ls)
	if c := m.coachText(&s, w-2); c != "" && ls.level == 0 && ls.nudge == "" {
		row2 := s.paint(s.text, " ") + c
		return []string{chromekit.Fill(row1, w, s.ground), chromekit.Fill(ansi.Truncate(row2, w, "…"), w, s.ground)}
	}
	return []string{
		chromekit.Fill(ansi.Truncate(row1, w, ""), w, s.ground),
		chromekit.Fill(ansi.Truncate(s.paint(s.dim, " "+line), w, "…"), w, s.ground),
	}
}

func (m *Model) spread(left, right string, w int) string {
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return left
	}
	return left + overlay.PlainText(m.cardStyles().ground, strings.Repeat(" ", gap)) + right
}

func (m *Model) bar(ls lessonState, width int) string {
	s := m.cardStyles()
	n := len(m.track.Steps)
	if width < n || n == 0 {
		return ""
	}
	done, todo := "━", "─"
	if m.ascii {
		done, todo = "=", "-"
	}
	var b strings.Builder
	for i := range n {
		cells := (i+1)*width/n - i*width/n
		seg, fg, bold := todo, s.mute, false
		switch {
		case i < len(ls.results) && ls.results[i] != "":
			seg, fg = done, chromekit.Readable(s.pal.Success, s.ground)
		case m.doneBefore[m.track.Steps[i].ID]:
			seg, fg = done, s.dim
		case i == ls.shown && ls.hasLesson:
			seg, fg, bold = done, s.key, true
		}
		b.WriteString(s.bold(fg, bold, strings.Repeat(seg, cells)))
	}
	return b.String()
}

func (m *Model) keycaps(ls lessonState) string {
	s := m.cardStyles()
	if ls.explainer {
		return s.keyText("enter") + s.paint(s.dim, " go on")
	}
	var parts []string
	for i, k := range ls.step.Keys {
		label := k.Chord
		if k.Text != "" {
			label = k.Text
		}
		if ansi.StringWidth(label) == 1 {
			label = " " + label + " "
		}
		lit := i < ls.pressed
		parts = append(parts, m.keycap(label, lit))
	}
	return strings.Join(parts, s.paint(s.text, " "))
}

func (m *Model) keycap(label string, lit bool) string {
	s := m.cardStyles()
	if s.pal.Depth == chromekit.Depth16 {
		capText := "[" + label + "]"
		if lit {
			return s.pal.Mark(lipgloss.NewStyle().Bold(true).Render(capText), chromekit.RowState{Cursor: true, Focused: true})
		}
		return s.paint(s.text, capText)
	}
	if lit {
		g := s.pal.Success
		return overlay.BoldText(g, chromekit.Readable(s.pal.Canvas, g), true, " "+label+" ")
	}
	return overlay.KeyBadge(label, s.pal)
}

func (m *Model) noteLine(ls lessonState) string {
	switch {
	case !ls.hasLesson:
		return "One moment."
	case ls.explainer:
		body := ls.step.Explainer.Body
		if ls.step.Try != "" {
			body += " After the tutor, try " + ls.step.Try + "."
		}
		return body
	case ls.waiting:
		return ls.step.Waiting
	}
	switch ls.nudge {
	case "noWindow":
		return "There is no window to work with. Press n for a new one."
	case "altBlocked":
		return "Your alt keys do not reach tuios. Turn on Option as Meta in your terminal."
	case "wrongModeTerminal":
		return "You are in window mode. Press i to type into the shell."
	case "wrongModeWindow":
		return "You are typing into the shell. Press ctrl+b, then esc, for window mode."
	}
	if ls.level >= 1 {
		return "Hint: " + ls.step.Hint
	}
	return ls.step.Note
}

func (m *Model) buttons(ls lessonState, y int) (string, int) {
	s := m.cardStyles()
	type button struct {
		key, label string
		strong     bool
		do         func() tea.Cmd
	}
	list := []button{
		{key: "F2", label: "menu", do: func() tea.Cmd { m.openPause(); return nil }},
		{key: "F3", label: "show me", strong: ls.level >= 2, do: func() tea.Cmd { _, _ = m.lessons.Command("showMe"); return nil }},
		{key: "F4", label: "skip", do: func() tea.Cmd { _, _ = m.lessons.Command("skip"); return nil }},
	}
	if ls.explainer {
		list[1] = button{key: "enter", label: "go on", do: func() tea.Cmd { _, _ = m.lessons.Command("next"); return nil }}
	}
	var b strings.Builder
	x := 1
	b.WriteString(s.paint(s.text, " "))
	for i, bt := range list {
		if i > 0 {
			b.WriteString(s.paint(s.text, "   "))
			x += 3
		}
		text := s.keyText(bt.key) + s.paint(s.dim, " "+bt.label)
		if bt.strong {
			text = s.pal.Mark(text, chromekit.RowState{Cursor: true, Focused: true})
			if s.pal.Depth != chromekit.Depth16 {
				text = s.keyText(bt.key) + s.bold(s.text, true, " "+bt.label)
			}
		}
		width := lipgloss.Width(text)
		m.hits = append(m.hits, hit{y: y, x0: x, x1: x + width, do: bt.do})
		b.WriteString(text)
		x += width
	}
	return b.String(), x
}

func (m *Model) coachText(s *styles, room int) string {
	text := m.coach
	if text == "" || time.Now().After(m.coachUntil) {
		text = m.saveErr
		if text == "" {
			return ""
		}
		return s.paint(s.warn, ansi.Truncate(text, max(room, 0), "…"))
	}
	if ansi.StringWidth("Tilly: "+text) <= room {
		text = "Tilly: " + text
	}
	return s.titleText(ansi.Truncate(text, max(room, 0), "…"))
}

func (m *Model) finishView() tea.View {
	s := m.styles()
	f := m.finished
	clean, hinted, skipped := 0, 0, 0
	for _, r := range f.results {
		switch r {
		case string(lessons.Clean):
			clean++
		case string(lessons.Hinted):
			hinted++
		case string(lessons.Skipped):
			skipped++
		}
	}
	tick := "✓"
	if m.ascii {
		tick = "[x]"
	}
	summary := tick + " " + plural.Count(len(f.results), "step") + " in " + clock(f.seconds) + ": " + itoa(clean) + " on your own"
	if hinted > 0 {
		summary += ", " + itoa(hinted) + " with a hint"
	}
	if skipped > 0 {
		summary += ", " + itoa(skipped) + " skipped"
	}
	lines := []string{s.titleText(f.track.Title + ": done"), "", summary}
	if m.saveErr != "" {
		lines = append(lines, s.paint(s.warn, "The tutor did not save your progress. Check the track menu."))
	}
	if f.line != "" {
		lines = append(lines, "", s.titleText("Tilly: ")+s.paint(s.text, f.line))
	}
	lines = append(lines, "", "When you are ready, run "+s.keyText("tuios")+" to start for real.")
	return m.full(lines, m.rows(), "enter choose    q leave")
}

func (m *Model) full(text []string, rows []row, keys string) tea.View {
	s := m.styles()
	var lines []string
	for _, l := range text {
		lines = append(lines, strings.Split(ansi.Wordwrap(l, min(max(m.w-2, 10), 72), ""), "\n")...)
	}
	labelW, detailW := 0, 0
	for _, r := range rows {
		labelW = max(labelW, ansi.StringWidth(r.label))
		detailW = max(detailW, ansi.StringWidth(r.detail))
	}
	rowW := labelW + 4
	if detailW > 0 {
		rowW += 3 + detailW
	}
	rowW = min(rowW, m.w-2)
	block := len(lines)
	if len(rows) > 0 {
		block += 1 + len(rows)
	}
	if keys != "" {
		block += 2
	}
	top := max((m.h-block)/2, 0)
	out := make([]string, 0, m.h)
	for range top {
		out = append(out, "")
	}
	centre := func(l string) string {
		left := max((m.w-lipgloss.Width(l))/2, 0)
		return strings.Repeat(" ", left) + ansi.Truncate(l, m.w-left, "…")
	}
	for _, l := range lines {
		out = append(out, centre(l))
	}
	if len(rows) > 0 {
		out = append(out, "")
		left := max((m.w-rowW)/2, 0)
		for i, r := range rows {
			st := chromekit.RowState{Cursor: i == m.sel, Focused: true}
			mark := "  "
			if st.Cursor {
				mark = "> "
			}
			ground := s.pal.Ground(st, chromekit.NoColor)
			if s.pal.Depth == chromekit.Depth16 {
				ground = chromekit.NoColor
			}
			text := overlay.BoldText(ground, chromekit.Readable(s.pal.AccentBright, ground), true, mark) +
				overlay.BoldText(ground, chromekit.Readable(s.pal.Fg, ground), st.Cursor, r.label)
			if r.detail != "" {
				pad := labelW - ansi.StringWidth(r.label) + 3
				text += overlay.PlainText(ground, strings.Repeat(" ", pad)) +
					overlay.Text(ground, chromekit.Readable(s.pal.FgDim, ground), r.detail)
			}
			text = s.pal.Row(ansi.Truncate(text, rowW, "…"), rowW, st, chromekit.NoColor)
			y := len(out)
			idx, do := i, r.do
			m.hits = append(m.hits, hit{y: y, x0: left, x1: left + rowW, do: func() tea.Cmd { m.sel = idx; return do() }})
			out = append(out, strings.Repeat(" ", left)+text)
		}
	}
	if keys != "" {
		out = append(out, "", centre(s.paint(s.mute, keys)))
	}
	for len(out) < m.h {
		out = append(out, "")
	}
	v := tea.NewView(strings.Join(out[:m.h], "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func itoa(n int) string { return strconv.Itoa(n) }

func clock(seconds int) string {
	return itoa(seconds/60) + ":" + strconv.FormatInt(int64(seconds%60+100), 10)[1:]
}
