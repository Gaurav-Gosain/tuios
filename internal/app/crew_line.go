package app

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

const (
	crewWide    = 170
	crewDetail  = 42
	crewSubMin  = 6
	crewSubMost = 10
)

type crewShape struct {
	focus int
	need  []int
	drop  int
}

func (p *crewPen) quiet(i int) bool {
	c := p.mod.nodes[i].class
	return c == crewReview || c == crewQuiet
}

func crewCeil(a, b int) int { return (a + b - 1) / b }

func (p *crewPen) active(ids []int) int {
	n := 0
	for _, i := range ids {
		if !p.quiet(i) {
			n++
		}
	}
	return n
}

func (p *crewPen) bench(ids []int, rows, cols int, open bool) (cards []int, h int, lines []int, more int) {
	act := p.active(ids)
	if open {
		for _, h := range [2]int{4, 3} {
			if crewCeil(act, cols)*h+crewCeil(len(ids)-act, cols) <= rows {
				return ids[:act], h, ids[act:], 0
			}
		}
		for n := act - act%cols; n >= 0; n -= cols {
			if n/cols*3+crewCeil(len(ids)-n, cols) <= rows {
				return ids[:n], 3, ids[n:], 0
			}
		}
	}
	n := 0
	if rows >= 4 {
		n = min(cols, act)
	}
	free := rows * cols
	if n > 0 {
		free -= 3 * cols
	}
	rest := ids[n:]
	if len(rest) > free {
		keep := max(free-1, 0)
		more = len(rest) - keep
		if at := slices.Index(rest, p.sel); at >= keep && keep > 0 {
			rest = slices.Clone(rest)
			rest[at], rest[keep-1] = rest[keep-1], rest[at]
		}
		rest = rest[:keep]
	}
	return ids[:n], 3, rest, more
}

func (p *crewPen) focusCrew() int {
	if p.sel >= 0 {
		if g := p.mod.nodes[p.sel].crew; g >= 0 {
			return g
		}
	}
	return 0
}

func (p *crewPen) shape(rows, cols int) crewShape {
	crews := p.mod.crews
	s := crewShape{focus: p.focusCrew(), need: make([]int, len(crews))}
	total := 0
	for k, g := range crews {
		act := p.active(g.members)
		if k == s.focus {
			s.need[k] = 1 + crewCeil(act, cols)*4 + crewCeil(len(g.members)-act, cols)
		} else {
			n := min(cols, act)
			s.need[k] = 1 + crewCeil(len(g.members)-n, cols)
			if n > 0 {
				s.need[k] += 3
			}
		}
		if g.head >= 0 {
			s.need[k] = max(s.need[k], crewSubMin)
		}
		total += s.need[k]
	}
	for total > rows {
		at := -1
		for k, g := range crews {
			if k != s.focus && (s.need[k] > crewSubMin || g.head < 0 && s.need[k] > 5) && (at < 0 || s.need[k] > s.need[at]) {
				at = k
			}
		}
		if at < 0 {
			break
		}
		s.need[at]--
		total--
	}
	var order []int
	for k := range crews {
		if k != s.focus {
			order = append(order, k)
		}
	}
	sort.SliceStable(order, func(a, b int) bool {
		na, nb := p.mod.counts(crews[order[a]].all()), p.mod.counts(crews[order[b]].all())
		if x, y := na[crewNeeds]+na[crewStopped], nb[crewNeeds]+nb[crewStopped]; x != y {
			return x < y
		}
		return na[crewWorks] < nb[crewWorks]
	})
	for _, k := range order {
		if total <= rows {
			break
		}
		total -= s.need[k] - 1
		s.need[k] = 1
	}
	for total > rows && s.focus < len(s.need) && s.need[s.focus] > 8 {
		s.need[s.focus]--
		total--
	}
	for _, k := range order {
		if total <= rows && s.drop == 0 || total+1 <= rows || rows < 2 {
			break
		}
		if s.need[k] > 0 {
			total -= s.need[k]
			s.need[k] = 0
			s.drop++
		}
	}
	return s
}

