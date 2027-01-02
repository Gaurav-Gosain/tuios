package vt

import (
	"encoding/binary"
	"slices"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"
)

//go:noinline
func (e *Emulator) canStreamLines() bool {
	if e.parser.state != parser.GroundState || len(e.grapheme) != 0 || e.csiCustom&(1<<('m'-0x40)) != 0 {
		return false
	}
	s := e.scr
	if s != &e.scrs[0] || s.scrollback == nil || s.scrollback.discard {
		return false
	}
	g := s.buf
	h := len(g.rows)
	if h < 2 || h > 256 || g.width < 1 || s.scroll != g.Bounds() {
		return false
	}
	if s.cur.Y != h-1 || s.cur.X < 0 || s.cur.X >= g.width || e.atPhantom {
		return false
	}
	if g.ext[h-1] != 0 || g.wrap[h-1] != 0 || len(g.rowTail(h-1)) != 0 || g.hasProtected() {
		return false
	}
	if !e.autoWrapMode() || e.insertMode() || e.originMode() || e.cachedLineFeedNewLine.Load() {
		return false
	}
	if e.gsingle != 0 || e.charsets[e.gl] != nil || e.cb.CursorPosition != nil {
		return false
	}
	if s.cur.Protected || s.cur.Link != (uv.Link{}) || s.cur.Pen.Bg != nil || !e.defaultTabs {
		return false
	}
	return true
}

func appendWidth(buf []byte, width int) []byte {
	if width < 0x80 {
		return append(buf, byte(width))
	}
	return binary.AppendUvarint(buf, uint64(width))
}

//go:noinline
func appendPackedStyle(buf []byte, st packedStyle) []byte {
	if st.fg < 0x80 && st.bg < 0x80 && st.ul < 0x80 {
		return append(buf, sbStyle, byte(st.fg), byte(st.bg), byte(st.ul), st.attrs, st.underline)
	}
	buf = append(buf, sbStyle)
	buf = binary.AppendUvarint(buf, uint64(st.fg))
	buf = binary.AppendUvarint(buf, uint64(st.bg))
	buf = binary.AppendUvarint(buf, uint64(st.ul))
	return append(buf, st.attrs, st.underline)
}

var spaceBytes = [64]byte{
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
}

//go:noinline
func appendSpaces(buf []byte, n int) []byte {
	start := len(buf)
	buf = slices.Grow(buf, n)[:start+n]
	dst := buf[start:]
	for len(dst) > 0 {
		k := copy(dst, spaceBytes[:])
		dst = dst[k:]
	}
	return buf
}

type streamRow struct {
	start, end int32
	srcEnd     int32
	lastOff    int32
	endCol     uint16
	flag       rowFlag
	raw        bool
	style      packedStyle
	fgIndex    uint8
	ulIndex    uint8
}

type streamSGRCache struct {
	buf       [24]byte
	sgrLen    int
	word      uint64
	mask      uint64
	styleWord uint64
	style     packedStyle
	fg, ul    uint8
}

type streamRing struct {
	ring      []streamRow
	data      []byte
	p         []byte
	g         *grid
	sb        *Scrollback
	head      int
	tail      int
	count     int
	mask      int
	rowStart  int
	h, w      int
	wBuf      [binary.MaxVarintLen64]byte
	wLen      int
	flushed   bool
	batchTrim bool
	prevHold  bool
	split     int
	splitCol  int
	splitY    int
	splitOff  int32
	splitSt   packedStyle
	splitFg   uint8
	splitUl   uint8
}

//go:noinline
func (sr *streamRing) flushRawRun(c *sbChunk, cd []byte, ce []uint32, head, lines, rem int) ([]byte, []uint32, int, int, int) {
	ring := sr.ring
	mask := sr.mask
	p := sr.p
	sb := sr.sb
	wBytes := sr.wBuf[:sr.wLen]
	run := 1
	for run < rem && ring[(head+run)&mask].raw {
		run++
	}
	cd = slices.Grow(cd, run*(sr.wLen+sr.w))
	ce = slices.Grow(ce, run)
	var wraps []rowFlag
	if sr.wLen == 1 {
		wByte := wBytes[0]
		for i := range run {
			ent := &ring[head]
			rowLen := int(ent.end - ent.start)
			pos := len(cd)
			cd = cd[:pos+1+rowLen]
			cd[pos] = wByte
			copy(cd[pos+1:], p[ent.start:ent.end])
			ce = append(ce, uint32(len(cd)))
			if ent.flag != 0 {
				if wraps == nil {
					c.ensureWraps(lines+run, &sb.spareWraps)
					wraps = c.wraps[lines : lines+run]
				}
				wraps[i] = ent.flag
			}
			if ent.lastOff >= 0 {
				sr.splitOff = ent.lastOff
			}
			head = (head + 1) & mask
		}
	} else {
		for i := range run {
			ent := &ring[head]
			rowLen := int(ent.end - ent.start)
			pos := len(cd)
			cd = cd[:pos+sr.wLen+rowLen]
			copy(cd[pos:], wBytes)
			copy(cd[pos+sr.wLen:], p[ent.start:ent.end])
			ce = append(ce, uint32(len(cd)))
			if ent.flag != 0 {
				if wraps == nil {
					c.ensureWraps(lines+run, &sb.spareWraps)
					wraps = c.wraps[lines : lines+run]
				}
				wraps[i] = ent.flag
			}
			if ent.lastOff >= 0 {
				sr.splitOff = ent.lastOff
			}
			head = (head + 1) & mask
		}
	}
	return cd, ce, head, lines + run, rem - run
}

