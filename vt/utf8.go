package vt

import (
	"bytes"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

const maxClusterBytes = 64

var (
	asciiStr   [128]string
	asciiCells [128]uv.Cell
)

var symbolStr string

const (
	symbolFirst = 0x2000
	symbolEnd   = 0x2C00
)

func init() {
	for i := range asciiStr {
		s := string(rune(i))
		asciiStr[i] = s
		asciiCells[i] = uv.Cell{Content: s, Width: 1}
	}
	b := make([]byte, 0, (symbolEnd-symbolFirst)*3)
	for r := rune(symbolFirst); r < symbolEnd; r++ {
		b = utf8.AppendRune(b, r)
	}
	symbolStr = string(b)
}

type openGrapheme struct {
	active      bool
	noJoin      bool
	x, y        int
	width       int
	left, right int
	base        string
	baseRune    rune
}

//go:noinline
func (o *openGrapheme) baseCluster() string {
	if o.baseRune != 0 {
		if o.baseRune < utf8.RuneSelf {
			return asciiStr[o.baseRune]
		}
		if o.baseRune >= symbolFirst && o.baseRune < symbolEnd {
			i := int(o.baseRune-symbolFirst) * 3
			return symbolStr[i : i+3]
		}
		return string(o.baseRune)
	}
	return o.base
}

func (o *openGrapheme) arm(x, y, width, left, right int, ascii byte, base string) {
	o.active = true
	o.noJoin = ascii != 0
	o.x, o.y = x, y
	o.width = width
	o.left, o.right = left, right
	o.baseRune = rune(ascii)
	if o.base != "" || base != "" {
		o.base = base
	}
}

func (o *openGrapheme) armRune(x, y, width, left, right int, r rune, noJoin bool) {
	o.active = true
	o.noJoin = noJoin
	o.x, o.y = x, y
	o.width = width
	o.left, o.right = left, right
	o.baseRune = r
	if o.base != "" {
		o.base = ""
	}
}

func (o *openGrapheme) disarm() {
	o.active = false
	o.noJoin = false
	o.baseRune = 0
	if o.base != "" {
		o.base = ""
	}
}

func (e *Emulator) lastPrintedCluster() string {
	if e.lastRune != 0 {
		if e.lastRune < utf8.RuneSelf {
			return asciiStr[e.lastRune]
		}
		if e.lastRune >= symbolFirst && e.lastRune < symbolEnd {
			i := int(e.lastRune-symbolFirst) * 3
			return symbolStr[i : i+3]
		}
		return string(e.lastRune)
	}
	return e.lastCluster
}

const standaloneTableLen = 0x3100

var standaloneTable [standaloneTableLen]uint8

var standaloneRanges = [...]struct {
	lo, hi uint16
	width  uint8
}{
	{0x00A0, 0x00A8, 1}, {0x00AA, 0x00AC, 1}, {0x00AF, 0x02FF, 1},
	{0x0370, 0x0377, 1}, {0x037A, 0x037F, 1}, {0x0384, 0x038A, 1}, {0x038C, 0x038C, 1},
	{0x038E, 0x03A1, 1}, {0x03A3, 0x0482, 1}, {0x048A, 0x052F, 1},
	{0x0531, 0x0556, 1}, {0x0559, 0x058A, 1}, {0x05D0, 0x05EA, 1},
	{0x0606, 0x060F, 1}, {0x061D, 0x064A, 1}, {0x0660, 0x066F, 1}, {0x0671, 0x06D5, 1}, {0x06EE, 0x070D, 1},
	{0x0E01, 0x0E30, 1}, {0x0E32, 0x0E32, 1}, {0x0E3F, 0x0E46, 1},
	{0x10D0, 0x10FF, 1}, {0x1E00, 0x1F15, 1},
	{0x2010, 0x2027, 1}, {0x202F, 0x203B, 1}, {0x20A0, 0x20C0, 1},
	{0x2190, 0x2193, 1}, {0x219A, 0x21A8, 1}, {0x21AB, 0x2319, 1},
	{0x2500, 0x25A9, 1}, {0x25AC, 0x25B5, 1}, {0x25B7, 0x25BF, 1}, {0x25C1, 0x25FA, 1},
	{0x2713, 0x2713, 1}, {0x2717, 0x271C, 1}, {0x2765, 0x2794, 1}, {0x2800, 0x28FF, 1},
	{0x3000, 0x3029, 2}, {0x3041, 0x3096, 2}, {0x309B, 0x30FF, 2},
}

func init() {
	for _, s := range standaloneRanges {
		for r := s.lo; r <= s.hi; r++ {
			standaloneTable[r] = s.width
		}
	}
}

func fastStandaloneWidth(r rune) int {
	if r >= 0 && r < standaloneTableLen {
		return int(standaloneTable[r])
	}
	switch {
	case r >= 0x3400 && r <= 0x9FFF:
		return 2
	case r >= 0xAC00 && r <= 0xD7A3:
		return 2
	case r >= 0xE000 && r <= 0xF8FF:
		return 1
	case r >= 0xFF01 && r <= 0xFF60:
		return 2
	case r >= 0xFF61 && r <= 0xFF9D:
		return 1
	}
	return 0
}

func cannotExtendPrevious(r rune) bool {
	if fastStandaloneWidth(r) > 0 {
		return true
	}
	if r >= 0x2600 && r <= 0x27BF {
		return true
	}
	if r >= 0x1F300 && r <= 0x1FAFF && (r < 0x1F3FB || r > 0x1F3FF) {
		return true
	}
	return false
}

//go:noinline
func fastEmojiWidth(r rune) int {
	if (r >= 0x1F337 && r <= 0x1F37C) || (r >= 0x1F37E && r <= 0x1F393) ||
		(r >= 0x1F3A0 && r <= 0x1F3CA) || (r >= 0x1F400 && r <= 0x1F43E) ||
		(r >= 0x1F442 && r <= 0x1F4FC) || (r >= 0x1F4FF && r <= 0x1F53D) ||
		(r >= 0x1F600 && r <= 0x1F64F) || (r >= 0x1F680 && r <= 0x1F6C5) ||
		(r >= 0x1F910 && r <= 0x1F93A) || (r >= 0x1F93C && r <= 0x1F945) ||
		(r >= 0x1F947 && r <= 0x1F9FF) {
		return 2
	}
	return 0
}

func fastWidthAfterNoJoin(r rune) int {
	if w := fastStandaloneWidth(r); w > 0 {
		return w
	}
	if r >= 0x1F337 {
		return fastEmojiWidth(r)
	}
	return 0
}

//go:noinline
func decodeFastUTF8(p []byte) (rune, int) {
	if len(p) == 0 {
		return utf8.RuneError, 0
	}
	b0 := p[0]
	if b0 < 0xe0 {
		if b0 < 0xc2 || len(p) < 2 || p[1]&0xc0 != 0x80 {
			return utf8.RuneError, 0
		}
		return rune(b0&0x1f)<<6 | rune(p[1]&0x3f), 2
	}
	if b0 < 0xf0 {
		if len(p) < 3 || p[1]&0xc0 != 0x80 || p[2]&0xc0 != 0x80 {
			return utf8.RuneError, 0
		}
		r := rune(b0&0x0f)<<12 | rune(p[1]&0x3f)<<6 | rune(p[2]&0x3f)
		if r < 0x800 || (r >= 0xd800 && r <= 0xdfff) {
			return utf8.RuneError, 0
		}
		return r, 3
	}
	if b0 > 0xf4 || len(p) < 4 || p[1]&0xc0 != 0x80 || p[2]&0xc0 != 0x80 || p[3]&0xc0 != 0x80 {
		return utf8.RuneError, 0
	}
	r := rune(b0&0x07)<<18 | rune(p[1]&0x3f)<<12 | rune(p[2]&0x3f)<<6 | rune(p[3]&0x3f)
	if r < 0x10000 || r > 0x10ffff {
		return utf8.RuneError, 0
	}
	return r, 4
}

//go:noinline
func (e *Emulator) flushPrintSpan(y, lo, hi int) {
	if y < 0 {
		return
	}
	g := e.scr.buf
	g.rows[y].touch(lo, hi)
	g.raiseExt(y, hi)
	g.dropTail(y)
	if g.prot != nil {
		g.clearProtected(y, lo, hi)
	}
	e.markPrinted(lo, y, hi-lo)
}

func (e *Emulator) printUTF8Run(p []byte) int {
	if e.insertMode() || e.gsingle != 0 || e.cb.CursorPosition != nil {
		return 0
	}
	if e.openGrapheme.active && !e.openGrapheme.noJoin {
		return 0
	}
	g := e.scr.buf
	if g.width < 2 {
		return 0
	}
	r, sz := decodeFastUTF8(p)
	if sz == 0 {
		return 0
	}
	w := fastWidthAfterNoJoin(r)
	if w == 0 {
		return 0
	}
	awm := e.autoWrapMode()
	x, y := e.scr.cur.X, e.scr.cur.Y
	left, right := e.wrapMargins(x)
	if right-left < 2 || x < 0 || y < 0 || y >= len(g.rows) {
		return 0
	}
	styleID, ok := e.scr.curPenID()
	if !ok {
		return 0
	}
	styleTabGen := g.tabGen
	asciiOK := e.charsets[e.gl] == nil
	off := 0
	var lastR rune
	var lastW, lastX, lastY int
	spanY := -1
	spanLo, spanHi := 0, 0
	gr := &g.rows[y]
	if !gr.live {
		g.makeLive(y)
	}
	row := gr.cells
	oldWideHi := int(gr.wideHi)
	for {
		nextOff := off + sz
		var nr rune
		var nsz, nw int
		if nextOff < len(p) {
			nb := p[nextOff]
			if nb >= ansi.SP && nb < ansi.DEL && asciiOK {
				nr, nsz, nw = rune(nb), 1, 1
			} else if nb >= utf8.RuneSelf {
				nr, nsz = decodeFastUTF8(p[nextOff:])
				nw = fastWidthAfterNoJoin(nr)
				if nsz == 0 || (nw == 0 && !cannotExtendPrevious(nr)) {
					break
				}
			}
		}
		needWrap := false
		if w == 2 && x+2 > right {
			if !awm || right < g.width {
				break
			}
			if spanY >= 0 {
				e.flushPrintSpan(spanY, spanLo, spanHi)
				spanY = -1
			}
			e.scr.cur.X, e.scr.cur.Y = x, y
			if !e.atPhantom {
				e.scr.SetCell(x, y, nil)
				e.noteSoftWrap(left, right)
				if g.SoftWrapped(y) {
					g.setPadded(y)
				}
			} else {
				e.noteSoftWrap(left, right)
			}
			needWrap = true
		} else if e.atPhantom && awm {
			if spanY >= 0 {
				e.flushPrintSpan(spanY, spanLo, spanHi)
				spanY = -1
			}
			e.scr.cur.X, e.scr.cur.Y = x, y
			e.noteSoftWrap(left, right)
			needWrap = true
		}
		if needWrap {
			e.index()
			y = e.scr.cur.Y
			x = left
			right = min(right, e.scr.scroll.Max.X)
			if y == len(g.rows)-1 && x == 0 && g.ext[y] == 0 && len(p)-off >= len(g.rows)*g.width {
				e.scr.cur.X = 0
				if k, _ := e.streamSimpleLines(p[off:]); k > 0 {
					return off + k
				}
			}
			if x < 0 || x+w > g.width || y < 0 || y >= len(g.rows) {
				break
			}
			if styleTabGen != g.tabGen {
				styleID, ok = e.scr.curPenID()
				if !ok {
					break
				}
				styleTabGen = g.tabGen
			}
			gr = &g.rows[y]
			if !gr.live {
				g.makeLive(y)
			}
			row = gr.cells
			oldWideHi = int(gr.wideHi)
		} else if x+w > g.width {
			break
		}
		if x >= oldWideHi && !e.atPhantom && x+w <= right && asciiOK {
			startX := x
			hitEnd := false
			stopRun := false
			wideStart := -1
			wideEnd := 0
			for {
				row[x] = cell{r: uint32(r) ^ runeBias, style: styleID, w: uint8(w) ^ 1}
				if w == 2 {
					row[x+1] = zeroWidthCell
					if wideStart < 0 {
						wideStart = x
					}
					wideEnd = x + 2
				}
				lastR, lastW, lastX = r, w, x
				x += w
				off = nextOff
				if x >= right {
					hitEnd = true
					break
				}
				if nw == 0 {
					stopRun = true
					break
				}
				if nw == 2 && x+2 > right {
					r, sz, w = nr, nsz, nw
					break
				}
				r, sz, w = nr, nsz, nw
				nextOff = off + sz
				nr, nsz, nw = 0, 0, 0
				if nextOff < len(p) {
					nb := p[nextOff]
					if nb >= ansi.SP && nb < ansi.DEL {
						nr, nsz, nw = rune(nb), 1, 1
					} else if nb >= utf8.RuneSelf {
						if nb >= 0xc2 && nb < 0xe0 && nextOff+1 < len(p) {
							b1 := p[nextOff+1]
							if b1&0xc0 == 0x80 {
								r2 := rune(nb&0x1f)<<6 | rune(b1&0x3f)
								if w2 := int(standaloneTable[r2]); w2 > 0 {
									nr, nsz, nw = r2, 2, w2
								}
							}
						} else if nb >= 0xe0 && nb < 0xf0 && nextOff+2 < len(p) {
							b1, b2 := p[nextOff+1], p[nextOff+2]
							if ((b1 ^ 0x80) | (b2 ^ 0x80)) < 0x40 {
								r3 := rune(nb&0x0f)<<12 | rune(b1&0x3f)<<6 | rune(b2&0x3f)
								if r3 >= 0x800 {
									if r3 < standaloneTableLen {
										if w3 := int(standaloneTable[r3]); w3 > 0 {
											nr, nsz, nw = r3, 3, w3
										}
									} else if (r3 >= 0x3400 && r3 <= 0x9fff) || (r3 >= 0xac00 && r3 <= 0xd7a3) {
										nr, nsz, nw = r3, 3, 2
									}
								}
							}
						}
						if nsz == 0 {
							nr, nsz = decodeFastUTF8(p[nextOff:])
							nw = fastWidthAfterNoJoin(nr)
							if nsz == 0 || (nw == 0 && !cannotExtendPrevious(nr)) {
								stopRun = true
								break
							}
						}
					}
				}
			}
			lastY = y
			if wideStart >= 0 {
				gr.noteWide(wideStart, wideEnd-wideStart)
				oldWideHi = int(gr.wideHi)
			}
			endX := lastX + lastW
			if spanY == y && startX == spanHi {
				spanHi = endX
			} else {
				if spanY >= 0 {
					e.flushPrintSpan(spanY, spanLo, spanHi)
				}
				spanY, spanLo, spanHi = y, startX, endX
			}
			if hitEnd {
				e.parkedX, e.parkedY = lastX, y
				e.atPhantom = awm
				x = right - 1
				if nw == 0 {
					break
				}
				r, sz, w = nr, nsz, nw
			} else {
				e.parkedX = -1
				e.atPhantom = false
				if stopRun {
					break
				}
			}
			continue
		}
		if w == 1 && sz == 3 && !e.atPhantom && x+1 < right && p[off] == 0xe2 {
			b0, b1, b2 := p[off], p[off+1], p[off+2]
			if (b1 == 0x94 || b1 == 0x95 || (b1 == 0x96 && b2 <= 0x9f)) && b2 >= 0x80 && b2 < 0xc0 {
				if nextOff+3 <= len(p) && p[nextOff] == b0 && p[nextOff+1] == b1 && p[nextOff+2] == b2 {
					limitX := right - 1
					if gr.wideLo < gr.wideHi && int32(x) < gr.wideHi {
						if int32(x) >= gr.wideLo {
							limitX = x
						} else if int(gr.wideLo) < limitX {
							limitX = int(gr.wideLo)
						}
					}
					if x < limitX {
						cc := cell{r: uint32(r) ^ runeBias, style: styleID}
						startX := x
						for {
							row[x] = cc
							lastR, lastW, lastX, lastY = r, 1, x, y
							x++
							off = nextOff
							nextOff = off + 3
							if x >= limitX || nextOff+3 > len(p) || p[nextOff] != b0 || p[nextOff+1] != b1 || p[nextOff+2] != b2 {
								break
							}
						}
						if spanY == y && startX == spanHi {
							spanHi = x
						} else {
							if spanY >= 0 {
								e.flushPrintSpan(spanY, spanLo, spanHi)
							}
							spanY, spanLo, spanHi = y, startX, x
						}
						e.parkedX = -1
						e.atPhantom = false
						if off >= len(p) || p[off] < utf8.RuneSelf {
							break
						}
						nr, nsz = decodeFastUTF8(p[off:])
						if nsz == 0 {
							break
						}
						nw = fastStandaloneWidth(nr)
						if nw == 0 {
							break
						}
						r, sz, w = nr, nsz, nw
						continue
					}
				}
			}
		}
		cc := cell{r: uint32(r) ^ runeBias, style: styleID, w: uint8(w) ^ 1}
		if x < oldWideHi && !(w == 2 && row[x].w == 3 && row[x+1] == zeroWidthCell) && gr.overlapsWide(x, x+w) && (row[x].w != 0 || (w == 2 && row[x+1].w != 0)) {
			if spanY >= 0 {
				e.flushPrintSpan(spanY, spanLo, spanHi)
				spanY = -1
			}
			e.scr.cur.X, e.scr.cur.Y = x, y
			e.scr.setRuneCell(x, y, cc, w)
			e.markPrinted(x, y, w)
			oldWideHi = int(gr.wideHi)
		} else {
			row[x] = cc
			if w == 2 {
				row[x+1] = zeroWidthCell
				gr.noteWide(x, 2)
				oldWideHi = int(gr.wideHi)
			}
			if spanY == y && x == spanHi {
				spanHi = x + w
			} else {
				if spanY >= 0 {
					e.flushPrintSpan(spanY, spanLo, spanHi)
				}
				spanY, spanLo, spanHi = y, x, x+w
			}
		}
		lastR, lastW, lastX, lastY = r, w, x, y
		if x+w >= right {
			e.parkedX, e.parkedY = x, y
			e.atPhantom = awm
			x = right - 1
		} else {
			e.parkedX = -1
			e.atPhantom = false
			x += w
		}
		off = nextOff
		if nw == 0 {
			break
		}
		r, sz, w = nr, nsz, nw
	}
	if spanY >= 0 {
		e.flushPrintSpan(spanY, spanLo, spanHi)
	}
	if off == 0 {
		return 0
	}
	e.scr.cur.X, e.scr.cur.Y = x, y
	e.scr.wideCol = false
	e.lastRune = lastR
	e.lastCluster = ""
	e.lastClusterWidth = lastW
	e.lastCellX, e.lastCellY = lastX, lastY
	e.lastCellLeft, e.lastCellRight = left, right
	e.openGrapheme.armRune(lastX, lastY, lastW, left, right, lastR, true)
	return off
}

func (e *Emulator) handlePrint(r rune) {
	if r >= ansi.SP && r < ansi.DEL {
		if len(e.grapheme) > 0 {
			e.flushGrapheme()
		}
		shifted := e.gsingle > 1 && e.gsingle < 4 && e.charsets[e.gsingle] != nil
		e.handleGrapheme(asciiStr[r], 1)

		if e.charsets[e.gl] == nil && !shifted {
			e.openGrapheme.arm(e.lastCellX, e.lastCellY, 1, e.lastCellLeft, e.lastCellRight, byte(r), "")
		} else {
			e.openGrapheme.disarm()
		}
	} else {
		if !e.refMode && e.openGrapheme.active && e.openGrapheme.noJoin && cannotExtendPrevious(r) {
			e.openGrapheme.disarm()
		}
		if e.openGrapheme.active && len(e.grapheme) == 0 {
			e.grapheme = append(e.grapheme[:0], e.openGrapheme.baseCluster()...)
		}
		e.grapheme = utf8.AppendRune(e.grapheme, r)
		if e.openGrapheme.active {
			e.extendOpenGrapheme(r)
		}
	}
}

func (e *Emulator) flushGrapheme() {
	if e.openGrapheme.active {
		e.openGrapheme.disarm()
		e.grapheme = e.grapheme[:0]
		return
	}
	if len(e.grapheme) == 0 {
		return
	}
	e.renderGraphemeBuffer()
	e.grapheme = e.grapheme[:0]
}

func (e *Emulator) startsCluster(p []byte) bool {
	r, size := decodeFastUTF8(p)
	if size == 0 || fastWidthAfterNoJoin(r) == 0 {
		return false
	}
	last, _ := utf8.DecodeLastRune(e.grapheme)
	return fastWidthAfterNoJoin(last) > 0
}

func (e *Emulator) renderGraphemeBuffer() {
	buf := e.grapheme
	var run clusterRun
	for len(buf) > 0 {
		cluster, width := firstPrintCluster(buf)
		e.handleGrapheme(run.str(e, buf, len(cluster)), width)
		buf = buf[len(cluster):]
	}
}

var variationSelector16 = utf8.AppendRune(nil, 0xfe0f)

func firstPrintCluster(buf []byte) ([]byte, int) {
	cluster, width := ansi.FirstGraphemeCluster(buf, ansi.GraphemeWidth)
	if width != 0 && (width != 2 || len(cluster) <= 4 || !bytes.Contains(cluster, variationSelector16)) {
		return cluster, width
	}
	_, n := utf8.DecodeRune(cluster)
	if n == len(cluster) || width != 0 && !bytes.HasPrefix(cluster[n:], variationSelector16) {
		return cluster, width
	}
	if _, w := ansi.FirstGraphemeCluster(cluster[:n], ansi.GraphemeWidth); w == 0 {
		return cluster[:n], 0
	}
	return cluster, width
}

const clusterTableLen = 1024

const maxInternBytes = 32

const maxRunMisses = 4

type clusterRun struct {
	misses  int
	rest    string
	restLen int
}

func (run *clusterRun) str(e *Emulator, buf []byte, n int) string {
	b := buf[:n]
	if r, size := utf8.DecodeRune(b); size == n {
		if r < utf8.RuneSelf {
			return asciiStr[r]
		}
		if r >= symbolFirst && r < symbolEnd {
			i := int(r-symbolFirst) * 3
			return symbolStr[i : i+3]
		}
	}
	if run.rest != "" {
		off := run.restLen - len(buf)
		return run.rest[off : off+n]
	}
	if n > maxInternBytes {
		return string(b)
	}
	if e.clusters == nil {
		e.clusters = new([clusterTableLen]string)
	}
	slot := &e.clusters[clusterHash(b)&(clusterTableLen-1)]
	if *slot == string(b) {
		return *slot
	}
	if run.misses >= maxRunMisses {
		run.rest = string(buf)
		run.restLen = len(buf)
		return run.rest[:n]
	}
	run.misses++
	*slot = string(b)
	return *slot
}

func clusterHash(b []byte) uint32 {
	h := uint32(2166136261)
	for _, c := range b {
		h ^= uint32(c)
		h *= 16777619
	}
	return h
}

func (e *Emulator) flushGraphemeAtWriteEnd() {
	if len(e.grapheme) == 0 || e.openGrapheme.active {
		return
	}

	buf := e.grapheme
	var run clusterRun
	var open string
	for len(buf) > 0 {
		raw, width := firstPrintCluster(buf)
		cluster := run.str(e, buf, len(raw))
		res := e.handleGrapheme(cluster, width)
		buf = buf[len(raw):]
		if len(buf) > 0 {
			continue
		}
		switch res {
		case printedCell:
			open = cluster
			e.openGrapheme.arm(e.lastCellX, e.lastCellY, width, e.lastCellLeft, e.lastCellRight, 0, cluster)
		case printDeferred:
			if len(cluster) <= maxClusterBytes {
				open = cluster
			}
		case printConsumed:
		}
	}
	e.grapheme = append(e.grapheme[:0], open...)
}

func (e *Emulator) extendOpenGrapheme(r rune) {
	width := e.openGrapheme.width
	fastComb := !e.refMode && r >= 0x0300 && r <= 0x036F && width > 0 && len(e.grapheme) <= maxClusterBytes &&
		(e.openGrapheme.baseRune != 0 || !IsKittyPlaceholder(e.openGrapheme.base))
	if !fastComb {
		first, w := ansi.FirstGraphemeCluster(e.grapheme, ansi.GraphemeWidth)
		if len(first) != len(e.grapheme) {
			e.openGrapheme.disarm()
			e.grapheme = append(e.grapheme[:0], e.grapheme[len(first):]...)
			return
		}
		width = w
		if len(e.grapheme) > maxClusterBytes {
			_, n := utf8.DecodeLastRune(e.grapheme)
			e.grapheme = e.grapheme[:len(e.grapheme)-n]
			return
		}
	}
	var run clusterRun
	cluster := run.str(e, e.grapheme, len(e.grapheme))
	placeholder := !fastComb && IsKittyPlaceholder(cluster)
	droppedPlaceholder := placeholder && e.kittyPlaceholderMode == KittyPlaceholdersDrop
	if droppedPlaceholder {
		width = 1
	}

	ox, oy := e.openGrapheme.x, e.openGrapheme.y
	left, right := e.openGrapheme.left, e.openGrapheme.right
	if width > right-ox {
		drawn := e.openGrapheme.baseCluster()
		e.openGrapheme.disarm()
		if e.autoWrapMode() {
			e.scr.SetCell(ox, oy, nil)
			e.scr.setCursor(ox, oy, false)
			e.atPhantom = false
			if e.handleGraphemeWithin(cluster, width, left, right) == printedCell {
				e.openGrapheme.arm(e.lastCellX, e.lastCellY, width, e.lastCellLeft, e.lastCellRight, 0, cluster)
			}
			return
		}
		e.grapheme = append(e.grapheme[:0], cluster[len(drawn):]...)
		return
	}

	cell := uv.Cell{
		Content: cluster,
		Width:   width,
		Style:   e.scr.cursorPen(),
		Link:    e.scr.cursorLink(),
	}
	if placeholder {
		e.scr.cur.placeholderColors(&cell.Style)
	}
	if droppedPlaceholder {
		e.placeDroppedPlaceholder(cluster, &cell.Style, e.openGrapheme.x, e.openGrapheme.y)
		cell.Content = " "
	} else if placeholder {
		var left *uv.Cell
		var leftCell uv.Cell
		if e.openGrapheme.x > 0 && e.scr.buf.cellInto(e.openGrapheme.x-1, e.openGrapheme.y, &leftCell) {
			left = &leftCell
		}
		rewriteKittyPlaceholder(&cell, left, e.kittyImageIDTranslator, &e.kittyPlaceholderMemo, e.openGrapheme.x, e.openGrapheme.y)
	}
	e.openGrapheme.baseRune = 0
	e.openGrapheme.noJoin = false
	e.openGrapheme.base = cluster
	e.lastRune = 0
	e.lastCluster, e.lastClusterWidth = cluster, width
	e.placeGrapheme(ox, oy, right, e.openGrapheme.width, &cell)
	e.openGrapheme.width = width
}

type printOutcome uint8

const (
	printedCell printOutcome = iota
	printConsumed
	printDeferred
)

func (e *Emulator) attachZeroWidth(content string) printOutcome {
	x, y := e.scr.CursorPosition()
	tx := x - 1
	if x == e.parkedX && y == e.parkedY {
		tx = x
	}
	if tx < 0 {
		return printDeferred
	}
	var cell uv.Cell
	has := e.scr.buf.cellInto(tx, y, &cell)
	if (!has || cell.Content == "") && tx > 0 {
		var lead uv.Cell
		if e.scr.buf.cellInto(tx-1, y, &lead) && lead.Width == 2 {
			tx, cell, has = tx-1, lead, true
		}
	}
	if !has || cell.Content == "" {
		return printDeferred
	}

	changed := false
	for _, r := range content {
		rs := string(r)
		if len(cell.Content)+len(rs) > maxClusterBytes {
			continue
		}
		if _, rw := ansi.FirstGraphemeCluster(rs, ansi.GraphemeWidth); rw != 0 {
			continue
		}
		joined := cell.Content + rs
		cl, cw := ansi.FirstGraphemeCluster(joined, ansi.GraphemeWidth)
		if len(cl) != len(joined) || cw != cell.Width {
			continue
		}
		cell.Content = joined
		changed = true
	}
	if changed {
		was := e.scr.buf.Protected(tx, y)
		e.scr.SetCell(tx, y, &cell)
		if was {
			e.scr.buf.setProtected(tx, y, max(cell.Width, 1), true)
		}
	}
	return printConsumed
}

func (e *Emulator) printASCIIRun(run []byte) {
	for len(run) > 0 {
		if e.insertMode() || e.gsingle != 0 || e.charsets[e.gl] != nil || e.cb.CursorPosition != nil {
			e.handlePrint(rune(run[0]))
			run = run[1:]
			continue
		}

		x, y := e.scr.CursorPosition()
		left, right := e.wrapMargins(x)
		awm := e.autoWrapMode()
		if e.atPhantom && awm {
			e.noteSoftWrap(left, right)
			e.index()
			_, y = e.scr.CursorPosition()
			x = left
			right = min(right, e.scr.ScrollRegion().Max.X)
			e.scr.cur.X = x
			if y == len(e.scr.buf.rows)-1 && x == 0 && e.scr.buf.ext[y] == 0 && len(run) >= len(e.scr.buf.rows)*right {
				if k := e.streamLongASCII(run); k > 0 {
					run = run[k:]
					continue
				}
				if k, _ := e.streamSimpleLines(run); k > 0 {
					run = run[k:]
					continue
				}
			}
		}
		n := min(len(run), right-x)
		if n <= 0 {
			e.handlePrint(rune(run[0]))
			run = run[1:]
			continue
		}

		id, ok := e.scr.curPenID()
		if ok && e.scr.buf.printASCIIID(x, y, run[:n], id) {
			e.scr.wideCol = false
		} else {
			cell := uv.Cell{
				Width: 1,
				Style: e.scr.cursorPen(),
				Link:  e.scr.cursorLink(),
			}
			for k := range n {
				cell.Content = asciiStr[run[k]]
				e.scr.SetCell(x+k, y, &cell)
			}
		}
		e.markPrinted(x, y, n)

		last := run[n-1]
		e.lastRune = 0
		e.lastCluster, e.lastClusterWidth = asciiStr[last], 1
		e.lastCellX, e.lastCellY = x+n-1, y
		e.lastCellLeft, e.lastCellRight = left, right
		nx := x + n
		if nx >= right {
			e.parkedX, e.parkedY = x+n-1, y
			e.atPhantom = awm
			nx = right - 1
		} else {
			e.parkedX = -1
			e.atPhantom = false
		}
		e.scr.cur.X = nx
		e.openGrapheme.arm(x+n-1, y, 1, left, right, last, "")
		run = run[n:]
	}
}

func (e *Emulator) handleGrapheme(content string, width int) printOutcome {
	if width == 0 {
		return e.attachZeroWidth(content)
	}

	x, _ := e.scr.CursorPosition()
	left, right := e.wrapMargins(x)
	return e.handleGraphemeWithin(content, width, left, right)
}

func (e *Emulator) wrapMargins(x int) (left, right int) {
	right = e.scr.Width()
	if r := e.scr.ScrollRegion(); r.Min.X != 0 || r.Max.X != right {
		left = r.Min.X
		if x < r.Max.X {
			right = r.Max.X
		}
	}
	return left, right
}

func (e *Emulator) handleGraphemeWithin(content string, width, left, right int) printOutcome {
	if len(content) > maxClusterBytes {
		n := maxClusterBytes
		for n > 0 && content[n]&0xC0 == 0x80 {
			n--
		}
		content = content[:n]
		if cl, w := ansi.FirstGraphemeCluster(content, ansi.GraphemeWidth); len(cl) == len(content) {
			width = w
		}
	}

	awm := e.autoWrapMode()
	cell := uv.Cell{
		Content: content,
		Width:   width,
		Style:   e.scr.cursorPen(),
		Link:    e.scr.cursorLink(),
	}
	placeholder := IsKittyPlaceholder(content)
	if placeholder {
		e.scr.cur.placeholderColors(&cell.Style)
	}
	droppedPlaceholder := placeholder && e.kittyPlaceholderMode == KittyPlaceholdersDrop
	if droppedPlaceholder {
		cell.Content, cell.Width = " ", 1
	} else if placeholder {
		var left *uv.Cell
		var leftCell uv.Cell
		px, py := e.scr.CursorPosition()
		if px > 0 && e.scr.buf.cellInto(px-1, py, &leftCell) {
			left = &leftCell
		}
		rewriteKittyPlaceholder(&cell, left, e.kittyImageIDTranslator, &e.kittyPlaceholderMemo, px, py)
	}

	x, y := e.scr.CursorPosition()

	if e.atPhantom && awm {
		e.noteSoftWrap(left, right)
		e.index()
		_, y = e.scr.CursorPosition()
		x = left
		right = min(right, e.scr.ScrollRegion().Max.X)
	}
	if droppedPlaceholder {
		e.placeDroppedPlaceholder(content, &cell.Style, x, y)
	}

	single := e.gsingle
	e.gsingle = 0
	if len(content) == 1 { //nolint:nestif
		var charset CharSet
		c := content[0]
		if single > 1 && single < 4 {
			charset = e.charsets[single]
		} else if c < 128 {
			charset = e.charsets[e.gl]
		} else {
			charset = e.charsets[e.gr]
		}

		if charset != nil {
			if r, ok := charset[c]; ok {
				cell.Content = r
				cell.Width = 1
			}
		}
	}

	if cell.Width > 1 && x+cell.Width > right {
		if !awm {
			_, sz := utf8.DecodeRuneInString(content)
			base, tail := content[:sz], content[sz:]
			_, bw := ansi.FirstGraphemeCluster(base, ansi.GraphemeWidth)
			if bw > 0 && x+bw <= right {
				e.handleGraphemeWithin(base, bw, left, right)
			} else {
				e.scr.setCursor(x, y, false)
			}
			if tail != "" {
				e.attachZeroWidth(tail)
			}
			return printConsumed
		}
		if right < e.Width() {
			e.scr.SetCell(x, y, &uv.Cell{Content: " ", Width: 1, Style: cell.Style})
		} else {
			e.scr.SetCell(x, y, nil)
		}
		e.noteSoftWrap(left, right)
		if e.scr.buf.SoftWrapped(y) {
			e.scr.buf.setPadded(y)
		}
		e.index()
		_, y = e.scr.CursorPosition()
		x = left
		right = min(right, e.scr.ScrollRegion().Max.X)
	}

	e.lastRune = 0
	e.lastCluster, e.lastClusterWidth = content, width

	e.lastCellX, e.lastCellY = x, y
	e.lastCellLeft, e.lastCellRight = left, right
	e.placeGrapheme(x, y, right, 0, &cell)
	return printedCell
}

func (e *Emulator) placeGrapheme(x, y, right, previousWidth int, cell *uv.Cell) {
	if cell.Width > previousWidth && e.insertMode() {
		e.scr.insertCellAt(x, y, cell.Width-previousWidth)
	}
	e.scr.SetCell(x, y, cell)
	e.markPrinted(x, y, cell.Width)
	if cell.Width == previousWidth {
		return
	}

	if x+cell.Width >= right {
		e.parkedX, e.parkedY = x, y
		e.atPhantom = e.autoWrapMode()
		x = right - 1
	} else {
		e.parkedX = -1
		e.atPhantom = false
		x += cell.Width
	}
	e.scr.setCursor(x, y, false)
}
