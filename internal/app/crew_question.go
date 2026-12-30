package app

import (
	"strconv"

	"tuios.dev/cellstr"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (r ckRow) mapQuestion() bool {
	it := &r.item
	return r.hasItem && it.Kind == session.AttentionAsk && it.RequestID != "" && it.Given == nil &&
		it.Access == nil && it.Secret == nil && it.Upgrade == nil && it.Plugin == nil && it.SnoozedUntil == 0 &&
		len(it.Options) > 0 && len(it.Options) <= 9
}

func (p *crewPen) questionLines(y0, y1 int) []string {
	if p.sel < 0 || p.m.CockpitTop() != CockpitBase || p.m.InboxAgentsMarks() > 0 {
		return nil
	}
	n := &p.mod.nodes[p.sel]
	it := &n.row.item
	m := p.m
	if !n.row.mapQuestion() || m.inboxThere(it) || m.inboxAsksYes(it) || m.inboxPanePrompt(*it) != nil || !inboxPrintable(it) {
		return nil
	}
	if held, _ := m.inboxTypingHeld(*it, p.now); held {
		return nil
	}
	width := p.w - 8
	if width < 12 {
		return nil
	}
	if it.Summary == "" {
		return nil
	}
	lines := cellstr.Wrap(it.Summary, width, cellstr.WrapOptions{Hard: true})
	for i, o := range it.Options {
		if o == "" {
			return nil
		}
		for j, line := range cellstr.Wrap(o, width-4, cellstr.WrapOptions{Hard: true}) {
			prefix := "    "
			if j == 0 {
				prefix = " " + strconv.Itoa(i+1) + "  "
			}
			lines = append(lines, prefix+line)
		}
	}
	y := y1 - len(lines) - 2
	if y-y0 < 10 {
		m.Inbox.ck.cutKey = inboxShownKey(*it)
		return nil
	}
	return lines
}

func (p *crewPen) questionCard(y int, lines []string) {
	n := &p.mod.nodes[p.sel]
	pal := p.l.pal
	h := len(lines) + 2
	p.wipe(0, y, p.w, h)
	p.frame(2, y, p.w-4, h, crewLineCard, pal.Attention)
	p.put(3, y, p.w-3, ckSeg{t: " " + ckTrunc(p.titleOf(n), p.w-13) + " asks ", fg: pal.Attention, attrs: ckBold})
	for j, line := range lines {
		p.text(4, y+1+j, p.w-4, line, pal.Fg)
	}
	p.m.noteInboxShown(&n.row.item, "map", nil, p.now)
}