//go:noinline
func (sr *streamRing) flushBatch(data []byte, need int) ([]byte, int) {
	n := sr.count - sr.h
	ring := sr.ring
	mask := sr.mask
	if n > 0 {
		sb := sr.sb
		if !sr.flushed {
			if sr.batchTrim {
				sr.prevHold = sb.holdTrims
				sb.holdTrims = true
				sb.heldTrims = 0
			}
			sr.g.pushRows(sb, 0, sr.h-1)
			sr.g.blankRows(0, sr.h-1, nil)
			sr.g.epoch = gridEpochs.Add(1)
			sr.flushed = true
		}
		for n > 0 {
			c := sb.tailChunk()
			take := min(n, sbChunkLines-int(c.lines))
			head := sr.head
			cd := c.data
			ce := c.ends
			lines := int(c.lines)
			for rem := take; rem > 0; {
				if !ring[head].raw {
					run := 1
					for run < rem && !ring[(head+run)&mask].raw {
						run++
					}
					runStart := ring[head].start
					runEnd := ring[(head+run-1)&mask].end
					baseOff := uint32(len(cd)) - uint32(runStart)
					cd = append(cd, data[runStart:runEnd]...)
					for range run {
						ent := &ring[head]
						ce = append(ce, uint32(ent.end)+baseOff)
						if ent.flag != 0 {
							c.setFlag(lines, ent.flag)
						}
						lines++
						if ent.lastOff >= 0 {
							sr.splitOff = ent.lastOff
						}
						head = (head + 1) & mask
					}
					rem -= run
				} else {
					cd, ce, head, lines, rem = sr.flushRawRun(c, cd, ce, head, lines, rem)
				}
			}
			last := &ring[(head-1)&mask]
			sr.split = int(last.srcEnd)
			sr.splitCol = int(last.endCol)
			if last.raw {
				sr.splitSt, sr.splitFg, sr.splitUl = packedStyle{}, 0, 0
			} else {
				sr.splitSt, sr.splitFg, sr.splitUl = last.style, last.fgIndex, last.ulIndex
			}
			c.data = cd
			c.ends = ce
			c.lines = uint16(lines)
			sr.head = head
			sr.count -= take
			n -= take
			sb.length += take
			sb.stored += int64(take)
			sb.gen += uint64(take)
			if excess := sb.length - sb.maxLines; excess > 0 {
				sb.dropOldest(excess)
			}
			if sb.rowLinks > 0 || len(sb.linkRows) > 0 {
				sb.boundLinks()
			}
		}
	}
	base := sr.rowStart
	if sr.count > 0 {
		idx := sr.head
		for range sr.count {
			if !ring[idx].raw {
				base = int(ring[idx].start)
				break
			}
			idx = (idx + 1) & mask
		}
	}
	if base > 0 {
		copy(data, data[base:])
		data = data[:len(data)-base]
		idx := sr.head
		for range sr.count {
			if !ring[idx].raw {
				ring[idx].start -= int32(base)
				ring[idx].end -= int32(base)
			}
			idx = (idx + 1) & mask
		}
		sr.rowStart -= base
	}
	if cap(data)-len(data) < need {
		k := len(data)
		return growEncodeBuf(data, k, need), k
	}
	return data[:cap(data)], len(data)
}

//go:noinline
func (sr *streamRing) commitRow(dst []byte, di, need, srcEnd int, lastOff int32, endCol int, flag rowFlag, style packedStyle, fg, ul uint8) ([]byte, int) {
	sr.ring[sr.tail] = streamRow{
		start: int32(sr.rowStart), end: int32(di), srcEnd: int32(srcEnd),
		lastOff: lastOff, endCol: uint16(endCol), flag: flag,
		style: style, fgIndex: fg, ulIndex: ul,
	}
	sr.tail = (sr.tail + 1) & sr.mask
	sr.count++
	sr.rowStart = di
	if sr.count == len(sr.ring) || di >= len(dst)-need {
		dst, di = sr.flushBatch(dst[:di], need)
	}
	di += copy(dst[di:], sr.wBuf[:sr.wLen])
	return dst, di
}

