// Package linediff computes the line edit script between two texts. It is
// pure Go with no imports from tuios, so the browser build uses it too.
//
// Diff is Myers' O((n+m)D) algorithm in linear space, the divide and conquer
// form that finds the middle snake of each region, as git's xdiff does. A
// region whose search grows past a cost cap is split at the best point found
// so far, so a pair of unrelated texts costs O((n+m) sqrt(n+m)) and still
// gives a correct, if longer, script. A big region is first cut at the lines
// that appear exactly once on each side and in the same order (patience
// anchors), which keeps the work local and lines a moved function up with
// itself instead of with a stray brace.
package linediff

import (
	"slices"
	"strings"
)

// Op is one line of an edit script: Op is ' ' for a kept line, '-' for a line
// removed from a, '+' for a line added from b.
type Op struct {
	Op   byte
	Line string
}

// Split is s as lines, without a final empty line for a trailing newline. An
// empty s has no lines.
func Split(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// Diff is the edit script from a to b. Within each changed run, removed lines
// come before added ones. A run that could sit at more than one place, as
// an added function between two blank lines can, is put where it lines up
// with a change on the other side, or else where it ends on a blank line.
func Diff(a, b []string) []Op {
	ca, cb := Changes(a, b)
	return Script(a, b, ca, cb)
}

// Changes marks which lines of a are removed and which lines of b are added.
func Changes(a, b []string) (removed, added []bool) {
	removed, added, _ = ChangesUntil(a, b, nil)
	return removed, added
}

// ChangesUntil is Changes for texts that may take long to compare. It asks
// stop now and then while it works, and gives up with ok false when stop
// reports true. The marks are then not a script. A nil stop never gives up.
func ChangesUntil(a, b []string, stop func() bool) (removed, added []bool, ok bool) {
	ids := make(map[string]int32, len(a)+len(b))
	ha, hb := number(ids, a), number(ids, b)
	removed, added = make([]bool, len(a)), make([]bool, len(b))
	d := &differ{a: ha, b: hb, ra: removed, rb: added, stop: stop}
	d.compare(0, len(ha), 0, len(hb), false)
	if d.stopped {
		return removed, added, false
	}
	compact(ha, removed, added, blanks(a))
	compact(hb, added, removed, blanks(b))
	return removed, added, true
}

// Script turns the marks of Changes into an edit script.
func Script(a, b []string, removed, added []bool) []Op {
	ops := make([]Op, 0, max(len(a), len(b)))
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && removed[i]:
			ops = append(ops, Op{'-', a[i]})
			i++
		case j < len(b) && added[j]:
			ops = append(ops, Op{'+', b[j]})
			j++
		default:
			ops = append(ops, Op{' ', a[i]})
			i++
			j++
		}
	}
	return ops
}

func number(ids map[string]int32, lines []string) []int32 {
	out := make([]int32, len(lines))
	for i, l := range lines {
		id, ok := ids[l]
		if !ok {
			id = int32(len(ids))
			ids[l] = id
		}
		out[i] = id
	}
	return out
}

const patienceMin = 1024

type differ struct {
	a, b       []int32
	ra, rb     []bool
	kvdf, kvdb []int
	off        int
	maxCost    int
	stop       func() bool
	stopped    bool
}

const stopEvery = 16

func (d *differ) mustStop() bool {
	if !d.stopped && d.stop != nil {
		d.stopped = d.stop()
	}
	return d.stopped
}

func (d *differ) compare(aLo, aHi, bLo, bHi int, needMin bool) {
	for aLo < aHi && bLo < bHi && d.a[aLo] == d.b[bLo] {
		aLo++
		bLo++
	}
	for aLo < aHi && bLo < bHi && d.a[aHi-1] == d.b[bHi-1] {
		aHi--
		bHi--
	}
	switch {
	case aLo == aHi:
		for j := bLo; j < bHi; j++ {
			d.rb[j] = true
		}
		return
	case bLo == bHi:
		for i := aLo; i < aHi; i++ {
			d.ra[i] = true
		}
		return
	}
	if d.stopped {
		return
	}
	if (aHi-aLo)+(bHi-bLo) >= patienceMin && (d.mustStop() || d.anchored(aLo, aHi, bLo, bHi)) {
		return
	}
	x, y, minLo, minHi := d.split(aLo, aHi, bLo, bHi, needMin)
	if d.stopped {
		return
	}
	d.compare(aLo, x, bLo, y, minLo)
	d.compare(x, aHi, y, bHi, minHi)
}

