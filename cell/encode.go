package cell

import (
	"bytes"
	"hash/maphash"
	"math/bits"
	"strconv"
	"unsafe"
)

// Caps are the terminal features an Encoder may use.
type Caps uint16

const (
	// CapECH allows ECH (CSI n X) to erase runs of blanks.
	CapECH Caps = 1 << iota
	// CapREP allows REP (CSI n b) to repeat a character.
	CapREP
	// CapScroll allows scroll regions (DECSTBM) with SU and SD.
	CapScroll
	// CapSync wraps each frame in synchronized output (mode 2026).
	CapSync
	// CapHyperlinks writes OSC 8 hyperlinks. Without it links are dropped.
	CapHyperlinks
	// CapUnderlineStyles writes curly, dotted, dashed and double underlines
	// and underline colours. Without it every underline is single.
	CapUnderlineStyles
	// CapBCE says erases fill with the current background colour.
	CapBCE
	// CapBackspace allows backspace to move the cursor left. Leave it out
	// when the output passes through something that may not move the cursor
	// for it.
	CapBackspace
)

// DefaultCaps is what xterm-compatible terminals from the last years have.
const DefaultCaps = CapECH | CapREP | CapScroll | CapSync | CapHyperlinks | CapUnderlineStyles | CapBCE | CapBackspace

// Cursor is where the terminal cursor goes after a frame.
type Cursor struct {
	X, Y    int
	Visible bool
}

// Encoder turns buffers into terminal output. It keeps a copy of what the
// terminal shows and writes only the difference. An Encoder is for one
// terminal and is not safe for concurrent use.
type Encoder struct {
	Caps Caps
	// CallerCursor leaves showing and hiding the cursor to the caller: the
	// encoder never writes DECTCEM and only moves the cursor to a visible
	// Cursor after a frame.
	CallerCursor bool
	// Inline draws the buffer in place, with its top left where the cursor
	// was at the first frame, as a prompt under a shell line does. The
	// encoder then moves only relative to that origin, a full frame writes
	// its rows instead of clearing the screen, and scroll regions are off.
	// The rows must exist on the screen before the first frame.
	Inline bool

	front *Buffer
	tab   *Table
	gen   uint32
	full  bool

	pen     uint16
	penLink uint32
	penOK   bool
	cx, cy  int
	shown   int8

	check  []uint64
	params []byte
	alt    []byte

	seed    maphash.Seed
	oldHash []uint64
	newHash []uint64
	oldnum  []int
	hashtab []hashEntry

	penMemo [256]penEntry
	penBuf  []byte
	penCaps Caps
}

type penEntry struct {
	key uint32
	off uint32
	n   uint16
	ok  bool
}

// NewEncoder returns an encoder for a terminal with caps. Its first frame
// clears the screen and draws everything.
func NewEncoder(caps Caps) *Encoder {
	return &Encoder{Caps: caps, cx: -1, cy: -1, shown: -1, seed: maphash.MakeSeed()}
}

// Invalidate makes the next frame clear the screen and draw everything, for
// example after the terminal was resized or written to by someone else.
func (e *Encoder) Invalidate() {
	e.full = true
	e.penOK = false
	e.cx, e.cy = -1, -1
	e.shown = -1
}

// Front returns the encoder's copy of the screen. Do not change it.
func (e *Encoder) Front() *Buffer { return e.front }

