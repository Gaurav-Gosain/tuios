package input

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

type recordingFixture struct {
	name string
	data []byte
}

func loadRealRecordings(t *testing.T) []recordingFixture {
	t.Helper()
	var out []recordingFixture
	matches, err := filepath.Glob(filepath.Join("..", "..", "vt", "testdata", "corpus", "*.bin"))
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(matches)
	for _, m := range matches {
		b, err := os.ReadFile(m)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, recordingFixture{name: filepath.Base(m), data: b})
	}
	rawPath := filepath.Join("..", "..", "vt", "testdata", "claude_title_ghost.raw")
	if b, err := os.ReadFile(rawPath); err == nil && len(b) > 0 {
		out = append(out, recordingFixture{name: "claude_title_ghost.raw", data: b})
	}
	if len(out) == 0 {
		t.Fatal("no real recordings found in vt/testdata")
	}
	return out
}

type searchLine struct {
	text    []byte
	cell    []int32
	cols    []int32
	fold    bool
	scratch []byte
}

func (l *searchLine) reset(fold bool) {
	l.text, l.cell, l.cols = l.text[:0], l.cell[:0], l.cols[:0]
	l.fold = fold
}

func (l *searchLine) add(content []byte, width, col int) {
	if width == 0 {
		return
	}
	k := int32(len(l.cols))
	l.cols = append(l.cols, int32(col))
	if len(content) == 1 && content[0] < utf8.RuneSelf {
		c := content[0]
		if l.fold && 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		l.text = append(l.text, c)
		l.cell = append(l.cell, k)
		return
	}
	if len(content) == 0 || bytes.HasPrefix(content, sixelLead) {
		l.text = append(l.text, ' ')
		l.cell = append(l.cell, k)
		return
	}
	if l.fold {
		l.text = vt.AppendSearchFold(l.text, content)
	} else {
		l.text = append(l.text, content...)
	}
	for len(l.cell) < len(l.text) {
		l.cell = append(l.cell, k)
	}
}

var sixelLead = []byte(vt.SixelMarkerLead)

func (l *searchLine) end(next int) {
	l.cols = append(l.cols, int32(next))
}

var space = []byte{' '}

func (l *searchLine) fromScreen(term terminal.CopyText, y int, fold bool) {
	l.reset(fold)
	width := term.Width()
	for x := range width {
		if c := term.CellAt(x, y); c != nil {
			l.scratch = append(l.scratch[:0], c.Content...)
			l.add(l.scratch, c.Width, x)
		} else {
			l.add(space, 1, x)
		}
	}
	l.end(width)
}

func (l *searchLine) find(query []byte, absLine int, out []terminal.SearchMatch) []terminal.SearchMatch {
	at := 0
	for at <= len(l.text) {
		idx := bytes.Index(l.text[at:], query)
		if idx < 0 {
			break
		}
		start := at + idx
		stop := start + len(query)
		out = append(out, terminal.SearchMatch{
			Line:   absLine,
			StartX: int(l.cols[l.cell[start]]),
			EndX:   int(l.cols[l.cell[stop-1]+1]),
		})
		at = stop
	}
	return out
}

func referenceCopyModeSearch(w *terminal.Window, rawQuery string, caseSensitive bool, maxMatches int) []terminal.SearchMatch {
	if rawQuery == "" {
		return nil
	}
	fold := !caseSensitive
	query := rawQuery
	if fold {
		query = vt.FoldSearch(query)
	}
	q := []byte(query)
	term := w.Text()
	sbLen := w.ScrollbackLen()
	screenH := term.Height()

	var lines [][]terminal.SearchMatch
	total := 0
	var sl searchLine
	for y := screenH - 1; y >= 0 && total < maxMatches; y-- {
		sl.fromScreen(term, y, fold)
		if found := sl.find(q, sbLen+y, nil); len(found) > 0 {
			lines = append(lines, found)
			total += len(found)
		}
	}
	padFor := func(width int) int {
		if strings.Trim(query, " ") == "" {
			return width
		}
		return utf8.RuneCountInString(query)
	}
	var block [][]terminal.SearchMatch
	for end := sbLen; end > 0 && total < maxMatches; {
		from := max(end-searchBlock, 0)
		block = block[:0]
		w.Terminal.ScrollbackText(from, end, func(i, width int, cells []vt.TextCell) bool {
			sl.reset(fold)
			for x := range cells {
				sl.add(cells[x].Content, cells[x].Width, x)
			}
			next := len(cells)
			for pad := padFor(width); next < width && pad > 0; next, pad = next+1, pad-1 {
				sl.add(space, 1, next)
			}
			sl.end(next)
			if found := sl.find(q, i, nil); len(found) > 0 {
				block = append(block, found)
			}
			return true
		})
		for k := len(block) - 1; k >= 0 && total < maxMatches; k-- {
			lines = append(lines, block[k])
			total += len(block[k])
		}
		end = from
	}
	out := make([]terminal.SearchMatch, 0, total)
	for _, l := range slices.Backward(lines) {
		out = append(out, l...)
	}
	return out
}