//go:noinline
func appendStreamPendingSlow(dst []byte, di, pending int, emitted *packedStyle, curStyle packedStyle) ([]byte, int) {
	if len(dst)-di < 32 {
		dst = growEncodeBuf(dst, di, 256)
	}
	if pending > 0 {
		if pending >= 3 || *emitted != (packedStyle{}) {
			for pending > 0 {
				k := min(pending, 255)
				dst[di], dst[di+1] = sbSpaces, byte(k)
				di += 2
				pending -= k
			}
		} else {
			for range pending {
				dst[di] = ' '
				di++
			}
		}
	}
	if *emitted != curStyle {
		out := appendPackedStyle(dst[:di], curStyle)
		dst = out[:cap(out)]
		di = len(out)
		*emitted = curStyle
	}
	return dst, di
}

//go:noinline
func (e *Emulator) streamHandleSGR(p []byte, off int, fromReset bool, curStyle packedStyle, curFg, curUl uint8, cache *streamSGRCache) (int, packedStyle, uint8, uint8, bool, bool) {
	if off+2 >= len(p) || p[off+1] != '[' {
		return 0, curStyle, curFg, curUl, false, false
	}
	if p[off+2] == 'm' {
		return 3, packedStyle{}, 0, 0, false, true
	}
	if off+3 < len(p) && p[off+2] == '0' && p[off+3] == 'm' {
		return 4, packedStyle{}, 0, 0, false, true
	}
	j := off + 2
	for j < len(p) && ((p[j] >= '0' && p[j] <= '9') || p[j] == ';') {
		j++
	}
	if j >= len(p) || p[j] != 'm' {
		return 0, curStyle, curFg, curUl, false, false
	}
	sgrLen := j + 1 - off
	if fromReset && sgrLen == cache.sgrLen {
		eq := true
		for k := range sgrLen {
			if p[off+k] != cache.buf[k] {
				eq = false
				break
			}
		}
		if eq {
			return sgrLen, cache.style, cache.fg, cache.ul, false, true
		}
	}
	s := e.scr
	sb := s.scrollback
	if fromReset {
		s.cur.Pen = uv.Style{}
	} else {
		s.cur.Pen = sb.unpackStyle(curStyle)
	}
	s.cur.fgIndex, s.cur.ulIndex = curFg, curUl
	if e.fastCSI(p[off:]) != sgrLen || s.cur.Pen.Bg != nil {
		return 0, curStyle, curFg, curUl, true, false
	}
	var st packedStyle
	if !(s.penValid && s.penID == 0) {
		st = sb.packStyle(&s.cur.Pen)
	}
	fg, ul := s.cur.fgIndex, s.cur.ulIndex
	if fromReset && sgrLen <= len(cache.buf) {
		copy(cache.buf[:], p[off:off+sgrLen])
		cache.sgrLen = sgrLen
		cache.style, cache.fg, cache.ul = st, fg, ul
		if st.fg < 0x80 && st.bg == 0 && st.ul < 0x80 {
			cache.styleWord = uint64(sbStyle) | uint64(st.fg)<<8 | uint64(st.ul)<<24 | uint64(st.attrs)<<32 | uint64(st.underline)<<40
		} else {
			cache.styleWord = 0
		}
		if sgrLen <= 8 {
			if sgrLen == 8 {
				cache.mask = ^uint64(0)
			} else {
				cache.mask = (uint64(1) << (uint(sgrLen) * 8)) - 1
			}
			var tmp [8]byte
			copy(tmp[:], p[off:off+sgrLen])
			cache.word = binary.LittleEndian.Uint64(tmp[:])
		} else {
			cache.mask = 0
		}
	}
	return sgrLen, st, fg, ul, true, true
}

//go:noinline
func streamSlowUTF8(p []byte) (sz, w int, canStop bool) {
	r, n := decodeFastUTF8(p)
	if n == 0 {
		return 0, 0, true
	}
	rw := fastWidthAfterNoJoin(r)
	if rw == 0 && !cannotExtendPrevious(r) {
		return 0, 0, true
	}
	return n, rw, false
}

//go:noinline
func streamNextCannotExtend(p []byte) bool {
	if len(p) == 0 {
		return false
	}
	if p[0] < utf8.RuneSelf {
		return true
	}
	_, _, stop := streamSlowUTF8(p)
	return !stop
}

