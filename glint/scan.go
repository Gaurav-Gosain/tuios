package glint

import "sync"

// lx is the work state of one line scan.
type lx struct {
	s    string
	toks []Token
	base int // offset of s in the line the tokens describe
	end  int // end of the last token, in s
}

// emit adds the run from the last token's end to end, of class c. Runs of
// one class merge.
func (x *lx) emit(end int, c Class) {
	if end <= x.end {
		return
	}
	x.end = end
	t := tok(end+x.base, c)
	n := len(x.toks)
	if n > 0 && Class(x.toks[n-1]) == c {
		x.toks[n-1] = t
		return
	}
	if n < cap(x.toks) {
		x.toks = x.toks[:n+1]
		x.toks[n] = t
		return
	}
	x.push(t)
}

// emitHot is emit for the hottest loops, small enough to inline.
func (x *lx) emitHot(end int, c Class) {
	if end <= x.end {
		return
	}
	x.end = end
	t := tok(end+x.base, c)
	if n := len(x.toks); n > 0 && Class(x.toks[n-1]) == c {
		x.toks[n-1] = t
		return
	}
	x.toks = append(x.toks, t)
}

// push appends t. It stays out of line, so the many inlined emit calls
// do not each carry a copy of append's growth path.
//
//go:noinline
func (x *lx) push(t Token) { x.toks = append(x.toks, t) }

// space adds the blanks from the last token's end to end. They join the
// token before them when it is adjacent and draws no background, so a line
// has fewer tokens and draws the same.
func (x *lx) space(end int) {
	if n := len(x.toks); n > 0 {
		t := x.toks[n-1]
		if c := t.Class(); c > Error && c < Generic && t.End() == x.end+x.base {
			x.toks[n-1] = tok(end+x.base, c)
			x.end = end
			return
		}
	}
	x.emit(end, Text)
}

// text emits a Text run to end.
func (x *lx) text(end int) { x.emit(end, Text) }

// keyword tables

type kwEnt struct {
	k8   uint64 // the first eight bytes, lower case in a ci table
	off  uint16
	n    uint8
	c    Class
	role uint8
}

// Roles of a keyword: the name after it is a function or a type.
const (
	roleFunc = 1 + iota
	roleType
	roleValue // a keyword that ends an expression, such as true or this
)

// kwTable is an open hash table of words in one string slab.
type kwTable struct {
	slab  string
	ents  []kwEnt
	mask  uint32
	ci    bool
	first [256]bool // bytes a word starts with
	lens  uint64    // bit n: a word of n bytes

	// A perfect hash of the words: slot pkey(k8, n) holds the only word
	// that can match. pmul is 0 when the table has none, such as a case
	// blind table.
	pents  []kwEnt
	pmul   uint64
	pshift uint8
}

const phi64 = 0x9E3779B97F4A7C15

// pslot is the perfect hash slot of a word with key k8 and length n.
func (t *kwTable) pslot(k8 uint64, n int) uint64 {
	return ((k8 ^ uint64(n)*phi64) * t.pmul) >> t.pshift
}

// perfect finds a multiplier that gives every word its own slot.
func (t *kwTable) perfect() {
	var words []kwEnt
	for _, e := range t.ents {
		if e.n != 0 {
			words = append(words, e)
		}
	}
	if t.ci || len(words) == 0 {
		return
	}
	bitsN := 4
	for 1<<bitsN < 2*len(words) {
		bitsN++
	}
	seed := uint64(0x2545F4914F6CDD1D)
	for ; bitsN <= 14; bitsN++ {
		size := 1 << bitsN
		for try := 0; try < 4000; try++ {
			// splitmix64
			seed += phi64
			z := seed
			z = (z ^ z>>30) * 0xBF58476D1CE4E5B9
			z = (z ^ z>>27) * 0x94D049BB133111EB
			t.pmul = (z ^ z>>31) | 1
			t.pshift = uint8(64 - bitsN)
			ents := make([]kwEnt, size)
			ok := true
			for _, w := range words {
				h := t.pslot(w.k8, int(w.n))
				if ents[h].n != 0 {
					ok = false
					break
				}
				ents[h] = w
			}
			if ok {
				t.pents = ents
				return
			}
		}
	}
	t.pmul = 0
}

const fnvOff, fnvPrime = 2166136261, 16777619

// hashWord hashes a word from its length and three of its bytes. A
// keyword table compares the whole word after the probe, so the hash only
// spreads words over the table.
func hashWord(s string, ci bool) uint32 {
	n := len(s)
	if n == 0 {
		return 0
	}
	a, b, c := s[0], s[n-1], s[n>>1]
	if ci {
		a, b, c = a|0x20, b|0x20, c|0x20
	}
	return (uint32(n)*0x9E3779B1 ^ uint32(a)*0x85EBCA77 ^ uint32(b)*0xC2B2AE3D ^ uint32(c)*0x27D4EB2F) >> 8
}

// kwGroup is a class and its words, separated by spaces.
type kwGroup struct {
	words string
	c     Class
	role  uint8
}

