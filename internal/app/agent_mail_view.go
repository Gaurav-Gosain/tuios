package app

import (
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
			_, n := ansi.FirstGraphemeCluster(s[i:], ansi.GraphemeWidth)
			end = i + max(n, 1)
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

func agentMailMessageText(text string) string {
	return strings.Join(session.UntrustedBodyLines(strings.TrimRight(text, "\n"), ""), "\n")
}

func (v *agentMailView) copyTarget() int {
	msg := -1
	for i := v.top; i < min(v.top+v.visible, len(v.rows)); i++ {
		msg = max(msg, v.rows[i].msg)
	}
	return msg
}

// AgentMailCopy puts the message the thread view shows on the clipboard, as it
// was sent. It does nothing outside an open thread.
func (m *OS) AgentMailCopy() tea.Cmd {
	st := &m.AgentMail
	v := &st.view
	if st.Thread == 0 || v.thread != st.Thread {
		return nil
	}
	msg := v.copyTarget()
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
	cmd := tea.Batch(m.CopyToClipboard(text), m.SaveToPasteBuffers(text))
	m.ShowNotification("Copied the message from "+v.from[msg]+".", "success", m.Settings.NotificationDuration)
	return cmd
}
