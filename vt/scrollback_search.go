package vt

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode"
	"unicode/utf8"
)

var sixelMarkerLeadBytes = []byte(SixelMarkerLead)

func isSixelMarkerBytes(b []byte) bool {
	return len(b) >= len(sixelMarkerLeadBytes) &&
		b[0] == sixelMarkerLeadBytes[0] &&
		b[1] == sixelMarkerLeadBytes[1] &&
		b[2] == sixelMarkerLeadBytes[2] &&
		b[3] == sixelMarkerLeadBytes[3]
}

func foldASCIIByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func addTrigram(mask *[32]uint64, a, b, c byte) {
	h := (uint32(a)*2654435761 ^ uint32(b)*2246822519 ^ uint32(c)*3266489917) >> 21
	mask[h>>6] |= 1 << (h & 63)
}

func (c *sbChunk) buildGramMask() {
	var mask [32]uint64
	var lineBuf [512]byte
	raw := c.data
	var start uint32
	for _, end := range c.ends {
		line, _ := extractSearchLineBytes(lineBuf[:0], raw[start:end], true, false)
		start = end
		if len(line) < 3 {
			continue
		}
		a, b := line[0], line[1]
		for k := 2; k < len(line); k++ {
			ch := line[k]
			addTrigram(&mask, a, b, ch)
			a, b = b, ch
		}
	}
	c.gramMask = mask
	c.gramReady = true
}

func queryGramMask(q []byte) ([32]uint64, [16]uint16, int) {
	var mask [32]uint64
	var bits [16]uint16
	n := 0
	if len(q) < 3 {
		return mask, bits, 0
	}
	for i := 0; i+2 < len(q); i++ {
		a, b, ch := q[i], q[i+1], q[i+2]
		if a == ' ' || b == ' ' || ch == ' ' {
			continue
		}
		h := (uint32(a)*2654435761 ^ uint32(b)*2246822519 ^ uint32(ch)*3266489917) >> 21
		bit := uint64(1) << (h & 63)
		if mask[h>>6]&bit == 0 {
			mask[h>>6] |= bit
			if n < len(bits) {
				bits[n] = uint16(h)
				n++
			}
		}
	}
	return mask, bits, n
}

func chunkMayMatch(mask *[32]uint64, bits *[16]uint16, n int) bool {
	for i := range n {
		h := bits[i]
		if mask[h>>6]&(1<<(h&63)) == 0 {
			return false
		}
	}
	return true
}

// FoldSearch is s as a search without case compares it. Two texts that the
// regexp flag (?i) calls equal fold to the same text, such as "σ", "ς" and "Σ".
func FoldSearch(s string) string {
	return string(AppendSearchFold(make([]byte, 0, len(s)), []byte(s)))
}

func foldSearchRune(r rune) rune {
	if (r >= 0x24ea && r < 0x2c00) || (r >= 0x2e80 && r < 0xa640) {
		return r
	}
	r = unicode.ToLower(r)
	low := r
	for o := unicode.SimpleFold(r); o != r; o = unicode.SimpleFold(o) {
		low = min(low, o)
	}
	if low >= 'A' && low <= 'Z' {
		low += 'a' - 'A'
	}
	return low
}

// AppendSearchFold appends src to dst folded as FoldSearch folds it.
func AppendSearchFold(dst, src []byte) []byte {
	for i := 0; i < len(src); {
		b := src[i]
		if b < utf8.RuneSelf {
			dst = append(dst, foldASCIIByte(b))
			i++
			continue
		}
		r, sz := utf8.DecodeRune(src[i:])
		dst = utf8.AppendRune(dst, foldSearchRune(r))
		i += sz
	}
	return dst
}

