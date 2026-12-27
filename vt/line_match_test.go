package vt

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
)

type oldMatchScratch struct {
	cells      []TextCell
	text       []byte
	cellOfByte []int32
	cols       []int32
}

func oldStoredMatches(sc *oldMatchScratch, data, query []byte, lineIdx int, fold, padSpaces bool, fn func(line, startCol, endCol int) bool) bool {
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

func oldStoredSelection(out, data []byte, lo, hi int, wraps, padded bool) []byte {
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

func oldWindowMatches(lineIdx, width int, cells []TextCell, query []byte, fold, padSpaces bool, fn func(line, startCol, endCol int) bool) bool {
	var text []byte
	var cellOfByte []int32
	var cols []int32
	add := func(content []byte, cw, col int) {
		if cw == 0 {
			return
		}
		k := int32(len(cols))
		cols = append(cols, int32(col))
		if len(content) == 0 || bytes.HasPrefix(content, sixelMarkerLeadBytes) {
			text = append(text, ' ')
			cellOfByte = append(cellOfByte, k)
			return
		}
		if len(content) == 1 && content[0] < utf8.RuneSelf {
			ch := content[0]
			if fold && ch >= 'A' && ch <= 'Z' {
				ch += 'a' - 'A'
			}
			text = append(text, ch)
			cellOfByte = append(cellOfByte, k)
			return
		}
		s := string(content)
		if fold {
			s = FoldSearch(s)
		}
		text = append(text, s...)
		for range len(s) {
			cellOfByte = append(cellOfByte, k)
		}
	}
	for col, tc := range cells {
		add(tc.Content, tc.Width, col)
	}
	nextCol := len(cells)
	if padSpaces {
		for ; nextCol < width; nextCol++ {
			add([]byte{' '}, 1, nextCol)
		}
	}
	cols = append(cols, int32(nextCol))
	for at := 0; at <= len(text); {
		idx := bytes.Index(text[at:], query)
		if idx < 0 {
			break
		}
		start := at + idx
		stop := start + len(query)
		if !fn(lineIdx, int(cols[cellOfByte[start]]), int(cols[cellOfByte[stop-1]+1])) {
			return false
		}
		at = stop
	}
	return true
}

func oldWindowSelection(buf *strings.Builder, line uv.Line, lo, hi int, wraps, padded bool) {
	if wraps && padded && len(line) > 0 {
		line = line[:len(line)-1]
	}
	if lo < 0 {
		lo = 0
	}
	if hi < 0 || hi >= len(line) {
		hi = len(line) - 1
	}
	if !wraps {
		last := len(line) - 1
		for last >= 0 && (line[last].Content == "" || line[last].Content == " ") {
			last--
		}
		if hi > last {
			hi = last
		}
	}
	for lo > 0 && lo <= hi && line[lo].Width == 0 && line[lo].Content == "" && line[lo-1].Width > 1 {
		lo--
	}
	covered := 0
	for x := lo; x <= hi; x++ {
		c := line[x]
		if covered > 0 {
			covered--
			if c.Content == "" {
				continue
			}
		}
		if c.Content == "" {
			buf.WriteByte(' ')
			continue
		}
		buf.WriteString(c.Content)
		if c.Width > 1 {
			covered = c.Width - 1
		}
	}
	if !wraps {
		buf.WriteByte('\n')
	}
}

func oldGridMatches(line, width int, cells []uv.Cell, qBytes []byte, fold, padSpaces bool, fn func(line, startCol, endCol int) bool) bool {
	var text []byte
	var cellOfByte []int32
	var cols []int32
	add := func(content string, cw, col int) {
		if cw == 0 {
			return
		}
		k := int32(len(cols))
		cols = append(cols, int32(col))
		if content == "" {
			text = append(text, ' ')
			cellOfByte = append(cellOfByte, k)
			return
		}
		if fold {
			content = FoldSearch(content)
		}
		text = append(text, content...)
		for range len(content) {
			cellOfByte = append(cellOfByte, k)
		}
	}
	for col, c := range cells {
		add(c.Content, c.Width, col)
	}
	nextCol := len(cells)
	if padSpaces {
		for ; nextCol < width; nextCol++ {
			add(" ", 1, nextCol)
		}
	}
	cols = append(cols, int32(nextCol))
	for at := 0; at <= len(text); {
		idx := bytes.Index(text[at:], qBytes)
		if idx < 0 {
			break
		}
		start := at + idx
		stop := start + len(qBytes)
		if !fn(line, int(cols[cellOfByte[start]]), int(cols[cellOfByte[stop-1]+1])) {
			return false
		}
		at = stop
	}
	return true
}

func oldGridSelection(buf *strings.Builder, cells []uv.Cell, fromCol, endCol int, first, final, wraps bool) {
	lo := 0
	if first {
		lo = fromCol
	}
	hi := len(cells) - 1
	if final && endCol >= 0 && endCol < hi {
		hi = endCol
	}
	if !wraps {
		last := len(cells) - 1
		for last >= 0 && (cells[last].Content == "" || cells[last].Content == " ") {
			last--
		}
		if hi > last {
			hi = last
		}
	}
	for lo > 0 && lo <= hi && cells[lo].Width == 0 && cells[lo].Content == "" && cells[lo-1].Width > 1 {
		lo--
	}
	covered := 0
	for x := lo; x <= hi; x++ {
		c := cells[x]
		if covered > 0 {
			covered--
			if c.Content == "" {
				continue
			}
		}
		if c.Content == "" {
			buf.WriteByte(' ')
			continue
		}
		buf.WriteString(c.Content)
		if c.Width > 1 {
			covered = c.Width - 1
		}
	}
	if !wraps {
		buf.WriteByte('\n')
	}
}

type lineHit struct{ line, start, end int }

func randomMatchText(rng *rand.Rand, n int) string {
	pieces := []string{
		"a", "A", "b", "B", "ab", "aB", " ", " ", "  ", "日", "本", "日本", "é", "É", "e" + string(rune(0x301)),
		"σ", "ς", "Σ", string(rune(0x212a)), "k", "🚀", "✅", "ﬀ", "İ", string(rune(0x200b)), "0", ".",
	}
	var b strings.Builder
	for range n {
		b.WriteString(pieces[rng.IntN(len(pieces))])
	}
	return b.String()
}

func randomHistory(t *testing.T, rng *rand.Rand, width int) *Emulator {
	t.Helper()
	e := NewEmulator(width, 2)
	t.Cleanup(func() { _ = e.Close() })
	for range 120 {
		if rng.IntN(4) == 0 {
			_, _ = e.WriteString("\x1b[3" + string(rune('1'+rng.IntN(7))) + "m")
		}
		if rng.IntN(12) == 0 {
			_, _ = e.WriteString("\x1b[" + string(rune('1'+rng.IntN(9))) + "C")
		}
		_, _ = e.WriteString(randomMatchText(rng, rng.IntN(2*width)))
		if rng.IntN(3) == 0 {
			_, _ = e.WriteString("\x1b[0m")
		}
		_, _ = e.WriteString("\r\n")
	}
	return e
}

func randomCells(rng *rand.Rand, width int) uv.Line {
	contents := []string{"", " ", "a", "B", "日", "é", "Σ", "ab", "\xff", "\xe6\x97", SixelMarker(3, 1, 1)}
	line := make(uv.Line, width)
	for x := range line {
		line[x] = uv.Cell{Content: contents[rng.IntN(len(contents))], Width: rng.IntN(4)}
	}
	return line
}

func textOf(line uv.Line) []TextCell {
	cells := make([]TextCell, len(line))
	for x := range line {
		cells[x] = TextCell{Content: []byte(line[x].Content), Width: line[x].Width}
	}
	return cells
}

func describeRow(line uv.Line) string {
	var b strings.Builder
	for _, c := range line {
		fmt.Fprintf(&b, "[%q %d]", c.Content, c.Width)
	}
	return b.String()
}

func hasMarker(line uv.Line) bool {
	return slices.ContainsFunc(line, func(c uv.Cell) bool { return IsSixelMarker(c.Content) })
}

// TestLineMatcherFindsWhatEachCopyFound runs the shared matcher against the
// three matchers it replaced: the one for stored rows, the one for a window's
// remote rows and the one for a preview. The preview's did not read an image
// cell as a blank, so rows with one are left out for it.
func TestLineMatcherFindsWhatEachCopyFound(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	hits, previews := 0, 0
	for round := range 40000 {
		width := 1 + rng.IntN(24)
		line := randomCells(rng, rng.IntN(width+1))
		cells := textOf(line)
		query := randomMatchText(rng, 1+rng.IntN(2))
		if rng.IntN(20) == 0 {
			query = "\xff"
		}
		caseSensitive := rng.IntN(2) == 0
		q := query
		if !caseSensitive {
			q = FoldSearch(q)
		}
		pad := strings.Contains(q, " ")
		stop := 1 + rng.IntN(4)
		collect := func(out *[]lineHit) func(int, int, int) bool {
			return func(l, a, b int) bool {
				*out = append(*out, lineHit{l, a, b})
				return len(*out) < stop
			}
		}
		m := NewLineMatcher(query, caseSensitive)
		var got, text, window, grid []lineHit
		more := m.Match(round, len(line), width, func(x int) *uv.Cell { return &line[x] }, collect(&got))
		m.matchText(round, width, cells, collect(&text))
		oldMore := oldWindowMatches(round, width, cells, []byte(q), !caseSensitive, pad, collect(&window))
		if !slices.Equal(got, window) || !slices.Equal(text, window) || more != oldMore {
			t.Fatalf("row %s, query %q, case %v: got %v and %v, want %v", describeRow(line), query, caseSensitive, got, text, window)
		}
		if !hasMarker(line) {
			previews++
			oldGridMatches(round, width, line, []byte(q), !caseSensitive, pad, collect(&grid))
			if !slices.Equal(got, grid) {
				t.Fatalf("row %s, query %q, case %v: got %v, want %v", describeRow(line), query, caseSensitive, got, grid)
			}
		}
		hits += len(got)
	}
	if hits < 1000 || previews < 1000 {
		t.Fatalf("the rows gave %d matches and %d previews, too few to compare", hits, previews)
	}
}

// TestWriteSelectedLineWritesWhatEachCopyWrote runs the shared writer against
// the window's and the preview's.
func TestWriteSelectedLineWritesWhatEachCopyWrote(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	for range 40000 {
		line := randomCells(rng, rng.IntN(24))
		wraps, padded := rng.IntN(2) == 0, rng.IntN(2) == 0
		lo, hi := rng.IntN(26)-1, rng.IntN(28)-1
		var got, want strings.Builder
		WriteSelectedLine(&got, line, lo, hi, wraps, padded)
		oldWindowSelection(&want, line, lo, hi, wraps, padded)
		if got.String() != want.String() {
			t.Fatalf("row %s, %d to %d, wraps %v, padded %v: got %q, want %q", describeRow(line), lo, hi, wraps, padded, got.String(), want.String())
		}
		if lo < 0 {
			continue
		}
		got.Reset()
		want.Reset()
		first, final := rng.IntN(2) == 0, rng.IntN(2) == 0
		from, to := 0, -1
		if first {
			from = lo
		}
		if final {
			to = hi
		}
		WriteSelectedLine(&got, line, from, to, wraps, false)
		oldGridSelection(&want, line, lo, hi, first, final, wraps)
		if got.String() != want.String() {
			t.Fatalf("preview row %s, %d to %d, wraps %v: got %q, want %q", describeRow(line), from, to, wraps, got.String(), want.String())
		}
	}
}

// TestHistoryReadsWhatTheOldCodeRead runs the search and the selection of the
// stored history against the code for one stored row that they replaced.
func TestHistoryReadsWhatTheOldCodeRead(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	hits := 0
	for range 60 {
		width := 2 + rng.IntN(30)
		e := randomHistory(t, rng, width)
		sb := e.scrs[0].scrollback
		n := sb.length
		row := func(i int) ([]byte, rowFlag) {
			ci, li := sb.locate(i)
			decoded := -1
			raw, _ := sb.chunkRaw(ci, nil, &decoded)
			var start uint32
			if li > 0 {
				start = sb.chunks[ci].ends[li-1]
			}
			return raw[start:sb.chunks[ci].ends[li]], sb.chunks[ci].wraps[li]
		}
		for range 40 {
			query := randomMatchText(rng, 1+rng.IntN(3))
			caseSensitive := rng.IntN(2) == 0
			q := query
			if !caseSensitive {
				q = FoldSearch(q)
			}
			var got, want []lineHit
			e.SearchScrollback(0, n, query, caseSensitive, func(l, a, b int) bool {
				got = append(got, lineHit{l, a, b})
				return true
			})
			var sc oldMatchScratch
			for i := range n {
				data, _ := row(i)
				oldStoredMatches(&sc, data, []byte(q), i, !caseSensitive, strings.Contains(q, " "), func(l, a, b int) bool {
					want = append(want, lineHit{l, a, b})
					return true
				})
			}
			if !slices.Equal(got, want) {
				t.Fatalf("width %d, query %q, case %v: got %v, want %v", width, query, caseSensitive, got, want)
			}
			hits += len(got)

			from := rng.IntN(n)
			end := min(from+rng.IntN(4), n-1)
			fromCol, endCol := rng.IntN(width+1), rng.IntN(width+2)-1
			var sel strings.Builder
			e.AppendScrollbackSelection(&sel, from, fromCol, end, endCol)
			var old []byte
			for i := from; i <= end; i++ {
				data, f := row(i)
				lo, hi := 0, 1<<30
				if i == from {
					lo = fromCol
				}
				if i == end && endCol >= 0 {
					hi = endCol
				}
				wraps := i < end && f&rowWrapped != 0
				old = oldStoredSelection(old, data, lo, hi, wraps, wraps && f&rowPadded != 0)
			}
			if sel.String() != string(old) {
				t.Fatalf("width %d, %d:%d to %d:%d: got %q, want %q", width, from, fromCol, end, endCol, sel.String(), old)
			}
		}
	}
	if hits < 1000 {
		t.Fatalf("the rows gave %d matches, too few to compare", hits)
	}
}

func benchmarkRemoteRows() []uv.Line {
	rng := rand.New(rand.NewPCG(7, 8))
	rows := make([]uv.Line, 200)
	for i := range rows {
		rows[i] = make(uv.Line, 120)
		for x := range rows[i] {
			rows[i][x] = uv.Cell{Content: string(rune('a' + rng.IntN(26))), Width: 1}
		}
	}
	return rows
}

func BenchmarkLineMatcher(b *testing.B) {
	rows := benchmarkRemoteRows()
	none := func(int, int, int) bool { return true }
	b.Run("shared", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			m := NewLineMatcher("No Such", false)
			var line uv.Line
			cell := func(x int) *uv.Cell { return &line[x] }
			for i := range rows {
				line = rows[i]
				m.Match(i, len(line), len(line), cell, none)
			}
		}
	})
	b.Run("old-window", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var buf []TextCell
			for i, line := range rows {
				buf = buf[:0]
				for x := range line {
					buf = append(buf, TextCell{Content: []byte(line[x].Content), Width: line[x].Width})
				}
				oldWindowMatches(i, len(line), buf, []byte("no such"), true, true, none)
			}
		}
	})
	b.Run("old-preview", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for i, line := range rows {
				oldGridMatches(i, len(line), line, []byte("no such"), true, true, none)
			}
		}
	})
}

