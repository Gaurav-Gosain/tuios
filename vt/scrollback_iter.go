package vt

import (
	"encoding/binary"
	"sync"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
)

// TextCell is one history cell without its style or link: what it shows and
// how many columns it takes. Content is the cell's text, empty for the spacer
// a wide character leaves in the column after it. It aliases the history's
// own storage, so it is valid only until the callback it was passed to
// returns.
type TextCell struct {
	Content []byte // text of the cell
	Width   int    // columns the cell takes
}

var (
	asciiByteTable [128]byte
	asciiTextCells [128]TextCell
)

func init() {
	for i := range asciiByteTable {
		asciiByteTable[i] = byte(i)
		asciiTextCells[i] = TextCell{Content: asciiByteTable[i : i+1 : i+1], Width: 1}
	}
}

func (sb *Scrollback) eachRow(from, end int, fn func(index int, line uv.Line) bool) {
	from, end = max(from, 0), min(end, sb.length)
	if from >= end {
		return
	}
	var buf uv.Line
	var ctx sbDecodeCtx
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
	var endsBuf [sbChunkLines]uint32
	decChunk := -1
	initLen := 0
	prevUsed := 0
	prevStyled := 0
	for i := from; i < end; {
		ci, li := sb.locate(i)
		c := &sb.chunks[ci]
		var raw []byte
		var ends []uint32
		raw, ends, decBuf = sb.chunkRaw(ci, decBuf, endsBuf[:], &decChunk)
		limit := min(c.lineCount(), li+(end-i))
		var start uint32
		if li > 0 {
			start = ends[li-1]
		}
		for ; li < limit; li++ {
			stop := ends[li]
			data := raw[start:stop]
			start = stop
			w, n := lineWidth(data)
			if n <= 0 {
				i++
				continue
			}
			if cap(buf) < w {
				buf = make(uv.Line, w)
				fillBlankUV(buf)
				initLen = w
				prevUsed = 0
				prevStyled = 0
			} else if w > initLen {
				full := buf[:cap(buf)]
				fillBlankUV(full[initLen:w])
				initLen = w
			}
			line := buf[:w:w]
			used, maxStyled := sb.decodeReuseInto(line, data[n:], &ctx, prevStyled)
			if used < prevUsed {
				full := buf[:cap(buf)]
				fillBlankUV(full[used:prevUsed])
			}
			prevUsed = used
			prevStyled = maxStyled
			if !fn(i, line) {
				return
			}
			i++
		}
	}
}

func (sb *Scrollback) eachText(from, end int, fn func(index, width int, cells []TextCell) bool) {
	from, end = max(from, 0), min(end, sb.length)
	if from >= end {
		return
	}
	var cells []TextCell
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
	var endsBuf [sbChunkLines]uint32
	decChunk := -1
	for i := from; i < end; {
		ci, li := sb.locate(i)
		c := &sb.chunks[ci]
		var raw []byte
		var ends []uint32
		raw, ends, decBuf = sb.chunkRaw(ci, decBuf, endsBuf[:], &decChunk)
		limit := min(c.lineCount(), li+(end-i))
		var start uint32
		if li > 0 {
			start = ends[li-1]
		}
		for ; li < limit; li++ {
			stop := ends[li]
			data := raw[start:stop]
			start = stop
			w, n := lineWidth(data)
			if n <= 0 {
				i++
				continue
			}
			cells = appendTextCells(cells[:0], data[n:], w)
			if !fn(i, w, cells) {
				return
			}
			i++
		}
	}
}

func skipStyle(data []byte, i int) (int, bool) {
	if i+5 <= len(data) && (data[i]|data[i+1]|data[i+2]) < 0x80 {
		return i + 5, true
	}
	for range 3 {
		if i >= len(data) {
			return i, false
		}
		if data[i] < 0x80 {
			i++
			continue
		}
		_, m := binary.Uvarint(data[i:])
		if m <= 0 {
			return i, false
		}
		i += m
	}
	if i+2 > len(data) {
		return i, false
	}
	return i + 2, true
}

