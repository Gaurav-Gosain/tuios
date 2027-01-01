package input

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

func newColoredCopyWindow(cols, rows, seed int) *terminal.Window {
	e := vt.NewEmulator(cols, rows)
	var b strings.Builder
	for y := range rows {
		fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;18;20;28mrow %03d seed %02d alpha beta gamma delta token-%03d\x1b[0m",
			(y*7+seed*13)%200+40, (y*11+seed*5)%200+40, (y*3+seed*17)%200+40, y, seed, y)
		for x := 55; x < cols-1; x++ {
			b.WriteByte(byte('a' + (x+y+seed)%26))
		}
		if y+1 < rows {
			b.WriteString("\r\n")
		}
	}
	_, _ = e.Write([]byte(b.String()))
	return &terminal.Window{
		ID:       fmt.Sprintf("w-%d", seed),
		Width:    cols + 2,
		Height:   rows + 2,
		Terminal: e,
	}
}

type cellAtOnlyText struct{ terminal.CopyText }

type cellAtOnlyGrid struct {
	terminal.CopyGrid
	text cellAtOnlyText
}

func (g cellAtOnlyGrid) Text() terminal.CopyText { return g.text }

func wrapCellAtOnly(w *terminal.Window) terminal.CopyGrid {
	return cellAtOnlyGrid{CopyGrid: w, text: cellAtOnlyText{CopyText: w.Text()}}
}

func TestCopyModeMirrorFreeParityOnRecordedStreams(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "vt", "testdata", "corpus", "*.bin"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("glob corpus: %v (%d)", err, len(paths))
	}
	raw := filepath.Join("..", "..", "vt", "testdata", "claude_title_ghost.raw")
	if _, err := os.Stat(raw); err == nil {
		paths = append(paths, raw)
	}

	check := func(name string, data []byte) {
		t.Helper()
		newE := vt.NewEmulator(120, 40)
		refE := vt.NewEmulator(120, 40)
		_, _ = newE.Write(data)
		_, _ = refE.Write(data)
		newW := &terminal.Window{ID: "new", Width: 122, Height: 42, Terminal: newE}
		refW := &terminal.Window{ID: "ref", Width: 122, Height: 42, Terminal: refE}
		refGrid := wrapCellAtOnly(refW)

		queries := []struct {
			q  string
			cs bool
		}{
			{"a", false},
			{"a", true},
			{"the ", false},
			{"   ", false},
			{"日", false},
			{"commit", false},
			{"--", true},
		}
		for _, qc := range queries {
			cmNew := &terminal.CopyMode{Active: true, CaseSensitive: qc.cs}
			cmNew.Search.Set(qc.q)
			cmRef := &terminal.CopyMode{Active: true, CaseSensitive: qc.cs}
			cmRef.Search.Set(qc.q)
			executeSearch(cmNew, newW, 1000)
			executeSearch(cmRef, refGrid, 1000)
			if len(cmNew.SearchMatches) != len(cmRef.SearchMatches) {
				t.Fatalf("%s query %q cs=%v: matches %d != %d", name, qc.q, qc.cs, len(cmNew.SearchMatches), len(cmRef.SearchMatches))
			}
			for i := range cmRef.SearchMatches {
				if cmNew.SearchMatches[i] != cmRef.SearchMatches[i] {
					t.Fatalf("%s query %q cs=%v match[%d]: got %+v, want %+v", name, qc.q, qc.cs, i, cmNew.SearchMatches[i], cmRef.SearchMatches[i])
				}
			}
		}

		for y := range newE.Height() {
			if got, want := extractScreenLineText(newW.Text(), y), extractScreenLineText(refGrid.Text(), y); got != want {
				t.Fatalf("%s screen line %d: got %q, want %q", name, y, got, want)
			}
			gotC := getScreenLineCells(newW.Text(), y)
			wantC := getScreenLineCells(refGrid.Text(), y)
			if len(gotC) != len(wantC) {
				t.Fatalf("%s screen cells %d len %d != %d", name, y, len(gotC), len(wantC))
			}
			for x := range wantC {
				if gotC[x] != wantC[x] {
					t.Fatalf("%s screen cell (%d,%d): got %+v, want %+v", name, x, y, gotC[x], wantC[x])
				}
			}
		}

		sbLen := newW.ScrollbackLen()
		for _, state := range []terminal.CopyModeState{
			terminal.CopyModeVisualChar,
			terminal.CopyModeVisualLine,
			terminal.CopyModeVisualBlock,
		} {
			cmNew := &terminal.CopyMode{
				Active:      true,
				State:       state,
				VisualStart: terminal.Position{X: 3, Y: sbLen},
				VisualEnd:   terminal.Position{X: 80, Y: sbLen + 20},
			}
			cmRef := *cmNew
			got := extractVisualText(cmNew, newW)
			want := extractVisualText(&cmRef, refGrid)
			if got != want {
				t.Fatalf("%s visual state %v: got %q, want %q", name, state, got, want)
			}
		}

		for _, dir := range []int{1, -1} {
			cmNew := &terminal.CopyMode{Active: true, CursorX: 10, CursorY: 5}
			cmRef := *cmNew
			findCharOnLine(cmNew, newW, 'e', dir, false)
			findCharOnLine(&cmRef, refGrid, 'e', dir, false)
			if cmNew.CursorX != cmRef.CursorX || cmNew.CursorY != cmRef.CursorY {
				t.Fatalf("%s findChar dir=%d: got (%d,%d), want (%d,%d)", name, dir, cmNew.CursorX, cmNew.CursorY, cmRef.CursorX, cmRef.CursorY)
			}
			if got, want := firstNonBlankCol(cmNew, newW), firstNonBlankCol(&cmRef, refGrid); got != want {
				t.Fatalf("%s firstNonBlankCol: got %d, want %d", name, got, want)
			}
			if got, want := lastTextCol(cmNew, newW), lastTextCol(&cmRef, refGrid); got != want {
				t.Fatalf("%s lastTextCol: got %d, want %d", name, got, want)
			}
		}
	}

	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		check(filepath.Base(path), data)
	}

	var syn strings.Builder
	for i := range 30 {
		fmt.Fprintf(&syn, "\x1b[38;2;200;100;50mline %02d 日本語 e\u0301 👨‍👩‍👧‍👦 the quick brown fox\x1b[0m\r\n", i)
	}
	check("synthetic-unicode", []byte(syn.String()))
}