func (p *crewPen) crewLabel(g crewGroup) string {
	switch {
	case g.gone:
		return "Their lead ended"
	case g.fromYou:
		return "Straight from you"
	}
	return "Straight from the lead"
}

func crewShortLabel(g crewGroup) string {
	switch {
	case g.gone:
		return "Lead ended"
	case g.fromYou:
		return "From you"
	}
	return "From the lead"
}

func (p *crewPen) lineOn(ids ...int) (bool, uint8) {
	for _, i := range ids {
		if p.onWay[i] {
			return true, crewLineOn
		}
	}
	return false, crewLineLow
}

func (p *crewPen) markWay() {
	p.onWay = map[int]bool{}
	for i := p.sel; i >= 0; i = p.mod.nodes[i].up {
		p.onWay[i] = true
	}
}

func (p *crewPen) members(ids []int, rows, cols int, open bool, xs [2]int, w, spine, y int, gone bool) int {
	mp := &p.m.Inbox.ck.mp
	cards, h, lines, more := p.bench(ids, rows, cols, open)
	on := p.l.pal.AccentBright
	nameW := 10
	for _, i := range lines {
		nameW = max(nameW, ckWidth(ckSeg{t: p.titleOf(&p.mod.nodes[i])}))
	}
	nameW = min(nameW, max(w/2-2, 12))
	place := func(i, k, ty, tall int) {
		x := xs[k%cols]
		left := x < spine
		py, end := ty, x+1
		if tall > 1 {
			py, end = ty+1, x
		}
		if left {
			end = x + w - 2
			if tall > 1 {
				end++
			}
		}
		ink, rank := p.lineInk(), uint8(crewLineLow)
		if i >= 0 && p.onWay[i] {
			ink, rank = on, crewLineOn
		}
		leg := []crewPoint{{spine, y - 1}, {spine, py}, {end, py}}
		p.path(0, rank, ink, leg...)
		if i < 0 {
			return
		}
		mp.routes[i] = leg
		if tall > 1 {
			p.agentCard(i, x, ty, w, tall, i == p.sel)
			return
		}
		p.agentLine(i, x, ty, w, nameW, i == p.sel)
	}
	for k, i := range cards {
		place(i, k, y+k/cols*h, h)
	}
	ly := y + crewCeil(len(cards), cols)*h
	for k, i := range lines {
		place(i, k, ly+k/cols, 1)
	}
	n := len(lines)
	if more > 0 {
		x, yy := xs[n%cols], ly+n/cols
		place(-1, n, yy, 1)
		e := p.put(x+2, yy, x+w-2, ckSeg{t: strconv.Itoa(more) + " more", fg: p.l.pal.FgDim})
		var hidden []int
		for _, i := range ids {
			if !slices.Contains(cards, i) && !slices.Contains(lines, i) {
				hidden = append(hidden, i)
			}
		}
		p.counts(max(e+3, x+4+nameW+2), yy, x+w-2, 2, hidden)
		n++
	}
	return ly + crewCeil(n, cols)
}

func (p *crewPen) drawLine(y0, y1 int) {
	if p.w >= crewWide {
		p.lineWide(y0, y1)
		return
	}
	p.lineNarrow(y0, y1)
}

