package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const askPageRows = 5

const (
	askPageLeast  = 2
	askPanelFrame = 2
)

type askPager struct {
	key                       string
	drawn                     bool
	scroll, page, total, seen int
}

func (p *askPager) unread() bool { return !p.drawn || p.seen < p.total }

func (p *askPager) next() { p.scroll = min(p.scroll+p.page, p.seen, max(p.total-p.page, 0)) }

func (p *askPager) back() { p.scroll = max(p.scroll-p.page, 0) }

func (p *askPager) show(lines []string, room int) []string {
	if key := strconv.Itoa(len(lines)) + ansi.Strip(strings.Join(lines, "\n")); !p.drawn || key != p.key {
		*p = askPager{key: key, drawn: true}
	}
	p.total, p.page = len(lines), max(min(room, len(lines)), 0)
	p.scroll = min(p.scroll, p.total-p.page)
	last := p.scroll + p.page
	if p.scroll <= p.seen {
		p.seen = max(p.seen, last)
	}
	return lines[p.scroll:last]
}

func (p *askPager) position(key string, width int) string {
	long, short := fmt.Sprintf("Lines %d to %d of %d.", p.scroll+1, p.scroll+p.page, p.total), fmt.Sprintf("%d-%d of %d.", p.scroll+1, p.scroll+p.page, p.total)
	more := ""
	switch {
	case p.page == 0:
		return "Make the terminal larger to see all."
	case p.unread():
		more = " " + key + " shows more."
	case p.scroll > 0:
		more = " PgUp goes back."
	}
	if ansi.StringWidth(long+more) <= width-1 {
		return long + more
	}
	return short + more
}

type askBody struct {
	title, pinned, details, notes []string
	keys                          string
	sent                          bool
	labels                        []string
	cursor                        *int
	risky                         bool
}

func (m *OS) askPanelBody(p *askPager, b askBody, width int, pal chromekit.Palette) (body []string, top int) {
	bg := pal.Canvas
	blank := dialogBodyLine("", width, pal.FgDim, bg)
	note := func(s string) string { return dialogBodyLine(s, width, pal.FgMute, bg) }
	rule := chromekit.Fill(overlay.Style(bg).Render(" ")+overlay.DashRule(max(width-2, 0), bg, pal), width, bg)
	keys := b.keys
	if b.sent {
		keys = "Sending your answer..."
	}
	notes := slices.Clone(b.notes)
	if keys != "" {
		notes = append(notes, note(keys))
	}
	if len(notes) > 0 {
		notes = append([]string{blank}, notes...)
	}
	answers := func() []string {
		locked := p.unread()
		if locked && !b.sent {
			*b.cursor = 0
		}
		return askAnswerRows(b.labels, 0, *b.cursor, b.risky, locked, width, pal)
	}
	room := m.askPanelRoom() - 3
	end := 1 + len(b.labels)
	head := append(slices.Clone(b.title), blank)
	fits := func(notes []string) bool { return len(head)+len(b.details)+len(notes)+end <= room }
	for _, notes := range [][]string{notes, nil} {
		if fits(notes) {
			body = append(append(append(head, p.show(b.details, len(b.details))...), notes...), rule)
			return append(body, answers()...), len(body)
		}
	}
	head = append(slices.Clone(b.title), b.pinned...)
	page := room - len(head) - end - 1
	notes = b.notes
	details := b.details
	if roomy := page - len(notes) - 1; roomy >= askPageRows {
		head, page = append(head, blank), roomy
	} else {
		notes = nil
	}
	if page < askPageLeast {
		page = m.GetRenderHeight() - askPanelFrame - len(head) - end - 1
	}
	if page < askPageLeast {
		page += len(head) - 1
		head, details = slices.Clone(b.title[:1]), withoutEmptyLines(slices.Concat(b.title[1:], b.pinned, details))
	}
	shown := p.show(details, page)
	more, ink := p.position("Down", width), pal.Warn
	switch {
	case b.sent:
		more, ink = keys, pal.FgMute
	case p.page > 0 && !p.unread():
		ink = pal.FgMute
	}
	body = append(append(head, shown...), dialogBodyLine(more, width, ink, bg))
	body = append(append(body, notes...), rule)
	return append(body, answers()...), len(body)
}

func askAnswerRows(labels []string, from, cursor int, risky, locked bool, width int, pal chromekit.Palette) []string {
	const why = "  (read every line first)"
	rows := make([]string, len(labels))
	for i, label := range labels {
		if locked && i > 0 {
			if i == 1 && ansi.StringWidth(label+why) <= width-4 {
				label += why
			}
			rows[i] = dialogAnswerRow(overlay.Truncate(label, max(width-4, 1)), false, true, width, pal)
			continue
		}
		on := cursor == from+i
		rows[i] = dialogAnswerRow(overlay.Truncate(label, max(width-4, 1)), on, on && risky && i > 0, width, pal)
	}
	return rows
}

func quotedReason(name string) string {
	return "“" + strings.NewReplacer("“", "'", "”", "'", "\"", "'").Replace(printableTitle(name)) + "”"
}

func askingPane(it session.AttentionItem) string {
	if it.Window == "" {
		return "A process on this machine"
	}
	return "Pane " + shortID(it.Window) + " in session " + printableTitle(it.Session)
}

func askingName(it session.AttentionItem) string {
	if it.Window == "" || printableTitle(it.Name) == "" {
		return ""
	}
	return " The pane's name is " + session.QuotedAgentName(it.Name, 40) + "."
}
