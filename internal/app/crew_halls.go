package app

import (
	"slices"
	"sort"
	"strconv"

	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

const (
	hallMin  = 28
	hallMost = 46
)

type crewColumn struct {
	host string
	crew int
	head int
	ids  []int
}

func (c crewColumn) all() []int {
	if c.head < 0 {
		return c.ids
	}
	return append([]int{c.head}, c.ids...)
}

func (mod *crewModel) columnKey(c crewColumn) string {
	g := mod.crews[c.crew]
	switch {
	case g.head >= 0:
		return c.host + "\x00" + mod.nodes[g.head].key
	case g.gone:
		return c.host + "\x00gone\x00" + mod.nodes[g.members[0]].gone
	case g.fromYou:
		return c.host + "\x00you"
	}
	return c.host + "\x00lead"
}

func (mp *ckMap) columns() []crewColumn {
	mod := mp.model
	var cols []crewColumn
	for k, g := range mod.crews {
		at := map[string]int{}
		for _, i := range g.all() {
			h := mod.nodes[i].e.Host
			j, ok := at[h]
			if !ok {
				j = len(cols)
				at[h] = j
				cols = append(cols, crewColumn{host: h, crew: k, head: -1})
			}
			if i == g.head {
				cols[j].head = i
			} else {
				cols[j].ids = append(cols[j].ids, i)
			}
		}
	}
	type place struct {
		c          crewColumn
		host, rank int
	}
	places := make([]place, len(cols))
	hosts := map[string]int{}
	for i, c := range cols {
		r, ok := mp.hall[mod.columnKey(c)]
		if !ok {
			n := mod.counts(c.all())
			r = 1<<20 - 1000*min(n[crewNeeds]+n[crewStopped], 99) + i
		}
		places[i] = place{c: c, rank: r}
		if at, ok := hosts[c.host]; !ok || r < at {
			hosts[c.host] = r
		}
	}
	for i := range places {
		places[i].host = hosts[places[i].c.host]
	}
	sort.SliceStable(places, func(a, b int) bool {
		if places[a].host != places[b].host {
			return places[a].host < places[b].host
		}
		return places[a].rank < places[b].rank
	})
	mp.hall = map[string]int{}
	for i := range places {
		cols[i] = places[i].c
		mp.hall[mod.columnKey(cols[i])] = i
	}
	return cols
}

func hallWidth(cols []crewColumn, w int) int {
	n := 0
	for i, c := range cols {
		switch {
		case i == 0:
			n += 4
		case cols[i-1].host != c.host:
			n += 6
		default:
			n += 2
		}
		n += w
	}
	return n
}

func (p *crewPen) hallWindow(cols []crewColumn, room int) (first, last, w int) {
	mp := &p.m.Inbox.ck.mp
	least := min(hallMin, room-4)
	last = len(cols)
	if hallWidth(cols, least) > room {
		focus := slices.IndexFunc(cols, func(c crewColumn) bool { return c.head == p.sel && p.sel >= 0 || slices.Contains(c.ids, p.sel) })
		first = min(max(mp.hallAt, 0), len(cols)-1)
		if focus >= 0 && focus < first {
			first = focus
		}
		grow := func() {
			last = first + 1
			for last < len(cols) && hallWidth(cols[first:last+1], least) <= room {
				last++
			}
		}
		grow()
		for focus >= last {
			first++
			grow()
		}
		for first > 0 && hallWidth(cols[first-1:last], least) <= room {
			first--
		}
	}
	mp.hallAt = first
	for w = least; (w < hallMost || last-first < len(cols)) && hallWidth(cols[first:last], w+1) <= room; w++ {
	}
	return first, last, w
}

func (p *crewPen) hallTop(y0 int, tall bool) (y int, lead, you crewPoint) {
	mp := &p.m.Inbox.ck.mp
	at := p.mod.lead
	on := p.l.pal.AccentBright
	ink, rank := p.lineInk(), uint8(crewLineLow)
	if at >= 0 && p.onWay[at] {
		ink, rank = on, crewLineOn
	}
	if tall {
		const yw, lx, lh = 38, 46, 8
		h := p.youCard(2, y0, yw, 40)
		you = crewPoint{2 + yw/2, y0 + h - 1}
		if at < 0 {
			p.latest(2+yw+4, y0, p.w-2, h)
			return y0 + h, you, you
		}
		lw := min(66, p.w-2-lx)
		leg := []crewPoint{{2 + yw - 1, y0 + 1}, {lx, y0 + 1}}
		p.path(0, rank, ink, leg...)
		mp.routes[at] = leg
		p.hallLead(lx, y0, lw, lh)
		p.latest(lx+lw+4, y0, p.w-2, lh)
		return y0 + max(h, lh), crewPoint{lx + lw/2, y0 + lh - 1}, you
	}
	wait := p.waiting()
	x := p.put(2, y0, 0, ckSeg{t: "You ", fg: p.l.pal.Fg, attrs: ckBold})
	you = crewPoint{3, y0}
	if len(wait) > 0 {
		x = p.counts(x, y0, p.w-8, 1, wait)
	}
	if at < 0 {
		return y0 + 1, you, you
	}
	n := &p.mod.nodes[at]
	leg := []crewPoint{{x, y0}, {x + 2, y0}}
	p.path(0, rank, ink, leg...)
	mp.routes[at] = leg
	x += 4
	g, gi := p.l.ckMark(n.e.State, n.e.DoneSeen)
	name := p.nameInk(n)
	if p.sel == at {
		name.fg = on
	}
	name.t = ckTrunc(p.titleOf(n), max(p.w-x-10, 4))
	e := p.put(x, y0, p.w-4, ckSeg{t: g + " ", fg: gi}, name)
	if p.sel == at {
		p.c.mark(p.l.pal, x+2, y0, e-x-2, 1, ckOn)
	}
	p.box(at, x-1, y0, e-x+2, 1)
	if t, _ := p.saying(n); p.w-e > 24 {
		e = p.put(e+2, y0, p.w-6, ckSeg{t: ckTrunc(t, min(p.w-e-10, 48)), fg: p.l.pal.FgMute})
	}
	p.path(0, rank, ink, crewPoint{e + 1, y0}, crewPoint{e + 3, y0})
	return y0 + 1, crewPoint{e + 3, y0}, you
}

func (p *crewPen) hallLead(x, y, w, h int) {
	i := p.mod.lead
	n := &p.mod.nodes[i]
	ids := p.leads()
	p.card(i, x, y, w, h, i == p.sel)
	half := w
	if _, _, measured := p.mod.load(ids); measured && w >= 50 {
		half = w - w/2
		p.graph(x+half, y+2, w-half-2, 4, p.sum(ids, crewBuckets, true), p.total, p.l.pal.Busy)
	}
	t, ink := p.saying(n)
	p.put(x+2, y+1, x+w-2, ckSeg{t: ckTrunc(t, w-4), fg: ink})
	p.put(x+2, y+2, x+half-2, ckSeg{t: ckTrunc(p.second(n), half-4), fg: p.l.pal.FgMute})
	p.counts(x+2, y+4, x+half-2, 3, ids)
	p.put(x+2, y+6, x+w-2, ckSeg{t: ckTrunc(p.m.ckMachine(n.e.Host), w-4), fg: p.l.pal.FgMute})
	p.loadEdge(x, y+h-1, w, ids, p.total, true)
}

func (p *crewPen) latest(x, y, right, h int) {
	w := right - x
	if w < 50 || len(p.mod.events) == 0 {
		return
	}
	p.heading(x, y, w, "Latest", "")
	names := min(w/2-3, 36)
	for k, e := range p.mod.events {
		if k >= h-1 {
			return
		}
		p.mail(e, x, y+1+k, 6+names, 1, k == 0 && p.at-e.at < int64(crewPulseFresh))
		p.put(x+7+names, y+1+k, right, ckSeg{t: ckTrunc(crewEventText(e), w-7-names), fg: p.l.pal.FgMute})
	}
}

func (p *crewPen) drawHalls(y0, y1 int) {
	mp := &p.m.Inbox.ck.mp
	mod := p.mod
	p.markWay()
	mp.cols = mp.columns()
	tall := p.w >= 120 && y1-y0 >= 34
	y, lead, you := p.hallTop(y0, tall)
	if len(mp.cols) == 0 {
		return
	}
	first, last, w := p.hallWindow(mp.cols, p.w-4)
	mp.hallTo = last
	aside := first > 0 || last < len(mp.cols)
	if aside {
		y1--
	}
	both := false
	for _, c := range mp.cols[first:last] {
		both = both || mod.lead >= 0 && mod.crews[c.crew].fromYou
	}
	byLead, byYou := y, y
	if both {
		byYou = y + 1
		y++
	}
	y++
	if tall {
		y++
	}
	x, low := 2, y+3
	for a := first; a < last; {
		b := a
		for b < last && mp.cols[b].host == mp.cols[a].host {
			b++
		}
		hw := hallWidth(mp.cols[a:b], w)
		if slack := p.w - 2 - x - hw; b == last && slack < b-a+2 {
			hw += slack
		}
		cx, end := x+2, y+2
		if tall {
			end++
		}
		for _, c := range mp.cols[a:b] {
			from, belt, net := lead, byLead, uint8(1)
			if mod.crews[c.crew].fromYou {
				from, belt, net = you, byYou, 2
			}
			end = max(end, p.hallCrew(c, cx, y+1, w, y1-1, from, belt, net, tall))
			cx += w + 2
		}
		if tall && end < y1-1 {
			end++
		}
		p.hall(mp.cols[a].host, x, y, hw, end+1-y)
		low = max(low, end+1)
		x += hw + 2
		a = b
	}
	if aside {
		p.hallAside(first, last, min(low, y1))
	}
}

func (p *crewPen) hall(host string, x, y, w, h int) {
	var ids []int
	for i := range p.mod.nodes {
		if p.mod.nodes[i].e.Host == host {
			ids = append(ids, i)
		}
	}
	pal := p.l.pal
	p.frame(x, y, w, h, 0, p.l.edge)
	p.put(x+2, y, x+w-2, ckSeg{t: " " + ckTrunc(p.m.ckMachine(host), w-8) + " ", fg: pal.Fg, attrs: ckBold})
	end, b := x+w-2, y+h-1
	cpu, mem, measured := p.mod.load(ids)
	if mem > 0 {
		end = p.putR(end, b, ckSeg{t: " " + crewMemory(mem) + " ", fg: pal.FgMute}) - 1
	}
	if !measured {
		p.putR(end, b, ckSeg{t: " " + plural.Count(len(ids), "agent") + " ", fg: pal.FgMute})
		return
	}
	words, share := crewCores(cpu), 0.0
	if cores := p.hostCores(host); cores > 0 {
		share = min(cpu/float64(cores)/100, 1)
		words = strconv.Itoa(int(share*100+0.5)) + "% of " + strconv.Itoa(cores) + " cores"
	}
	end = p.putR(end, b, ckSeg{t: " " + words + " ", fg: pal.Fg, attrs: ckBold})
	if share > 0 {
		p.meter(x+1, b, end-x-1, share)
	}
}

func (p *crewPen) hallCrew(c crewColumn, x, y, w, y1 int, from crewPoint, belt int, net uint8, tall bool) int {
	mp := &p.m.Inbox.ck.mp
	g := p.mod.crews[c.crew]
	ink, rank := p.lineInk(), uint8(crewLineLow)
	if ok, r := p.lineOn(c.all()...); ok {
		ink, rank = p.l.pal.AccentBright, r
	}
	if tall {
		y++
	}
	if c.head < 0 {
		label := p.crewLabel(g)
		if g.head >= 0 {
			label = "Works for " + p.titleOf(&p.mod.nodes[g.head])
		}
		p.path(net, rank, ink, from, crewPoint{from.x, belt}, crewPoint{x, belt}, crewPoint{x, y})
		p.put(x+2, y, x+w, ckSeg{t: ckTrunc(label, w-2), fg: p.l.pal.FgDim})
		return p.stack(c.ids, x, w-2, y+1, y1, crewPoint{x, y})
	}
	n := &p.mod.nodes[c.head]
	ids := c.all()
	if y1-y < 5 {
		p.path(net, rank, ink, from, crewPoint{from.x, belt}, crewPoint{x, belt}, crewPoint{x, y}, crewPoint{x + 1, y})
		p.agentLine(c.head, x, y, w, 20, c.head == p.sel)
		return p.stack(c.ids, x, w-2, y+1, y1, crewPoint{x, y})
	}
	h := 3
	switch room := y1 - y; {
	case room >= 22:
		h = 5
	case room >= 12:
		h = 4
	}
	ex := x + min(5+ckWidth(ckSeg{t: p.titleOf(n)})+1, w-5)
	if from.x > ex && from.x <= min(ex+4, x+w-5) {
		ex = from.x
	}
	leg := []crewPoint{from, {from.x, belt}, {ex, belt}, {ex, y}}
	p.path(net, rank, ink, leg...)
	mp.routes[c.head] = leg
	if h < 5 {
		p.headCard(c.head, ids, x, y, w, h)
	} else {
		p.card(c.head, x, y, w, h, c.head == p.sel)
		t, tone := p.saying(n)
		p.put(x+2, y+1, x+w-2, ckSeg{t: ckTrunc(t, w-4), fg: tone})
		p.put(x+2, y+2, x+w-2, ckSeg{t: ckTrunc(p.second(n), w-4), fg: p.l.pal.FgMute})
		p.counts(x+2, y+3, x+w-14, 2, ids)
		if _, _, measured := p.mod.load(ids); measured {
			p.graph(x+w-12, y+3, 10, 1, p.sum(ids, 10, true), p.group, p.l.pal.Busy)
		}
		p.loadEdge(x, y+h-1, w, ids, p.group, true)
	}
	return p.stack(c.ids, x, w-2, y+h, y1, crewPoint{x, y + h - 1})
}

func (p *crewPen) countWidth(ids []int, gap int) int {
	w := 0
	for _, n := range p.mod.counts(ids) {
		if n > 0 {
			w += 2 + len(strconv.Itoa(n)) + gap
		}
	}
	return max(w-gap, 0)
}

func (p *crewPen) hallAside(first, last, y int) {
	mp := &p.m.Inbox.ck.mp
	ck := &p.m.Inbox.ck
	left, right := ckGlyph{"‹", "‹", "<"}, ckGlyph{"›", "›", ">"}
	side := func(cols []crewColumn) (ids []int, words string) {
		for _, c := range cols {
			ids = append(ids, c.all()...)
		}
		words = plural.Count(len(cols), "crew")
		hosts := map[string]bool{}
		for _, c := range cols {
			hosts[c.host] = true
		}
		switch {
		case len(hosts) > 1:
			words += " on " + plural.Count(len(hosts), "machine")
		case first < last && cols[0].host != mp.cols[first].host:
			words += " on " + ckTrunc(p.m.ckMachine(cols[0].host), 20)
		}
		return ids, words
	}
	hit := func(c crewColumn, x0, x1 int) {
		ck.hits = append(ck.hits, ckHit{x0: x0, y0: p.top + y, x1: x1, y1: p.top + y + 1, kind: ckHitRow, key: p.mod.nodes[c.all()[0]].row.key})
	}
	if first > 0 {
		ids, words := side(mp.cols[:first])
		e := p.put(2, y, 0, ckSeg{t: p.l.g(left) + " ", fg: p.l.pal.AccentBright, attrs: ckBold}, ckSeg{t: words, fg: p.l.pal.FgDim})
		e = p.counts(e+2, y, p.w/2, 2, ids)
		hit(mp.cols[first-1], 2, e)
	}
	if last < len(mp.cols) {
		ids, words := side(mp.cols[last:])
		x := p.w - 4 - p.countWidth(ids, 2) - 2 - ckWidth(ckSeg{t: words})
		e := p.put(x, y, 0, ckSeg{t: words, fg: p.l.pal.FgDim})
		p.counts(e+2, y, p.w-4, 2, ids)
		p.putR(p.w-2, y, ckSeg{t: p.l.g(right), fg: p.l.pal.AccentBright, attrs: ckBold})
		hit(mp.cols[last], x, p.w-2)
	}
}

func (mp *ckMap) stepHalls(at, dx, dy int) int {
	mod := mp.model
	if at == mod.lead {
		if (dx > 0 || dy > 0) && len(mp.cols) > 0 {
			return mp.cols[min(mp.hallAt, len(mp.cols)-1)].all()[0]
		}
		return -1
	}
	here := func(c crewColumn) bool { return c.head == at || slices.Contains(c.ids, at) }
	k := slices.IndexFunc(mp.cols, here)
	if k < 0 {
		return -1
	}
	from := slices.IndexFunc(mp.boxes, func(b crewPlaceBox) bool { return b.node == at })
	if dx != 0 {
		if k+dx < 0 || k+dx >= len(mp.cols) {
			return -1
		}
		ids := mp.cols[k+dx].all()
		best, far := ids[0], 1<<20
		for _, b := range mp.boxes {
			if from >= 0 && slices.Contains(ids, b.node) {
				if d := max(b.y0-mp.boxes[from].y0, mp.boxes[from].y0-b.y0); d < far {
					best, far = b.node, d
				}
			}
		}
		return best
	}
	ids := mp.cols[k].all()
	i := slices.Index(ids, at) + dy
	switch {
	case i >= 0 && i < len(ids):
		return ids[i]
	case i < 0 && !mod.crews[mp.cols[k].crew].fromYou:
		return mod.lead
	}
	return -1
}
