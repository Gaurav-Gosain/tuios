package app

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type agentMailRow struct {
	msg, line int
	a, b      int
	pad       int
}

type agentMailView struct {
	thread  uint64
	rows    []agentMailRow
	lines   [][]string
	ids     []uint64
	from    []string
	top     int
	visible int
	bodyX   int
	bodyY   int
	textX   int
	width   int
}

type agentMailPos struct{ row, col int }

type agentMailSel struct {
	down, dragged, on bool
	anchor, head      agentMailPos
}

func (s agentMailSel) ordered() (agentMailPos, agentMailPos) {
	a, b := s.anchor, s.head
	if b.row < a.row || b.row == a.row && b.col < a.col {
		a, b = b, a
	}
	return a, b
}

func agentMailBodyLine(raw string) string {
	return strings.TrimRight(printableRunes(strings.ReplaceAll(raw, "\t", "    ")), " ")
}

func agentMailWrapLine(s string, width int) (spans [][2]int, pad int) {
	width = max(width, 1)
	if s == "" {
		return [][2]int{{0, 0}}, 0
	}
	if indent := len(s) - len(strings.TrimLeft(s, " ")); indent < width/2 {
		pad = indent
	}
	for i, first := 0, true; i < len(s); first = false {
		w := width
		if !first {
			w = max(width-pad, 1)
		}
		j, cols, brk, text := i, 0, -1, false
		for j < len(s) {
			g, gw := ansi.FirstGraphemeCluster(s[j:], ansi.GraphemeWidth)
			if g == "" {
				g = s[j : j+1]
			}
			if cols+gw > w {
				break
			}
			if g == " " {
				if text {
					brk = j
				}
			} else {
				text = true
			}
			cols += gw
			j += len(g)
		}
		if j >= len(s) {
			spans = append(spans, [2]int{i, len(s)})
			break
		}
		end := j
		if brk > i {
			end = brk
		}
		if end == i {
			g, _ := ansi.FirstGraphemeCluster(s[i:], ansi.GraphemeWidth)
			end = i + max(len(g), 1)
		}
		for end < len(s) && s[end] == ' ' {
			end++
		}
		spans = append(spans, [2]int{i, end})
		i = end
	}
	return spans, pad
}

func (v *agentMailView) rowText(r agentMailRow) string {
	line := v.lines[r.msg][r.line]
	return strings.Repeat(" ", r.pad) + strings.TrimRight(line[r.a:r.b], " ")
}

func (v *agentMailView) offsetAt(r agentMailRow, col int, after bool) int {
	line := v.lines[r.msg][r.line]
	c := col - r.pad
	if c < 0 {
		return r.a
	}
	x := 0
	for i := r.a; i < r.b; {
		g, gw := ansi.FirstGraphemeCluster(line[i:r.b], ansi.GraphemeWidth)
		if g == "" {
			g = line[i : i+1]
		}
		if x+max(gw, 1) > c {
			if after {
				return i + len(g)
			}
			return i
		}
		x += gw
		i += len(g)
	}
	return r.b
}

func (v *agentMailView) selBytes(s agentMailSel, i int) (from, to int, ok bool) {
	a, b := s.ordered()
	if !s.on || i < a.row || i > b.row || i >= len(v.rows) || v.rows[i].line < 0 {
		return 0, 0, false
	}
	r := v.rows[i]
	from, to = r.a, r.b
	if i == a.row {
		from = v.offsetAt(r, a.col, false)
	}
	if i == b.row {
		to = v.offsetAt(r, b.col, true)
	}
	return from, max(from, to), true
}

func (v *agentMailView) selText(s agentMailSel) string {
	a, b := s.ordered()
	var sb strings.Builder
	lastMsg, lastLine := -1, -1
	for i := max(a.row, 0); i <= min(b.row, len(v.rows)-1); i++ {
		from, to, ok := v.selBytes(s, i)
		if !ok {
			continue
		}
		r := v.rows[i]
		switch {
		case lastMsg < 0:
		case r.msg != lastMsg:
			sb.WriteString("\n\n")
		case r.line != lastLine:
			sb.WriteString("\n")
		}
		lastMsg, lastLine = r.msg, r.line
		sb.WriteString(v.lines[r.msg][r.line][from:to])
	}
	return strings.TrimRight(sb.String(), " ")
}

func (v *agentMailView) posAt(lx, ly int) (agentMailPos, bool) {
	y := ly - v.bodyY
	if y < 0 || y >= v.visible || v.top+y >= len(v.rows) {
		return agentMailPos{}, false
	}
	return agentMailPos{row: v.top + y, col: lx - v.bodyX - v.textX}, true
}

