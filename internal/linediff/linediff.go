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
	"hash/maphash"
	"strings"
)

var lineHashSeed = maphash.MakeSeed()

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
	removed, added = make([]bool, len(a)), make([]bool, len(b))
	if !diffMarks(a, b, removed, added, stop) {
		return removed, added, false
	}
	compact(a, removed, added)
	compact(b, added, removed)
	return removed, added, true
}

// ChangesCountUntil counts how many lines of a are removed and how many lines
// of b are added. It asks stop now and then while it works, and gives up with
// ok false when stop reports true. A nil stop never gives up.
func ChangesCountUntil(a, b []string, stop func() bool) (removed, added int, ok bool) {
	aLo, aHi := 0, len(a)
	bLo, bHi := 0, len(b)
	for aLo < aHi && bLo < bHi && a[aLo] == b[bLo] {
		aLo++
		bLo++
	}
	for aLo < aHi && bLo < bHi && a[aHi-1] == b[bHi-1] {
		aHi--
		bHi--
	}
	if aLo == aHi {
		return 0, bHi - bLo, true
	}
	if bLo == bHi {
		return aHi - aLo, 0, true
	}
	ra := make([]bool, aHi-aLo)
	rb := make([]bool, bHi-bLo)
	if !diffTrimmed(a[aLo:aHi], b[bLo:bHi], len(a)+len(b)+3, ra, rb, stop) {
		return 0, 0, false
	}
	for _, r := range ra {
		if r {
			removed++
		}
	}
	for _, x := range rb {
		if x {
			added++
		}
	}
	return removed, added, true
}

func diffMarks(a, b []string, removed, added []bool, stop func() bool) bool {
	aLo, aHi := 0, len(a)
	bLo, bHi := 0, len(b)
	for aLo < aHi && bLo < bHi && a[aLo] == b[bLo] {
		aLo++
		bLo++
	}
	for aLo < aHi && bLo < bHi && a[aHi-1] == b[bHi-1] {
		aHi--
		bHi--
	}
	if aLo == aHi {
		for j := bLo; j < bHi; j++ {
			added[j] = true
		}
		return true
	}
	if bLo == bHi {
		for i := aLo; i < aHi; i++ {
			removed[i] = true
		}
		return true
	}
	return diffTrimmed(a[aLo:aHi], b[bLo:bHi], len(a)+len(b)+3, removed[aLo:aHi], added[bLo:bHi], stop)
}

func diffTrimmed(a, b []string, totalN int, ra, rb []bool, stop func() bool) bool {
	ha, hb, numIDs := numberLines(a, b)
	d := &differ{a: ha, b: hb, ra: ra, rb: rb, numIDs: numIDs, totalN: totalN, stop: stop}
	d.compare(0, len(ha), 0, len(hb), false)
	return !d.stopped
}

