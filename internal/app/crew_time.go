package app

import (
	"image/color"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

var (
	crewSpans = [...]time.Duration{5 * time.Minute, 7 * time.Minute, 10 * time.Minute, 15 * time.Minute, 20 * time.Minute, 30 * time.Minute,
		45 * time.Minute, time.Hour, 90 * time.Minute, 2 * time.Hour, 3 * time.Hour, 4 * time.Hour, 6 * time.Hour, 8 * time.Hour, 12 * time.Hour, 24 * time.Hour, 48 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour}
	crewTicks = [...]time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour,
		2 * time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour, 48 * time.Hour, 7 * 24 * time.Hour}
)

const crewYouRow = -2

type crewAxis struct {
	l0, l1    int
	r, rw, lw int
	tx, tw    int
	wide      bool
	now, span int64
	rows      map[int]int
}

func (a *crewAxis) at(t int64) int {
	return min(max(a.l1-int(float64(a.now-t)/float64(a.span)*float64(a.l1-a.l0)+0.5), a.l0), a.l1)
}

func (a *crewAxis) seen(t int64) bool { return t > 0 && t >= a.now-a.span }

func (mod *crewModel) timeOrder(ids []int) []int {
	out := slices.Clone(ids)
	rest := func(i int) bool { return mod.nodes[i].class == crewReview || mod.nodes[i].class == crewQuiet }
	sort.SliceStable(out, func(a, b int) bool {
		x, y := out[a], out[b]
		if rest(x) != rest(y) {
			return rest(y)
		}
		if rest(x) {
			return mod.nodes[x].at > mod.nodes[y].at
		}
		return mod.nodes[x].start > mod.nodes[y].start
	})
	return out
}

func (p *crewPen) axis(focus, rows int) crewAxis {
	mp := &p.m.Inbox.ck.mp
	a := crewAxis{lw: 13, rw: 2, now: p.now.UnixNano(), rows: map[int]int{}, wide: p.w >= 150 && rows >= 34}
	switch {
	case p.w >= 150:
		a.lw = 32
	case p.w >= 96:
		a.lw = 17
	case p.w >= 64:
		a.lw = 16
	}
	a.l0 = 2 + a.lw + 1
	name, text := 0, 0
	for i := range p.mod.nodes {
		n := &p.mod.nodes[i]
		t, _ := p.saying(n)
		w := ckWidth(ckSeg{t: t})
		if !p.asks(i) {
			w = min(w, 40)
		}
		text = max(text, w)
		name = max(name, min(ckWidth(ckSeg{t: p.titleOf(n)}), 26))
	}
	if p.w >= 50 {
		a.rw = 2 + text + 5
		if a.wide {
			a.rw = max(a.rw+name+2, 44)
		}
		a.rw = min(a.rw, p.w-2-a.l0-3-max(p.w/4-5, 8))
	}
	a.r = p.w - 2 - a.rw
	a.l1 = a.r - 3
	a.tx = a.r + 2
	if a.wide {
		a.tx += name + 2
	}
	a.tw = max(p.w-2-5-a.tx, 1)
	early := a.now
	if focus < len(p.mod.crews) {
		for _, i := range p.mod.crews[focus].members {
			if s := p.mod.nodes[i].start; s > 0 {
				early = min(early, s)
			}
		}
	}
	need := (a.now - early) / 100 * 104
	at := 0
	for at < len(crewSpans)-1 && int64(crewSpans[at]) < need {
		at++
	}
	at = min(max(at+mp.reach, 0), len(crewSpans)-1)
	mp.spanAt, a.span = at, int64(crewSpans[at])
	if mp.reach == 0 {
		a.span = min(a.span, crewFit(need))
	}
	if per := a.span / int64(max(a.l1-a.l0, 1)); per > 0 {
		a.now += per - a.now%per
	}
	return a
}

func crewFit(need int64) int64 {
	step := int64(crewSpans[0]) / 5
	for _, s := range crewTicks {
		if int64(s) <= need/8 {
			step = int64(s)
		}
	}
	return max((need+step-1)/step*step, int64(crewSpans[0]))
}