func extractSearchLineBytes(dst, data []byte, fold, padSpaces bool) ([]byte, bool) {
	width, n := binary.Uvarint(data)
	if n <= 0 {
		return dst, true
	}
	rem := data[n:]
	k := lowASCII7Len(rem)
	if k == len(rem) && uint64(k) <= width {
		if !fold {
			dst = append(dst, rem...)
		} else {
			base := len(dst)
			dst = append(dst, rem...)
			for j := base; j < len(dst); j++ {
				if dst[j] >= 'A' && dst[j] <= 'Z' {
					dst[j] += 'a' - 'A'
				}
			}
		}
		if padSpaces && uint64(k) < width {
			dst = appendSpaces(dst, int(width)-k)
		}
		return dst, true
	}

	asciiCols := true
	x := uint64(0)
	i := n
	if k > 0 {
		m := k
		if uint64(m) > width {
			m = int(width)
		}
		if !fold {
			dst = append(dst, rem[:m]...)
		} else {
			base := len(dst)
			dst = append(dst, rem[:m]...)
			for j := base; j < len(dst); j++ {
				if dst[j] >= 'A' && dst[j] <= 'Z' {
					dst[j] += 'a' - 'A'
				}
			}
		}
		i += m
		x += uint64(m)
	}
	for i < len(data) && x < width {
		b := data[i]
		if b < utf8.RuneSelf {
			m := lowASCII7Len(data[i:])
			if remCols := width - x; uint64(m) > remCols {
				m = int(remCols)
			}
			if !fold {
				dst = append(dst, data[i:i+m]...)
			} else {
				base := len(dst)
				dst = append(dst, data[i:i+m]...)
				for j := base; j < len(dst); j++ {
					if dst[j] >= 'A' && dst[j] <= 'Z' {
						dst[j] += 'a' - 'A'
					}
				}
			}
			i += m
			x += uint64(m)
			continue
		}
		switch b {
		case sbStyle:
			j, ok := skipStyle(data, i+1)
			if !ok {
				i = len(data)
				break
			}
			i = j
		case sbLink:
			if i+1 < len(data) && data[i+1] < 0x80 && data[i+1] != 1 {
				i += 2
				continue
			}
			j, ok := skipLink(data, i+1)
			if !ok {
				i = len(data)
				break
			}
			i = j
		case sbCell:
			if i+1 >= len(data) {
				i = len(data)
				break
			}
			asciiCols = false
			w := data[i+1]
			content, j, ok := readContentBytes(data, i+2)
			if !ok {
				i = len(data)
				break
			}
			i = j
			x++
			if w == 0 {
				continue
			}
			if len(content) == 0 || isSixelMarkerBytes(content) {
				dst = append(dst, ' ')
				continue
			}
			if !fold {
				dst = append(dst, content...)
			} else {
				dst = AppendSearchFold(dst, content)
			}
		default:
			content, j, ok := readContentBytes(data, i)
			if !ok {
				i = len(data)
				break
			}
			i = j
			x++
			if len(content) == 0 || isSixelMarkerBytes(content) {
				dst = append(dst, ' ')
				continue
			}
			if len(content) != 1 || content[0] >= utf8.RuneSelf {
				asciiCols = false
			}
			if !fold {
				dst = append(dst, content...)
			} else {
				dst = AppendSearchFold(dst, content)
			}
		}
	}
	if padSpaces && x < width {
		dst = appendSpaces(dst, int(width-x))
	}
	return dst, asciiCols
}

type searchMatchScratch struct {
	cells      []TextCell
	text       []byte
	cellOfByte []int32
	cols       []int32
}