func (d *differ) anchored(aLo, aHi, bLo, bHi int) bool {
	type seen struct{ na, nb, ia, ib int }
	count := make(map[int32]*seen, aHi-aLo)
	for i := aLo; i < aHi; i++ {
		s := count[d.a[i]]
		if s == nil {
			s = &seen{}
			count[d.a[i]] = s
		}
		s.na++
		s.ia = i
	}
	for j := bLo; j < bHi; j++ {
		if s := count[d.b[j]]; s != nil {
			s.nb++
			s.ib = j
		}
	}
	var pairs [][2]int
	for i := aLo; i < aHi; i++ {
		if s := count[d.a[i]]; s.na == 1 && s.nb == 1 {
			pairs = append(pairs, [2]int{i, s.ib})
		}
	}
	if len(pairs) == 0 {
		return false
	}
	run := longestRun(pairs)
	pa, pb := aLo, bLo
	for _, p := range run {
		d.compare(pa, p[0], pb, p[1], false)
		pa, pb = p[0]+1, p[1]+1
	}
	d.compare(pa, aHi, pb, bHi, false)
	return true
}

func longestRun(pairs [][2]int) [][2]int {
	tails := []int{}
	prev := make([]int, len(pairs))
	for i, p := range pairs {
		k, _ := slices.BinarySearchFunc(tails, p[1], func(t, v int) int { return pairs[t][1] - v })
		if k > 0 {
			prev[i] = tails[k-1]
		} else {
			prev[i] = -1
		}
		if k == len(tails) {
			tails = append(tails, i)
		} else {
			tails[k] = i
		}
	}
	out := make([][2]int, len(tails))
	for i, k := len(tails)-1, tails[len(tails)-1]; i >= 0; i, k = i-1, prev[k] {
		out[i] = pairs[k]
	}
	return out
}

func (d *differ) init() {
	if d.kvdf != nil {
		return
	}
	n := len(d.a) + len(d.b) + 3
	d.kvdf, d.kvdb = make([]int, n), make([]int, n)
	d.off = len(d.b) + 1
	d.maxCost = max(256, isqrt(n))
}

func isqrt(n int) int {
	r := 1
	for r*r < n {
		r++
	}
	return r
}

func (d *differ) split(off1, lim1, off2, lim2 int, needMin bool) (int, int, bool, bool) {
	d.init()
	a, b := d.a, d.b
	kf := func(k int) *int { return &d.kvdf[k+d.off] }
	kb := func(k int) *int { return &d.kvdb[k+d.off] }
	dmin, dmax := off1-lim2, lim1-off2
	fmid, bmid := off1-off2, lim1-lim2
	odd := (fmid-bmid)&1 != 0
	fmin, fmax, bmin, bmax := fmid, fmid, bmid, bmid
	*kf(fmid) = off1
	*kb(bmid) = lim1
	const far = int(^uint(0) >> 1)
	for ec := 1; ; ec++ {
		if ec%stopEvery == 0 && d.mustStop() {
			return off1, off2, false, false
		}
		if fmin > dmin {
			fmin--
			*kf(fmin - 1) = -1
		} else {
			fmin++
		}
		if fmax < dmax {
			fmax++
			*kf(fmax + 1) = -1
		} else {
			fmax--
		}
		for k := fmax; k >= fmin; k -= 2 {
			var i1 int
			if *kf(k - 1) >= *kf(k + 1) {
				i1 = *kf(k - 1) + 1
			} else {
				i1 = *kf(k + 1)
			}
			i2 := i1 - k
			for i1 < lim1 && i2 < lim2 && a[i1] == b[i2] {
				i1++
				i2++
			}
			*kf(k) = i1
			if odd && bmin <= k && k <= bmax && *kb(k) <= i1 {
				return i1, i2, true, true
			}
		}
		if bmin > dmin {
			bmin--
			*kb(bmin - 1) = far
		} else {
			bmin++
		}
		if bmax < dmax {
			bmax++
			*kb(bmax + 1) = far
		} else {
			bmax--
		}
		for k := bmax; k >= bmin; k -= 2 {
			var i1 int
			if *kb(k - 1) < *kb(k + 1) {
				i1 = *kb(k - 1)
			} else {
				i1 = *kb(k + 1) - 1
			}
			i2 := i1 - k
			for i1 > off1 && i2 > off2 && a[i1-1] == b[i2-1] {
				i1--
				i2--
			}
			*kb(k) = i1
			if !odd && fmin <= k && k <= fmax && i1 <= *kf(k) {
				return i1, i2, true, true
			}
		}
		if needMin || ec < d.maxCost {
			continue
		}
		fbest, fbest1 := -1, -1
		for k := fmax; k >= fmin; k -= 2 {
			i1 := min(*kf(k), lim1)
			i2 := i1 - k
			if lim2 < i2 {
				i1, i2 = lim2+k, lim2
			}
			if fbest < i1+i2 {
				fbest, fbest1 = i1+i2, i1
			}
		}
		bbest, bbest1 := far, far
		for k := bmax; k >= bmin; k -= 2 {
			i1 := max(off1, *kb(k))
			i2 := i1 - k
			if i2 < off2 {
				i1, i2 = off2+k, off2
			}
			if i1+i2 < bbest {
				bbest, bbest1 = i1+i2, i1
			}
		}
		if (lim1+lim2)-bbest < fbest-(off1+off2) {
			return fbest1, fbest - fbest1, true, false
		}
		return bbest1, bbest - bbest1, false, true
	}
}