func TestCopyModeMirrorFreeLiveHeap(t *testing.T) {
	const panes = 20
	wins := make([]*terminal.Window, panes)
	for i := range panes {
		wins[i] = newColoredCopyWindow(200, 55, i)
	}
	runtime.GC()
	runtime.GC()
	var m0 runtime.MemStats
	runtime.ReadMemStats(&m0)

	for _, w := range wins {
		cm := &terminal.CopyMode{Active: true}
		cm.Search.Set("token-042")
		executeSearch(cm, w, 1000)
		cm.State = terminal.CopyModeVisualChar
		cm.VisualStart = terminal.Position{X: 0, Y: 0}
		cm.VisualEnd = terminal.Position{X: 199, Y: 54}
		_ = extractVisualText(cm, w)
		findCharOnLine(cm, w, 't', 1, false)
		_ = firstNonBlankCol(cm, w)
		_ = lastTextCol(cm, w)
		for y := range 55 {
			_ = extractScreenLineText(w.Text(), y)
		}
	}
	runtime.GC()
	runtime.GC()
	var m1 runtime.MemStats
	runtime.ReadMemStats(&m1)
	runtime.KeepAlive(wins)

	beforeKB := int64(m0.HeapAlloc) / 1024
	afterKB := int64(m1.HeapAlloc) / 1024
	t.Logf("20 panes copy mode HeapAlloc KB: before=%d after=%d delta=%+d", beforeKB, afterKB, afterKB-beforeKB)
	if afterKB-beforeKB > 256 {
		t.Fatalf("copy mode retained %+d KB across %d panes (row mirrors leaked)", afterKB-beforeKB, panes)
	}
}

func BenchmarkCopyModeSearch(b *testing.B) {
	b.Run("first-search-vt", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			b.StopTimer()
			w := newColoredCopyWindow(200, 55, 1)
			cm := &terminal.CopyMode{Active: true}
			cm.Search.Set("token-042")
			b.StartTimer()
			executeSearch(cm, w, 1000)
			if len(cm.SearchMatches) != 1 {
				b.Fatalf("matches=%d", len(cm.SearchMatches))
			}
		}
	})
	b.Run("steady-search-vt", func(b *testing.B) {
		w := newColoredCopyWindow(200, 55, 1)
		cm := &terminal.CopyMode{Active: true}
		cm.Search.Set("token-042")
		executeSearch(cm, w, 1000)
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			cm.SearchCache.Valid = false
			executeSearch(cm, w, 1000)
			if len(cm.SearchMatches) != 1 {
				b.Fatalf("matches=%d", len(cm.SearchMatches))
			}
		}
	})
	b.Run("steady-search-fallback", func(b *testing.B) {
		w := newColoredCopyWindow(200, 55, 1)
		g := wrapCellAtOnly(w)
		cm := &terminal.CopyMode{Active: true}
		cm.Search.Set("token-042")
		executeSearch(cm, g, 1000)
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			cm.SearchCache.Valid = false
			executeSearch(cm, g, 1000)
			if len(cm.SearchMatches) != 1 {
				b.Fatalf("matches=%d", len(cm.SearchMatches))
			}
		}
	})
}

func BenchmarkCopyModeVisualYank(b *testing.B) {
	b.Run("first-yank-vt", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			b.StopTimer()
			w := newColoredCopyWindow(200, 55, 1)
			cm := &terminal.CopyMode{
				Active:      true,
				State:       terminal.CopyModeVisualChar,
				VisualStart: terminal.Position{X: 0, Y: 0},
				VisualEnd:   terminal.Position{X: 199, Y: 54},
			}
			b.StartTimer()
			got := extractVisualText(cm, w)
			if len(got) == 0 {
				b.Fatal("empty yank")
			}
		}
	})
	b.Run("steady-yank-vt", func(b *testing.B) {
		w := newColoredCopyWindow(200, 55, 1)
		cm := &terminal.CopyMode{
			Active:      true,
			State:       terminal.CopyModeVisualChar,
			VisualStart: terminal.Position{X: 0, Y: 0},
			VisualEnd:   terminal.Position{X: 199, Y: 54},
		}
		_ = extractVisualText(cm, w)
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			got := extractVisualText(cm, w)
			if len(got) == 0 {
				b.Fatal("empty yank")
			}
		}
	})
	_ = uv.EmptyCell
}