//go:noinline
func (sr *streamRing) runStyled(p, dst []byte, di, off, col, pending, need int, atPhantom, isStyled, emittedStyled bool, rowLastOff int32, cache *streamSGRCache) ([]byte, int, int, int, int, bool, bool, bool, int32, bool) {
	w := sr.w
	limit := len(p) - 8
	ring := sr.ring
	mask := sr.mask
	ringCap := len(ring)
	wByte := sr.wBuf[0]
	rowBody := sr.rowStart + 1
	flushAt := len(dst) - need
	cacheMask := cache.mask
	cacheWord := cache.word
	cacheLen := cache.sgrLen
	cacheStyleWord := cache.styleWord
	cacheStyle := cache.style
	cacheFg, cacheUl := cache.fg, cache.ul

	for off < limit {
		b := p[off]
		if b >= ansi.SP && b < ansi.DEL {
			if atPhantom {
				if !emittedStyled {
					for di > rowBody && dst[di-1] == ' ' {
						di--
					}
				}
				var st packedStyle
				var fg, ul uint8
				if isStyled {
					st, fg, ul = cacheStyle, cacheFg, cacheUl
				}
				dst, di = sr.commitRow(dst, di, need, off, rowLastOff, 0, rowWrapped, st, fg, ul)
				flushAt = len(dst) - need
				rowBody = di
				col, pending, atPhantom, emittedStyled = 0, 0, false, false
			}
			if !isStyled && b == ' ' {
				for off < limit && col < w && p[off] == ' ' {
					pending++
					col++
					off++
				}
				rowLastOff = int32(off - 1)
				if col == w {
					col = w - 1
					atPhantom = true
				}
				continue
			}
			if di >= flushAt {
				dst, di = sr.flushBatch(dst[:di], need)
				flushAt = len(dst) - need
				rowBody = sr.rowStart + 1
			}
			if pending > 0 {
				if pending >= 3 || emittedStyled {
					dst[di], dst[di+1] = sbSpaces, byte(pending)
					di += 2
				} else if pending == 1 {
					dst[di] = ' '
					di++
				} else {
					dst[di], dst[di+1] = ' ', ' '
					di += 2
				}
				pending = 0
			}
			if emittedStyled != isStyled {
				if isStyled {
					binary.LittleEndian.PutUint64(dst[di:], cacheStyleWord)
					emittedStyled = true
				} else {
					binary.LittleEndian.PutUint64(dst[di:], uint64(sbStyle))
					emittedStyled = false
				}
				di += 6
			}
			dst[di] = b
			di++
			off++
			col++
			for col < w && off < limit {
				b = p[off]
				if b < ansi.SP || b >= ansi.DEL {
					rowLastOff = int32(off - 1)
					goto checkCtrl
				}
				dst[di] = b
				di++
				off++
				col++
			}
			rowLastOff = int32(off - 1)
			if col == w {
				col = w - 1
				atPhantom = true
			}
			continue
		}
	checkCtrl:
		if b == ansi.ESC {
			if binary.LittleEndian.Uint32(p[off:]) == 0x6d305b1b {
				isStyled = false
				off += 4
				continue
			}
			if !isStyled && binary.LittleEndian.Uint64(p[off:])&cacheMask == cacheWord {
				isStyled = true
				off += cacheLen
				continue
			}
			if p[off+1] == '[' && p[off+2] == 'm' {
				isStyled = false
				off += 3
				continue
			}
			return dst, di, off, col, pending, atPhantom, isStyled, emittedStyled, rowLastOff, false
		}
		if b == ansi.LF || (b == ansi.CR && p[off+1] == ansi.LF) {
			if !emittedStyled {
				for di > rowBody && dst[di-1] == ' ' {
					di--
				}
			}
			var st packedStyle
			var fg, ul uint8
			if isStyled {
				st, fg, ul = cacheStyle, cacheFg, cacheUl
			}
			adv := 1
			if b == ansi.CR {
				col = 0
				adv = 2
			}
			ring[sr.tail] = streamRow{
				start: int32(sr.rowStart), end: int32(di), srcEnd: int32(off + adv),
				lastOff: rowLastOff, endCol: uint16(col),
				style: st, fgIndex: fg, ulIndex: ul,
			}
			sr.tail = (sr.tail + 1) & mask
			sr.count++
			sr.rowStart = di
			if sr.count == ringCap || di >= flushAt {
				dst, di = sr.flushBatch(dst[:di], need)
				flushAt = len(dst) - need
			}
			dst[di] = wByte
			di++
			rowBody = di
			pending, atPhantom, emittedStyled, rowLastOff = col, false, false, -1
			off += adv
			continue
		}
		return dst, di, off, col, pending, atPhantom, isStyled, emittedStyled, rowLastOff, b >= utf8.RuneSelf
	}
	return dst, di, off, col, pending, atPhantom, isStyled, emittedStyled, rowLastOff, false
}