func appendTextCells(cells []TextCell, data []byte, width int) []TextCell {
	if cap(cells) < width {
		cells = make([]TextCell, width)
	}
	dst := cells[:width]
	k := 0
	i := 0
	for i < len(data) && k < width {
		c := data[i]
		if c < utf8.RuneSelf {
			rem := min(len(data)-i, width-k)
			j := 0
			for j+4 <= rem {
				b0, b1, b2, b3 := data[i+j], data[i+j+1], data[i+j+2], data[i+j+3]
				if (b0|b1|b2|b3)&0x80 != 0 {
					break
				}
				dst[k+j] = asciiTextCells[b0]
				dst[k+j+1] = asciiTextCells[b1]
				dst[k+j+2] = asciiTextCells[b2]
				dst[k+j+3] = asciiTextCells[b3]
				j += 4
			}
			for j < rem && data[i+j] < utf8.RuneSelf {
				dst[k+j] = asciiTextCells[data[i+j]]
				j++
			}
			i += j
			k += j
			continue
		}
		switch c {
		case sbStyle:
			j, ok := skipStyle(data, i+1)
			if !ok {
				return dst[:k]
			}
			i = j
		case sbLink:
			if i+1 < len(data) && data[i+1] < 0x80 && data[i+1] != 1 {
				i += 2
				continue
			}
			j, ok := skipLink(data, i+1)
			if !ok {
				return dst[:k]
			}
			i = j
		case sbCell:
			if i+1 >= len(data) {
				return dst[:k]
			}
			w := int(data[i+1])
			content, j, ok := readContentBytes(data, i+2)
			if !ok {
				return dst[:k]
			}
			i = j
			dst[k] = TextCell{Content: content, Width: w}
			k++
		case sbSpaces:
			if i+1 >= len(data) {
				return dst[:k]
			}
			end := min(k+int(data[i+1]), len(dst))
			for k < end {
				dst[k] = asciiTextCells[' ']
				k++
			}
			i += 2
		default:
			content, j, ok := readContentBytes(data, i)
			if !ok {
				return dst[:k]
			}
			i = j
			dst[k] = TextCell{Content: content, Width: 1}
			k++
		}
	}
	return dst[:k]
}

func readContentBytes(data []byte, i int) ([]byte, int, bool) {
	if i >= len(data) {
		return nil, i, false
	}
	switch data[i] {
	case sbEmpty:
		return nil, i + 1, true
	case sbGrapheme:
		s, next, ok := readString(data, i+1)
		if !ok {
			return nil, i, false
		}
		return s[:len(s):len(s)], next, true
	case sbStyle, sbLink, sbCell, sbSpaces:
		return nil, i, false
	}
	r, size := utf8.DecodeRune(data[i:])
	if r == utf8.RuneError && size <= 1 {
		return nil, i, false
	}
	return data[i : i+size : i+size], i + size, true
}

// ScrollbackCopy is a run of history lines copied out of a terminal in the
// form the pure emulator's ring keeps them, a byte or so a cell for text. A
// reader copies the lines while it holds the terminal's lock and decodes them
// after releasing it, so the terminal is held for a copy of the encoded bytes
// and not for the decode.
//
// A backend that cannot copy its lines cheaply copies something else under the
// lock and makes the lines from it on first use: see build.
type ScrollbackCopy struct {
	sb    *Scrollback
	build func() *Scrollback
	once  sync.Once
}

//nolint:unused // Only the ghostty backend calls it (ghostty_scrollback_iter.go).
func lazyScrollbackCopy(build func() *Scrollback) *ScrollbackCopy {
	return &ScrollbackCopy{build: build}
}

func (c *ScrollbackCopy) lines() *Scrollback {
	if c.build != nil {
		c.once.Do(func() { c.sb = c.build() })
	}
	return c.sb
}

func (sb *Scrollback) copyLines(from, end int) *ScrollbackCopy {
	from, end = max(from, 0), min(end, sb.length)
	n := max(end-from, 0)
	c := &Scrollback{
		maxLines:    max(n, 1),
		colors:      sb.colors[:len(sb.colors):len(sb.colors)],
		decompChunk: -1,
	}
	if n == 0 {
		return &ScrollbackCopy{sb: c}
	}
	firstCI, firstLI := sb.locate(from)
	lastCI, lastLI := sb.locate(end - 1)
	numChunks := lastCI - firstCI + 1
	c.chunks = make([]sbChunk, numChunks)
	for k := range numChunks {
		src := &sb.chunks[firstCI+k]
		limit := src.lineCount()
		if k == numChunks-1 {
			limit = lastLI + 1
		}
		var wraps []rowFlag
		if wn := min(len(src.wraps), limit); wn > 0 {
			wraps = make([]rowFlag, wn)
			copy(wraps, src.wraps[:wn])
		}
		var ends []uint32
		var data []byte
		if src.compressed {
			data = make([]byte, len(src.data))
			copy(data, src.data)
		} else if limit > 0 {
			ends = make([]uint32, limit)
			copy(ends, src.ends[:limit])
			dataLen := src.ends[limit-1]
			data = make([]byte, dataLen)
			copy(data, src.data[:dataLen])
		}
		c.chunks[k] = sbChunk{
			data:       data,
			ends:       ends,
			wraps:      wraps,
			rawLen:     src.rawLen,
			dataLen:    src.dataLen,
			lines:      uint16(limit),
			compressed: src.compressed,
		}
	}
	c.headOff = firstLI
	c.length = n
	return &ScrollbackCopy{sb: c}
}