func (p *crewPen) lineWide(y0, y1 int) {
	mp := &p.m.Inbox.ck.mp
	mod := p.mod
	const x1, w1, x2, w2 = 2, 32, 37, 31
	px := p.w - 2 - crewDetail
	subs, both := false, false
	for _, g := range mod.crews {
		subs = subs || g.head >= 0
		both = both || g.fromYou && mod.lead >= 0
	}
	x3 := 41
	if subs {
		x3 = 73
	}
	const cols = 2
	w := (px - 5 - x3 - 2) / cols
	spine := x3 + w + 1
	xs := [2]int{x3, spine + 2}
	s := p.shape(y1-y0-1, cols)

	p.markWay()
	on := p.l.pal.AccentBright
	hy := p.youCard(x1, y0, w1, y1-y0)
	next := y0 + hy + 1
	lp := crewPoint{x1 + w1 - 1, y0 + 1}
	yp := lp
	trunk, yours := 35, 35
	if both {
		trunk, yours = 36, 34
	}
	if mod.lead >= 0 {
		lh := crewSubMost
		if y1-y0 < 40 {
			lh = crewSubMost - 1
		}
		ink, rank := p.lineInk(), uint8(crewLineLow)
		if ok, r := p.lineOn(mod.lead); ok {
			ink, rank = on, r
		}
		tx := x1 + w1/2
		leg := []crewPoint{{tx, y0 + hy - 1}, {tx, next}}
		p.path(0, rank, ink, leg...)
		mp.routes[mod.lead] = leg
		p.leadCard(x1, next, w1, lh)
		lp = crewPoint{x1 + w1 - 1, next + 1}
		next += lh + 1
	}
	p.mails(x1, next, w1, y1-next, 3)

	yy := y0 + 1
	for k, g := range mod.crews {
		r := s.need[k]
		if r == 0 {
			continue
		}
		from, tr, net := lp, trunk, uint8(1)
		if g.fromYou {
			from, tr, net = yp, yours, 2
		}
		ink, rank := p.lineInk(), uint8(crewLineLow)
		if ok, n := p.lineOn(g.all()...); ok {
			ink, rank = on, n
		}
		end := spine
		if g.head >= 0 {
			end = x2
		}
		legs := []crewPoint{from, {tr, from.y}, {tr, yy}, {end, yy}}
		p.path(net, rank, ink, legs...)
		if r == 1 {
			p.crewLine(k, x2, yy, px-5)
			if g.head >= 0 {
				mp.routes[g.head] = legs
			}
			yy++
			continue
		}
		belt := legs
		if g.head >= 0 {
			h := crewSubMin
			if k == s.focus {
				h = min(r, crewSubMost)
			}
			p.subCard(k, x2, yy-1, w2, h)
			mp.routes[g.head] = legs
			belt = []crewPoint{{x2 + w2 - 1, yy}, {spine, yy}}
			hot := p.sel >= 0 && p.sel != g.head && p.onWay[g.head]
			ink, rank = p.lineInk(), crewLineLow
			if hot {
				ink, rank = on, crewLineOn
			}
			p.path(0, rank, ink, belt...)
		} else if subs {
			p.put(x2+1, yy, spine, ckSeg{t: " " + p.crewLabel(g) + " ", fg: p.l.pal.FgMute})
		}
		p.members(g.members, r-1, cols, k == s.focus, xs, w, spine, yy+1, g.gone)
		for _, i := range g.members {
			if leg := mp.routes[i]; leg != nil {
				mp.routes[i] = append(slices.Clone(belt), leg[1:]...)
			}
		}
		yy += r
	}
	if s.drop > 0 {
		p.moreCrews(s, x2+1, y1-1, px-5)
	}
	for y := y0; y < y1; y++ {
		p.put(px-3, y, 0, ckSeg{t: vtGlyph(), fg: p.l.edge})
	}
	p.detail(px, y0, crewDetail, y1)
}

func (p *crewPen) moreCrews(s crewShape, x, y, right int) {
	var ids []int
	for k, g := range p.mod.crews {
		if s.need[k] == 0 {
			ids = append(ids, g.all()...)
		}
	}
	words := strconv.Itoa(s.drop) + " more crews"
	if s.drop == 1 {
		words = "1 more crew"
	}
	e := p.put(x, y, right, ckSeg{t: " " + words, fg: p.l.pal.FgDim})
	p.counts(max(e+3, x+37), y, right, 3, ids)
}