func BenchmarkWideStoredRow(b *testing.B) {
	e := NewEmulator(120, 2)
	defer func() { _ = e.Close() }()
	_, _ = e.WriteString(strings.Repeat("\x1b[31mred\x1b[0m plain 日本 ", 6) + "\r\n\r\n\r\n")
	none := func(int, int, int) bool { return true }
	b.Run("shared", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			e.SearchScrollback(0, 1, "日本 r", false, none)
		}
	})
	b.Run("old", func(b *testing.B) {
		sb := e.scrs[0].scrollback
		data := sb.chunks[0].data[:sb.chunks[0].ends[0]]
		b.ReportAllocs()
		for b.Loop() {
			var sc oldMatchScratch
			text, _ := extractSearchLineBytes(nil, data, true, true)
			if bytes.Contains(text, []byte("日本 r")) {
				oldStoredMatches(&sc, data, []byte("日本 r"), 0, true, true, none)
			}
		}
	})
}

func BenchmarkWriteSelectedLine(b *testing.B) {
	rows := benchmarkRemoteRows()
	b.Run("shared", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var buf strings.Builder
			for _, line := range rows {
				WriteSelectedLine(&buf, line, 0, -1, false, false)
			}
		}
	})
	b.Run("old-window", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var buf strings.Builder
			for _, line := range rows {
				oldWindowSelection(&buf, line, 0, -1, false, false)
			}
		}
	})
}

func BenchmarkSelectionInsideOneRow(b *testing.B) {
	e := NewEmulator(120, 2)
	defer func() { _ = e.Close() }()
	_, _ = e.WriteString(strings.Repeat("\x1b[31mred\x1b[0m plain 日本 ", 5) + "\r\n\r\n\r\n")
	b.Run("shared", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var buf strings.Builder
			e.AppendScrollbackSelection(&buf, 0, 3, 0, 60)
		}
	})
	b.Run("old", func(b *testing.B) {
		sb := e.scrs[0].scrollback
		data := sb.chunks[0].data[:sb.chunks[0].ends[0]]
		b.ReportAllocs()
		for b.Loop() {
			var buf strings.Builder
			buf.Grow(len(data) + 1)
			buf.Write(oldStoredSelection(nil, data, 3, 60, false, false))
		}
	})
}
