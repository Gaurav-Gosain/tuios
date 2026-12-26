package app

import (
	"slices"
	"strconv"

	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

type crewStop struct {
	crew int
	h    int
}

func (p *crewPen) lineNarrow(y0, y1 int) {
	mod := p.mod
	mp := &p.m.Inbox.ck.mp
	p.markWay()
	focus := p.focusCrew()
	if len(mod.crews) == 0 {
		return
	}
	room := y1 - y0
	x, lw := 2, 30
	switch {
	case p.w < 64:
		if mod.lead >= 0 && room > 6 {
			p.agentLine(mod.lead, 0, y0, p.w-1, 20, p.sel == mod.lead)
			mp.routes[mod.lead] = []crewPoint{{1, y0}, {1, y0 + 1}}
			y0++
		}
		p.crewBeside(focus, 1, y0, y1, crewPoint{1, y0}, true)
		return
	case p.w < 96:
		lw = 27
	}
	h := 4
	if room < 4*(len(mod.crews)+1) {
		h = 3
	}
	y := y0
	if mod.lead >= 0 {
		p.headCard(mod.lead, append([]int{mod.lead}, mod.under(mod.lead)...), x, y, lw, h)
		mp.routes[mod.lead] = []crewPoint{{x, y0}, {x, y0 + 1}}
		y += h
	} else {
		y += p.youCard(x, y, lw, min(room, 22))
	}
	trunk := crewPoint{x, y - 1}
	stops := make([]crewStop, len(mod.crews))
	total := 0
	for k, g := range mod.crews {
		stops[k] = crewStop{k, h}
		if g.head < 0 {
			stops[k].h = 1
		}
		total += stops[k].h
	}
	first, last := focus, focus+1
	used := stops[focus].h
	free := y1 - y
	if total > free {
		free--
	}
	for grew := true; grew; {
		grew = false
		if last < len(stops) && used+stops[last].h <= free {
			used += stops[last].h
			last, grew = last+1, true
		}
		if first > 0 && used+stops[first-1].h <= free {
			used += stops[first-1].h
			first, grew = first-1, true
		}
	}
	from := crewPoint{x + lw - 1, y0 + 1}
	for _, st := range stops[first:last] {
		g := mod.crews[st.crew]
		ink, rank := p.lineInk(), uint8(crewLineLow)
		if ok, n := p.lineOn(g.all()...); ok {
			ink, rank = p.l.pal.AccentBright, n
		}
		py := y
		if st.h > 1 {
			py++
		}
		leg := []crewPoint{trunk, {x, py}, {x + 3, py}}
		p.path(0, rank, ink, leg...)
		if g.head >= 0 {
			p.headCard(g.head, g.all(), x+3, y, lw-3, st.h)
			mp.routes[g.head] = leg
		} else {
			e := p.put(x+4, y, x+lw, ckSeg{t: crewShortLabel(g), fg: p.l.pal.FgDim})
			p.counts(e+1, y, x+lw, 1, g.members)
			p.box(g.members[0], x+4, y, lw-4, 1)
		}
		if st.crew == focus {
			from = crewPoint{x + lw - 1, py}
		}
		y += st.h
	}
	if n := len(stops) - (last - first); n > 0 {
		p.put(x+4, y, x+lw, ckSeg{t: strconv.Itoa(n) + " more " + plural.Word(n, "crew", "crews"), fg: p.l.pal.FgMute})
		y++
	}
	if y1-y >= 5 {
		p.mails(x, y+1, lw, y1-y-1, 2)
	}
	p.crewBeside(focus, x+lw+3, y0, y1, from, false)
}

func (p *crewPen) headCard(i int, ids []int, x, y, w, h int) {
	p.card(i, x, y, w, h, i == p.sel)
	p.counts(x+2, y+1, x+w-2, 1, ids)
	full := p.group
	if i == p.mod.lead {
		full = p.total
	}
	_, _, measured := p.mod.load(ids)
	if h > 3 && measured {
		p.graph(x+2, y+2, w-4, 1, p.sum(ids, crewBuckets, true), full, p.l.pal.Busy)
	}
	p.loadEdge(x, y+h-1, w, ids, full, true)
}

func (p *crewPen) crewBeside(k, x, y0, y1 int, from crewPoint, alone bool) {
	mp := &p.m.Inbox.ck.mp
	g := p.mod.crews[k]
	on := p.l.pal.AccentBright
	ink, rank := p.lineInk(), uint8(crewLineLow)
	if p.sel >= 0 && slices.Contains(g.members, p.sel) {
		ink, rank = on, crewLineOn
	}
	inner := p.w - 4 - x
	if inner >= 76 {
		w := (inner - 3) / 2
		spine := x + 2 + w + 1
		belt := []crewPoint{from, {x, from.y}, {x, y0}, {spine, y0}}
		p.path(0, rank, ink, belt...)
		e := p.members(g.members, y1-y0-1, 2, true, [2]int{x + 2, spine + 2}, w, spine, y0+1, g.gone)
		for _, i := range g.members {
			if leg := mp.routes[i]; leg != nil {
				mp.routes[i] = append(slices.Clone(belt), leg[1:]...)
			}
		}
		if p.sel >= 0 && y1-e >= 7 {
			p.openCard(p.sel, x+2, e+1, p.w-4-x, min(10, y1-e-1), false)
		}
		return
	}
	y := y0
	if alone {
		label := p.crewLabel(g)
		if g.head >= 0 {
			label = p.titleOf(&p.mod.nodes[g.head])
			p.box(g.head, x, y, p.w-2*x, 1)
		}
		p.heading(x, y, p.w-2*x, label, "")
		y++
		from = crewPoint{x, y}
	}
	p.stack(g.members, x, p.w-4-x, y, y1, from)
}

func (p *crewPen) stack(ids []int, x, w, y, y1 int, from crewPoint) int {
	mp := &p.m.Inbox.ck.mp
	on := p.l.pal.AccentBright
	rows := y1 - y
	if len(ids) == 0 || rows < 1 {
		return y
	}
	open := 0
	if slices.Contains(ids, p.sel) {
		open = min(p.openRows(p.sel, w), max(5, rows-(len(ids)-1)), rows)
		if open < 4 {
			open = 1
		}
	}
	tall := map[int]int{}
	used := 0
	for _, i := range ids {
		tall[i] = 1
		if i == p.sel {
			tall[i] = open
		}
		used += tall[i]
	}
	for c := crewNeeds; c <= crewWorks; c++ {
		for _, i := range ids {
			if tall[i] != 1 || p.mod.nodes[i].class != c {
				continue
			}
			for h := p.cardRows(i, w); h >= 3; h-- {
				if used+h-1 <= rows {
					tall[i] = h
					used += h - 1
					break
				}
			}
		}
	}
	show := slices.Clone(ids)
	hidden := []int{}
	for len(show) > 1 {
		need := used
		if len(hidden) > 0 {
			need++
		}
		if need <= rows {
			break
		}
		at := len(show) - 1
		if show[at] == p.sel {
			at--
		}
		used -= tall[show[at]]
		hidden = append(hidden, show[at])
		show = slices.Delete(show, at, at+1)
	}
	nameW := 10
	for _, i := range show {
		if tall[i] == 1 {
			nameW = max(nameW, ckWidth(ckSeg{t: p.titleOf(&p.mod.nodes[i])}))
		}
	}
	nameW = min(nameW, max(w/2-2, 12))
	leg := func(yy, end int, hot bool) []crewPoint {
		ink, rank := p.lineInk(), uint8(crewLineLow)
		if hot {
			ink, rank = on, crewLineOn
		}
		pts := []crewPoint{from, {x, from.y}, {x, yy}, {end, yy}}
		p.path(0, rank, ink, pts...)
		return pts
	}
	for _, i := range show {
		h := tall[i]
		if h == 1 {
			mp.routes[i] = leg(y, x+3, i == p.sel)
			p.agentLine(i, x+2, y, w, nameW, i == p.sel)
		} else {
			mp.routes[i] = leg(y+1, x+2, i == p.sel)
			if i == p.sel {
				p.openCard(i, x+2, y, w, h, true)
			} else {
				p.agentCard(i, x+2, y, w, h, false)
			}
		}
		y += h
	}
	if len(hidden) > 0 {
		leg(y, x+3, false)
		e := p.put(x+4, y, x+w, ckSeg{t: strconv.Itoa(len(hidden)) + " more", fg: p.l.pal.FgDim})
		p.counts(e+3, y, x+w, 2, hidden)
		y++
	}
	return y
}

func (p *crewPen) cardRows(i, w int) int {
	if !p.asks(i) {
		return 3
	}
	t, _ := p.saying(&p.mod.nodes[i])
	return 2 + max(len(crewWrap(t, w-4, p.openLines(i))), 1)
}

func (p *crewPen) openLines(i int) int {
	if p.asks(i) {
		return 6
	}
	return 2
}

func (p *crewPen) openRows(i, w int) int {
	n := &p.mod.nodes[i]
	t, _ := p.saying(n)
	h := 2 + len(crewWrap(t, w-4, p.openLines(i))) + len(crewWrap(p.second(n), w-4, 3))
	if n.measured {
		h++
	}
	for _, e := range p.mod.events {
		if e.a == i || e.b == i {
			h++
		}
	}
	return min(max(h, 4), 9)
}

func (p *crewPen) openCard(i, x, y, w, h int, place bool) {
	n := &p.mod.nodes[i]
	pal := p.l.pal
	if place {
		p.card(i, x, y, w, h, true)
	} else {
		p.frame(x, y, w, h, crewLineOn, pal.AccentBright)
		e := p.titleLine(n, x+1, y, w-2)
		p.c.mark(pal, x+4, y, e-x-4, 1, ckOn)
	}
	end := y + h - 1
	t, ink := p.saying(n)
	if n.class == crewWorks || n.class == crewReview || n.class == crewQuiet {
		ink = pal.Fg
	}
	at := y + 1
	for _, line := range crewWrap(t, w-4, max(min(p.openLines(i), end-at-1), 1)) {
		p.put(x+2, at, x+w-2, ckSeg{t: line, fg: ink})
		at++
	}
	for _, line := range crewWrap(p.second(n), w-4, min(3, end-at-1)) {
		p.put(x+2, at, x+w-2, ckSeg{t: line, fg: pal.FgDim})
		at++
	}
	if n.measured && at < end {
		p.graph(x+2, at, 18, 1, p.sum([]int{i}, crewBuckets, true), p.full, pal.Busy)
		if words := "last 3 min"; w >= 24+len(words) {
			p.put(x+22, at, x+w-2, ckSeg{t: words, fg: pal.FgMute})
		}
		at++
	}
	for _, e := range p.mod.events {
		if at >= end {
			break
		}
		if e.a != i && e.b != i {
			continue
		}
		who := e.from
		if e.a == i {
			who = "to " + e.to
		}
		q := p.put(x+2, at, x+w-8, ckSeg{t: ckTrunc(who, 20), fg: pal.FgDim})
		p.put(q+2, at, x+w-2, ckSeg{t: ckTrunc(crewEventText(e), x+w-4-q), fg: pal.FgMute})
		at++
	}
	p.loadEdge(x, y+h-1, w, []int{i}, p.full, false)
}