func emitSearchLineMatches(sc *searchMatchScratch, data, query []byte, lineIdx int, fold, padSpaces bool, fn func(line, startCol, endCol int) bool) bool {
	width, n := binary.Uvarint(data)
	if n <= 0 {
		return true
	}
	sc.cells = appendTextCells(sc.cells[:0], data[n:], int(width))
	sc.text = sc.text[:0]
	sc.cellOfByte = sc.cellOfByte[:0]
	sc.cols = sc.cols[:0]
	addCell := func(content []byte, cw, col int) {
		if cw == 0 {
			return
		}
		k := int32(len(sc.cols))
		sc.cols = append(sc.cols, int32(col))
		if len(content) == 1 && content[0] < utf8.RuneSelf {
			ch := content[0]
			if fold {
				ch = foldASCIIByte(ch)
			}
			sc.text = append(sc.text, ch)
			sc.cellOfByte = append(sc.cellOfByte, k)
			return
		}
		if len(content) == 0 || isSixelMarkerBytes(content) {
			sc.text = append(sc.text, ' ')
			sc.cellOfByte = append(sc.cellOfByte, k)
			return
		}
		before := len(sc.text)
		if fold {
			sc.text = AppendSearchFold(sc.text, content)
		} else {
			sc.text = append(sc.text, content...)
		}
		for range len(sc.text) - before {
			sc.cellOfByte = append(sc.cellOfByte, k)
		}
	}
	for col, tc := range sc.cells {
		addCell(tc.Content, tc.Width, col)
	}
	nextCol := len(sc.cells)
	if padSpaces {
		for ; nextCol < int(width); nextCol++ {
			addCell(spaceByteSlice, 1, nextCol)
		}
	}
	sc.cols = append(sc.cols, int32(nextCol))
	for at := 0; at <= len(sc.text); {
		idx := bytes.Index(sc.text[at:], query)
		if idx < 0 {
			break
		}
		start := at + idx
		stop := start + len(query)
		if !fn(lineIdx, int(sc.cols[sc.cellOfByte[start]]), int(sc.cols[sc.cellOfByte[stop-1]+1])) {
			return false
		}
		at = stop
	}
	return true
}

// SearchScrollback searches main screen history lines [from, end) for query
// without decoding cells or allocating per-cell slices. Cold compressed chunks
// whose 2-gram bloom mask cannot contain query are skipped without LZ4
// decompression. fn is called for each match with the history line index and
// half-open column range [startCol, endCol); returning false stops the search.
func (e *Emulator) SearchScrollback(from, end int, query string, caseSensitive bool, fn func(line, startCol, endCol int) bool) {
	sb := e.scrs[0].scrollback
	if sb == nil || query == "" {
		return
	}
	from, end = max(from, 0), min(end, sb.length)
	if from >= end {
		return
	}
	fold := !caseSensitive
	var q []byte
	var filterQ []byte
	if fold {
		q = AppendSearchFold(nil, []byte(query))
		filterQ = q
	} else {
		q = []byte(query)
		if utf8.Valid(q) {
			var foldStack [128]byte
			filterQ = AppendSearchFold(foldStack[:0], q)
		}
	}
	_, qBits, nBits := queryGramMask(filterQ)
	padSpaces := bytes.IndexByte(q, ' ') >= 0

	sp := sbDataPool.Get().(*[]byte)
	decBuf := *sp
	*sp = nil
	sbDataPool.Put(sp)
	defer func() {
		if cap(decBuf) >= 4096 && cap(decBuf) <= 1<<20 {
			p := sbDataPool.Get().(*[]byte)
			*p = decBuf[:0]
			sbDataPool.Put(p)
		}
	}()
	decChunk := -1
	var lineStack [512]byte
	lineBuf := lineStack[:0]
	var sc searchMatchScratch

	for i := from; i < end; {
		ci, li := sb.locate(i)
		c := &sb.chunks[ci]
		limit := min(len(c.ends), li+(end-i))
		if nBits > 0 && c.gramReady && !chunkMayMatch(&c.gramMask, &qBits, nBits) {
			i += limit - li
			continue
		}
		var raw []byte
		raw, decBuf = sb.chunkRaw(ci, decBuf, &decChunk)
		var start uint32
		if li > 0 {
			start = c.ends[li-1]
		}
		for ; li < limit; li++ {
			stop := c.ends[li]
			data := raw[start:stop]
			start = stop
			var asciiCols bool
			lineBuf, asciiCols = extractSearchLineBytes(lineBuf[:0], data, fold, padSpaces)
			if idx := bytes.Index(lineBuf, q); idx >= 0 {
				if asciiCols {
					for at := idx; ; {
						stopCol := at + len(q)
						if !fn(i, at, stopCol) {
							return
						}
						next := bytes.Index(lineBuf[stopCol:], q)
						if next < 0 {
							break
						}
						at = stopCol + next
					}
				} else if !emitSearchLineMatches(&sc, data, q, i, fold, padSpaces, fn) {
					return
				}
			}
			i++
		}
	}
}