func (p *crewPen) asks(i int) bool {
	c := p.mod.nodes[i].class
	return c == crewNeeds || c == crewStopped
}

func (p *crewPen) timeText(a *crewAxis, i int) []string {
	t, _ := p.saying(&p.mod.nodes[i])
	if p.asks(i) && a.rw > 2 {
		return crewWrap(t, a.tw, 12)
	}
	return []string{ckTrunc(t, a.tw)}
}

func (p *crewPen) ticks(a *crewAxis, y int) {
	pal := p.l.pal
	step := crewTicks[len(crewTicks)-1]
	form := "15:04"
	for _, s := range crewTicks {
		if float64(s)/float64(a.span)*float64(a.l1-a.l0) >= 11 {
			step = s
			break
		}
	}
	if step >= 24*time.Hour {
		form = "Jan 2"
	}
	p.put(a.l1-2, y, 0, ckSeg{t: "now", fg: pal.Fg, attrs: ckBold})
	_, off := p.now.Zone()
	shift := int64(off) * int64(time.Second)
	none := true
	for t := a.now - (a.now+shift)%int64(step); t > a.now-a.span; t -= int64(step) {
		s := time.Unix(0, t).In(p.now.Location()).Format(form)
		x := a.at(t) - len(s)/2
		if x+len(s) >= a.l1-3 {
			continue
		}
		if x < a.l0 {
			break
		}
		none = false
		p.put(x, y, 0, ckSeg{t: s, fg: pal.FgMute})
	}
	if s := time.Unix(0, a.now-a.span).In(p.now.Location()).Format(form); none && a.l0+len(s) < a.l1-3 {
		p.put(a.l0, y, 0, ckSeg{t: s, fg: pal.FgMute})
	}
}

type crewBlock struct {
	crew, h int
	ids     []int
	more    []int
}

func (p *crewPen) timeHead(a *crewAxis, g crewGroup) int {
	if g.head < 0 || !p.asks(g.head) {
		return 1
	}
	return len(p.timeText(a, g.head))
}

func (p *crewPen) timeRows(a *crewAxis, i int) int {
	if a.wide && i == p.sel {
		return 1
	}
	return len(p.timeText(a, i))
}

func (p *crewPen) timeFit(a *crewAxis, ids []int, room int, focus bool) (show, more []int) {
	mod := p.mod
	used := 0
	for _, i := range ids {
		used += p.timeRows(a, i)
	}
	if used <= room {
		return ids, nil
	}
	if focus {
		room = max(room-1, 1)
	}
	rank := func(i int) crewClass {
		switch {
		case i == p.sel:
			return 0
		case focus && !p.asks(i):
			return crewClasses
		}
		return mod.nodes[i].class + 1
	}
	order := slices.Clone(ids)
	sort.SliceStable(order, func(x, y int) bool { return rank(order[x]) < rank(order[y]) })
	used = 0
	for _, i := range order {
		if h := p.timeRows(a, i); used+h <= room || focus && len(show) == 0 {
			show, used = append(show, i), used+h
			continue
		}
		more = append(more, i)
	}
	return mod.timeOrder(show), more
}

func (p *crewPen) timeOpen(a *crewAxis, i int) int {
	if a.wide {
		return min(max(p.openRows(i, p.w-2-a.r), 5), 7) - 1
	}
	if a.rw <= 2 {
		return 0
	}
	return len(crewWrap(p.second(&p.mod.nodes[i]), p.w-2-a.tx, 2))
}

