package vt

import (
	"bytes"
	"encoding/binary"
	"slices"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"
)

func (e *Emulator) canStreamLines() bool {
	if e.parser.state != parser.GroundState || len(e.grapheme) != 0 || e.csiCustom&(1<<('m'-0x40)) != 0 {
		return false
	}
	if len(e.ccHandlers[ansi.LF]) != 1 || len(e.ccHandlers[ansi.CR]) != 1 || len(e.ccHandlers[ansi.HT]) != 1 {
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
	if s.cur.Y != h-1 || s.cur.X != 0 || e.atPhantom {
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

func validSimpleSGR(p []byte) (int, bool) {
	if len(p) < 3 || p[0] != ansi.ESC || p[1] != '[' {
		return 0, false
	}
	var vals [16]int
	n := 0
	val := -1
	has := false
	j := 2
	for j < len(p) {
		b := p[j]
		if b >= '0' && b <= '9' {
			if val < 0 {
				val = 0
			}
			val = val*10 + int(b-'0')
			if val > 1<<20 {
				return 0, false
			}
			has = true
			j++
			continue
		}
		if b == ';' {
			if n >= len(vals) {
				return 0, false
			}
			if val < 0 {
				val = 0
			}
			vals[n] = val
			n++
			val = -1
			has = true
			j++
			continue
		}
		if b != 'm' {
			return 0, false
		}
		if has {
			if n >= len(vals) {
				return 0, false
			}
			if val < 0 {
				val = 0
			}
			vals[n] = val
			n++
		}
		for i := 0; i < n; i++ {
			v := vals[i]
			if v == 38 || v == 58 {
				if i+2 < n && vals[i+1] == 5 {
					i += 2
					continue
				}
				if i+4 < n && vals[i+1] == 2 {
					i += 4
					continue
				}
				return 0, false
			}
			if (v >= 40 && v <= 48) || (v >= 100 && v <= 107) {
				return 0, false
			}
		}
		return j + 1, true
	}
	return 0, false
}

func validSimpleLine(line []byte, width int) bool {
	col := 0
	for k := 0; k < len(line); {
		if n := asciiRunLen(line[k:]); n > 0 {
			col += n
			if col > width {
				return false
			}
			k += n
			continue
		}
		b := line[k]
		if b == ansi.HT {
			if col >= width {
				return false
			}
			next := ((col >> 3) + 1) << 3
			if next >= width {
				next = width - 1
			}
			col = next
			k++
			continue
		}
		if b == ansi.ESC {
			sz, ok := validSimpleSGR(line[k:])
			if !ok {
				return false
			}
			k += sz
			continue
		}
		return false
	}
	return col <= width
}

func firstSimpleLineEnd(p []byte, width int) (int, bool) {
	nl := bytes.IndexByte(p, '\n')
	if nl < 0 {
		return len(p), false
	}
	if nl == 0 || p[nl-1] != '\r' || !validSimpleLine(p[:nl-1], width) {
		return nl + 1, false
	}
	return nl + 1, true
}

func scanSimpleLines(p []byte, width, height, firstEnd int) (int, int, int) {
	var ring [256]int
	ring[0] = 0
	count := 1
	pos := firstEnd
	for pos < len(p) {
		nl := bytes.IndexByte(p[pos:], '\n')
		if nl < 0 {
			if count < height {
				return 0, 0, len(p)
			}
			break
		}
		lineEnd := pos + nl
		if lineEnd == pos || p[lineEnd-1] != '\r' || !validSimpleLine(p[pos:lineEnd-1], width) {
			if count < height {
				return 0, 0, lineEnd + 1
			}
			break
		}
		ring[count%height] = pos
		count++
		pos = lineEnd + 1
	}
	if count < height {
		return 0, 0, len(p)
	}
	splitIdx := (count - (height - 1)) % height
	return count, ring[splitIdx], 0
}

func appendWidth(buf []byte, width int) []byte {
	if width < 0x80 {
		return append(buf, byte(width))
	}
	return binary.AppendUvarint(buf, uint64(width))
}

func appendPackedStyle(buf []byte, st packedStyle) []byte {
	buf = append(buf, sbStyle)
	buf = binary.AppendUvarint(buf, uint64(st.fg))
	buf = binary.AppendUvarint(buf, uint64(st.bg))
	buf = binary.AppendUvarint(buf, uint64(st.ul))
	return append(buf, st.attrs, st.underline)
}

func appendSpaces(buf []byte, n int) []byte {
	start := len(buf)
	buf = slices.Grow(buf, n)[:start+n]
	for i := start; i < start+n; i++ {
		buf[i] = ' '
	}
	return buf
}

func (e *Emulator) streamSimpleLines(p []byte) (int, int) {
	if len(p) < 512 || !e.canStreamLines() {
		return 0, 0
	}
	s := e.scr
	g := s.buf
	sb := s.scrollback
	h := len(g.rows)
	w := g.width

	firstEnd, ok := firstSimpleLineEnd(p, w)
	if !ok {
		return 0, firstEnd
	}
	count, split, failEnd := scanSimpleLines(p, w, h, firstEnd)
	if count < h || split == 0 {
		return 0, failEnd
	}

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

	curStyle := sb.packStyle(&s.cur.Pen)
	var lastByte byte
	for pos := 0; pos < split; {
		nl := bytes.IndexByte(p[pos:split], '\n')
		line := p[pos : pos+nl-1]
		pos += nl + 1

		if curStyle == (packedStyle{}) && asciiRunLen(line) == len(line) {
			if len(line) > 0 {
				lastByte = line[len(line)-1]
			}
			end := len(line)
			for end > 0 && line[end-1] == ' ' {
				end--
			}
			c := sb.tailChunk()
			c.data = appendWidth(c.data, w)
			c.data = append(c.data, line[:end]...)
			sb.finishPush(c, 0)
			continue
		}
		var ch byte
		curStyle, ch = e.streamStyledLine(sb, line, w, curStyle)
		if ch != 0 {
			lastByte = ch
		}
	}

	if batchTrim {
		trimmed := sb.heldTrims
		sb.holdTrims = prevHold
		sb.heldTrims = 0
		if trimmed > 0 && sb.onTrim != nil {
			sb.onTrim(trimmed)
		}
	}

	if lastByte != 0 {
		e.lastRune = rune(lastByte)
		e.lastCluster = ""
		e.lastClusterWidth = 1
	}
	s.cur.X, s.cur.Y = 0, 0
	s.wideCol = false
	e.atPhantom = false
	e.parkedX = -1
	e.openGrapheme.disarm()
	return split, 0
}

func (e *Emulator) streamStyledLine(sb *Scrollback, line []byte, width int, curStyle packedStyle) (packedStyle, byte) {
	c := sb.tailChunk()
	data := appendWidth(c.data, width)
	emitted := packedStyle{}
	pending := 0
	col := 0
	var lastByte byte

	for k := 0; k < len(line); {
		if n := asciiRunLen(line[k:]); n > 0 {
			seg := line[k : k+n]
			lastByte = seg[n-1]
			if curStyle == (packedStyle{}) {
				end := n
				for end > 0 && seg[end-1] == ' ' {
					end--
				}
				if end > 0 {
					if emitted != (packedStyle{}) {
						data = appendPackedStyle(data, packedStyle{})
						emitted = packedStyle{}
					}
					if pending > 0 {
						data = appendSpaces(data, pending)
						pending = 0
					}
					data = append(data, seg[:end]...)
				}
				pending += n - end
			} else {
				if pending > 0 {
					if emitted != (packedStyle{}) {
						data = appendPackedStyle(data, packedStyle{})
						emitted = packedStyle{}
					}
					data = appendSpaces(data, pending)
					pending = 0
				}
				if emitted != curStyle {
					data = appendPackedStyle(data, curStyle)
					emitted = curStyle
				}
				data = append(data, seg...)
			}
			col += n
			k += n
			continue
		}
		b := line[k]
		if b == ansi.HT {
			next := ((col >> 3) + 1) << 3
			if next >= width {
				next = width - 1
			}
			if next > col {
				pending += next - col
				col = next
			}
			k++
			continue
		}
		if sz := e.fastCSI(line[k:]); sz > 0 {
			k += sz
		} else {
			k++
		}
		if e.scr.penValid && e.scr.penID == 0 {
			curStyle = packedStyle{}
		} else {
			curStyle = sb.packStyle(&e.scr.cur.Pen)
		}
	}

	c.data = data
	sb.finishPush(c, 0)
	return curStyle, lastByte
}