// Encode appends to dst the bytes that change the screen into next and put
// the cursor at cur, and returns the extended slice. It reads the dirty rows
// of next and clears them. When nothing changed it appends nothing.
func (e *Encoder) Encode(dst []byte, next *Buffer, cur Cursor) []byte {
	full := e.full || e.front == nil || e.front.W != next.W || e.front.H != next.H ||
		e.tab != next.Tab || e.gen != next.Tab.gen
	if !full && next.DirtyRows() == 0 && e.cursorDone(cur) {
		return dst
	}
	start := len(dst)
	sync := e.Caps&CapSync != 0
	if sync {
		dst = append(dst, "\x1b[?2026h"...)
	}
	body := len(dst)
	shown, hid := e.shown, false
	if !sync && e.shown != 0 && !e.CallerCursor {
		dst = append(dst, "\x1b[?25l"...)
		e.shown, hid = 0, true
	}
	mark := len(dst)
	scrolled := false
	e.newHash = e.newHash[:0]
	if full {
		e.full = false
		if e.tab != next.Tab || e.gen != next.Tab.gen || e.penCaps != e.Caps {
			clear(e.penMemo[:])
			e.penBuf = e.penBuf[:0]
			e.penCaps = e.Caps
		}
		e.tab, e.gen = next.Tab, next.Tab.gen
		if e.front == nil || e.front.W != next.W || e.front.H != next.H {
			e.front = NewBuffer(next.W, next.H, next.Tab)
		} else {
			e.front.Tab = next.Tab
			e.front.Fill(Rect{0, 0, next.W, next.H}, Blank)
		}
		e.penOK = false
		dst = e.setPen(dst, 0)
		if e.Inline {
			if e.cy < 0 {
				e.cx, e.cy = 0, 0
			}
			dst = e.move(dst, 0, 0)
			for y := range next.H {
				dst = e.move(dst, 0, y)
				dst = append(dst, "\x1b[K"...)
			}
		} else {
			dst = append(dst, "\x1b[H\x1b[2J"...)
			e.cx, e.cy = 0, 0
		}
		e.oldHash = e.oldHash[:0]
		e.check = append(e.check[:0], next.Dirty...)
		for i := range e.check {
			e.check[i] = ^uint64(0)
		}
	} else {
		e.check = append(e.check[:0], next.Dirty...)
		if e.Caps&CapScroll != 0 && !e.Inline && next.DirtyRows()*4 >= next.H && next.H > 2 {
			dst = e.scrollOptimize(dst, next)
			scrolled = true
		}
	}
	for wi, w := range e.check {
		for w != 0 {
			b := w & -w
			y := wi*64 + bitIndex(b)
			w ^= b
			if y >= next.H {
				break
			}
			dst = e.line(dst, next, y)
		}
	}
	next.ClearDirty()
	if len(e.newHash) == next.H && scrolled {
		e.oldHash, e.newHash = e.newHash, e.oldHash[:0]
	} else if len(dst) > mark {
		e.oldHash = e.oldHash[:0]
	}
	if hid && len(dst) == mark {
		dst = dst[:body]
		e.shown = shown
	}
	dst = e.placeCursor(dst, cur)
	if len(dst) == body {
		return dst[:start]
	}
	if sync {
		dst = append(dst, "\x1b[?2026l"...)
	}
	return dst
}

func bitIndex(b uint64) int { return bits.TrailingZeros64(b) }

func (e *Encoder) cursorDone(cur Cursor) bool {
	if e.CallerCursor {
		return !cur.Visible || e.cx == cur.X && e.cy == cur.Y
	}
	if cur.Visible {
		return e.shown == 1 && e.cx == cur.X && e.cy == cur.Y
	}
	return e.shown == 0
}

func (e *Encoder) placeCursor(dst []byte, cur Cursor) []byte {
	if e.CallerCursor {
		if cur.Visible && cur.X >= 0 && cur.Y >= 0 && cur.X < e.front.W && cur.Y < e.front.H {
			dst = e.move(dst, cur.X, cur.Y)
		}
		return dst
	}
	if !cur.Visible {
		if e.shown != 0 {
			dst = append(dst, "\x1b[?25l"...)
			e.shown = 0
		}
		return dst
	}
	if cur.X >= 0 && cur.Y >= 0 && cur.X < e.front.W && cur.Y < e.front.H {
		dst = e.move(dst, cur.X, cur.Y)
	}
	if e.shown != 1 {
		dst = append(dst, "\x1b[?25h"...)
		e.shown = 1
	}
	return dst
}

func cells64(row []Cell) []uint64 {
	if len(row) == 0 {
		return nil
	}
	return unsafe.Slice((*uint64)(unsafe.Pointer(&row[0])), len(row))
}