func (p *crewPen) timeSpare(a *crewAxis, list []crewBlock, focus, least, rows int) {
	spare := rows
	for _, b := range list {
		spare -= b.h
	}
	if spare < 0 || a.wide && list[focus].h < 6 {
		return
	}
	full := make([]int, len(list))
	for k := range list {
		b := &list[k]
		g := p.mod.crews[b.crew]
		edge := p.timeHead(a, g)
		if a.wide {
			edge++
		}
		want := edge
		full[k] = edge
		for _, i := range b.ids {
			h := p.timeRows(a, i)
			full[k] += h
			if p.asks(i) {
				want += h
			}
		}
		if a.wide && g.head >= 0 {
			want = max(want, 4)
		}
		if k == focus || want == edge || want <= b.h || a.wide && b.h == 1 && want-1 > spare {
			continue
		}
		more := min(want-b.h, spare+max(list[focus].h-least, 0))
		b.h += more
		if spare -= more; spare < 0 {
			list[focus].h += spare
			spare = 0
		}
	}
	for grew := true; grew && spare > 0; {
		grew = false
		for k := range list {
			if b := &list[k]; k != focus && spare > 0 && b.h < full[k] && (!a.wide || b.h > 1) {
				b.h++
				spare--
				grew = true
			}
		}
	}
}

func (p *crewPen) blocks(a *crewAxis, focus, rows int) (list []crewBlock, hidden int) {
	mod := p.mod
	open := 0
	if g := mod.crews[focus]; p.sel >= 0 && slices.Contains(g.members, p.sel) {
		open = p.timeOpen(a, p.sel)
	}
	least := 1 + open + min(len(mod.crews[focus].members), 3)
	if a.wide {
		least = max(least, 5)
	}
	steps := []int{4, 3, 2, 1}
	if a.wide {
		steps = []int{5, 4, 1}
	}
	for _, other := range steps {
		list = list[:0]
		used := 0
		for k, g := range mod.crews {
			b := crewBlock{crew: k, h: other, ids: mod.timeOrder(g.members)}
			total := p.timeHead(a, g)
			for _, i := range b.ids {
				total += p.timeRows(a, i)
			}
			switch {
			case k == focus:
				b.h = total + open
				if a.wide {
					b.h = max(b.h+1, 6)
				}
			case !a.wide:
				b.h = min(other, total)
			case other > 1 && g.head < 0:
				b.h = min(other, total+1)
			}
			used += b.h
			list = append(list, b)
		}
		if used <= rows {
			break
		}
		if other == 1 {
			list[focus].h = max(list[focus].h-(used-rows), min(least, rows))
			break
		}
	}
	p.timeSpare(a, list, focus, least, rows)
	first, last, used := focus, focus+1, list[focus].h
	total := 0
	for _, b := range list {
		total += b.h
	}
	if total > rows {
		rows--
	}
	for grew := true; grew; {
		grew = false
		if last < len(list) && used+list[last].h <= rows {
			used += list[last].h
			last, grew = last+1, true
		}
		if first > 0 && used+list[first-1].h <= rows {
			used += list[first-1].h
			first, grew = first-1, true
		}
	}
	hidden = len(list) - (last - first)
	list = list[first:last]
	for i := range list {
		b := &list[i]
		room := b.h - 1
		switch {
		case b.crew == focus:
			room = b.h - p.timeHead(a, mod.crews[b.crew]) - open
		case b.h > 1:
			room = b.h - p.timeHead(a, mod.crews[b.crew])
			if a.wide {
				room--
			}
		}
		b.ids, b.more = p.timeFit(a, b.ids, max(room, 0), b.crew == focus)
	}
	return list, hidden
}

type crewStretch struct {
	from, to int64
	class    crewClass
}

func crewStretchClass(state string) crewClass {
	switch c := crewClassOf(sidebarAgentEntry{State: state, DoneSeen: true}); {
	case state == "unknown" || state == "none" || state == "":
		return crewClasses
	default:
		return c
	}
}

func (n *crewNode) stretches(now int64) []crewStretch {
	out := make([]crewStretch, 0, len(n.states)+1)
	add := func(at int64, c crewClass) {
		if k := len(out); k > 0 {
			if out[k-1].class == c {
				return
			}
			at = max(at, out[k-1].from)
			out[k-1].to = at
		}
		out = append(out, crewStretch{from: at, to: now, class: c})
	}
	for _, s := range n.states {
		add(s.At, crewStretchClass(s.State))
	}
	if c := crewStretchClass(n.e.State); n.at > 0 {
		add(n.at, c)
	}
	return out
}