// Len is the number of lines in the copy.
func (c *ScrollbackCopy) Len() int {
	if c == nil || c.lines() == nil {
		return 0
	}
	return c.sb.Len()
}

// Rows calls fn with the copy's lines from index from to end-1, counted from
// the copy's first line, each decoded to its full width into a buffer reused
// from line to line. fn must copy what it keeps. It stops when fn returns
// false.
func (c *ScrollbackCopy) Rows(from, end int, fn func(index int, line uv.Line) bool) {
	if c.Len() == 0 {
		return
	}
	c.sb.eachRow(from, end, fn)
}

// Text is Rows for a reader of text: see Terminal.ScrollbackText.
func (c *ScrollbackCopy) Text(from, end int, fn func(index, width int, cells []TextCell) bool) {
	if c.Len() == 0 {
		return
	}
	c.sb.eachText(from, end, fn)
}

// Wrapped reports whether line index of the copy carried on to the next line
// by autowrap.
func (c *ScrollbackCopy) Wrapped(index int) bool {
	return c.Len() > 0 && c.sb.LineWrapped(index)
}

// Padded reports whether line index of the copy wrapped a column early before
// a wide character. See Terminal.ScrollbackPadded.
func (c *ScrollbackCopy) Padded(index int) bool {
	return c.Len() > 0 && c.sb.lineFlags(index)&rowPadded != 0
}

//nolint:unused // Only the ghostty backend calls it (ghostty_scrollback_iter.go).
func (c *ScrollbackCopy) push(line uv.Line, flags rowFlag, n int) {
	if c.sb == nil {
		c.sb = NewScrollback(max(n, 1))
	}
	if len(line) == 0 {
		c.sb.PushBlankLine(1)
	} else {
		c.sb.PushLine(line)
	}
	c.sb.markNewest(flags)
}

// ScrollbackRows calls fn with each main screen history line from index from
// to end-1, oldest first, decoded into a buffer reused from line to line. See
// Terminal.ScrollbackRows.
func (e *Emulator) ScrollbackRows(from, end int, fn func(index int, line uv.Line) bool) {
	if sb := e.scrs[0].scrollback; sb != nil {
		sb.eachRow(from, end, fn)
	}
}

// ScrollbackText calls fn with each main screen history line from index from
// to end-1 as text cells. See Terminal.ScrollbackText.
func (e *Emulator) ScrollbackText(from, end int, fn func(index, width int, cells []TextCell) bool) {
	if sb := e.scrs[0].scrollback; sb != nil {
		sb.eachText(from, end, fn)
	}
}

// CopyScrollback copies the main screen history lines from index from to
// end-1. See Terminal.CopyScrollback.
func (e *Emulator) CopyScrollback(from, end int) *ScrollbackCopy {
	sb := e.scrs[0].scrollback
	if sb == nil {
		return &ScrollbackCopy{}
	}
	return sb.copyLines(from, end)
}

// ScrollbackBase implements [Terminal.ScrollbackBase].
func (e *Emulator) ScrollbackBase() (base int64, ok bool) {
	if sb := e.scrs[0].scrollback; sb != nil {
		return sb.Base(), true
	}
	return 0, false
}

// ScrollbackEpoch implements [Terminal.ScrollbackEpoch].
func (e *Emulator) ScrollbackEpoch() uint64 {
	if sb := e.scrs[0].scrollback; sb != nil {
		return sb.Epoch()
	}
	return 0
}

// SetScrollbackBase implements [Terminal.SetScrollbackBase].
func (e *Emulator) SetScrollbackBase(base int64) {
	if sb := e.scrs[0].scrollback; sb != nil {
		sb.SetBase(base)
	}
}

// ScrollbackGeneration is a number that changes whenever the main screen's
// history does: a line pushed, the ring trimmed, cleared or resized. A reader
// that derived something from the history can keep it for as long as the
// number stays the same.
func (e *Emulator) ScrollbackGeneration() uint64 {
	if sb := e.scrs[0].scrollback; sb != nil {
		return sb.gen
	}
	return 0
}
