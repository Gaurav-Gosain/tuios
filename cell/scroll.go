package cell

import (
	"hash/maphash"
	"strconv"
)

// Scroll detection is the ncurses hashmap algorithm as Ultraviolet carries
// it: hash each row of the old and new screen, pair rows whose hash is
// unique in both, grow the pairs into hunks, drop hunks that cost more to
// move than to draw, then scroll each hunk with a scroll region.

type hashEntry struct {
	value              uint64
	oldcount, newcount int
	oldindex, newindex int
}

const newIndex = -1

func (e *Encoder) rowHash(row []Cell) uint64 {
	h := maphash.Bytes(e.seed, rowBytes(row))
	if h == 0 {
		h = 1 // 0 marks an empty slot in the table
	}
	return h
}

func (e *Encoder) scrollOptimize(dst []byte, next *Buffer) []byte {
	h := next.H
	if cap(e.oldnum) < h {
		e.oldnum = make([]int, h)
	}
	e.oldnum = e.oldnum[:h]
	if len(e.oldHash) != h {
		e.oldHash = e.oldHash[:0]
		for y := range h {
			e.oldHash = append(e.oldHash, e.rowHash(e.front.Row(y)))
		}
	}
	e.newHash = e.newHash[:0]
	for y := range h {
		e.newHash = append(e.newHash, e.rowHash(next.Row(y)))
	}
	e.updateHashmap(next)

	// Pass 1: top to bottom, hunks that move up.
	for i := 0; i < h; {
		for i < h && (e.oldnum[i] == newIndex || e.oldnum[i] <= i) {
			i++
		}
		if i >= h {
			break
		}
		shift := e.oldnum[i] - i
		start := i
		i++
		for i < h && e.oldnum[i] != newIndex && e.oldnum[i]-i == shift {
			i++
		}
		dst = e.scrolln(dst, shift, start, i-1+shift)
	}
	// Pass 2: bottom to top, hunks that move down.
	for i := h - 1; i >= 0; {
		for i >= 0 && (e.oldnum[i] == newIndex || e.oldnum[i] >= i) {
			i--
		}
		if i < 0 {
			break
		}
		shift := e.oldnum[i] - i
		end := i
		i--
		for i >= 0 && e.oldnum[i] != newIndex && e.oldnum[i]-i == shift {
			i--
		}
		dst = e.scrolln(dst, shift, i+1+shift, end)
	}
	return dst
}

func (e *Encoder) slot(v uint64) *hashEntry {
	n := len(e.hashtab)
	for i := int(v % uint64(n)); ; i = (i + 1) % n {
		s := &e.hashtab[i]
		if s.value == 0 || s.value == v {
			s.value = v
			return s
		}
	}
}