//go:noinline
func (sr *streamRing) runUTF8(p, dst []byte, di, off, col, need int, curFg, curUl uint8) ([]byte, int, int, int, bool, bool) {
	w := sr.w
	utf8Limit := len(p) - 4
	rowBody := sr.rowStart + sr.wLen
	if di >= len(dst)-need {
		dst, di = sr.flushBatch(dst[:di], need)
		rowBody = sr.rowStart + sr.wLen
	}
	for off < utf8Limit {
		padded := false
		for col < w && off < utf8Limit {
			b0 := p[off]
			if b0 >= ansi.SP && b0 < ansi.DEL {
				dst[di] = b0
				di++
				off++
				col++
				for col < w && off < utf8Limit {
					b0 = p[off]
					if b0 < ansi.SP || b0 >= ansi.DEL {
						goto nonASCII
					}
					dst[di] = b0
					di++
					off++
					col++
				}
				continue
			}
		nonASCII:
			if b0 >= 0xc2 {
				if b0 < 0xe0 {
					b1 := p[off+1]
					if b1&0xc0 == 0x80 && standaloneTable[uint32(b0&0x1f)<<6|uint32(b1&0x3f)] == 1 {
						dst[di], dst[di+1] = b0, b1
						di += 2
						off += 2
						col++
						continue
					}
				} else if b0 < 0xf0 {
					b1, b2 := p[off+1], p[off+2]
					if ((b1 ^ 0x80) | (b2 ^ 0x80)) < 0x40 {
						if (b0 >= 0xe5 && b0 <= 0xe9) || (b0 == 0xe4 && b1 >= 0xb8) || (b0 >= 0xeb && b0 <= 0xec) {
							if col == w-1 {
								padded = true
								break
							}
							binary.LittleEndian.PutUint64(dst[di:], wide3Mask|uint64(b0)<<16|uint64(b1)<<24|uint64(b2)<<32)
							di += 8
							off += 3
							col += 2
							continue
						}
						r3 := uint32(b0&0x0f)<<12 | uint32(b1&0x3f)<<6 | uint32(b2&0x3f)
						if r3 >= 0x800 && r3 < standaloneTableLen {
							if w3 := standaloneTable[r3]; w3 == 1 {
								dst[di], dst[di+1], dst[di+2] = b0, b1, b2
								di += 3
								off += 3
								col++
								continue
							} else if w3 == 2 {
								if col == w-1 {
									padded = true
									break
								}
								binary.LittleEndian.PutUint64(dst[di:], wide3Mask|uint64(b0)<<16|uint64(b1)<<24|uint64(b2)<<32)
								di += 8
								off += 3
								col += 2
								continue
							}
						}
					}
				}
				sz, rw, stop := streamSlowUTF8(p[off:])
				if stop || rw == 0 {
					return dst, di, off, col, false, true
				}
				if rw == 2 && col == w-1 {
					padded = true
					break
				}
				if rw == 1 {
					di += copy(dst[di:], p[off:off+sz])
				} else {
					dst[di], dst[di+1] = sbCell, 2
					di += 2 + copy(dst[di+2:], p[off:off+sz])
					dst[di], dst[di+1], dst[di+2] = sbCell, 0, sbEmpty
					di += 3
				}
				off += sz
				col += rw
				continue
			}
			if b0 >= utf8.RuneSelf {
				return dst, di, off, col, false, true
			}
			break
		}
		if off >= utf8Limit {
			return dst, di, off, col, false, true
		}
		var flag rowFlag
		adv := 0
		if padded {
			flag = rowWrapped | rowPadded
		} else if p[off] == ansi.CR && p[off+1] == ansi.LF {
			adv = 2
		} else if col == w {
			nb := p[off]
			canWrap := nb >= ansi.SP && nb < ansi.DEL
			if !canWrap && nb >= utf8.RuneSelf {
				canWrap = streamNextCannotExtend(p[off:])
			}
			if canWrap {
				flag = rowWrapped
			} else if nb >= utf8.RuneSelf {
				return dst, di, off, col, false, true
			} else {
				return dst, di, off, w - 1, true, false
			}
		} else {
			return dst, di, off, col, false, false
		}
		for di > rowBody && dst[di-1] == ' ' {
			di--
		}
		lo := int32(-1)
		if col > 0 {
			lo = int32(off - 1)
		}
		dst, di = sr.commitRow(dst, di, need, off+adv, lo, 0, flag, packedStyle{}, curFg, curUl)
		rowBody = di
		col = 0
		off += adv
	}
	return dst, di, off, col, false, true
}

//go:noinline
func (e *Emulator) initStreamRing(p []byte) (*streamRing, int, packedStyle) {
	s := e.scr
	g := s.buf
	sb := s.scrollback
	h, w := len(g.rows), g.width
	ringCap := 256
	if sb.customTrim {
		ringCap = 128
	}
	for ringCap < h*2 {
		ringCap <<= 1
	}
	need := max(w*5+64, 512)
	bufInit := max(16384, need*2)
	sr := e.stream
	if sr == nil {
		sr = &streamRing{}
		e.stream = sr
	}
	if cap(sr.ring) < ringCap {
		sr.ring = make([]streamRow, ringCap)
	} else {
		sr.ring = sr.ring[:ringCap]
	}
	if cap(sr.data) < bufInit {
		sr.data = make([]byte, 0, bufInit)
	}
	curStyle := sb.packStyle(&s.cur.Pen)
	sr.wLen = binary.PutUvarint(sr.wBuf[:], uint64(w))
	sr.p, sr.g, sr.sb = p, g, sb
	sr.head, sr.tail, sr.count, sr.rowStart = 0, 0, 0, 0
	sr.mask = ringCap - 1
	sr.h, sr.w = h, w
	sr.flushed = false
	sr.batchTrim = !sb.customTrim
	sr.split, sr.splitCol, sr.splitY, sr.splitOff = 0, 0, 0, -1
	sr.splitSt, sr.splitFg, sr.splitUl = curStyle, s.cur.fgIndex, s.cur.ulIndex
	return sr, need, curStyle
}