func (a *crewAxis) belt(list []crewStretch) []crewClass {
	out := make([]crewClass, a.l1-a.l0+1)
	per := float64(a.span) / float64(max(a.l1-a.l0, 1))
	k := 0
	for x := range out {
		out[x] = crewClasses
		mid := float64(a.now) - float64(a.l1-a.l0-x)*per
		from, to := int64(mid-per/2), min(int64(mid+per/2), a.now)
		for k < len(list) && list[k].to <= from {
			k++
		}
		var most int64
		urgent := false
		for j := k; j < len(list) && list[j].from < to; j++ {
			s := list[j]
			long := min(s.to, to) - max(s.from, from)
			hot := s.class == crewNeeds || s.class == crewStopped
			if s.class == crewClasses || long <= 0 || urgent && !hot || hot == urgent && long <= most {
				continue
			}
			most, urgent, out[x] = long, hot, s.class
		}
	}
	if n := len(list); n > 0 && list[n-1].to >= a.now {
		out[len(out)-1] = list[n-1].class
	}
	return out
}

func (p *crewPen) beltOf(a *crewAxis, i int) []crewClass {
	return a.belt(p.mod.nodes[i].stretches(a.now))
}

func (p *crewPen) known(a *crewAxis, ids []int) []crewClass {
	out := make([]crewClass, a.l1-a.l0+1)
	for x := range out {
		out[x] = crewClasses
	}
	for _, i := range ids {
		for x, c := range p.beltOf(a, i) {
			if c != crewClasses {
				out[x] = crewQuiet
			}
		}
	}
	return out
}

func (p *crewPen) strokeOf(c crewClass) (uint8, color.Color) {
	switch c {
	case crewNeeds:
		return crewStrokeWait, p.l.pal.Attention
	case crewStopped:
		return crewStrokeStop, p.l.pal.Warn
	case crewWorks:
		return crewStrokeWork, p.l.pal.Busy
	}
	return crewStrokeThin, p.lineInk()
}

func (p *crewPen) drawBelt(a *crewAxis, y int, belt []crewClass) {
	for k, class := range belt {
		x := a.l0 + k
		if class == crewClasses || x < 0 || x >= p.w || y < 0 || y >= p.h {
			continue
		}
		c := &p.cells[y*p.w+x]
		if c.lock || c.mask&(crewUp|crewDown) != 0 {
			continue
		}
		stroke, ink := p.strokeOf(class)
		*c = crewCell{mask: crewLeft | crewRight, net: 1, rank: crewLineLow, stroke: stroke, ink: ink}
	}
}

func (p *crewPen) dot(x, y int, g ckSeg) bool {
	if y < 0 || y >= p.h || x < 1 || x >= p.w-1 {
		return false
	}
	row := p.cells[y*p.w : (y+1)*p.w]
	if row[x-1].lock || row[x].lock || row[x+1].lock {
		return false
	}
	p.put(x, y, 0, g)
	return true
}

func (p *crewPen) timeMarks(a *crewAxis) {
	turn, ink := p.l.ckMark("done", false)
	mail := ckSeg{t: p.l.g(ckGlyph{"•", "•", "*"}), fg: p.l.pal.Fg}
	for _, e := range p.mod.events {
		if y, ok := a.rows[e.b]; ok && e.b >= 0 && e.kind != "started" && e.kind != "ended" && e.kind != "read" && a.seen(e.at) {
			p.dot(a.at(e.at), y, mail)
		}
	}
	for i, y := range a.rows {
		if i < 0 {
			continue
		}
		list := p.mod.nodes[i].stretches(a.now)
		for k := len(list) - 1; k > 0; k-- {
			if list[k].class == crewQuiet && list[k-1].class == crewWorks && a.seen(list[k].from) {
				p.dot(a.at(list[k].from), y, ckSeg{t: turn, fg: ink})
			}
		}
	}
}