func (p *crewPen) crewLine(k, x, y, right int) {
	g := p.mod.crews[k]
	ids := g.all()
	i := g.members[0]
	name := ckSeg{t: p.crewLabel(g), fg: p.l.pal.FgDim}
	mark := ckSeg{t: " "}
	if g.head >= 0 {
		i = g.head
		n := &p.mod.nodes[i]
		sign, ink := p.l.ckMark(n.e.State, n.e.DoneSeen)
		mark = ckSeg{t: " " + sign + " ", fg: ink}
		name = p.nameInk(n)
		name.attrs = 0
		name.t = ckTrunc(p.titleOf(n), 18)
		if p.onWay[i] {
			name.fg = p.l.pal.AccentBright
		}
	}
	name.t += " "
	words := strconv.Itoa(len(ids)) + " agents"
	if len(ids) == 1 {
		words = "1 agent"
	}
	p.put(x+1, y, x+24, mark, name)
	if x+37 < right {
		p.putR(x+34, y, ckSeg{t: words, fg: p.l.pal.FgMute})
		cpu, mem, measured := p.mod.load(ids)
		end := right
		if measured {
			end = p.putR(right, y, ckSeg{t: crewCores(cpu) + "   " + ckPadLeft(crewMemory(mem), 6), fg: p.l.pal.FgMute})
		}
		p.counts(x+37, y, end-2, 3, ids)
	}
	p.box(i, x+1, y, right-x-1, 1)
}

func (p *crewPen) subCard(k, x, y, w, h int) {
	g := p.mod.crews[k]
	n := &p.mod.nodes[g.head]
	ids := g.all()
	p.card(g.head, x, y, w, h, g.head == p.sel)
	t, ink := p.saying(n)
	p.put(x+2, y+1, x+w-2, ckSeg{t: ckTrunc(t, w-4), fg: ink})
	p.put(x+2, y+2, x+w-2, ckSeg{t: ckTrunc(p.second(n), w-4), fg: p.l.pal.FgMute})
	place := ckTrunc(p.m.ckMachine(n.e.Host), w-18)
	_, _, measured := p.mod.load(ids)
	if h >= 9 {
		p.counts(x+2, y+h-6, x+w-2, 2, ids)
		if measured {
			p.graph(x+2, y+h-4, w-4, 2, p.sum(ids, crewBuckets, true), p.group, p.l.pal.Busy)
		}
		p.put(x+2, y+h-2, x+w-2, ckSeg{t: place, fg: p.l.pal.FgMute})
	} else if h >= 6 {
		p.counts(x+2, y+3, x+w-2, 2, ids)
		p.put(x+2, y+4, x+w-2, ckSeg{t: place, fg: p.l.pal.FgMute})
		if measured {
			p.graph(x+w-14, y+4, 12, 1, p.sum(ids, 12, true), p.group, p.l.pal.Busy)
		}
	}
	p.loadEdge(x, y+h-1, w, ids, p.group, true)
}

func (p *crewPen) leadCard(x, y, w, h int) {
	i := p.mod.lead
	n := &p.mod.nodes[i]
	ids := p.leads()
	p.card(i, x, y, w, h, i == p.sel)
	t, ink := p.saying(n)
	p.put(x+2, y+1, x+w-2, ckSeg{t: ckTrunc(t, w-4), fg: ink})
	p.put(x+2, y+2, x+w-2, ckSeg{t: ckTrunc(p.second(n), w-4), fg: p.l.pal.FgMute})
	p.counts(x+2, y+h-6, x+w-2, 2, ids)
	if _, _, measured := p.mod.load(ids); measured {
		p.graph(x+2, y+h-4, w-4, 2, p.sum(ids, crewBuckets, true), p.total, p.l.pal.Busy)
	}
	p.put(x+2, y+h-2, x+w-2, ckSeg{t: ckTrunc(p.m.ckMachine(n.e.Host), w-4), fg: p.l.pal.FgMute})
	p.loadEdge(x, y+h-1, w, ids, p.total, true)
}