func blanks(lines []string) []bool {
	out := make([]bool, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimSpace(l) == ""
	}
	return out
}

type group struct{ start, end int }

type side struct {
	h    []int32
	rchg []bool
}

func (s side) changed(i int) bool { return i >= 0 && i < len(s.rchg) && s.rchg[i] }

func (s side) first() group {
	g := group{}
	for s.changed(g.end) {
		g.end++
	}
	return g
}

func (s side) next(g *group) bool {
	if g.end >= len(s.h) {
		return false
	}
	g.start = g.end + 1
	g.end = g.start
	for s.changed(g.end) {
		g.end++
	}
	return true
}

func (s side) previous(g *group) bool {
	if g.start == 0 {
		return false
	}
	g.end = g.start - 1
	g.start = g.end
	for s.changed(g.start - 1) {
		g.start--
	}
	return true
}

func (s side) slideDown(g *group) bool {
	if g.end < len(s.h) && s.h[g.start] == s.h[g.end] {
		s.rchg[g.start] = false
		s.rchg[g.end] = true
		g.start++
		g.end++
		for s.changed(g.end) {
			g.end++
		}
		return true
	}
	return false
}

func (s side) slideUp(g *group) bool {
	if g.start > 0 && s.h[g.start-1] == s.h[g.end-1] {
		g.start--
		g.end--
		s.rchg[g.start] = true
		s.rchg[g.end] = false
		for s.changed(g.start - 1) {
			g.start--
		}
		return true
	}
	return false
}

func compact(h []int32, rchg, other []bool, blank []bool) {
	s := side{h: h, rchg: rchg}
	o := side{h: make([]int32, len(other)), rchg: other}
	g, og := s.first(), o.first()
	for {
		if g.end != g.start {
			var earliest, matching int
			for {
				size := g.end - g.start
				matching = -1
				for s.slideUp(&g) {
					o.previous(&og)
				}
				earliest = g.end
				if og.end > og.start {
					matching = g.end
				}
				for s.slideDown(&g) {
					o.next(&og)
					if og.end > og.start {
						matching = g.end
					}
				}
				if size == g.end-g.start {
					break
				}
			}
			switch {
			case g.end == earliest:
			case matching >= 0:
				for og.end == og.start {
					s.slideUp(&g)
					o.previous(&og)
				}
			default:
				target := -1
				for e := g.end; e >= earliest; e-- {
					if blank[e-1] {
						target = e
						break
					}
				}
				for target >= 0 && g.end > target {
					s.slideUp(&g)
					o.previous(&og)
				}
			}
		}
		if !s.next(&g) {
			break
		}
		o.next(&og)
	}
}
