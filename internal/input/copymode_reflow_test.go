package input

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

type selectionModelRow struct {
	cells     []string
	wrap, pad bool
}

func selectionModelGrid(source []string, width int) ([]selectionModelRow, []terminal.Position) {
	var rows []selectionModelRow
	pos := make([]terminal.Position, len(source))
	row := selectionModelRow{cells: make([]string, width)}
	x := 0
	for i, g := range source {
		if g == "\n" {
			rows = append(rows, row)
			row = selectionModelRow{cells: make([]string, width)}
			x = 0
			continue
		}
		size := 1
		if g == "界" {
			size = 2
		}
		if x+size > width {
			row.wrap, row.pad = true, x < width
			rows = append(rows, row)
			row = selectionModelRow{cells: make([]string, width)}
			x = 0
		}
		pos[i] = terminal.Position{X: x, Y: len(rows)}
		row.cells[x] = g
		x += size
	}
	return append(rows, row), pos
}

func TestSelectionReflow(t *testing.T) {
	rng := rand.New(rand.NewPCG(1222, 141))
	for trace := 0; trace < 16; trace++ {
		source := []string{"0", "\n", "1", "\n", "2", "\n", "a", "b", "c", "d", "界", "e\u0301", "\n", "\n", "Q", "\n", "!", "\n", "Z"}
		if trace%2 == 1 {
			source = append(source[:10], source[11:]...)
		}
		start, end := 9+rng.IntN(2), len(source)-5
		if trace%4 < 2 {
			start, end = end, start
		}
		widths := []int{5, 7, 4, 5}
		widths = append(widths, 4+rng.IntN(4), 4+rng.IntN(4))
		t.Run(fmt.Sprintf("pcg1222_141_%02d", trace), func(t *testing.T) {
			checkSelectionReflow(t, source, 6, 1+trace%2, start, end, widths)
		})
	}
	t.Run("single", func(t *testing.T) {
		checkSelectionReflow(t, []string{"a", "b", "c", "\n", "Z"}, 2, 0, 2, 2, []int{3, 2})
	})
}