func (p *crewPen) hostCores(host string) int {
	if host == "" && p.m.AttachedHost == "" {
		return p.m.LocalLoad.Cores
	}
	name := p.m.hostOr(host)
	for _, h := range p.m.FederationHosts {
		if h.Name == name {
			return h.Cores
		}
	}
	return 0
}

func (p *crewPen) waiting() []int {
	var out []int
	for i := range p.mod.nodes {
		if p.mod.nodes[i].row.group == ckNeeds {
			out = append(out, i)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		x, y := &p.mod.nodes[out[a]], &p.mod.nodes[out[b]]
		if x.class != y.class {
			return x.class < y.class
		}
		return x.at > y.at
	})
	return out
}

func (p *crewPen) youCard(x, y, w, room int) int {
	wait := p.waiting()
	h, most, tall := 3, min(len(wait), 3, max((room-20)/2, 1)), 1
	if room >= 30 {
		tall = 2
	}
	asked := make([][]string, most)
	for k := range asked {
		t, _ := p.saying(&p.mod.nodes[wait[k]])
		asked[k] = crewWrap(t, w-6, tall)
	}
	if most > 0 {
		h = 2 + most
		for _, lines := range asked {
			h += max(len(lines), 1)
		}
		if len(wait) > most {
			h++
		}
	}
	ink := p.lineInk()
	if len(wait) > 0 {
		ink = p.mix(p.l.canvas, p.l.pal.Attention, 0.8)
	}
	p.frame(x, y, w, h, crewLineCard+1, ink)
	p.put(x+1, y, 0, ckSeg{t: " You ", fg: p.l.pal.Fg, attrs: ckBold})
	p.putR(x+w-1, y, ckSeg{t: " " + p.now.Format("15:04") + " ", fg: p.l.pal.FgMute})
	if most == 0 {
		p.put(x+2, y+1, x+w-2, ckSeg{t: "Nothing waits for you", fg: p.l.pal.FgDim})
		return h
	}
	yy := y + 1
	for k, i := range wait[:most] {
		n := &p.mod.nodes[i]
		g, gi := p.l.ckMark(n.e.State, false)
		right := x + w - 2
		if n.at > 0 {
			right = p.putR(right, yy, ckSeg{t: p.age(n.at), fg: p.l.pal.FgMute}) - 1
		}
		p.put(x+2, yy, right, ckSeg{t: g + " ", fg: gi}, ckSeg{t: ckTrunc(p.titleOf(n), right-x-4), fg: p.l.pal.Fg, attrs: ckBold})
		for j, line := range asked[k] {
			p.put(x+4, yy+1+j, x+w-2, ckSeg{t: line, fg: p.l.pal.FgDim})
		}
		end := yy + 1 + max(len(asked[k]), 1)
		ck := &p.m.Inbox.ck
		ck.hits = append(ck.hits, ckHit{x0: x + 1, y0: p.top + yy, x1: x + w - 1, y1: p.top + end, kind: ckHitRow, key: n.row.key})
		yy = end
	}
	if len(wait) > most {
		p.put(x+4, y+h-2, x+w-2, ckSeg{t: plural.CountAs(len(wait)-most, "more waits", "more wait") + " for you", fg: p.l.pal.FgMute})
	}
	return h
}

func (p *crewPen) mails(x, y, w, h, room int) {
	if h < 3 || len(p.mod.events) == 0 {
		return
	}
	p.heading(x, y, w, "Latest", "")
	at := y + 1
	for k, e := range p.mod.events {
		if at+1 >= y+h {
			break
		}
		hot := k == 0 && p.at-e.at < int64(crewPulseFresh)
		p.mail(e, x, at, w, 2, hot)
		at += room
	}
}