//go:noinline
func (e *Emulator) finishStreamRing(sr *streamRing, p []byte, savedCur Cursor, penTouched bool, off int) (int, int) {
	s := e.scr
	sb := s.scrollback
	sr.p, sr.g, sr.sb = nil, nil, nil
	if !sr.flushed {
		if penTouched {
			s.cur = savedCur
			s.invalidatePen()
		}
		return 0, max(off+1, 1)
	}
	if sr.batchTrim {
		trimmed := sb.heldTrims
		sb.holdTrims = sr.prevHold
		sb.heldTrims = 0
		if trimmed > 0 && sb.onTrim != nil {
			sb.onTrim(trimmed)
		}
	}
	if sr.splitOff >= 0 {
		pos := int(sr.splitOff)
		for pos > 0 && p[pos]&0xc0 == 0x80 {
			pos--
		}
		r, _ := utf8.DecodeRune(p[pos:])
		e.lastRune = r
		e.lastCluster = ""
		rw := 1
		if r >= utf8.RuneSelf {
			if fw := fastWidthAfterNoJoin(r); fw > 0 {
				rw = fw
			}
		}
		e.lastClusterWidth = rw
	}
	if sr.splitSt == (packedStyle{}) {
		s.cur.Pen = uv.Style{}
		s.cur.fgIndex, s.cur.ulIndex = sr.splitFg, sr.splitUl
		s.setResetPen()
	} else {
		s.cur.Pen = sb.unpackStyle(sr.splitSt)
		s.cur.fgIndex, s.cur.ulIndex = sr.splitFg, sr.splitUl
		s.invalidatePen()
	}
	s.cur.X, s.cur.Y = sr.splitCol, sr.splitY
	s.wideCol = false
	e.atPhantom = false
	e.parkedX = -1
	e.openGrapheme.disarm()
	return sr.split, 0
}

//go:noinline
func (e *Emulator) streamLongASCII(run []byte) int {
	if !e.canStreamLines() {
		return 0
	}
	s := e.scr
	if s.cur.Pen != (uv.Style{}) || s.cur.X != 0 || s.cur.fgIndex != 0 || s.cur.ulIndex != 0 {
		return 0
	}
	g := s.buf
	h, w := len(g.rows), g.width
	if s.scrollback.customTrim || w >= 0x80 || len(run) <= h*w {
		return 0
	}
	totalFull := (len(run) - 1) / w
	if totalFull < h {
		return 0
	}
	sb := s.scrollback
	batchTrim := !sb.customTrim
	var prevHold bool
	if batchTrim {
		prevHold = sb.holdTrims
		sb.holdTrims = true
		sb.heldTrims = 0
	}
	g.pushRows(sb, 0, h-1)
	g.blankRows(0, h-1, nil)
	g.epoch = gridEpochs.Add(1)

	toScrollback := totalFull - (h - 1)
	wByte := byte(w)
	off := 0
	rem := toScrollback
	for rem > 0 {
		c := sb.tailChunk()
		take := min(rem, sbChunkLines-int(c.lines))
		cd := slices.Grow(c.data, take*(w+1))
		ce := slices.Grow(c.ends, take)
		lines := int(c.lines)
		c.ensureWraps(lines+take, &sb.spareWraps)
		wraps := c.wraps[lines : lines+take]
		for i := range take {
			row := run[off : off+w]
			end := w
			for end > 0 && row[end-1] == ' ' {
				end--
			}
			pos := len(cd)
			cd = cd[:pos+1+end]
			cd[pos] = wByte
			copy(cd[pos+1:], row[:end])
			ce = append(ce, uint32(len(cd)))
			wraps[i] = rowWrapped
			off += w
		}
		c.data = cd
		c.ends = ce
		c.lines = uint16(lines + take)
		rem -= take
		sb.length += take
		sb.stored += int64(take)
		sb.gen += uint64(take)
		if excess := sb.length - sb.maxLines; excess > 0 {
			sb.dropOldest(excess)
		}
		if sb.rowLinks > 0 || len(sb.linkRows) > 0 {
			sb.boundLinks()
		}
	}

	for y := range h - 1 {
		g.setPlainASCIIRow(y, run[off:off+w], rowWrapped)
		off += w
	}
	if batchTrim {
		trimmed := sb.heldTrims
		sb.holdTrims = prevHold
		sb.heldTrims = 0
		if trimmed > 0 && sb.onTrim != nil {
			sb.onTrim(trimmed)
		}
	}
	e.lastRune = rune(run[off-1])
	e.lastCluster = ""
	e.lastClusterWidth = 1
	s.cur.X, s.cur.Y = 0, h-1
	s.wideCol = false
	e.atPhantom = false
	e.parkedX = -1
	e.openGrapheme.disarm()
	return off
}