func appendSelectionWholeLine(out, data []byte, wraps, padded bool) []byte {
	width, n := binary.Uvarint(data)
	if n <= 0 {
		if !wraps {
			return append(out, '\n')
		}
		return out
	}
	limit := int(width)
	if wraps && padded && limit > 0 {
		limit--
	}
	rem := data[n:]
	k := lowASCII7Len(rem)
	if k == len(rem) {
		m := min(k, limit)
		if !wraps {
			for m > 0 && rem[m-1] == ' ' {
				m--
			}
			out = append(out, rem[:m]...)
			return append(out, '\n')
		}
		out = append(out, rem[:m]...)
		if m < limit {
			out = appendSpaces(out, limit-m)
		}
		return out
	}

	pending := 0
	x := 0
	covered := 0
	i := n
	if k > 0 {
		m := min(k, limit)
		if !wraps {
			end := m
			for end > 0 && rem[end-1] == ' ' {
				end--
			}
			if end > 0 {
				out = append(out, rem[:end]...)
			}
			pending = m - end
		} else {
			out = append(out, rem[:m]...)
		}
		i += m
		x += m
	}
	for i < len(data) && x < limit {
		b := data[i]
		if b < utf8.RuneSelf {
			m := min(lowASCII7Len(data[i:]), limit-x)
			if covered > 0 {
				if covered >= m {
					covered -= m
				} else {
					covered = 0
				}
			}
			seg := data[i : i+m]
			if !wraps {
				end := m
				for end > 0 && seg[end-1] == ' ' {
					end--
				}
				if end > 0 {
					if pending > 0 {
						out = appendSpaces(out, pending)
						pending = 0
					}
					out = append(out, seg[:end]...)
				}
				pending += m - end
			} else {
				out = append(out, seg...)
			}
			i += m
			x += m
			continue
		}
		switch b {
		case sbStyle:
			j, ok := skipStyle(data, i+1)
			if !ok {
				i = len(data)
				break
			}
			i = j
		case sbLink:
			if i+1 < len(data) && data[i+1] < 0x80 && data[i+1] != 1 {
				i += 2
				continue
			}
			j, ok := skipLink(data, i+1)
			if !ok {
				i = len(data)
				break
			}
			i = j
		case sbCell:
			if i+1 >= len(data) {
				i = len(data)
				break
			}
			w := int(data[i+1])
			content, j, ok := readContentBytes(data, i+2)
			if !ok {
				i = len(data)
				break
			}
			i = j
			x++
			if covered > 0 {
				covered--
				if len(content) == 0 {
					continue
				}
			}
			if len(content) == 0 || (len(content) == 1 && content[0] == ' ') {
				if !wraps {
					pending++
				} else {
					out = append(out, ' ')
				}
				if w > 1 {
					covered = w - 1
				}
				continue
			}
			if pending > 0 {
				out = appendSpaces(out, pending)
				pending = 0
			}
			out = append(out, content...)
			if w > 1 {
				covered = w - 1
			}
		default:
			content, j, ok := readContentBytes(data, i)
			if !ok {
				i = len(data)
				break
			}
			i = j
			x++
			if covered > 0 {
				covered--
				if len(content) == 0 {
					continue
				}
			}
			if len(content) == 0 || (len(content) == 1 && content[0] == ' ') {
				if !wraps {
					pending++
				} else {
					out = append(out, ' ')
				}
				continue
			}
			if pending > 0 {
				out = appendSpaces(out, pending)
				pending = 0
			}
			out = append(out, content...)
		}
	}
	if wraps {
		if x < limit {
			out = appendSpaces(out, limit-x)
		}
		return out
	}
	return append(out, '\n')
}