func (p *crewPen) mail(e crewLine, x, y, w, h int, hot bool) {
	pal := p.l.pal
	tm, name, text := ckSeg{fg: pal.FgMute}, ckSeg{fg: pal.FgDim}, ckSeg{fg: pal.FgMute}
	if hot {
		tm.fg, name.fg, name.attrs, text.fg = pal.Fg, pal.Fg, ckBold, pal.FgDim
	}
	tm.t = p.clock(e.at)
	p.put(x, y, 0, tm)
	arrow := " → "
	if p.l.ascii {
		arrow = " > "
	}
	room := w - 6 - 3 - 1
	a, b := e.from, e.to
	wa, wb := ckWidth(ckSeg{t: a}), ckWidth(ckSeg{t: b})
	if wa+wb > room {
		b = ckTrunc(b, max(8, room-wa))
		a = ckTrunc(a, room-ckWidth(ckSeg{t: b}))
	}
	na, nb := name, name
	na.t, nb.t = a, b
	p.put(x+6, y, x+w, na, ckSeg{t: arrow, fg: pal.FgMute}, nb)
	if h < 2 {
		return
	}
	text.t = ckTrunc(crewEventText(e), w-6)
	p.put(x+6, y+1, x+w, text)
}

func crewEventText(e crewLine) string {
	if e.title != "" && e.title != e.from && e.title != e.to {
		return e.title
	}
	switch e.kind {
	case "started":
		return "Starts this agent"
	case "ended":
		return "Ended"
	case "question":
		return "Asks a question"
	case "answer":
		return "Answers"
	case "prompt":
		return "Gives a new task"
	case "task":
		return "Passes a task on"
	}
	return "Sends a message"
}

func (p *crewPen) detail(x, y, w, end int) {
	if p.sel < 0 {
		p.put(x, y, x+w, ckSeg{t: "Select a card to see it here.", fg: p.l.pal.FgMute})
		return
	}
	pal := p.l.pal
	n := &p.mod.nodes[p.sel]
	g, ink := p.l.ckMark(n.e.State, n.e.DoneSeen)
	state := p.stateWords(n)
	if n.at > 0 {
		state += " " + p.age(n.at)
	}
	pill := ckSeg{t: " " + g + " " + state + " ", fg: ink, bg: p.mix(p.l.canvas, ink, 0.16), attrs: ckBold}
	right := p.putR(x+w, y, pill)
	name := p.nameInk(n)
	name.fg, name.t = pal.Fg, ckTrunc(p.titleOf(n), right-x-1)
	p.put(x, y, right, name)
	facts := ckHarness(n.e.Harness)
	for _, f := range []string{n.model, p.m.ckMachine(n.e.Host)} {
		if f != "" {
			facts += "  " + f
		}
	}
	if n.context >= 0 {
		facts += "  context " + strconv.Itoa(n.context) + "%"
	}
	p.put(x, y+1, x+w, ckSeg{t: ckTrunc(facts, w), fg: pal.FgMute})
	y += 3
	text := func(title, s string, most int, tone ckSeg) {
		if s == "" || y+2 > end {
			return
		}
		p.heading(x, y, w, title, "")
		y++
		for _, line := range crewWrap(s, w, min(most, end-y)) {
			tone.t = line
			p.put(x, y, x+w, tone)
			y++
		}
		y++
	}
	if n.work != n.last {
		text("Task", n.work, 3, ckSeg{fg: pal.Fg})
	}
	text("Last words", n.last, 4, ckSeg{fg: pal.FgDim})
	if n.usage != nil && y+9 <= end {
		ids := []int{p.sel}
		if n.measured {
			p.heading(x, y, w, "Processor", strconv.Itoa(int(n.cpu+0.5))+"%")
			p.graph(x, y+1, w, 3, p.sum(ids, crewBuckets, true), max(p.full, n.cpu*1.1), pal.Busy)
			p.put(x, y+4, x+w, ckSeg{t: "3 min ago", fg: pal.FgMute})
			p.putR(x+w, y+4, ckSeg{t: "now", fg: pal.FgMute})
			y += 6
		}
		if y+4 <= end {
			p.heading(x, y, w, "Memory", crewMemory(n.mem))
			p.graph(x, y+1, w, 2, p.sum(ids, crewBuckets, false), float64(n.mem)*1.3+1, pal.FgDim)
			y += 4
		}
	}
	y = p.wayList(x, y, w, end)
	p.talks(x, y, w, end)
}

