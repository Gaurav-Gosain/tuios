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
	sb := e.scrs[0].scrollback
	if sb == nil {
		return
	}
	size := sb.length + e.Height()*(e.Width()+1)
	for i := range sb.chunks {
		if sb.chunks[i].compressed {
			size += sb.chunks[i].rawLen
		} else {
			size += len(sb.chunks[i].data)
		}
	}
	buf.Grow(size)
	var decBuf []byte
	decChunk := -1
	for i := 0; i < sb.length; {
		ci, li := sb.locate(i)
		c := &sb.chunks[ci]
		var raw []byte
		raw, decBuf = sb.chunkRaw(ci, decBuf, &decChunk)
		limit := min(len(c.ends), li+(sb.length-i))
		var start uint32
		if li > 0 {
			start = c.ends[li-1]
		}
		for ; li < limit; li++ {
			end := c.ends[li]
			sb.appendLineText(buf, raw[start:end])
			buf.WriteByte('\n')
			start = end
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

func writeSpaces(buf *strings.Builder, n int) {
	const sp = "                                                                "
	for n >= len(sp) {
		buf.WriteString(sp)
		n -= len(sp)
	}
	if n > 0 {
		buf.WriteString(sp[:n])
	}
}

func (sb *Scrollback) appendLineText(buf *strings.Builder, data []byte) {
	width, n := binary.Uvarint(data)
	if n <= 0 {
		return
	}
	rem := data[n:]
	if uint64(len(rem)) <= width {
		if k := lowASCII7Len(rem); k == len(rem) {
			for k > 0 && rem[k-1] == ' ' {
				k--
			}
			buf.Write(rem[:k])
			return
		}
	}

	styleEmpty, linkEmpty := true, true
	plain := true
	pending := 0
	x := uint64(0)
	i := n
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
						writeSpaces(buf, pending)
						pending = 0
					}
					buf.Write(seg[:end])
				}
				pending += m - end
			} else {
				if pending > 0 {
					writeSpaces(buf, pending)
					pending = 0
				}
				buf.Write(seg)
			}
			i += m
			x += uint64(m)
			continue
		}
		switch b {
		case sbStyle:
			st, j, ok := readStyle(data, i+1)
			if !ok {
				return
			}
			i = j
			styleEmpty = st == (packedStyle{})
			plain = styleEmpty && linkEmpty
		case sbLink:
			k, m := binary.Uvarint(data[i+1:])
			if m <= 0 {
				return
			}
			next, ok := skipLink(data, i+1)
			if !ok {
				return
			}
			i = next
			linkEmpty = k == 0
			plain = styleEmpty && linkEmpty
		case sbCell:
			if i+1 >= len(data) {
				return
			}
			w := data[i+1]
			content, j, ok := readContentBytes(data, i+2)
			if !ok {
				return
			}
			i = j
			x++
			switch {
			case plain && w == 0 && len(content) == 0:
			case plain && w == 1 && len(content) == 1 && content[0] == ' ':
				pending++
			default:
				if pending > 0 {
					writeSpaces(buf, pending)
					pending = 0
				}
				buf.Write(content)
			}
		default:
			content, j, ok := readContentBytes(data, i)
			if !ok {
				return
			}
			i = j
			x++
			if pending > 0 {
				writeSpaces(buf, pending)
				pending = 0
			}
			buf.Write(content)
		}
	}
}