func checkSelectionReflow(t *testing.T, source []string, height, top, start, end int, widths []int) {
	t.Helper()
	width := widths[0]
	v := vt.NewWithScrollback(width, height, 100)
	defer v.Close()
	w := &terminal.Window{Terminal: v, Tiled: true, Width: width, Height: height}
	text := strings.Join(source, "")
	if _, err := v.Write([]byte(strings.ReplaceAll(text, "\n", "\r\n"))); err != nil {
		t.Fatal(err)
	}
	w.EnterCopyMode()
	cm := w.CopyMode
	rows, pos := selectionModelGrid(source, width)
	first, last := -1, -1
	check := func(step string) {
		t.Helper()
		want := ""
		if first >= 0 {
			want = strings.Join(source[min(first, last):max(first, last)+1], "")
		}
		got, read := windowSelection(w)
		if read != nil {
			t.Fatal("unexpected deferred read")
		}
		if got != want {
			t.Errorf("%s width %d selection %q, want %q", step, width, got, want)
		}
		n := w.ScrollbackLen()
		if n+height != len(rows) || v.Width() != width || v.Height() != height {
			t.Fatalf("%s grid %dx%d, want %dx%d", step, v.Width(), n+v.Height(), width, len(rows))
		}
		if n-w.ScrollOffset() != top || cm.ScrollOffset != n-top {
			t.Errorf("%s viewport %d, copy offset %d, want %d and %d", step, n-w.ScrollOffset(), cm.ScrollOffset, top, n-top)
		}
		var original strings.Builder
		for y, row := range rows {
			cells := selectionRowCells(w, y)
			wrap, pad := selectionRowWraps(w, y), selectionRowPadded(w, y)
			if wrap != row.wrap || pad != row.pad {
				t.Errorf("%s row %d wrap/pad %t/%t, want %t/%t", step, y, wrap, pad, row.wrap, row.pad)
			}
			for x, c := range cells {
				if c.Content != "" && c.Content != " " {
					original.WriteString(c.Content)
				}
				if x >= width && c.Content != "" && c.Content != " " {
					t.Errorf("%s row %d extra glyph %q", step, y, c.Content)
				}
			}
			if !wrap && y < len(rows)-1 {
				original.WriteByte('\n')
			}
			for x, g := range row.cells {
				actual := ""
				if x < len(cells) {
					c := cells[x]
					if c.Content != " " {
						actual = c.Content
					}
					if g == "界" && c.Width != 2 || x > 0 && row.cells[x-1] == "界" && c.Width != 0 {
						t.Errorf("%s cell %d,%d width %d", step, x, y, c.Width)
					}
				}
				if actual != g {
					t.Errorf("%s cell %d,%d %q, want %q", step, x, y, actual, g)
				}
			}
		}
		if original.String() != text {
			t.Errorf("%s source %q, want %q", step, original.String(), text)
		}
		if first >= 0 && (cm.VisualStart != pos[first] || cm.VisualEnd != pos[last] || cm.CursorX != pos[last].X || cm.CursorY != pos[last].Y-top) {
			t.Errorf("%s endpoints %v..%v cursor %d,%d, want %v..%v top %d", step, cm.VisualStart, cm.VisualEnd, cm.CursorX, cm.CursorY, pos[first], pos[last], top)
		}
	}
	target := top
	top = len(rows) - height
	check("write")
	if top != target {
		top = target
		cm.ScrollOffset = len(rows) - height - top
		w.SetScrollOffset(cm.ScrollOffset)
		w.RecordScrollAnchor()
		check("scroll")
	}
	first, last = start, start
	cm.CursorX, cm.CursorY = pos[start].X, pos[start].Y-top
	enterVisualChar(cm, w)
	w.RecordScrollAnchor()
	check("start")
	if start != end {
		last = end
		cm.CursorX, cm.CursorY = pos[end].X, pos[end].Y-top
		updateVisualEnd(cm, w)
		check("extend")
	}
	for i, next := range widths[1:] {
		width = next
		rows, pos = selectionModelGrid(source, width)
		w.ResizeVisual(width, height)
		w.ApplyScrollAnchor()
		check(fmt.Sprintf("resize %d", i+1))
	}
}

func TestSelectionReflowSeam(t *testing.T) {
	checkSelectionReflow(t, []string{"a", "界", "\n", "Z"}, 2, 0, 1, 1, []int{2, 3, 2})
}

func TestSelectionReflowTrim(t *testing.T) {
	for _, sel := range []struct {
		name, text   string
		height, x, y int
		before, want string
	}{
		{"lost", "s\r\nabcd\r\nZ", 2, 0, 0, "s", ""},
		{"kept", "s\r\nabcd\r\nZ", 2, 3, 1, "d", "d"},
		{"shorter", "s\r\na\r\nb\r\nZ", 3, 0, 0, "s", ""},
	} {
		t.Run(sel.name, func(t *testing.T) {
			v := vt.NewWithScrollback(4, sel.height, 1)
			defer v.Close()
			if _, err := v.Write([]byte(sel.text)); err != nil {
				t.Fatal(err)
			}
			w := &terminal.Window{Terminal: v, Tiled: true, Width: 4, Height: sel.height}
			w.EnterCopyMode()
			cm := w.CopyMode
			cm.ScrollOffset = 1
			w.SetScrollOffset(1)
			cm.CursorX, cm.CursorY = sel.x, sel.y
			enterVisualChar(cm, w)
			w.RecordScrollAnchor()
			before, read := windowSelection(w)
			if read != nil || before != sel.before || w.ScrollbackLen() != 1 {
				t.Fatalf("setup %q history %d", before, w.ScrollbackLen())
			}
			w.HoldAnnouncements()
			w.Resize(2, 2)
			w.ApplyScrollAnchor()
			got, read := windowSelection(w)
			if read != nil || got != sel.want || w.HasSelection() != (sel.want != "") || w.ScrollbackLen() != 1 {
				t.Fatalf("resize %q, active %t, history %d, want %q", got, w.HasSelection(), w.ScrollbackLen(), sel.want)
			}
		})
	}
}

