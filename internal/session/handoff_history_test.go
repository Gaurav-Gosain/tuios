package session

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func testHistoryStore(t *testing.T) *historyStore {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "manifest")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	s := newHistoryStore(f, 1, 1)
	s.budget = 64 << 20
	return s
}

func historyFixture(t *testing.T) *PTY {
	t.Helper()
	term := vt.NewEmulator(19, 5)
	term.SetScrollbackMaxLines(4000)
	p := &PTY{terminal: term, marks: vt.NewSemanticMarkerList(100)}
	t.Cleanup(func() { _ = term.Close(); p.kittyReplay.close() })
	var b strings.Builder
	for i := range 2400 {
		fmt.Fprintf(&b, "\x1b[38;2;42;63;99m%04d\x1b[m\x1b]8;id=test;https://example.org\x1b\\abcdefghijklmn界\x1b]8;;\x1b\\\r\n", i)
	}
	_, _ = term.Write([]byte(b.String()))
	return p
}

func TestHandoffHistory(t *testing.T) {
	for _, what := range []string{"trim", "flood", "clear", "refill", "resize", "alternate", "partial", "corrupt", "no space"} {
		t.Run(what, func(t *testing.T) {
			s, p := testHistoryStore(t), historyFixture(t)
			src := p.terminal
			if what == "no space" {
				s.budget = 0
			}
			old := s.stage(p)
			if what != "no space" && len(old.pages) < 2 {
				t.Fatalf("staged %d pages", len(old.pages))
			}
			before := s.used.Load()
			switch what {
			case "trim":
				_, _ = src.Write([]byte(strings.Repeat("added\r\n", 137)))
			case "flood":
				_, _ = src.Write([]byte(strings.Repeat("more\r\n", 5400)))
			case "clear", "refill":
				src.ClearScrollback()
				if what == "refill" {
					_, _ = src.Write([]byte(strings.Repeat("new\r\n", 1800)))
				}
			case "resize":
				src.Resize(22, 7)
				p.vtResizes++
			case "alternate":
				_, _ = src.Write([]byte("\x1b[?1049hALT"))
			case "partial":
				old.pages = old.pages[:1]
			case "corrupt":
				if err := s.file.Truncate(0); err != nil {
					t.Fatal(err)
				}
			}
			p.marks.Add(vt.SemanticMarker{Type: vt.MarkerPromptStart, AbsLine: 5})
			p.marks.Add(vt.SemanticMarker{Type: vt.MarkerCommandStart, AbsLine: src.ScrollbackLen() + 1})
			p.shell.PromptLine = 12
			p.shell.History = []shellCommandRecord{{PromptOrigin: 12}}
			rec := handoffPane{Width: src.Width(), Height: src.Height()}
			rec.State, rec.Live = p.handoffCapture()
			rec.History = s.finish(p, old)
			if what == "trim" && (s.used.Load() <= before || len(rec.History.Pages) != len(old.pages)+1) {
				t.Fatal("expected a single new page")
			}
			var got handoffPane
			transferExitRecord(t, rec, &got)
			dst := vt.NewEmulator(src.Width(), src.Height())
			dst.SetScrollbackMaxLines(4000)
			defer dst.Close()
			got.restoreHistory(s.file, dst, 4000, time.Now().Add(time.Minute))
			got.applyState(dst)
			want := src.ScrollbackLen()
			switch what {
			case "corrupt", "no space":
				want = handoffHistoryRows
			case "partial":
				want = handoffHistoryRows + historyPageRows
			}
			if n := dst.ScrollbackLen(); n != want {
				t.Fatalf("got %d history rows, want %d", n, want)
			}
			if got.Live.Shell.PromptLine != 12-(src.ScrollbackLen()-want) || got.Live.Shell.History[0].PromptOrigin != got.Live.Shell.PromptLine {
				t.Fatal("shell prompt moved")
			}
			if want == src.ScrollbackLen() && !reflect.DeepEqual(got.Live.Marks, p.marks.All()) {
				t.Fatalf("marks changed: %v", got.Live.Marks)
			}
			if got.Live.Marks[len(got.Live.Marks)-1].AbsLine != want+1 {
				t.Fatal("screen mark moved")
			}
			check := func() {
				t.Helper()
				a, _ := src.ScrollbackBase()
				b, _ := dst.ScrollbackBase()
				if a+int64(src.ScrollbackLen()) != b+int64(dst.ScrollbackLen()) {
					t.Fatal("row numbers changed")
				}
				for i := range dst.ScrollbackLen() {
					j := src.ScrollbackLen() - dst.ScrollbackLen() + i
					w, _ := src.ScrollbackSoftWrapped(j)
					g, _ := dst.ScrollbackSoftWrapped(i)
					if w != g || src.ScrollbackPadded(j) != dst.ScrollbackPadded(i) || !reflect.DeepEqual(src.ScrollbackLine(j), dst.ScrollbackLine(i)) {
						t.Fatalf("row %d differs from source row %d", i, j)
					}
				}
			}
			check()
			if what == "alternate" {
				if !dst.IsAltScreen() {
					t.Fatal("lost alternate screen")
				}
				for _, term := range []vt.Terminal{src, dst} {
					_, _ = term.Write([]byte("\x1b[?1049l"))
				}
			}
			if want == src.ScrollbackLen() {
				src.Resize(13, 9)
				dst.Resize(13, 9)
				if src.ScrollbackLen() != dst.ScrollbackLen() {
					t.Fatalf("after resize got %d history rows, want %d (cursors %v and %v)", dst.ScrollbackLen(), src.ScrollbackLen(), dst.CursorPosition(), src.CursorPosition())
				}
				check()
			}
			dst.ClearScrollback()
			if dst.ScrollbackLen() != 0 {
				t.Fatal("history survived clear")
			}
		})
	}
}