//go:noinline
func (e *Emulator) pushLongRawRun(sr *streamRing, p, dst []byte, di, need, off, runLen int) ([]byte, int, int, int, int) {
	if off+runLen == len(p) && sr.count == 0 && !sr.flushed && sr.wLen == 1 {
		if k := e.streamLongASCII(p[off:]); k > 0 {
			sr.data = dst[:0]
			sr.p, sr.g, sr.sb = nil, nil, nil
			return dst, di, off + k, 0, off + k
		}
	}
	w := sr.w
	ring := sr.ring
	mask := sr.mask
	ringCap := len(ring)
	for runLen > w {
		seg := p[off : off+w]
		end := w
		for end > 0 && seg[end-1] == ' ' {
			end--
		}
		ent := &ring[sr.tail]
		ent.start = int32(off)
		ent.end = int32(off + end)
		ent.srcEnd = int32(off + w)
		ent.lastOff = int32(off + w - 1)
		ent.endCol = 0
		ent.flag = rowWrapped
		ent.raw = true
		sr.tail = (sr.tail + 1) & mask
		sr.count++
		if sr.count == ringCap {
			dst, di = sr.flushBatch(dst[:di], need)
		}
		off += w
		runLen -= w
	}
	return dst, di, off, runLen, 0
}

//go:noinline
func (sr *streamRing) blitScreen(p []byte) {
	if !sr.flushed || sr.count != sr.h {
		return
	}
	n := sr.h - 1
	ring := sr.ring
	mask := sr.mask
	idx := sr.head
	for range n {
		ent := &ring[idx]
		if !ent.raw || ent.flag&^rowWrapped != 0 || ent.endCol != 0 {
			return
		}
		idx = (idx + 1) & mask
	}
	idx = sr.head
	for y := range n {
		ent := &ring[idx]
		end := int(ent.end)
		if ent.lastOff >= 0 && int(ent.lastOff)+1 > end {
			end = int(ent.lastOff) + 1
		}
		sr.g.setPlainASCIIRow(y, p[ent.start:end], ent.flag)
		if ent.lastOff >= 0 {
			sr.splitOff = ent.lastOff
		}
		idx = (idx + 1) & mask
	}
	last := &ring[(sr.head+n-1)&mask]
	sr.split = int(last.srcEnd)
	sr.splitCol = 0
	sr.splitY = n
	sr.splitSt, sr.splitFg, sr.splitUl = packedStyle{}, 0, 0
}