func (e *Encoder) updateHashmap(next *Buffer) {
	h := next.H
	n := (h + 1) * 2
	if cap(e.hashtab) < n {
		e.hashtab = make([]hashEntry, n)
	}
	e.hashtab = e.hashtab[:n]
	clear(e.hashtab)
	for i := range h {
		s := e.slot(e.oldHash[i])
		s.oldcount++
		s.oldindex = i
	}
	for i := range h {
		s := e.slot(e.newHash[i])
		s.newcount++
		s.newindex = i
		e.oldnum[i] = newIndex
	}
	for i := range e.hashtab {
		s := &e.hashtab[i]
		if s.value != 0 && s.oldcount == 1 && s.newcount == 1 && s.oldindex != s.newindex {
			e.oldnum[s.newindex] = s.oldindex
		}
	}
	e.growHunks(next)
	// Drop hunks that could not grow, and hunks that move too far for
	// their size: they destroy more than they carry.
	for i := 0; i < h; {
		for i < h && e.oldnum[i] == newIndex {
			i++
		}
		if i >= h {
			break
		}
		start := i
		shift := e.oldnum[i] - i
		i++
		for i < h && e.oldnum[i] != newIndex && e.oldnum[i]-i == shift {
			i++
		}
		size := i - start
		if size < 3 || size+min(size/8, 2) < abs(shift) {
			for k := start; k < i; k++ {
				e.oldnum[k] = newIndex
			}
		}
	}
	e.growHunks(next)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (e *Encoder) growHunks(next *Buffer) {
	h := next.H
	var backLimit, backRefLimit, i, nextHunk int
	for i < h && e.oldnum[i] == newIndex {
		i++
	}
	for ; i < h; i = nextHunk {
		start := i
		shift := e.oldnum[i] - i
		i = start + 1
		for i < h && e.oldnum[i] != newIndex && e.oldnum[i]-i == shift {
			i++
		}
		end := i
		for i < h && e.oldnum[i] == newIndex {
			i++
		}
		nextHunk = i
		forwardLimit := i
		forwardRefLimit := i
		if i < h && e.oldnum[i] < i {
			forwardRefLimit = e.oldnum[i]
		}
		i = start - 1
		if shift < 0 {
			backLimit = backRefLimit + (-shift)
		}
		for i >= backLimit {
			if e.newHash[i] == e.oldHash[i+shift] || e.costEffective(next, i+shift, i, shift < 0) {
				e.oldnum[i] = i + shift
			} else {
				break
			}
			i--
		}
		i = end
		if shift > 0 {
			forwardLimit = forwardRefLimit - shift
		}
		for i < forwardLimit {
			if e.newHash[i] == e.oldHash[i+shift] || e.costEffective(next, i+shift, i, shift > 0) {
				e.oldnum[i] = i + shift
			} else {
				break
			}
			i++
		}
		backLimit = i
		backRefLimit = backLimit
		if shift > 0 {
			backRefLimit += shift
		}
	}
}

// costEffective reports whether moving old row from to row to costs no
// more than drawing both in place.
func (e *Encoder) costEffective(next *Buffer, from, to int, blank bool) bool {
	if from == to {
		return false
	}
	newFrom := e.oldnum[from]
	if newFrom == newIndex {
		newFrom = from
	}
	var before int
	if blank {
		before = blankCost(next.Row(to))
	} else {
		before = diffCost(e.front.Row(to), next.Row(to))
	}
	before += diffCost(e.front.Row(newFrom), next.Row(from))
	var after int
	if newFrom == from {
		after = blankCost(next.Row(from))
	} else {
		after = diffCost(e.front.Row(newFrom), next.Row(from))
	}
	after += diffCost(e.front.Row(from), next.Row(to))
	return before >= after
}

func diffCost(a, b []Cell) int {
	n := 0
	wa, wb := cells64(a), cells64(b)
	for i := range wa {
		if wa[i] != wb[i] {
			n++
		}
	}
	return n
}

func blankCost(b []Cell) int {
	n := 0
	for _, c := range b {
		if c != Blank {
			n++
		}
	}
	return n
}

// scrolln scrolls rows top to bot of the screen up by n (down when n is
// negative) and makes the front copy match.
func (e *Encoder) scrolln(dst []byte, n, top, bot int) []byte {
	h := e.front.H
	if n == 0 || top < 0 || bot >= h || bot-top+1 <= abs(n) {
		return dst
	}
	dst = e.setPen(dst, 0)
	region := top != 0 || bot != h-1
	if region {
		dst = append(dst, "\x1b["...)
		dst = strconv.AppendInt(dst, int64(top+1), 10)
		dst = append(dst, ';')
		dst = strconv.AppendInt(dst, int64(bot+1), 10)
		dst = append(dst, 'r')
	}
	if n > 0 {
		dst = appendCSI(dst, n, 'S')
	} else {
		dst = appendCSI(dst, -n, 'T')
	}
	if region {
		dst = append(dst, "\x1b[r"...)
		// DECSTBM homes the cursor.
		e.cx, e.cy = -1, -1
	}
	e.shiftFront(n, top, bot)
	for y := top; y <= bot; y++ {
		e.check[y>>6] |= 1 << (y & 63)
	}
	return dst
}

func (e *Encoder) shiftFront(n, top, bot int) {
	f := e.front
	w := f.W
	if n > 0 {
		copy(f.Cells[top*w:(bot+1-n)*w], f.Cells[(top+n)*w:(bot+1)*w])
		copy(e.oldHash[top:bot+1-n], e.oldHash[top+n:bot+1])
		for y := bot + 1 - n; y <= bot; y++ {
			e.blankRow(y)
		}
	} else {
		n = -n
		copy(f.Cells[(top+n)*w:(bot+1)*w], f.Cells[top*w:(bot+1-n)*w])
		copy(e.oldHash[top+n:bot+1], e.oldHash[top:bot+1-n])
		for y := top; y < top+n; y++ {
			e.blankRow(y)
		}
	}
}

func (e *Encoder) blankRow(y int) {
	row := e.front.Row(y)
	for i := range row {
		row[i] = Blank
	}
	e.oldHash[y] = e.rowHash(row)
}