func (p *crewPen) timeKey(y int) {
	pal := p.l.pal
	line := func(c crewClass) ckSeg {
		stroke, ink := p.strokeOf(c)
		return ckSeg{t: strings.Repeat(p.strokeGlyph(stroke, crewLeft|crewRight), 2), fg: ink}
	}
	turn, ink := p.l.ckMark("done", false)
	word := func(t string) ckSeg { return ckSeg{t: " " + t + "   ", fg: pal.FgMute} }
	segs := []ckSeg{line(crewWorks), word("works"), line(crewQuiet), word("idle"), line(crewNeeds), word("waits for you"), line(crewStopped), word("stopped"),
		{t: p.l.g(ckGlyph{"•", "•", "*"}), fg: pal.Fg}, word("message"), {t: turn, fg: ink}, {t: " turn ended", fg: pal.FgMute}}
	x := p.w - 2 - ckWidth(segs...)
	if x < 30 {
		return
	}
	for i := x - 3; i < p.w-2; i++ {
		if p.cells[y*p.w+i].lock {
			return
		}
	}
	p.put(x, y, 0, segs...)
}

func (p *crewPen) drawTime(y0, y1 int) {
	mp := &p.m.Inbox.ck.mp
	mod := p.mod
	pal := p.l.pal
	p.markWay()
	focus := p.focusCrew()
	a := p.axis(focus, y1-y0)
	p.ticks(&a, y0)
	y := p.timeTop(&a, y0+1)
	if len(mod.crews) == 0 {
		p.timeMarks(&a)
		return
	}
	list, hidden := p.blocks(&a, focus, y1-y)
	from := a.rows[crewYouRow]
	if mod.lead >= 0 {
		from = a.rows[mod.lead]
	}
	for _, b := range list {
		g := mod.crews[b.crew]
		yb := y
		if a.wide && b.h > 1 {
			yb = y + 1
		}
		ink, rank := p.lineInk(), uint8(crewLineLow)
		if ok, r := p.lineOn(g.all()...); ok {
			ink, rank = pal.AccentBright, r
		}
		if a.wide {
			rail := a.l0 - 1
			if !g.fromYou && mod.lead >= 0 {
				p.path(2, rank, ink, crewPoint{rail, from}, crewPoint{rail, yb})
			}
			if g.head >= 0 && b.h > 1 {
				p.path(2, rank, ink, crewPoint{1 + a.lw, yb}, crewPoint{rail, yb})
			}
		}
		if g.head >= 0 {
			p.drawBelt(&a, yb, p.beltOf(&a, g.head))
		} else {
			p.drawBelt(&a, yb, p.known(&a, g.members))
		}
		p.timeCrew(&a, b, y, yb, b.crew == focus)
		up := from
		if g.fromYou {
			up = a.rows[crewYouRow]
		}
		if g.head >= 0 {
			a.rows[g.head] = yb
			mp.routes[g.head] = []crewPoint{{a.l1, up}, {a.l1, yb}}
		}
		yy := yb + p.timeHead(&a, g)
		for _, i := range b.ids {
			yy += p.timeRow(&a, i, yb, yy, y+b.h)
			if g.head < 0 {
				mp.routes[i] = append([]crewPoint{{a.l1, up}}, mp.routes[i]...)
			}
		}
		if b.crew == focus && len(b.more) > 0 {
			words := ckSeg{t: strconv.Itoa(len(b.more)) + " more", fg: pal.FgDim}
			at := a.r
			if a.wide {
				at = p.put(a.r, yy, p.w-2, words) + 3
			} else {
				p.put(3, yy, 2+a.lw, words)
			}
			p.counts(at, yy, p.w-2, 2, b.more)
		}
		y += b.h
	}
	if hidden > 0 {
		p.put(2, y1-1, 0, ckSeg{t: strconv.Itoa(hidden) + " more " + plural.Word(hidden, "crew", "crews"), fg: pal.FgMute})
	}
	p.timeTalk(&a)
	p.timeMarks(&a)
}