func appendSelectionPartialLine(out, data []byte, lo, hi int, wraps, padded bool) []byte {
	width, n := binary.Uvarint(data)
	if n <= 0 {
		if !wraps {
			return append(out, '\n')
		}
		return out
	}
	limit := int(width)
	if wraps && padded && limit > 0 {
		limit--
	}
	cells := appendTextCells(nil, data[n:], int(width))
	if lo < 0 {
		lo = 0
	}
	if hi >= limit {
		hi = limit - 1
	}
	if !wraps {
		last := len(cells) - 1
		if last >= limit {
			last = limit - 1
		}
		for last >= 0 && (len(cells[last].Content) == 0 || (len(cells[last].Content) == 1 && cells[last].Content[0] == ' ')) {
			last--
		}
		if hi > last {
			hi = last
		}
	}
	for lo > 0 && lo <= hi && lo < len(cells) && cells[lo].Width == 0 && len(cells[lo].Content) == 0 && cells[lo-1].Width > 1 {
		lo--
	}
	covered := 0
	for x := lo; x <= hi; x++ {
		if x >= len(cells) {
			if covered > 0 {
				covered--
				continue
			}
			out = append(out, ' ')
			continue
		}
		tc := cells[x]
		if covered > 0 {
			covered--
			if len(tc.Content) == 0 {
				continue
			}
		}
		if len(tc.Content) == 0 {
			out = append(out, ' ')
			continue
		}
		out = append(out, tc.Content...)
		if tc.Width > 1 {
			covered = tc.Width - 1
		}
	}
	if !wraps {
		out = append(out, '\n')
	}
	return out
}

// AppendScrollbackSelection writes the selected text across main screen
// history lines [fromLine, endLine] inclusive into buf without decoding cells.
// Soft-wrapped lines are joined, padding before wide characters is dropped,
// and trailing spaces on unwrapped lines are trimmed.
func (e *Emulator) AppendScrollbackSelection(buf *strings.Builder, fromLine, fromCol, endLine, endCol int) {
	sb := e.scrs[0].scrollback
	if sb == nil || sb.length == 0 {
		return
	}
	if fromLine < 0 {
		fromLine = 0
	}
	if endLine >= sb.length {
		endLine = sb.length - 1
	}
	if fromLine > endLine {
		return
	}
	firstCI, _ := sb.locate(fromLine)
	lastCI, _ := sb.locate(endLine)
	est := endLine - fromLine + 1
	for ci := firstCI; ci <= lastCI; ci++ {
		if sb.chunks[ci].compressed {
			est += sb.chunks[ci].rawLen
		} else {
			est += len(sb.chunks[ci].data)
		}
	}
	buf.Grow(est)

	sp := sbDataPool.Get().(*[]byte)
	decBuf := *sp
	*sp = nil
	sbDataPool.Put(sp)
	defer func() {
		if cap(decBuf) >= 4096 && cap(decBuf) <= 1<<20 {
			p := sbDataPool.Get().(*[]byte)
			*p = decBuf[:0]
			sbDataPool.Put(p)
		}
	}()
	decChunk := -1
	var stackBuf [4096]byte
	outBuf := stackBuf[:0]
	end := endLine + 1

	for i := fromLine; i < end; {
		ci, li := sb.locate(i)
		c := &sb.chunks[ci]
		var raw []byte
		raw, decBuf = sb.chunkRaw(ci, decBuf, &decChunk)
		limit := min(len(c.ends), li+(end-i))
		var start uint32
		if li > 0 {
			start = c.ends[li-1]
		}
		for ; li < limit; li++ {
			stop := c.ends[li]
			data := raw[start:stop]
			start = stop
			f := c.wraps[li]
			wraps := i < endLine && f&rowWrapped != 0
			padded := wraps && f&rowPadded != 0
			if (i == fromLine && fromCol > 0) || (i == endLine && endCol >= 0) {
				lo := 0
				if i == fromLine {
					lo = fromCol
				}
				hi := 1<<30 - 1
				if i == endLine && endCol >= 0 {
					hi = endCol
				}
				outBuf = appendSelectionPartialLine(outBuf, data, lo, hi, wraps, padded)
			} else {
				outBuf = appendSelectionWholeLine(outBuf, data, wraps, padded)
			}
			if len(outBuf) >= 3500 {
				buf.Write(outBuf)
				outBuf = outBuf[:0]
			}
			i++
		}
	}
	if len(outBuf) > 0 {
		buf.Write(outBuf)
	}
}