func TestSelectionFollowsTheSizeOfTheDaemon(t *testing.T) {
	text := "The harbour wakes before the town does. Gulls circle the fish market, and a small red boat turns slowly into the wind."
	for _, tc := range []struct {
		name          string
		lines, after  int
		history, drop int
		applyEach     bool
		older         bool
	}{
		{"screen", 0, 0, 100, 0, true, false},
		{"history", 30, 0, 100, 0, true, false},
		{"two sizes in one update", 30, 0, 100, 0, false, false},
		{"output after the size", 30, 12, 100, 0, false, false},
		{"full history", 30, 12, 34, 0, false, false},
		{"older rows in the daemon", 80, 0, 34, 0, true, true},
		{"older rows and later output", 80, 12, 34, 0, false, true},
		{"rows gone", 0, 80, 30, 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := terminal.NewDaemonWindow("reflow", "pane", 0, 0, 60, 12, 0, "pty-reflow", nil, tc.history)
			t.Cleanup(w.Close)
			w.Tiled = true
			w.SetStreamOwnsSize(true)
			w.SetHistorySource(func(int64, int) (*snapshot.HistoryPage, error) { return nil, nil })
			if tc.older {
				w.LockIO()
				w.NoteDaemonHistory(0, 0, true)
				w.UnlockIO()
			}
			var told []terminal.Position
			w.DaemonResizeFunc = func(width, height int) error {
				told = append(told, terminal.Position{X: width, Y: height})
				return nil
			}
			w.Resize(60, 12)
			w.ResizeFromStream(told[0].X, told[0].Y)
			for i := range tc.lines {
				fmt.Fprintf(streamWriter{w}, "line %d\r\n", i)
			}
			w.WriteOutputAsync([]byte(text))
			w.DrainPendingOutput()
			w.EnterCopyMode()
			cm := w.CopyMode
			w.RLockIO()
			if older := w.ScrollbackLen() > w.Terminal.ScrollbackLen(); older != tc.older {
				t.Fatalf("rows only in the daemon: %v", older)
			}
			y := w.ScrollbackLen() - w.Terminal.ScrollbackLen()
			for !strings.Contains(windowRow(w, y), "turns") {
				y++
			}
			x := strings.Index(windowRow(w, y), "turns")
			top := w.ScrollbackLen() - w.ScrollOffset()
			cm.CursorX, cm.CursorY = x, y-top
			enterVisualChar(cm, w)
			cm.CursorX = x + len("turns slowly") - 1
			updateVisualEnd(cm, w)
			w.RUnlockIO()
			w.RecordScrollAnchor()
			if got, _ := windowSelection(w); got != "turns slowly" {
				t.Fatalf("setup %q", got)
			}
			told = nil
			for _, width := range []int{37, 81, 44} {
				if tc.applyEach {
					w.ResizeFromStream(width, 12)
					w.DrainPendingOutput()
					w.Resize(width, 12)
					told = nil
					w.ApplyScrollAnchor()
					w.RecordScrollAnchor()
					if got, _ := windowSelection(w); got != "turns slowly" {
						t.Fatalf("width %d selection %q", width, got)
					}
				} else {
					w.Resize(width, 12)
				}
			}
			for i, size := range told {
				w.ResizeFromStream(size.X, size.Y)
				for j := range tc.after {
					fmt.Fprintf(streamWriter{w}, "\r\nafter %d %d", i, j)
				}
			}
			w.DrainPendingOutput()
			w.ApplyScrollAnchor()
			want := "turns slowly"
			if tc.drop != 0 {
				want = ""
			}
			if got, _ := windowSelection(w); got != want {
				t.Fatalf("selection %q, want %q", got, want)
			}
		})
	}
}

type streamWriter struct{ w *terminal.Window }

func (s streamWriter) Write(b []byte) (int, error) {
	s.w.WriteOutputAsync(append([]byte(nil), b...))
	return len(b), nil
}

func windowRow(w *terminal.Window, y int) string {
	var row strings.Builder
	for _, c := range selectionRowCells(w, y) {
		row.WriteString(c.Content)
	}
	return row.String()
}