// Script turns the marks of Changes into an edit script.
func Script(a, b []string, removed, added []bool) []Op {
	n := len(a)
	for _, x := range added {
		if x {
			n++
		}
	}
	ops := make([]Op, 0, n)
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

func numberLines(a, b []string) (ha, hb []int32, numIDs int) {
	size := 16
	need := len(a) * 2
	for size < need {
		size <<= 1
	}
	mask := uint(size - 1)
	slots := make([]int32, size)
	ha = make([]int32, len(a))
	hb = make([]int32, len(b))
	seed := lineHashSeed
	var nextID int32
	for i, l := range a {
		h := uint(maphash.String(seed, l)) & mask
		for {
			v := slots[h]
			if v == 0 {
				slots[h] = int32(i + 1)
				ha[i] = nextID
				nextID++
				break
			}
			if a[v-1] == l {
				ha[i] = ha[v-1]
				break
			}
			h = (h + 1) & mask
		}
	}
	for j, l := range b {
		h := uint(maphash.String(seed, l)) & mask
		id := int32(-1)
		for {
			v := slots[h]
			if v == 0 {
				break
			}
			if a[v-1] == l {
				id = ha[v-1]
				break
			}
			h = (h + 1) & mask
		}
		hb[j] = id
	}
	return ha, hb, int(nextID)
}

const patienceMin = 1024

type anchorSeen struct {
	gen        uint32
	na, nb, ib int32
}

type differ struct {
	a, b       []int32
	ra, rb     []bool
	kvdf, kvdb []int
	maxCost    int
	totalN     int
	numIDs     int
	seenBuf    []anchorSeen
	seenGen    uint32
	pairsBuf   [][2]int32
	tailsBuf   []int32
	prevBuf    []int32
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
	if d.seenBuf == nil {
		d.seenBuf = make([]anchorSeen, d.numIDs)
	}
	d.seenGen++
	if d.seenGen == 0 {
		clear(d.seenBuf)
		d.seenGen = 1
	}
	gen := d.seenGen
	buf := d.seenBuf
	for i := aLo; i < aHi; i++ {
		s := &buf[d.a[i]]
		if s.gen != gen {
			*s = anchorSeen{gen: gen, na: 1}
		} else {
			s.na++
		}
	}
	for j := bLo; j < bHi; j++ {
		id := d.b[j]
		if id < 0 {
			continue
		}
		s := &buf[id]
		if s.gen == gen {
			s.nb++
			s.ib = int32(j)
		}
	}
	nPairs := 0
	for i := aLo; i < aHi; i++ {
		if s := &buf[d.a[i]]; s.gen == gen && s.na == 1 && s.nb == 1 {
			nPairs++
		}
	}
	if nPairs == 0 {
		return false
	}
	if cap(d.pairsBuf) < nPairs {
		d.pairsBuf = make([][2]int32, 0, nPairs)
	}
	pairs := d.pairsBuf[:0]
	for i := aLo; i < aHi; i++ {
		if s := &buf[d.a[i]]; s.gen == gen && s.na == 1 && s.nb == 1 {
			pairs = append(pairs, [2]int32{int32(i), s.ib})
		}
	}
	d.pairsBuf = pairs
	run := d.longestRun(pairs)
	pa, pb := aLo, bLo
	for _, p := range run {
		p0, p1 := int(p[0]), int(p[1])
		d.compare(pa, p0, pb, p1, false)
		pa, pb = p0+1, p1+1
	}
	d.compare(pa, aHi, pb, bHi, false)
	return true
}

func (d *differ) longestRun(pairs [][2]int32) [][2]int32 {
	if cap(d.tailsBuf) < len(pairs) {
		d.tailsBuf = make([]int32, 0, len(pairs))
	}
	tails := d.tailsBuf[:0]
	if cap(d.prevBuf) < len(pairs) {
		d.prevBuf = make([]int32, len(pairs))
	}
	prev := d.prevBuf[:len(pairs)]
	for i, p := range pairs {
		b := p[1]
		k := len(tails)
		if k > 0 && pairs[tails[k-1]][1] >= b {
			lo, hi := 0, k
			for lo < hi {
				mid := int(uint(lo+hi) >> 1)
				if pairs[tails[mid]][1] >= b {
					hi = mid
				} else {
					lo = mid + 1
				}
			}
			k = lo
		}
		if k > 0 {
			prev[i] = tails[k-1]
		} else {
			prev[i] = -1
		}
		if k == len(tails) {
			tails = append(tails, int32(i))
		} else {
			tails[k] = int32(i)
		}
	}
	d.tailsBuf = tails
	out := make([][2]int32, len(tails))
	for i, k := len(tails)-1, tails[len(tails)-1]; i >= 0; i, k = i-1, prev[k] {
		out[i] = pairs[k]
	}
	return out
}

func (d *differ) ensureK(span int) {
	if d.maxCost == 0 {
		d.maxCost = max(256, isqrt(d.totalN))
	}
	if cap(d.kvdf) < span {
		c := max(span, cap(d.kvdf)*2, 64)
		d.kvdf = make([]int, span, c)
		d.kvdb = make([]int, span, c)
	} else {
		d.kvdf = d.kvdf[:span]
		d.kvdb = d.kvdb[:span]
	}
}

func isqrt(n int) int {
	r := 1
	for r*r < n {
		r++
	}
	return r
}

func (d *differ) split(off1, lim1, off2, lim2 int, needMin bool) (int, int, bool, bool) {
	dmin, dmax := off1-lim2, lim1-off2
	span := (dmax - dmin) + 3
	d.ensureK(span)
	off := 1 - dmin
	kvdf, kvdb := d.kvdf, d.kvdb
	a, b := d.a, d.b
	fmid, bmid := off1-off2, lim1-lim2
	odd := (fmid-bmid)&1 != 0
	fmin, fmax, bmin, bmax := fmid, fmid, bmid, bmid
	kvdf[fmid+off] = off1
	kvdb[bmid+off] = lim1
	const far = int(^uint(0) >> 1)
	for ec := 1; ; ec++ {
		if ec%stopEvery == 0 && d.mustStop() {
			return off1, off2, false, false
		}
		if fmin > dmin {
			fmin--
			kvdf[fmin-1+off] = -1
		} else {
			fmin++
		}
		if fmax < dmax {
			fmax++
			kvdf[fmax+1+off] = -1
		} else {
			fmax--
		}
		for k := fmax; k >= fmin; k -= 2 {
			var i1 int
			if kvdf[k-1+off] >= kvdf[k+1+off] {
				i1 = kvdf[k-1+off] + 1
			} else {
				i1 = kvdf[k+1+off]
			}
			i2 := i1 - k
			for i1 < lim1 && i2 < lim2 && a[i1] == b[i2] {
				i1++
				i2++
			}
			kvdf[k+off] = i1
			if odd && bmin <= k && k <= bmax && kvdb[k+off] <= i1 {
				return i1, i2, true, true
			}
		}
		if bmin > dmin {
			bmin--
			kvdb[bmin-1+off] = far
		} else {
			bmin++
		}
		if bmax < dmax {
			bmax++
			kvdb[bmax+1+off] = far
		} else {
			bmax--
		}
		for k := bmax; k >= bmin; k -= 2 {
			var i1 int
			if kvdb[k-1+off] < kvdb[k+1+off] {
				i1 = kvdb[k-1+off]
			} else {
				i1 = kvdb[k+1+off] - 1
			}
			i2 := i1 - k
			for i1 > off1 && i2 > off2 && a[i1-1] == b[i2-1] {
				i1--
				i2--
			}
			kvdb[k+off] = i1
			if !odd && fmin <= k && k <= fmax && i1 <= kvdf[k+off] {
				return i1, i2, true, true
			}
		}
		if needMin || ec < d.maxCost {
			continue
		}
		fbest, fbest1 := -1, -1
		for k := fmax; k >= fmin; k -= 2 {
			i1 := min(kvdf[k+off], lim1)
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
			i1 := max(off1, kvdb[k+off])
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

func isBlank(l string) bool {
	for i := 0; i < len(l); i++ {
		c := l[i]
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' && c != '\v' && c != '\f' {
			if c < 0x80 {
				return false
			}
			return strings.TrimSpace(l) == ""
		}
	}
	return true
}

type group struct{ start, end int }

type side struct {
	lines []string
	rchg  []bool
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
	if g.end >= len(s.rchg) {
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
	if g.end < len(s.lines) && s.lines[g.start] == s.lines[g.end] {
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
	if g.start > 0 && s.lines[g.start-1] == s.lines[g.end-1] {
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

func compact(lines []string, rchg, other []bool) {
	s := side{lines: lines, rchg: rchg}
	o := side{rchg: other}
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
					if isBlank(lines[e-1]) {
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
