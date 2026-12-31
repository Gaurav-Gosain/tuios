//go:build !js

package app

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/skills"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
)

const (
	overlayKindHelpAnswer = "helpanswer"
	helpAnswerWidth       = 84
	paletteCategoryHelp   = "Help"
	paletteHelpRows       = 3
	paletteHelpOnlyRows   = 8
	helpQueryMin          = 3
)

type helpAnswer struct {
	open    bool
	query   string
	results []skills.Section
	at      int
	md      kit.Markdown
	measure *ui.Frame
}

type helpRowsMemo struct {
	query string
	rows  []CommandPaletteItem
}

func (m *OS) paletteHelpRows(query string) []CommandPaletteItem {
	if m.helpRows.query == query && m.helpRows.rows != nil {
		return m.helpRows.rows
	}
	q, only := helpQuery(query)
	n := paletteHelpRows
	if only {
		n = paletteHelpOnlyRows
	}
	rows := []CommandPaletteItem{}
	if len(q) >= helpQueryMin {
		found := skills.Search(q, n)
		for i, s := range found {
			rows = append(rows, CommandPaletteItem{
				Name:     helpHeading(s),
				Category: paletteCategoryHelp,
				Action: func(m *OS) (*OS, tea.Cmd) {
					m.OpenHelpAnswer(q, found, i)
					return m, nil
				},
			})
		}
	}
	m.helpRows = helpRowsMemo{query: query, rows: rows}
	return rows
}

func helpHeading(s skills.Section) string {
	if s.Heading == "" {
		return s.Topic
	}
	return s.Heading
}

// OpenHelpAnswer shows result at of a help search for query.
func (m *OS) OpenHelpAnswer(query string, results []skills.Section, at int) {
	if at < 0 || at >= len(results) {
		return
	}
	m.helpAnswer = helpAnswer{open: true, query: query, results: results, at: at}
	m.helpAnswer.show()
}

func (h *helpAnswer) show() {
	text := h.results[h.at].Text
	if first, rest, ok := strings.Cut(text, "\n"); ok && strings.HasPrefix(first, "#") {
		text = strings.TrimLeft(rest, "\n")
	}
	h.md = kit.Markdown{Source: text, Focused: true}
}

// HelpAnswerOpen reports whether the help panel is up.
func (m *OS) HelpAnswerOpen() bool { return m.helpAnswer.open }

// CloseHelpAnswer takes the help panel off the screen.
func (m *OS) CloseHelpAnswer() { m.helpAnswer = helpAnswer{} }

// HelpAnswerScroll moves the section by delta lines.
func (m *OS) HelpAnswerScroll(delta int) {
	key := "down"
	if delta < 0 {
		key, delta = "up", -delta
	}
	for range delta {
		m.helpAnswer.md.Update(ui.Key(key))
	}
}

// HelpAnswerKey handles a key while the help panel is open.
func (m *OS) HelpAnswerKey(key string) tea.Cmd {
	h := &m.helpAnswer
	switch key {
	case "esc", "q":
		m.CloseHelpAnswer()
	case "left", "h":
		if h.at > 0 {
			h.at--
			h.show()
		}
	case "right", "l":
		if h.at < len(h.results)-1 {
			h.at++
			h.show()
		}
	case "a":
		if m.agentsSeen() {
			return m.askAgentAboutHelp()
		}
	default:
		h.md.Update(ui.Key(key))
	}
	return nil
}

func (m *OS) askAgentAboutHelp() tea.Cmd {
	h := m.helpAnswer
	if !h.open {
		return nil
	}
	s := h.results[h.at]
	task := "Answer this question about tuios: " + h.query + "\n\nThis part of the tuios skill (tuios --skill " + s.Topic + ") may help:\n\n" + s.Text
	m.CloseHelpAnswer()
	m.OpenInbox("")
	if !m.ShowInbox {
		return nil
	}
	cmd := m.CockpitNewAgent()
	if sh := m.Inbox.ck.spawn; sh != nil && strings.TrimSpace(sh.task.Text()) == "" {
		sh.task.SetText(task)
	}
	return cmd
}

func (m *OS) helpAnswerHints() []overlay.Hint {
	hints := []overlay.Hint{{Key: hintListMove, Label: "scroll"}}
	if len(m.helpAnswer.results) > 1 {
		hints = append(hints, overlay.Hint{Key: "←→", Label: "next match"})
	}
	if m.agentsSeen() {
		hints = append(hints, overlay.Hint{Key: "a", Label: "ask an agent"})
	}
	return m.listHints(append(hints, overlay.Hint{Key: "esc", Label: "close"}))
}

func (m *OS) renderHelpAnswer() (string, overlay.Geometry, []overlayRowHit) {
	h := &m.helpAnswer
	pal := m.overlayUI()
	inner := m.panelWidth(helpAnswerWidth) - 4
	if h.measure == nil {
		h.measure = ui.NewFrame(inner, 1, kitlook.Theme(pal))
	}
	s := h.results[h.at]
	title := "Help: " + helpHeading(s)
	note := "tuios --skill " + s.Topic
	if len(h.results) > 1 {
		note = strconv.Itoa(h.at+1) + " of " + strconv.Itoa(len(h.results)) + "  " + note
	}
	room := max(m.GetRenderHeight()-10, 6)
	rows := min(h.md.Height(h.measure, inner-1), room)
	p := kitpanel.Panel{Title: title, Width: inner, Body: max(rows, 1), Hints: m.helpAnswerHints(), Note: note, Boxed: kitpanel.Boxed(pal)}
	content, geo := m.drawKitPanel(overlayKindHelpAnswer, p, pal, func(f *ui.Frame, r kcell.Rect) {
		h.md.Draw(f, r)
	})
	return content, geo, nil
}

// OpenHelpSearch opens the palette with the help token typed.
func (m *OS) OpenHelpSearch() tea.Cmd {
	cmd := m.OpenCommandPalette()
	m.paletteList.Query.Set(HelpToken)
	return cmd
}

func helpEmpty(query string) string {
	if len(query) < helpQueryMin {
		return "Type at least three characters to search the help."
	}
	return "No help topics match. Try another word."
}