func (p *crewPen) timeYou(a *crewAxis, wait []int) []crewClass {
	all := make([]int, len(p.mod.nodes))
	for i := range all {
		all[i] = i
	}
	out := p.known(a, all)
	hot := map[int]bool{}
	for _, i := range wait {
		hot[i] = true
	}
	for i := range p.mod.nodes {
		for x, c := range p.beltOf(a, i) {
			if c == crewNeeds || c == crewStopped && hot[i] {
				out[x] = crewNeeds
			}
		}
	}
	return out
}

func (p *crewPen) timeTop(a *crewAxis, y int) int {
	mp := &p.m.Inbox.ck.mp
	pal := p.l.pal
	wait := p.waiting()
	ink, rank := p.lineInk(), uint8(crewLineCard)
	words := "Nothing waits for you"
	var mark []ckSeg
	if len(wait) > 0 {
		ink = p.mix(p.l.canvas, pal.Attention, 0.8)
		g, gi := p.l.ckMark("needs_input", false)
		mark = []ckSeg{{t: g + " ", fg: gi}}
		words = strconv.Itoa(len(wait)) + " " + plural.Word(len(wait), "waits", "wait") + " for you"
	}
	yo, lead := y, p.mod.lead
	yl := y + 1
	asks := lead >= 0 && p.asks(lead)
	if a.wide {
		yo, yl = y+1, y+4
		p.frame(2, y, a.lw, 3, rank, ink)
		p.put(3, y, 0, ckSeg{t: " You ", fg: pal.Fg, attrs: ckBold})
		p.putR(1+a.lw, y, ckSeg{t: " " + p.now.Format("15:04") + " ", fg: pal.FgMute})
		p.put(4, yo, a.lw, append(mark, ckSeg{t: words, fg: pal.Fg})...)
		skip := 0
		if asks {
			skip = p.timeLine(a, lead, y) + 1
		}
		p.mails(a.r, y+skip, a.rw, 8-skip, 2)
	} else {
		p.put(2, yo, 0, ckSeg{t: "You", fg: pal.Fg, attrs: ckBold})
		p.put(a.r, yo, p.w-2, append(mark, ckSeg{t: words, fg: pal.FgDim})...)
	}
	p.drawBelt(a, yo, p.timeYou(a, wait))
	a.rows[crewYouRow] = yo
	if lead < 0 {
		if a.wide {
			return y + 8
		}
		return y + 1
	}
	a.rows[lead] = yl
	mp.routes[lead] = []crewPoint{{a.l1, yo}, {a.l1, yl}}
	if a.wide {
		ink, rank = p.lineInk(), crewLineLow
		if p.onWay[lead] {
			ink, rank = pal.AccentBright, crewLineOn
		}
		p.headCard(lead, p.leads(), 2, y+3, a.lw, 4)
		p.path(2, rank, ink, crewPoint{1 + a.lw, yl}, crewPoint{a.l0 - 1, yl})
		p.drawBelt(a, yl, p.beltOf(a, lead))
		return y + 8
	}
	p.timeName(a, lead, 2, yl)
	p.drawBelt(a, yl, p.beltOf(a, lead))
	return yl + p.timeLine(a, lead, yl)
}

func (p *crewPen) timeName(a *crewAxis, i, x, y int) {
	n := &p.mod.nodes[i]
	s := p.nameInk(n)
	if i != p.sel && x > 2 {
		s.attrs = 0
	}
	if i == p.sel {
		s.fg = p.l.pal.AccentBright
	}
	s.t = ckTrunc(p.titleOf(n), 2+a.lw-x)
	e := p.put(x, y, 2+a.lw, s)
	if i == p.sel {
		p.c.mark(p.l.pal, x, y, e-x, 1, ckOn)
	}
	p.box(i, x-1, y, p.w-1-x, 1)
}