func buildKw(groups []kwGroup, ci bool) *kwTable {
	n := 0
	size := 0
	for _, g := range groups {
		for w := range fields(g.words) {
			n++
			size += len(w)
		}
	}
	tsize := 16
	for tsize < n*2 {
		tsize <<= 1
	}
	t := &kwTable{ents: make([]kwEnt, tsize), mask: uint32(tsize - 1), ci: ci}
	slab := make([]byte, 0, size)
	seen := make(map[string]bool, n)
	for _, g := range groups {
		for w := range fields(g.words) {
			key := w
			if ci {
				key = lowerASCII(w)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			i := hashWord(w, ci) & t.mask
			for t.ents[i].n != 0 {
				i = (i + 1) & t.mask
			}
			t.ents[i] = kwEnt{k8: wordKey(w, 0, len(w), ci), off: uint16(len(slab)), n: uint8(len(w)), c: g.c, role: g.role}
			slab = append(slab, w...)
			t.first[w[0]] = true
			if ci {
				t.first[w[0]|0x20] = true
				t.first[w[0]&^0x20] = true
			}
			if len(w) < 64 {
				t.lens |= 1 << len(w)
			}
		}
	}
	t.slab = string(slab)
	t.perfect()
	return t
}

func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

func fields(s string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for i := 0; i < len(s); {
			for i < len(s) && s[i] == ' ' {
				i++
			}
			j := i
			for j < len(s) && s[j] != ' ' {
				j++
			}
			if j > i && !yield(s[i:j]) {
				return
			}
			i = j
		}
	}
}

// find returns the entry of w, whose hash is h.
func (t *kwTable) find(w string) (kwEnt, bool) {
	return t.findAt(w, 0, len(w))
}

// wordKey packs the first eight bytes of s[i:j] into a uint64, low byte
// first. With ci set, letters are lower case.
func wordKey(s string, i, j int, ci bool) uint64 {
	n := j - i
	var v uint64
	if i+8 <= len(s) {
		v = load8(s, i)
		if n < 8 {
			v &= 1<<(uint(n)*8) - 1
		}
	} else {
		for k := min(n, 8) - 1; k >= 0; k-- {
			v = v<<8 | uint64(s[i+k])
		}
	}
	if ci {
		v |= rangeBytes((v&lw8)|lo8*0x20, 'a', 'z') >> 2 &^ (v & hi8 >> 2)
	}
	return v
}

// findAt looks up the word s[i:j]. A word whose length or first byte no
// keyword has costs two loads.
func (t *kwTable) findAt(s string, i, j int) (kwEnt, bool) {
	n := j - i
	if t == nil || n <= 0 || n >= 64 || t.lens&(1<<n) == 0 || !t.first[s[i]] {
		return kwEnt{}, false
	}
	w := s[i:j]
	k8 := wordKey(s, i, j, t.ci)
	if t.pmul != 0 {
		e := t.pents[t.pslot(k8, n)]
		if int(e.n) == n && e.k8 == k8 && (n <= 8 || t.slab[int(e.off)+8:int(e.off)+n] == w[8:]) {
			return e, true
		}
		return kwEnt{}, false
	}
	h := hashWord(w, t.ci) & t.mask
	for {
		e := t.ents[h]
		if e.n == 0 {
			return kwEnt{}, false
		}
		if int(e.n) == n && e.k8 == k8 {
			if n <= 8 {
				return e, true
			}
			k := t.slab[e.off : int(e.off)+n]
			if k[8:] == w[8:] || (t.ci && equalFold(k[8:], w[8:])) {
				return e, true
			}
		}
		h = (h + 1) & t.mask
	}
}

// lookup returns the class of w, or Text when w is not in the table.
func (t *kwTable) lookup(w string) Class {
	e, _ := t.find(w)
	return e.c
}

func equalFold(a, b string) bool {
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if x >= 'A' && x <= 'Z' {
			x += 'a' - 'A'
		}
		if y >= 'A' && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// lazyKw builds a keyword table on first use.
type lazyKw struct {
	once sync.Once
	t    *kwTable
}

func (l *lazyKw) get(groups []kwGroup, ci bool) *kwTable {
	l.once.Do(func() { l.t = buildKw(groups, ci) })
	return l.t
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\f' || c == '\v' }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isHex(c byte) bool   { return isDigit(c) || (c|0x20 >= 'a' && c|0x20 <= 'f') }
func isAlpha(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }
func isWord(c byte) bool  { return isAlpha(c) || isDigit(c) || c == '_' || c >= 0x80 }
func isUpper(c byte) bool { return c >= 'A' && c <= 'Z' }
func isLower(c byte) bool { return c >= 'a' && c <= 'z' }

// skipSpace returns the first index at or after i that is not a space.
func skipSpace(s string, i int) int {
	for i < len(s) && isSpace(s[i]) {
		i++
	}
	return i
}

// hasAt reports whether s holds p at i.
func hasAt(s string, i int, p string) bool {
	return len(s)-i >= len(p) && s[i:i+len(p)] == p
}

// hasAtFold is hasAt that ignores ASCII case.
func hasAtFold(s string, i int, p string) bool {
	return len(s)-i >= len(p) && equalFold(s[i:i+len(p)], p)
}
