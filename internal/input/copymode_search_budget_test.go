package input

import (
	"fmt"
	"runtime"
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

// TestCopyModeSearchKeyBudget holds one key typed into the copy-mode search
// prompt to a memory budget on a full 207-column pane. Each key searches the
// whole buffer, and decoding every history line into cells to do it
// allocated 270 MB a key. The budget is in bytes, which do not depend on the
// machine's speed.
func TestCopyModeSearchKeyBudget(t *testing.T) {
	em := vt.NewEmulator(207, 55)
	t.Cleanup(func() { _ = em.Close() })
	em.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	for i := range vt.DefaultScrollbackSize + 100 {
		fmt.Fprintf(em, "\x1b[32m[%5d]\x1b[0m CC src/module_%03d/file.c -o build/obj/%x.o -O2 -Wall\r\n", i, i%97, i*2654435761)
	}
	w := &terminal.Window{Terminal: em, Width: 209, Height: 57, CopyMode: &terminal.CopyMode{Active: true}}
	cm := w.CopyMode
	cm.Search.Set("module_042/")
	allocated := func() uint64 {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.TotalAlloc
	}
	before := allocated()
	executeSearch(cm, w, config.SearchMaxMatchesDefault)
	used := allocated() - before
	if len(cm.SearchMatches) < 100 {
		t.Fatalf("the search found %d matches, want one per 97 lines", len(cm.SearchMatches))
	}
	const budget = 4 << 20
	if used > budget {
		t.Fatalf("one search key allocated %.1f MB, the budget is %d MB", float64(used)/(1<<20), budget>>20)
	}
}

func TestNarrowSearchReadsCompressedHistoryInBlocks(t *testing.T) {
	em := vt.NewEmulator(100, 5)
	t.Cleanup(func() { _ = em.Close() })
	for i := range 6000 {
		fmt.Fprintf(em, "build output repeated across lines %04d target-%d\r\n", i, i%10)
	}
	w := &terminal.Window{Terminal: em, Width: 102, Height: 7, CopyMode: &terminal.CopyMode{Active: true}}
	cm := w.CopyMode
	cm.Search.Set("target-3")
	executeSearch(cm, w, config.SearchMaxMatchesDefault)
	if len(cm.SearchMatches) != 600 || cm.SearchCache.Capped {
		t.Fatal("the first query must find all 600 lines")
	}
	cm.Search.Set("target-3 ")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	executeSearch(cm, w, config.SearchMaxMatchesDefault)
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 4<<20 {
		t.Fatalf("narrowing the search allocated %d bytes", used)
	}
	got := cm.SearchMatches
	cm.SearchCache = terminal.SearchCache{}
	executeSearch(cm, w, config.SearchMaxMatchesDefault)
	if len(got) != 600 || !slices.Equal(got, cm.SearchMatches) {
		t.Fatalf("the narrowed search found %d matches and the full search found %d", len(got), len(cm.SearchMatches))
	}
}

func TestCopyModeSearchTypingMatchesFullSearch(t *testing.T) {
	em := vt.NewEmulator(120, 8)
	t.Cleanup(func() { _ = em.Close() })
	em.SetScrollbackMaxLines(3000)
	for i := range 3700 {
		fmt.Fprintf(em, "\x1b[32m[%04d]\x1b[0m foo_bar_%02d 界 foo_bar_%02d baz\r\n", i, i%37, (i+1)%37)
	}
	w := &terminal.Window{Terminal: em, Width: 122, Height: 10, CopyMode: &terminal.CopyMode{Active: true}}
	for _, cs := range []bool{false, true} {
		for _, limit := range []int{50, 200, 1000} {
			cm := &terminal.CopyMode{Active: true, CaseSensitive: cs}
			w.CopyMode = cm
			const query = "foo_bar_17"
			for n := 1; n <= len(query); n++ {
				q := query[:n]
				cm.Search.Set(q)
				executeSearch(cm, w, limit)
				got := slices.Clone(cm.SearchMatches)
				gotCapped := cm.SearchCache.Capped

				fresh := &terminal.CopyMode{Active: true, CaseSensitive: cs}
				w.CopyMode = fresh
				fresh.Search.Set(q)
				executeSearch(fresh, w, limit)
				w.CopyMode = cm
				if !slices.Equal(got, fresh.SearchMatches) || gotCapped != fresh.SearchCache.Capped {
					t.Fatalf("cs=%v limit=%d q=%q: got (%d, capped=%v) want (%d, capped=%v)",
						cs, limit, q, len(got), gotCapped, len(fresh.SearchMatches), fresh.SearchCache.Capped)
				}
			}
		}
	}
}
