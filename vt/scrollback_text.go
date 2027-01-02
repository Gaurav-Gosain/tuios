package vt

import (
	"encoding/binary"
	"strings"
	"unicode/utf8"
)

// AppendScrollbackText writes the main screen's scrollback to buf as plain
// text, oldest line first, each line followed by a newline. The bytes are the
// same as ScrollbackLine(i).String() plus "\n" for every line, but no line is
// decoded into cells: a cell is 112 bytes, so decoding a full 10000-line ring
// to read its text allocated about 100 MB at 80 columns.
//
// It reads the ring and its intern tables and writes nothing to them, so it is
// safe under the same read lock ScrollbackLine is.
func (e *Emulator) AppendScrollbackText(buf *strings.Builder) {
	e.AppendScrollbackTextFrom(buf, 0)
}

// AppendScrollbackTextFrom is AppendScrollbackText from history line index
// from on. A reader that keeps the number of the last line it read
// (ScrollbackBase) reads only the lines that came after it.
func (e *Emulator) AppendScrollbackTextFrom(buf *strings.Builder, from int) {
	sb := e.scrs[0].scrollback
	if sb == nil {
		return
	}
	from = max(from, 0)
	size := e.Height() * (e.Width() + 1)
	if from < sb.length {
		size += sb.length - from
	}
	for i := (sb.headOff + from) >> sbChunkShift; i < len(sb.chunks); i++ {
		if sb.chunks[i].compressed {
			size += sb.chunks[i].rawLen
		} else {
			size += len(sb.chunks[i].data)
		}
	}
	buf.Grow(size)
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
	var stackBuf [4096]byte
	outBuf := stackBuf[:0]
	var endsBuf [sbChunkLines]uint32
	decChunk := -1
	for i := from; i < sb.length; {
		ci, li := sb.locate(i)
		c := &sb.chunks[ci]
		var raw []byte
		var ends []uint32
		raw, ends, decBuf = sb.chunkRaw(ci, decBuf, endsBuf[:], &decChunk)
		limit := min(c.lineCount(), li+(sb.length-i))
		var start uint32
		if li > 0 {
			start = ends[li-1]
		}
		for ; li < limit; li++ {
			end := ends[li]
			outBuf = appendLineTextBytes(outBuf, raw[start:end])
			outBuf = append(outBuf, '\n')
			if len(outBuf) >= 3500 {
				buf.Write(outBuf)
				outBuf = outBuf[:0]
			}
			start = end
			i++
		}
	}
	if len(outBuf) > 0 {
		buf.Write(outBuf)
	}
}

// ScrollbackTextRows calls fn with each main screen history line from index
// from to end-1, oldest first, as plain text bytes along with the line's
// column width. text is valid only until fn returns. Returning false stops the
// walk.
func (e *Emulator) ScrollbackTextRows(from, end int, fn func(index, width int, text []byte) bool) {
	sb := e.scrs[0].scrollback
	if sb == nil {
		return
	}
	from, end = max(from, 0), min(end, sb.length)
	if from >= end {
		return
	}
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
	var stackBuf [512]byte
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
			if width, n := lineWidth(data); n > 0 && !fn(i, width, appendLineTextBytes(stackBuf[:0], data)) {
				return
			}
			i++
		}
	}
}

func lowASCII7Len(p []byte) int {
	const hi80 = 0x8080808080808080
	n := 0
	for len(p)-n >= 8 {
		if binary.LittleEndian.Uint64(p[n:])&hi80 != 0 {
			break
		}
		n += 8
	}
	for n < len(p) && p[n] < utf8.RuneSelf {
		n++
	}
	return n
}

func (sb *Scrollback) appendLineText(buf *strings.Builder, data []byte) {
	var stack [256]byte
	buf.Write(appendLineTextBytes(stack[:0], data))
}

func appendLineTextBytes(out, data []byte) []byte {
	width, n := binary.Uvarint(data)
	if n <= 0 {
		return out
	}
	rem := data[n:]
	k := lowASCII7Len(rem)
	if k == len(rem) && uint64(k) <= width {
		for k > 0 && rem[k-1] == ' ' {
			k--
		}
		return append(out, rem[:k]...)
	}

	styleEmpty, linkEmpty := true, true
	plain := true
	pending := 0
	x := uint64(0)
	i := n
	if k > 0 {
		m := k
		if uint64(m) > width {
			m = int(width)
		}
		end := m
		for end > 0 && rem[end-1] == ' ' {
			end--
		}
		if end > 0 {
			out = append(out, rem[:end]...)
		}
		pending = m - end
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
			seg := data[i : i+m]
			if plain {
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
				if pending > 0 {
					out = appendSpaces(out, pending)
					pending = 0
				}
				out = append(out, seg...)
			}
			i += m
			x += uint64(m)
			continue
		}
		switch b {
		case sbStyle:
			if i+5 < len(data) && (data[i+1]|data[i+2]|data[i+3]) < 0x80 {
				styleEmpty = (data[i+1] | data[i+2] | data[i+3] | data[i+4] | data[i+5]) == 0
				plain = styleEmpty && linkEmpty
				i += 6
				continue
			}
			st, j, ok := readStyle(data, i+1)
			if !ok {
				return out
			}
			i = j
			styleEmpty = st == (packedStyle{})
			plain = styleEmpty && linkEmpty
		case sbLink:
			if i+1 < len(data) && data[i+1] < 0x80 && data[i+1] != 1 {
				linkEmpty = data[i+1] == 0
				plain = styleEmpty && linkEmpty
				i += 2
				continue
			}
			k, m := binary.Uvarint(data[i+1:])
			if m <= 0 {
				return out
			}
			next, ok := skipLink(data, i+1)
			if !ok {
				return out
			}
			i = next
			linkEmpty = k == 0
			plain = styleEmpty && linkEmpty
		case sbCell:
			if i+1 >= len(data) {
				return out
			}
			w := data[i+1]
			content, j, ok := readContentBytes(data, i+2)
			if !ok {
				return out
			}
			i = j
			x++
			switch {
			case plain && w == 0 && len(content) == 0:
			case plain && w == 1 && len(content) == 1 && content[0] == ' ':
				pending++
			default:
				if pending > 0 {
					out = appendSpaces(out, pending)
					pending = 0
				}
				out = append(out, content...)
			}
		case sbSpaces:
			if i+1 >= len(data) {
				return out
			}
			n := int(data[i+1])
			if rem := int(width - x); n > rem {
				n = rem
			}
			pending += n
			x += uint64(n)
			i += 2
		default:
			content, j, ok := readContentBytes(data, i)
			if !ok {
				return out
			}
			i = j
			x++
			if pending > 0 {
				out = appendSpaces(out, pending)
				pending = 0
			}
			out = append(out, content...)
		}
	}
	return out
}
