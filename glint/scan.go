package glint

import (
	"slices"
	"sync"
)

type lx struct {
	s    string
	toks []Token
	base int
	end  int
}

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

//go:noinline
func (x *lx) push(t Token) { x.toks = append(x.toks, t) }

type kwEnt struct {
	k8   uint64
	off  uint16
	n    uint8
	c    Class
	role uint8
}

const (
	roleFunc = 1 + iota
	roleType
	roleValue
)

type kwTable struct {
	slab    string
	pents   []kwEnt
	disp    []uint16
	pmul    uint64
	lengths [64]uint16
	m       uint64
	bsh     uint8
	ci      bool
}

const phi64 = 0x9E3779B97F4A7C15

func kwHash(k8 uint64, s string, j, n int, ci bool) uint64 {
	k8 ^= uint64(n) * phi64
	if n > 8 {
		k8 ^= wordKey(s, j-8, j, ci) * kwTail
	}
	return k8
}

const kwTail = 0xD6E8FEB86659FD93

func (t *kwTable) pslot(x uint64) uint32 {
	h := x * t.pmul
	return slotOf(h, t.disp[h>>t.bsh], t.m)
}

func slotOf(h uint64, d uint16, m uint64) uint32 {
	return uint32((uint64(uint32(h>>16)^uint32(d)<<16) * m) >> 32)
}

// The filter can admit collisions. The table still checks the exact word.
func (t *kwTable) possible(b byte, n int) bool {
	return t.lengths[b&63]&(1<<(n&15)) != 0
}

func (t *kwTable) perfect(words []kwEnt, keys []uint64) {
	n := len(words)
	rbits := 0
	for 4<<rbits < n {
		rbits++
	}
	seed := uint64(0x2545F4914F6CDD1D)
	hs := make([]uint64, n)
	for m := n + n/16 + 1; ; m += n/16 + 1 {
		if m > 16*n+64 {
			panic("glint: two keywords share a hash key")
		}
		r := 1 << rbits
		t.m = uint64(m)
		t.bsh = uint8(64 - rbits)
		cnt := make([]int32, r+1)
		order := make([]int32, n)
		used := make([]uint64, (m+63)/64)
		disp := make([]uint16, r)
		for try := 0; try < 64; try++ {
			seed += phi64
			z := seed
			z = (z ^ z>>30) * 0xBF58476D1CE4E5B9
			z = (z ^ z>>27) * 0x94D049BB133111EB
			t.pmul = (z ^ z>>31) | 1
			clear(cnt)
			clear(used)
			for i := range words {
				hs[i] = keys[i] * t.pmul
				cnt[(hs[i]>>t.bsh)+1]++
			}
			for b := 1; b <= r; b++ {
				cnt[b] += cnt[b-1]
			}
			pos := append([]int32(nil), cnt[:r]...)
			for i := range words {
				b := hs[i] >> t.bsh
				order[pos[b]] = int32(i)
				pos[b]++
			}
			bks := make([]int32, r)
			for b := range bks {
				bks[b] = int32(b)
			}
			size := func(b int32) int32 { return cnt[b+1] - cnt[b] }
			slices.SortStableFunc(bks, func(a, b int32) int { return int(size(b) - size(a)) })
			ok := true
			for _, b := range bks {
				mem := order[cnt[b]:cnt[b+1]]
				if len(mem) == 0 {
					break
				}
				found := false
				for d := 0; d < 1<<16; d++ {
					good := true
					for k, i := range mem {
						s := slotOf(hs[i], uint16(d), t.m)
						if used[s>>6]&(1<<(s&63)) != 0 {
							good = false
						}
						for _, i2 := range mem[:k] {
							if slotOf(hs[i2], uint16(d), t.m) == s {
								good = false
							}
						}
						if !good {
							break
						}
					}
					if good {
						for _, i := range mem {
							s := slotOf(hs[i], uint16(d), t.m)
							used[s>>6] |= 1 << (s & 63)
						}
						disp[b] = uint16(d)
						found = true
						break
					}
				}
				if !found {
					ok = false
					break
				}
			}
			if ok {
				t.disp = disp
				t.pents = make([]kwEnt, m)
				for i, w := range words {
					t.pents[slotOf(hs[i], disp[hs[i]>>t.bsh], t.m)] = w
				}
				return
			}
		}
	}
}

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

type kwGroup struct {
	words string
	c     Class
	role  uint8
}

func buildKw(groups []kwGroup, ci bool) *kwTable {
	n, size := 0, 0
	for _, g := range groups {
		for w := range fields(g.words) {
			n++
			size += max(len(w)-8, 0)
		}
	}
	t := &kwTable{ci: ci}
	slab := make([]byte, 0, size)
	words := make([]kwEnt, 0, n)
	keys := make([]uint64, 0, n)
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
			k8 := wordKey(w, 0, len(w), ci)
			keys = append(keys, kwHash(k8, w, len(w), len(w), ci))
			words = append(words, kwEnt{k8: k8, off: uint16(len(slab)), n: uint8(len(w)), c: g.c, role: g.role})
			if len(w) > 8 {
				slab = append(slab, w[8:]...)
			}
			for _, b := range [...]byte{w[0], w[0] | 0x20, w[0] &^ 0x20} {
				if b == w[0] || ci {
					t.lengths[b&63] |= 1 << (len(w) & 15)
				}
			}
		}
	}
	t.slab = string(slab)
	if len(words) > 0 {
		t.perfect(words, keys)
	}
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

func (t *kwTable) find(w string) (kwEnt, bool) {
	return t.findAt(w, 0, len(w))
}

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

func (t *kwTable) findAt(s string, i, j int) (kwEnt, bool) {
	n := j - i
	if t == nil || n <= 0 || n >= 64 || !t.possible(s[i], n) {
		return kwEnt{}, false
	}
	k8 := wordKey(s, i, j, t.ci)
	e := t.pents[t.pslot(kwHash(k8, s, j, n, t.ci))]
	if int(e.n) != n || e.k8 != k8 {
		return kwEnt{}, false
	}
	if n > 8 {
		k, w := t.slab[int(e.off):int(e.off)+n-8], s[i+8:j]
		if k != w && !(t.ci && equalFold(k, w)) {
			return kwEnt{}, false
		}
	}
	return e, true
}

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

func skipSpace(s string, i int) int {
	for i < len(s) && isSpace(s[i]) {
		i++
	}
	return i
}

func hasAt(s string, i int, p string) bool {
	return len(s)-i >= len(p) && s[i:i+len(p)] == p
}

func escEnd(s string, i int) int {
	e := min(i+2, len(s))
	for e < len(s) && s[e]&0xC0 == 0x80 {
		e++
	}
	return e
}