func (p *crewPen) timeCard(k, x, y, w, room int) {
	g := p.mod.crews[k]
	n := &p.mod.nodes[g.head]
	ids := g.all()
	t, ink := p.saying(n)
	lines := []ckSeg{{t: ckTrunc(t, w-4), fg: ink}}
	if s := p.second(n); s != "" && room >= 8 {
		lines = append(lines, ckSeg{t: ckTrunc(s, w-4), fg: p.l.pal.FgMute})
	}
	graph := 0
	if _, _, measured := p.mod.load(ids); measured {
		graph = min(max(room-len(lines)-4, 0), 2)
	}
	h := min(len(lines)+graph+4, room)
	p.card(g.head, x, y, w, h, g.head == p.sel)
	at := y + 1
	for _, s := range lines {
		p.put(x+2, at, x+w-2, s)
		at++
	}
	p.counts(x+2, at, x+w-2, 2, ids)
	if graph > 0 {
		p.graph(x+2, at+1, w-4, graph, p.sum(ids, crewBuckets, true), p.group, p.l.pal.Busy)
	}
	p.put(x+2, y+h-2, x+w-2, ckSeg{t: ckTrunc(p.m.ckMachine(n.e.Host), w-4), fg: p.l.pal.FgMute})
	p.loadEdge(x, y+h-1, w, ids, p.group, true)
}

func (p *crewPen) timeCrew(a *crewAxis, b crewBlock, y, yb int, focus bool) {
	g := p.mod.crews[b.crew]
	full := a.wide && b.h > 1
	switch {
	case g.head >= 0 && full && focus && b.h >= crewSubMin:
		p.timeCard(b.crew, 2, y, a.lw, b.h-1)
	case g.head >= 0 && full:
		p.headCard(g.head, g.all(), 2, y, a.lw, min(b.h, 4))
	case g.head >= 0:
		p.timeName(a, g.head, 2, yb)
	default:
		label := crewShortLabel(g)
		if a.wide {
			label = p.crewLabel(g)
		}
		p.put(2, yb, 2+a.lw, ckSeg{t: ckTrunc(label, a.lw), fg: p.l.pal.FgDim})
		if !focus {
			p.box(g.members[0], 1, yb, a.lw, 1)
		}
	}
	switch {
	case g.head >= 0 && p.asks(g.head) && b.h >= p.timeHead(a, g):
		p.timeLine(a, g.head, yb)
	case !focus && len(b.more) > 0 && len(b.ids) > 0:
		e := p.put(a.r, yb, p.w-2, ckSeg{t: strconv.Itoa(len(b.more)) + " more", fg: p.l.pal.FgDim})
		p.counts(e+3, yb, p.w-2, 3, b.more)
	case !focus && len(b.more) > 0:
		p.counts(a.r, yb, p.w-2, 2, g.all())
	case !a.wide && g.head >= 0:
		p.timeLine(a, g.head, yb)
	}
}

func (p *crewPen) timeLine(a *crewAxis, i, y int) int {
	n := &p.mod.nodes[i]
	pal := p.l.pal
	on := i == p.sel
	g, gi := p.l.ckMark(n.e.State, n.e.DoneSeen)
	p.put(a.r, y, 0, ckSeg{t: g, fg: gi})
	if a.rw <= 2 {
		return 1
	}
	if a.wide {
		s := p.nameInk(n)
		s.t = ckTrunc(p.titleOf(n), a.tx-a.r-4)
		s.attrs = 0
		if on {
			s.fg, s.attrs = pal.AccentBright, ckBold
		}
		e := p.put(a.r+2, y, a.tx-1, s)
		if on {
			p.c.mark(pal, a.r+2, y, e-a.r-2, 1, ckOn)
		}
	}
	num := ckSeg{fg: pal.FgMute}
	switch {
	case !p.quiet(i) && n.measured:
		num.t = strconv.Itoa(int(n.cpu+0.5)) + "%"
		if n.cpu >= 100 {
			num.fg, num.attrs = pal.Fg, ckBold
		}
	case n.at > 0:
		num.t = p.age(n.at)
	}
	if num.t != "" {
		p.putR(p.w-2, y, num)
	}
	_, tone := p.saying(n)
	switch {
	case on && !p.asks(i):
		tone = pal.Fg
	case !p.asks(i):
		tone = pal.FgMute
	}
	lines := p.timeText(a, i)
	for k, line := range lines {
		p.put(a.tx, y+k, p.w-2, ckSeg{t: line, fg: tone})
	}
	return max(len(lines), 1)
}