func (m *OS) agentMailPress(lx, ly int) bool {
	st := &m.AgentMail
	if st.Thread == 0 || st.Composing || st.view.thread != st.Thread {
		return false
	}
	p, ok := st.view.posAt(lx, ly)
	if !ok {
		return false
	}
	st.sel = agentMailSel{down: true, anchor: p, head: p}
	if msg := st.view.rows[p.row].msg; msg >= 0 {
		st.pick = st.view.ids[msg]
	}
	return true
}

func (m *OS) agentMailDrag(x, y int) {
	st := &m.AgentMail
	h, ok := m.overlayHitByKind("agentmail")
	if !ok || st.view.visible <= 0 {
		return
	}
	v := &st.view
	row := y - h.OriginY - v.bodyY
	switch {
	case row < 0:
		v.top = max(v.top-1, 0)
		row = 0
	case row >= v.visible:
		v.top = min(v.top+1, max(len(v.rows)-v.visible, 0))
		row = v.visible - 1
	}
	st.ThreadScroll = v.top
	st.sel.head = agentMailPos{row: v.top + row, col: x - h.OriginX - v.bodyX - v.textX}
	if st.sel.head != st.sel.anchor {
		st.sel.dragged, st.sel.on = true, true
	}
}

// AgentMailRelease ends a press in the thread view. A drag copies what it
// selected when appearance.copy_on_select is on. ok is false when no press
// was down.
func (m *OS) AgentMailRelease() (tea.Cmd, bool) {
	st := &m.AgentMail
	if !st.sel.down {
		return nil, false
	}
	st.sel.down = false
	if !st.sel.dragged {
		st.sel = agentMailSel{}
		return nil, true
	}
	if !m.Settings.CopyOnSelect {
		return nil, true
	}
	return m.agentMailCopySelection(), true
}

func (m *OS) agentMailCopySelection() tea.Cmd {
	text := m.AgentMail.view.selText(m.AgentMail.sel)
	if text == "" {
		return nil
	}
	cmd := batchCmds(m.CopyToClipboard(text), m.SaveToPasteBuffers(text))
	m.ShowNotification(agentMailLinesNote(text), "success", m.Settings.NotificationDuration)
	return cmd
}

// AgentMailPage moves a page: in an open thread the rows in view less one,
// so one row stays on screen, and in the list ten threads.
func (m *OS) AgentMailPage(dir int) {
	st := &m.AgentMail
	if st.Thread != 0 && st.view.thread == st.Thread && st.view.visible > 0 {
		m.AgentMailMove(dir * max(st.view.visible-1, 1))
		return
	}
	m.AgentMailMove(dir * 10)
}

// AgentMailClearSelection takes the selection off the thread view, and
// reports whether there was one.
func (m *OS) AgentMailClearSelection() bool {
	on := m.AgentMail.sel.on
	m.AgentMail.sel = agentMailSel{}
	return on
}

func agentMailLinesNote(text string) string {
	n := strings.Count(text, "\n") + 1
	if n == 1 {
		return "Copied 1 line."
	}
	return "Copied " + strconv.Itoa(n) + " lines."
}

func agentMailMessageText(text string) string {
	return strings.Join(session.UntrustedBodyLines(strings.TrimRight(text, "\n"), ""), "\n")
}

func (v *agentMailView) copyTarget(pick uint64) int {
	msg := -1
	for i := v.top; i < min(v.top+v.visible, len(v.rows)); i++ {
		r := v.rows[i].msg
		if r >= 0 && v.ids[r] == pick {
			return r
		}
		msg = max(msg, r)
	}
	return msg
}

// AgentMailCopy puts the selection of the thread view on the clipboard, or
// with no selection the message in view, as it was sent. It does nothing
// outside an open thread.
func (m *OS) AgentMailCopy() tea.Cmd {
	st := &m.AgentMail
	v := &st.view
	if st.Thread == 0 || v.thread != st.Thread {
		return nil
	}
	if st.sel.on {
		return m.agentMailCopySelection()
	}
	msg := v.copyTarget(st.pick)
	if msg < 0 {
		return nil
	}
	var text string
	for _, mm := range m.agentMailThreadMessages(st.Thread) {
		if mm.ID == v.ids[msg] {
			text = agentMailMessageText(mm.Text)
		}
	}
	if text == "" {
		return nil
	}
	cmd := batchCmds(m.CopyToClipboard(text), m.SaveToPasteBuffers(text))
	m.ShowNotification("Copied the message from "+v.from[msg]+".", "success", m.Settings.NotificationDuration)
	return cmd
}