func (e *Encoder) line(dst []byte, next *Buffer, y int) []byte {
	old, nw := e.front.Row(y), next.Row(y)
	if bytes.Equal(rowBytes(old), rowBytes(nw)) {
		return dst
	}
	ow, nwd := cells64(old), cells64(nw)
	w := len(nw)
	x0 := 0
	for x0 < w && ow[x0] == nwd[x0] {
		x0++
	}
	x1 := w - 1
	for x1 > x0 && ow[x1] == nwd[x1] {
		x1--
	}
	for x0 > 0 && (nw[x0].Width == 0 || old[x0].Width == 0) {
		x0--
	}
	for x1+1 < w && (nw[x1+1].Width == 0 || old[x1+1].Width == 0) {
		x1++
	}
	if nw[x1].Width == 2 && x1+1 < w {
		x1++
	}

	end, el := x1, false
	if last := nw[w-1]; last.IsBlank() && e.canErase(last.Style) {
		t := w - 1
		for t > x0 && nwd[t-1] == nwd[w-1] {
			t--
		}
		if t <= x1 && x1-t+1 > 3 {
			end, el = t-1, true
		}
	}

	for x := x0; x <= end; {
		c := nw[x]
		if c.Width == 0 {
			x++
			continue
		}
		if nwd[x] == ow[x] {
			r := 1
			for x+r <= end && nwd[x+r] == ow[x+r] {
				r++
			}
			if e.cx == x && e.cy == y && r <= 4 && e.plainRun(nw[x:x+r]) {
				for _, c := range nw[x : x+r] {
					dst = append(dst, byte(c.Rune))
				}
				e.cx += r
			}
			x += r
			continue
		}
		if x+1 <= end && nwd[x+1] == nwd[x] {
			if e.Caps&CapECH != 0 && c.IsBlank() && e.canErase(c.Style) {
				r := 2
				for x+r <= end && nwd[x+r] == nwd[x] {
					r++
				}
				if r >= 8 {
					dst = e.move(dst, x, y)
					dst = e.setPen(dst, c.Style)
					dst = append(dst, "\x1b["...)
					dst = strconv.AppendInt(dst, int64(r), 10)
					dst = append(dst, 'X')
					x += r
					continue
				}
			}
			if e.Caps&CapREP != 0 && c.Flags == 0 && c.Width == 1 && c.Rune >= 0x20 {
				r := 2
				for x+r <= end && nwd[x+r] == nwd[x] {
					r++
				}
				n := runeLen(c.Rune)
				if (r-1)*n > 4+digits(r-1) {
					dst = e.move(dst, x, y)
					dst = e.setPen(dst, c.Style)
					dst = appendRune(dst, rune(c.Rune))
					dst = append(dst, "\x1b["...)
					dst = strconv.AppendInt(dst, int64(r-1), 10)
					dst = append(dst, 'b')
					e.advance(r, w)
					x += r
					continue
				}
			}
		}
		if c.Flags == 0 && c.Width == 1 && c.Rune >= 0x20 && c.Rune < 0x80 {
			dst = e.move(dst, x, y)
			dst = e.setPen(dst, c.Style)
			st := c.Style
			startX := x
			for x <= end {
				cc := nw[x]
				if cc.Style != st || cc.Flags != 0 || cc.Width != 1 || cc.Rune < 0x20 || cc.Rune >= 0x80 || nwd[x] == ow[x] {
					break
				}
				if x > startX && x+1 <= end && nwd[x+1] == nwd[x] {
					if (e.Caps&CapREP != 0 && x+5 <= end && nwd[x+2] == nwd[x] && nwd[x+3] == nwd[x] && nwd[x+4] == nwd[x] && nwd[x+5] == nwd[x]) ||
						(e.Caps&CapECH != 0 && cc.IsBlank() && e.canErase(st) && x+7 <= end) {
						break
					}
				}
				dst = append(dst, byte(cc.Rune))
				x++
			}
			e.advance(x-startX, w)
			continue
		}
		dst = e.move(dst, x, y)
		dst = e.setPen(dst, c.Style)
		dst = next.appendText(dst, c)
		e.advance(int(c.Width), w)
		if c.Flags&FlagCluster != 0 && c.Width == 2 {
			e.cx = -1
		}
		x += int(c.Width)
	}
	if el {
		dst = e.move(dst, end+1, y)
		dst = e.setPen(dst, nw[w-1].Style)
		dst = append(dst, "\x1b[K"...)
	}
	copy(old, nw)
	return dst
}