func (p *crewPen) timeRow(a *crewAxis, i, yb, y, end int) int {
	mp := &p.m.Inbox.ck.mp
	n := &p.mod.nodes[i]
	top := y
	open := a.wide && i == p.sel && end-y >= 5
	if open {
		y++
	}
	a.rows[i] = y
	belt := p.beltOf(a, i)
	if x := min(a.at(n.start), a.l1-1); a.seen(n.start) && (belt[x-a.l0] != crewClasses || belt[x-a.l0+1] != crewClasses) {
		ink, rank := p.lineInk(), uint8(crewLineLow)
		if p.onWay[i] {
			ink, rank = p.l.pal.AccentBright, crewLineOn
		}
		p.seg(x, yb, crewDown, 1, 0, ink)
		if y > yb+1 {
			p.path(1, rank, ink, crewPoint{x, yb + 1}, crewPoint{x, y}, crewPoint{x + 1, y})
		}
		p.seg(x, yb+1, crewUp, 1, rank, ink)
		p.seg(x, y, crewRight, 1, rank, ink)
	}
	p.drawBelt(a, y, belt)
	mp.routes[i] = []crewPoint{{a.l1, yb}, {a.l1, y}, {a.r - 1, y}}
	if open {
		h := min(p.timeOpen(a, i)+1, end-top)
		p.openCard(i, a.r, top, p.w-2-a.r, h, true)
		return h
	}
	if !a.wide {
		p.timeName(a, i, 3, y)
	}
	h := p.timeLine(a, i, y)
	if a.wide {
		p.box(i, a.r-1, y, p.w-1-a.r, h)
		return h
	}
	if i == p.sel && a.rw > 2 {
		for _, line := range crewWrap(p.second(n), p.w-2-a.tx, min(2, end-y-h)) {
			p.put(a.tx, y+h, p.w-2, ckSeg{t: line, fg: p.l.pal.FgDim})
			h++
		}
	}
	return h
}

func (p *crewPen) timeTalk(a *crewAxis) {
	if p.sel < 0 {
		return
	}
	pal := p.l.pal
	row := func(i int, name string) (int, bool) {
		if i < 0 && name == "You" {
			i = crewYouRow
		}
		y, ok := a.rows[i]
		return y, ok
	}
	used := map[int]bool{}
	for _, e := range p.mod.events {
		if e.a != p.sel && e.b != p.sel || e.kind == "started" || !a.seen(e.at) {
			continue
		}
		x := a.at(e.at)
		from, ok := row(e.a, e.from)
		to, ok2 := row(e.b, e.to)
		if !ok || !ok2 || from == to || used[x] || used[x-1] || used[x+1] {
			continue
		}
		used[x] = true
		p.path(3, crewLineOn+1, pal.AccentBright, crewPoint{x, from}, crewPoint{x, to})
		for y := min(from, to) + 1; y < max(from, to); y++ {
			row := p.cells[y*p.w : (y+1)*p.w]
			if !row[x].lock && (x > 0 && row[x-1].lock || x+1 < p.w && row[x+1].lock) {
				row[x] = crewCell{}
			}
		}
		dot := ckSeg{t: p.l.g(ckGlyph{"●", "●", "*"}), fg: pal.AccentBright}
		for _, y := range [2]int{from, to} {
			if !p.cells[y*p.w+x].lock {
				p.put(x, y, 0, dot)
			}
		}
	}
}

func (mod *crewModel) stepTime(at, dy int) int {
	order := []int{}
	if mod.lead >= 0 {
		order = append(order, mod.lead)
	}
	for _, g := range mod.crews {
		if g.head >= 0 {
			order = append(order, g.head)
		}
		order = append(order, mod.timeOrder(g.members)...)
	}
	k := slices.Index(order, at) + dy
	if k < 0 || k >= len(order) {
		return -1
	}
	return order[k]
}
