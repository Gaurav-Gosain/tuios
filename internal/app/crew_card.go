package app

type crewHead uint8

const (
	headSmall crewHead = iota
	headLine
	headHall
	headTime
)

func (p *crewPen) headCard(i int, ids []int, x, y, w, h int, kind crewHead) {
	n := &p.mod.nodes[i]
	lead := i == p.mod.lead
	full := p.group
	if lead {
		full = p.total
	}
	_, _, measured := p.mod.load(ids)
	lines, graph := 2, 0
	if kind == headTime {
		if h < 8 || p.second(n) == "" {
			lines = 1
		}
		if measured {
			graph = min(max(h-lines-4, 0), 2)
		}
		h = min(h, lines+graph+4)
	}
	p.card(i, x, y, w, h, true)
	left, right := x+2, x+w-2
	inner := right
	if kind == headHall && lead && measured && w >= 50 {
		half := w - w/2
		inner = x + half - 2
		p.graph(x+half, y+2, w-half-2, 4, ids, crewBuckets, true, full, p.l.pal.Busy)
	}
	if h >= 5 {
		t, ink := p.saying(n)
		first, second, tone := t, "", p.l.pal.FgMute
		if lines == 2 {
			second = p.second(n)
			if lead && (n.class == crewWorks || n.e.State == "done") {
				if wrapped := crewWrap(t, w-4, 2); len(wrapped) == 2 {
					first, second, tone = wrapped[0], wrapped[1], ink
				}
			}
			p.text(left, y+2, inner, ckTrunc(second, inner-left), tone)
		}
		p.text(left, y+1, right, ckTrunc(first, w-4), ink)
	}
	placeY, placeW := y+h-2, w-4
	switch {
	case h <= 4:
		p.counts(left, y+1, right, 1, ids)
		if h == 4 && measured {
			p.graph(left, y+2, w-4, 1, ids, crewBuckets, true, full, p.l.pal.Busy)
		}
	case kind == headHall && !lead:
		p.counts(left, y+3, right-12, 2, ids)
		if measured {
			p.graph(right-10, y+3, 10, 1, ids, 10, true, full, p.l.pal.Busy)
		}
	case kind == headHall:
		p.counts(left, y+4, inner, 3, ids)
	case kind == headTime:
		p.counts(left, y+1+lines, right, 2, ids)
	case h >= 9:
		p.counts(left, y+h-6, right, 2, ids)
		graph = 2
	default:
		p.counts(left, y+3, right, 2, ids)
		placeY = y + 4
	}
	if graph > 0 && measured {
		p.graph(left, placeY-graph, w-4, graph, ids, crewBuckets, true, full, p.l.pal.Busy)
	}
	if h >= 5 && (kind != headHall || lead) {
		if kind == headLine && !lead {
			placeW -= 14
		}
		p.text(left, placeY, right, ckTrunc(p.m.ckMachine(n.e.Host), placeW), p.l.pal.FgMute)
		if kind == headLine && h < 9 && measured {
			p.graph(right-12, placeY, 12, 1, ids, 12, true, full, p.l.pal.Busy)
		}
	}
	p.loadEdge(x, y+h-1, w, ids, full, true)
}

type crewBlock struct {
	crew, h, total int
	ids            []int
	more           []int
}

func visibleCrews(list []crewBlock, focus, rows int) ([]crewBlock, int) {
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
	return list[first:last], len(list) - (last - first)
}