func (e *Encoder) advance(n, w int) {
	e.cx += n
	if e.cx >= w {
		e.cx = -1
	}
}

func (e *Encoder) plainRun(run []Cell) bool {
	if !e.penOK {
		return false
	}
	for _, c := range run {
		if c.Flags != 0 || c.Width != 1 || c.Rune >= 0x80 || c.Rune < 0x20 || c.Style != e.pen {
			return false
		}
	}
	return true
}

func (e *Encoder) canErase(s uint16) bool {
	st := e.tab.style(s)
	if !st.erasable() {
		return false
	}
	return st.Bg == 0 || e.Caps&CapBCE != 0
}

func runeLen(r uint32) int {
	switch {
	case r < 0x80:
		return 1
	case r < 0x800:
		return 2
	case r < 0x10000:
		return 3
	}
	return 4
}

func digits(n int) int {
	d := 1
	for n >= 10 {
		n /= 10
		d++
	}
	return d
}

func (e *Encoder) setPen(dst []byte, id uint16) []byte {
	if e.penOK && e.pen == id {
		return dst
	}
	if e.penCaps != e.Caps {
		clear(e.penMemo[:])
		e.penBuf = e.penBuf[:0]
		e.penCaps = e.Caps
	}
	var key uint32
	var slot uint32
	canMemo := e.penOK && e.penLink == 0
	if canMemo {
		key = uint32(e.pen)<<16 | uint32(id)
		slot = (key * 2654435761) >> 24
		if m := &e.penMemo[slot]; m.ok && m.key == key {
			dst = append(dst, e.penBuf[m.off:m.off+uint32(m.n)]...)
			e.pen = id
			return dst
		}
	}
	before := len(dst)
	to := e.tab.style(id)
	styled := e.Caps&CapUnderlineStyles != 0
	full := fullParams(e.alt[:0], to, styled)
	e.alt = full
	if e.penOK {
		from := e.tab.style(e.pen)
		delta := deltaParams(e.params[:0], from, to, styled)
		e.params = delta
		if len(delta) <= len(full)+2 {
			if len(delta) > 0 {
				dst = append(dst, "\x1b["...)
				dst = append(dst, delta...)
				dst = append(dst, 'm')
			}
			goto link
		}
	}
	if len(full) == 0 {
		dst = append(dst, "\x1b[m"...)
	} else {
		dst = append(dst, "\x1b[0;"...)
		dst = append(dst, full...)
		dst = append(dst, 'm')
	}
link:
	link := to.Link
	if e.Caps&CapHyperlinks == 0 {
		link = 0
	}
	if link != e.penLink || !e.penOK && link != 0 {
		if link == 0 {
			dst = append(dst, "\x1b]8;;\x1b\\"...)
		} else {
			l := e.tab.LinkOf(link)
			dst = append(dst, "\x1b]8;"...)
			if l.ID != "" {
				dst = append(dst, "id="...)
				dst = append(dst, l.ID...)
			}
			dst = append(dst, ';')
			dst = append(dst, l.URI...)
			dst = append(dst, "\x1b\\"...)
		}
		e.penLink = link
	} else if canMemo && link == 0 {
		n := len(dst) - before
		if n <= 0xffff {
			if len(e.penBuf)+n > 16384 {
				clear(e.penMemo[:])
				e.penBuf = e.penBuf[:0]
			}
			if len(e.penBuf)+n <= 16384 {
				off := uint32(len(e.penBuf))
				e.penBuf = append(e.penBuf, dst[before:]...)
				e.penMemo[slot] = penEntry{key: key, off: off, n: uint16(n), ok: true}
			}
		}
	}
	e.pen, e.penOK = id, true
	return dst
}