func TestHandoffHistoryLegacyTail(t *testing.T) {
	p := historyFixture(t)
	s := testHistoryStore(t)
	old := s.stage(p)
	rec := handoffPane{History: s.finish(p, old)}
	rec.State, rec.Live = p.handoffCapture()
	var legacy struct {
		State *snapshot.State
		Live  handoffLive
	}
	transferExitRecord(t, rec, &legacy)
	dst := vt.NewEmulator(19, 5)
	dst.SetScrollbackMaxLines(4000)
	defer dst.Close()
	ApplyTerminalState(dst, legacy.State)
	if dst.ScrollbackLen() != handoffHistoryRows {
		t.Fatal("legacy tail missing")
	}
}

func TestHandoffHistoryHeadroom(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "parent", "child")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for path, value := range map[string]string{"parent/memory.max": "104857600", "parent/memory.current": "52428800", "parent/child/memory.max": "max"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if left := historyHeadroom(root, "parent/child"); left != 25<<20 {
		t.Fatalf("available %d bytes", left)
	}
}

func TestHandoffHistoryNumbersAcrossBackends(t *testing.T) {
	for _, route := range []string{"selected to selected", "selected to Go", "Go to selected"} {
		t.Run(route, func(t *testing.T) {
			makeTerm := func(pure bool) vt.Terminal {
				if pure {
					e := vt.NewEmulator(30, 4)
					e.SetScrollbackMaxLines(1800)
					return e
				}
				return vt.NewWithScrollback(30, 4, 1800)
			}
			src, dst := makeTerm(route == "Go to selected"), makeTerm(route == "selected to Go")
			defer src.Close()
			defer dst.Close()
			store := testHistoryStore(t)
			p := &PTY{terminal: src, marks: vt.NewSemanticMarkerList(100)}
			defer p.kittyReplay.close()
			_, _ = src.Write([]byte(strings.Repeat("old\r\n", 2300)))
			old := store.stage(p)
			_, _ = src.Write([]byte("new\r\n\x1b[?1049hALT"))
			rec := handoffPane{Width: 30, Height: 4}
			rec.State, rec.Live = p.handoffCapture()
			rec.History = store.finish(p, old)
			var got handoffPane
			transferExitRecord(t, rec, &got)
			got.restoreHistory(store.file, dst, 1800, time.Now().Add(time.Minute))
			got.applyState(dst)
			if !dst.IsAltScreen() || dst.ScrollbackLen() != 1800 {
				t.Fatalf("alternate %v, history %d", dst.IsAltScreen(), dst.ScrollbackLen())
			}
			for _, term := range []vt.Terminal{src, dst} {
				_, _ = term.Write([]byte("\x1b[?1049l\r\n\r\n\r\n"))
				base, ok := term.ScrollbackBase()
				if !ok || base != 501 || strings.TrimSpace(term.ScrollbackLine(1799).String()) != "new" {
					t.Fatalf("base %d, numbered %v, last row %q", base, ok, term.ScrollbackLine(1799).String())
				}
			}
		})
	}
}