func referenceExtractVisual(cm *terminal.CopyMode, grid terminal.CopyGrid) string {
	s := shapeOfSelection(cm)
	var text strings.Builder
	for y := s.start.Y; y <= s.end.Y; y++ {
		wraps := !s.block && y < s.end.Y && selectionRowWraps(grid, y)
		var cells []uv.Cell
		sbLen := grid.ScrollbackLen()
		if y < sbLen {
			cells = grid.ScrollbackLine(y)
		} else {
			cells = selectionRowCells(grid, y)
		}
		s.writeRow(&text, y, cells, wraps, wraps && selectionRowPadded(grid, y))
	}
	return strings.TrimRight(text.String(), "\n")
}

func recordingWindow(t *testing.T, data []byte, w, h int) *terminal.Window {
	t.Helper()
	em := vt.NewEmulator(w, h)
	t.Cleanup(func() { _ = em.Close() })
	em.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	for range 3 {
		for off := 0; off < len(data); off += 4096 {
			_, _ = em.Write(data[off:min(off+4096, len(data))])
		}
		_, _ = em.Write([]byte("\r\n"))
	}
	return &terminal.Window{
		ID:       "rec-win",
		Terminal: em,
		Width:    w + 2,
		Height:   h + 2,
		CopyMode: &terminal.CopyMode{Active: true},
	}
}

func TestCopyModeSearchMatchesReferenceOnRecordings(t *testing.T) {
	queries := []struct {
		q  string
		cs bool
	}{
		{"a", false},
		{"e", true},
		{"git", false},
		{"commit", true},
		{"  ", false},
		{"the ", false},
		{"NO_SUCH_NEEDLE_XYZ", false},
		{"日", false},
	}

	for _, rec := range loadRealRecordings(t) {
		t.Run(rec.name, func(t *testing.T) {
			w := recordingWindow(t, rec.data, 60, 18)
			cm := w.CopyMode
			for _, tc := range queries {
				cm.SearchCache = terminal.SearchCache{}
				cm.CaseSensitive = tc.cs
				cm.Search.Set(tc.q)
				executeSearch(cm, w, config.SearchMaxMatchesDefault)
				want := referenceCopyModeSearch(w, tc.q, tc.cs, config.SearchMaxMatchesDefault)
				if !slices.Equal(cm.SearchMatches, want) {
					t.Fatalf("query=%q cs=%v: got %d matches %v, want %d matches %v",
						tc.q, tc.cs, len(cm.SearchMatches), cm.SearchMatches[:min(len(cm.SearchMatches), 5)],
						len(want), want[:min(len(want), 5)])
				}
			}

			cm.SearchCache = terminal.SearchCache{}
			cm.CaseSensitive = false
			for _, prefix := range []string{"c", "co", "com", "comm"} {
				cm.Search.Set(prefix)
				executeSearch(cm, w, config.SearchMaxMatchesDefault)
				want := referenceCopyModeSearch(w, prefix, false, config.SearchMaxMatchesDefault)
				if !slices.Equal(cm.SearchMatches, want) {
					t.Fatalf("incremental %q: got %d matches, want %d", prefix, len(cm.SearchMatches), len(want))
				}
			}
		})
	}
}

func TestVisualCopyMatchesReferenceOnRecordings(t *testing.T) {
	for _, rec := range loadRealRecordings(t) {
		t.Run(rec.name, func(t *testing.T) {
			w := recordingWindow(t, rec.data, 40, 14)
			sbLen := w.ScrollbackLen()
			if sbLen == 0 {
				return
			}
			total := sbLen + w.Terminal.Height()
			cases := []struct {
				name       string
				state      terminal.CopyModeState
				start, end terminal.Position
			}{
				{
					name:  "all-history-line",
					state: terminal.CopyModeVisualLine,
					start: terminal.Position{X: 0, Y: 0},
					end:   terminal.Position{X: 39, Y: sbLen - 1},
				},
				{
					name:  "history-partial-char",
					state: terminal.CopyModeVisualChar,
					start: terminal.Position{X: 3, Y: 0},
					end:   terminal.Position{X: 17, Y: sbLen - 1},
				},
				{
					name:  "single-history-line",
					state: terminal.CopyModeVisualChar,
					start: terminal.Position{X: 2, Y: sbLen / 2},
					end:   terminal.Position{X: 25, Y: sbLen / 2},
				},
				{
					name:  "history-into-screen",
					state: terminal.CopyModeVisualChar,
					start: terminal.Position{X: 4, Y: max(sbLen-10, 0)},
					end:   terminal.Position{X: 20, Y: min(sbLen+5, total-1)},
				},
				{
					name:  "visual-block",
					state: terminal.CopyModeVisualBlock,
					start: terminal.Position{X: 2, Y: 0},
					end:   terminal.Position{X: 18, Y: min(sbLen+3, total-1)},
				},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					cm := w.CopyMode
					cm.State = tc.state
					cm.VisualStart = tc.start
					cm.VisualEnd = tc.end
					got := extractVisualText(cm, w)
					want := referenceExtractVisual(cm, w)
					if got != want {
						t.Fatalf("mismatch (%d vs %d bytes)\ngot:  %q\nwant: %q", len(got), len(want), got[:min(len(got), 200)], want[:min(len(want), 200)])
					}
				})
			}
		})
	}
}

var _ = bytes.Index
var _ = unicode.ToLower