func (e *Emulator) streamSimpleLines(p []byte) (int, int) {
	if len(p) < 512 || !e.canStreamLines() {
		return 0, 0
	}
	s := e.scr
	savedCur := s.cur
	curFg, curUl := s.cur.fgIndex, s.cur.ulIndex
	penTouched := false

	sr, need, curStyle := e.initStreamRing(p)
	w, h, wLen := sr.w, sr.h, sr.wLen
	ring := sr.ring
	mask := sr.mask
	ringCap := len(ring)
	dst := sr.data[:cap(sr.data)]
	di := copy(dst, sr.wBuf[:wLen])
	rowBody := di

	var cache streamSGRCache

	col := s.cur.X
	pending := col
	atPhantom := false
	emitted := packedStyle{}
	off := 0
	rowLastOff := int32(-1)
	utf8Limit := len(p) - 4

	for off < len(p) {
		b := p[off]
		if b >= ansi.SP && b < ansi.DEL {
			if atPhantom {
				if emitted == (packedStyle{}) {
					for di > rowBody && dst[di-1] == ' ' {
						di--
					}
				}
				dst, di = sr.commitRow(dst, di, need, off, rowLastOff, 0, rowWrapped, curStyle, curFg, curUl)
				rowBody = di
				col, pending, atPhantom, emitted, rowLastOff = 0, 0, false, packedStyle{}, -1
			}
			var seg []byte
			var take int
			if col == 0 && curStyle == (packedStyle{}) && curFg == 0 && curUl == 0 && len(p)-off >= 8 && p[off+1] >= ansi.SP && p[off+1] < ansi.DEL {
				runLen := asciiRunLenLong(p[off:])
				if runLen > w {
					var done int
					dst, di, off, runLen, done = e.pushLongRawRun(sr, p, dst, di, need, off, runLen)
					if done > 0 {
						return done, 0
					}
					rowBody = sr.rowStart + wLen
				}
				take = runLen
				seg = p[off : off+take]
			} else {
				limit := min(len(p), off+w-col)
				seg = p[off:limit]
				take = 1
				for take < len(seg) && seg[take] >= ansi.SP && seg[take] < ansi.DEL {
					take++
				}
			}
			after := off + take
			if col == 0 && curStyle == (packedStyle{}) && curFg == 0 && curUl == 0 && after < len(p) {
				nb := p[after]
				var rawSrcEnd, rawCol int
				var rawFlag rowFlag
				rawOK := false
				if nb == ansi.CR && after+1 < len(p) && p[after+1] == ansi.LF {
					rawSrcEnd, rawOK = after+2, true
				} else if nb == ansi.LF {
					rawCol = take
					if rawCol == w {
						rawCol = w - 1
					}
					rawSrcEnd, rawOK = after+1, true
				} else if take == w && nb >= ansi.SP && nb < ansi.DEL {
					rawSrcEnd, rawFlag, rawOK = after, rowWrapped, true
				}
				if rawOK {
					end := take
					for end > 0 && seg[end-1] == ' ' {
						end--
					}
					ent := &ring[sr.tail]
					ent.start = int32(off)
					ent.end = int32(off + end)
					ent.srcEnd = int32(rawSrcEnd)
					ent.lastOff = int32(after - 1)
					ent.endCol = uint16(rawCol)
					ent.flag = rawFlag
					ent.raw = true
					sr.tail = (sr.tail + 1) & mask
					sr.count++
					if sr.count == ringCap {
						dst, di = sr.flushBatch(dst[:di], need)
						rowBody = sr.rowStart + wLen
					}
					col, pending = rawCol, rawCol
					off = rawSrcEnd
					continue
				}
			}
			if after == len(p) {
				break
			}
			if p[after] >= utf8.RuneSelf && !streamNextCannotExtend(p[after:]) {
				if take > 1 {
					take--
					after--
				} else {
					break
				}
			}
			writeEnd := take
			if curStyle == (packedStyle{}) {
				for writeEnd > 0 && seg[writeEnd-1] == ' ' {
					writeEnd--
				}
			}
			if writeEnd > 0 {
				if len(dst)-di < writeEnd+32 {
					dst, di = sr.flushBatch(dst[:di], writeEnd+need)
					rowBody = sr.rowStart + wLen
				}
				if pending > 0 || emitted != curStyle {
					dst, di = appendStreamPendingSlow(dst, di, pending, &emitted, curStyle)
					pending = 0
				}
				di += copy(dst[di:], seg[:writeEnd])
			}
			pending += take - writeEnd
			rowLastOff = int32(after - 1)
			if col+take == w {
				col = w - 1
				atPhantom = true
			} else {
				col += take
			}
			off = after
			continue
		}
		if b == ansi.ESC {
			fromReset := curStyle == (packedStyle{}) && curFg == 0 && curUl == 0
			var sgrLen int
			var touched, ok bool
			sgrLen, curStyle, curFg, curUl, touched, ok = e.streamHandleSGR(p, off, fromReset, curStyle, curFg, curUl, &cache)
			if touched {
				penTouched = true
			}
			if !ok {
				break
			}
			off += sgrLen
			if wLen == 1 && cache.mask != 0 && cache.styleWord != 0 && cache.style != (packedStyle{}) && off < len(p)-8 && curStyle == cache.style && (emitted == (packedStyle{}) || emitted == cache.style) {
				var isStyled, emittedStyled, stopOuter bool
				dst, di, off, col, pending, atPhantom, isStyled, emittedStyled, rowLastOff, stopOuter = sr.runStyled(
					p, dst, di, off, col, pending, need, atPhantom, true, emitted == cache.style, rowLastOff, &cache,
				)
				rowBody = sr.rowStart + wLen
				if isStyled {
					curStyle, curFg, curUl = cache.style, cache.fg, cache.ul
				} else {
					curStyle, curFg, curUl = packedStyle{}, 0, 0
				}
				if emittedStyled {
					emitted = cache.style
				} else {
					emitted = packedStyle{}
				}
				if stopOuter {
					break
				}
			}
			continue
		}
		if b == ansi.LF || (b == ansi.CR && off+1 < len(p) && p[off+1] == ansi.LF) {
			if emitted == (packedStyle{}) {
				for di > rowBody && dst[di-1] == ' ' {
					di--
				}
			}
			adv := 1
			if b == ansi.CR {
				col = 0
				adv = 2
			}
			dst, di = sr.commitRow(dst, di, need, off+adv, rowLastOff, col, 0, curStyle, curFg, curUl)
			rowBody = di
			pending, atPhantom, emitted, rowLastOff = col, false, packedStyle{}, -1
			off += adv
			continue
		}
		if b >= utf8.RuneSelf {
			if w < 2 || curStyle != (packedStyle{}) || emitted != (packedStyle{}) || pending != 0 || atPhantom || off >= utf8Limit {
				break
			}
			var stopOuter bool
			dst, di, off, col, atPhantom, stopOuter = sr.runUTF8(p, dst, di, off, col, need, curFg, curUl)
			rowBody = sr.rowStart + wLen
			if stopOuter {
				break
			}
			trimmed := 0
			for di > rowBody && dst[di-1] == ' ' {
				di--
				trimmed++
			}
			pending = trimmed
			if col > 0 {
				rowLastOff = int32(off - 1)
			}
			continue
		}
		if b == ansi.HT {
			if atPhantom || col >= w {
				break
			}
			next := ((col >> 3) + 1) << 3
			if next >= w {
				next = w - 1
			}
			if next > col {
				pending += next - col
				col = next
			}
			off++
			continue
		}
		break
	}

	if sr.count > h {
		dst, _ = sr.flushBatch(dst[:di], need)
	}
	sr.blitScreen(p)
	sr.data = dst[:0]
	return e.finishStreamRing(sr, p, savedCur, penTouched, off)
}