func crewWrap(s string, w, most int) []string {
	if s == "" || most <= 0 {
		return nil
	}
	lines := wrapPlain(s, w)
	if len(lines) > most {
		lines = slices.Clone(lines[:most])
		lines[most-1] = ckTrunc(strings.TrimRight(lines[most-1], " .,")+chromekit.Ellipsis(), w)
	}
	return lines
}

func (p *crewPen) wayList(x, y, w, end int) int {
	var chain []int
	for i := p.sel; i >= 0; i = p.mod.nodes[i].up {
		chain = append(chain, i)
	}
	slices.Reverse(chain)
	if y+2+2*len(chain) > end {
		return y
	}
	pal := p.l.pal
	p.heading(x, y, w, "From you to this agent", "")
	y++
	dot := ckGlyph{"●", "●", "*"}
	first := "You"
	if p.mod.nodes[chain[0]].gone != "" {
		first = "A lead that ended"
	}
	p.put(x+1, y, x+w, ckSeg{t: p.l.g(dot), fg: pal.AccentBright}, ckSeg{t: " " + first, fg: pal.Fg})
	for _, i := range chain {
		n := &p.mod.nodes[i]
		p.put(x+1, y+1, x+w, ckSeg{t: vtGlyph(), fg: pal.AccentBright})
		y += 2
		mark, ink := p.l.g(dot), pal.AccentBright
		name := ckSeg{fg: pal.Fg}
		words := "leads " + strconv.Itoa(n.size-1)
		if i == p.sel {
			mark, ink = p.l.ckMark(n.e.State, n.e.DoneSeen)
			name.attrs = ckBold
			if n.size == 1 {
				words = p.stateWords(n)
			}
		}
		right := p.putR(x+w, y, ckSeg{t: words, fg: pal.FgMute}) - 2
		name.t = " " + ckTrunc(p.titleOf(n), right-x-3)
		p.put(x+1, y, right, ckSeg{t: mark, fg: ink}, name)
	}
	return y + 2
}

func (p *crewPen) talks(x, y, w, end int) {
	if y+2 > end {
		return
	}
	type peer struct {
		name  string
		n     int
		at    int64
		title string
	}
	var peers []*peer
	for _, e := range p.mod.events {
		name := ""
		switch p.sel {
		case e.a:
			name = e.to
		case e.b:
			name = e.from
		default:
			continue
		}
		at := slices.IndexFunc(peers, func(q *peer) bool { return q.name == name })
		if at < 0 {
			peers = append(peers, &peer{name: name, at: e.at, title: crewEventText(e)})
			at = len(peers) - 1
		}
		peers[at].n++
	}
	if len(peers) == 0 {
		return
	}
	pal := p.l.pal
	p.heading(x, y, w, "Talks with", "")
	for k, q := range peers {
		y++
		if y >= end {
			return
		}
		if y == end-1 && k < len(peers)-1 {
			p.put(x, y, x+w, ckSeg{t: strconv.Itoa(len(peers)-k) + " more", fg: pal.FgMute})
			return
		}
		p.put(x, y, x+16, ckSeg{t: ckTrunc(q.name, 15), fg: pal.FgDim})
		p.putR(x+19, y, ckSeg{t: strconv.Itoa(q.n), fg: pal.Fg, attrs: ckBold})
		right := p.putR(x+w, y, ckSeg{t: p.clock(q.at), fg: pal.FgMute}) - 1
		p.put(x+21, y, right, ckSeg{t: ckTrunc(q.title, right-x-21), fg: pal.FgMute})
	}
}
