package vt

import (
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// ScrollbackStyledRows calls fn with each main screen history line from index
// from to end-1, oldest first, as text with its SGR and hyperlink sequences.
// The bytes are the ones uv.Line.Render writes for the line, but no line is
// decoded into cells. row is valid only until fn returns. Returning false
// stops the walk.
//
// It writes nothing to the history, so it is safe under the same read lock
// ScrollbackRows is.
func (e *Emulator) ScrollbackStyledRows(from, end int, fn func(index int, row []byte) bool) {
	if sb := e.scrs[0].scrollback; sb != nil {
		sb.eachStyled(from, end, fn)
	}
}

func (sb *Scrollback) eachStyled(from, end int, fn func(index int, row []byte) bool) {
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
	w := styledWriter{sb: sb}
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
			if width, n := lineWidth(data); n > 0 && !fn(i, w.row(data[n:], width)) {
				return
			}
			i++
		}
	}
}

type styledWriter struct {
	sb    *Scrollback
	out   []byte
	st    packedStyle
	pen   packedStyle
	link  uv.Link
	open  uv.Link
	steps [64]styleStep
	links [8]snapLinkCacheEntry
}

type styleStep struct {
	from, to packedStyle
	seq      string
	same     bool
	used     bool
}

func (w *styledWriter) row(data []byte, width int) []byte {
	w.out = w.out[:0]
	w.st, w.pen, w.link, w.open = packedStyle{}, packedStyle{}, uv.Link{}, uv.Link{}
	x := w.cells(data, width)
	if x < width {
		w.st, w.link = packedStyle{}, uv.Link{}
		w.setPen()
		w.out = appendSpaces(w.out, width-x)
	}
	if w.open.URL != "" {
		w.out = append(w.out, ansi.ResetHyperlink()...)
	}
	if w.pen != (packedStyle{}) {
		w.out = append(w.out, ansi.ResetStyle...)
	}
	return w.out
}

func (w *styledWriter) cells(data []byte, width int) int {
	var linksBuf [4]uv.Link
	seen := linksBuf[:0]
	x, i := 0, 0
	for i < len(data) && x < width {
		if data[i] < utf8.RuneSelf {
			n := min(lowASCII7Len(data[i:]), width-x)
			w.setPen()
			w.out = append(w.out, data[i:i+n]...)
			i += n
			x += n
			continue
		}
		var ok bool
		switch data[i] {
		case sbStyle:
			if w.st, i, ok = readStyle(data, i+1); !ok {
				return x
			}
		case sbLink:
			if w.link, seen, i, ok = readLinkCached(data, i+1, seen, &w.links); !ok {
				return x
			}
		case sbSpaces:
			if i+1 >= len(data) {
				return x
			}
			n := min(int(data[i+1]), width-x)
			st, lnk := w.st, w.link
			w.st, w.link = packedStyle{}, uv.Link{}
			w.setPen()
			w.out = appendSpaces(w.out, n)
			w.st, w.link = st, lnk
			x += n
			i += 2
		default:
			cols := 1
			if data[i] == sbCell {
				if i+1 >= len(data) {
					return x
				}
				cols = int(data[i+1])
				i += 2
			}
			content, next, ok := readContentBytes(data, i)
			if !ok {
				return x
			}
			i = next
			x++
			if cols == 0 && len(content) == 0 && w.st == (packedStyle{}) && w.link == (uv.Link{}) {
				continue
			}
			w.setPen()
			w.out = append(w.out, content...)
		}
	}
	return x
}

func (w *styledWriter) setPen() {
	if w.st != w.pen {
		w.setStyle()
	}
	if w.link == w.open {
		return
	}
	if w.open.URL != "" {
		w.out = append(w.out, ansi.ResetHyperlink()...)
		w.open = uv.Link{}
	}
	if w.link != w.open {
		w.out = append(w.out, ansi.SetHyperlink(w.link.URL, w.link.Params)...)
		w.open = w.link
	}
}

func (w *styledWriter) setStyle() {
	if w.st == (packedStyle{}) {
		w.out = append(w.out, ansi.ResetStyle...)
		w.pen = w.st
		return
	}
	h := (w.st.fg ^ w.st.bg*3 ^ w.st.ul*7 ^ uint32(w.st.attrs)*13 ^ uint32(w.st.underline)*29) * 2654435761
	h ^= (w.pen.fg ^ w.pen.bg*3 ^ w.pen.ul*7 ^ uint32(w.pen.attrs)*13 ^ uint32(w.pen.underline)*29) * 2246822519
	s := &w.steps[h>>26]
	if !s.used || s.from != w.pen || s.to != w.st {
		from, to := w.sb.unpackStyle(w.pen), w.sb.unpackStyle(w.st)
		*s = styleStep{from: w.pen, to: w.st, used: true, same: to.Equal(&from)}
		if !s.same {
			s.seq = to.Diff(&from)
		}
	}
	if !s.same {
		w.out = append(w.out, s.seq...)
		w.pen = w.st
	}
}