// Pos is where the encoder left the cursor, relative to the buffer's top
// left. x is -1 after a write to the last column and after an emoji of more
// than one code point, whose width differs between terminals, until the next
// move.
func (e *Encoder) Pos() (x, y int) { return e.cx, e.cy }

func (e *Encoder) move(dst []byte, x, y int) []byte {
	if e.cx == x && e.cy == y {
		return dst
	}
	if e.Inline && e.cy >= 0 {
		if e.cx < 0 {
			dst = append(dst, '\r')
			e.cx = 0
		}
		dst = appendV(dst, y-e.cy)
		dst = appendH(dst, e.cx, x, e.Caps&CapBackspace != 0)
		e.cx, e.cy = x, y
		return dst
	}
	best, how := cupCost(x, y), 0
	bs := e.Caps&CapBackspace != 0
	if e.cy >= 0 {
		dy := y - e.cy
		v := vCost(dy)
		if e.cx >= 0 {
			if c := v + hCost(e.cx, x, bs); c < best {
				best, how = c, 1
			}
		}
		if dy >= 0 {
			if c := 1 + dy + hCost(0, x, bs); c < best {
				how = 2
			}
		}
	}
	switch how {
	case 0:
		dst = append(dst, "\x1b["...)
		if x == 0 && y == 0 {
			dst = append(dst, 'H')
			break
		}
		dst = appendPosInt(dst, y+1)
		if x > 0 {
			dst = append(dst, ';')
			dst = appendPosInt(dst, x+1)
		}
		dst = append(dst, 'H')
	case 1:
		dst = appendV(dst, y-e.cy)
		dst = appendH(dst, e.cx, x, e.Caps&CapBackspace != 0)
	case 2:
		dst = append(dst, '\r')
		for range y - e.cy {
			dst = append(dst, '\n')
		}
		dst = appendH(dst, 0, x, e.Caps&CapBackspace != 0)
	}
	e.cx, e.cy = x, y
	return dst
}

func cupCost(x, y int) int {
	if x == 0 && y == 0 {
		return 3
	}
	c := 3 + digits(y+1)
	if x > 0 {
		c += 1 + digits(x+1)
	}
	return c
}

func csiCost(n int) int {
	if n == 1 {
		return 3
	}
	return 3 + digits(n)
}

func vCost(dy int) int {
	switch {
	case dy == 0:
		return 0
	case dy < 0:
		return csiCost(-dy)
	}
	return csiCost(dy)
}

func hCost(from, to int, bs bool) int {
	switch {
	case to == from:
		return 0
	case to > from || !bs:
		return csiCost(max(to-from, from-to))
	}
	return min(from-to, csiCost(from-to))
}

func appendPosInt(dst []byte, n int) []byte {
	if n < 10 {
		return append(dst, byte('0'+n))
	}
	if n < 100 {
		return append(dst, byte('0'+n/10), byte('0'+n%10))
	}
	if n < 1000 {
		return append(dst, byte('0'+n/100), byte('0'+(n/10)%10), byte('0'+n%10))
	}
	return strconv.AppendInt(dst, int64(n), 10)
}

func appendCSI(dst []byte, n int, final byte) []byte {
	dst = append(dst, "\x1b["...)
	if n != 1 {
		dst = appendPosInt(dst, n)
	}
	return append(dst, final)
}

func appendV(dst []byte, dy int) []byte {
	switch {
	case dy < 0:
		return appendCSI(dst, -dy, 'A')
	case dy > 0:
		return appendCSI(dst, dy, 'B')
	}
	return dst
}

func appendH(dst []byte, from, to int, bs bool) []byte {
	switch {
	case to > from:
		return appendCSI(dst, to-from, 'C')
	case to < from:
		n := from - to
		if bs && n <= csiCost(n) {
			for range n {
				dst = append(dst, '\b')
			}
			return dst
		}
		return appendCSI(dst, n, 'D')
	}
	return dst
}
