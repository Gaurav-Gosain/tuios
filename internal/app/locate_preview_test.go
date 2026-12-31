package app

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func locateFolder(tb testing.TB, extra int) string {
	tb.Helper()
	dir := tb.TempDir()
	put := func(name string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			tb.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("one\ntwo in "+name+"\n"), 0o600); err != nil {
			tb.Fatal(err)
		}
	}
	put("top.go")
	put("z/deep/one_test.go")
	put("z/deep/two_test.go")
	for i := range extra {
		put(filepath.Join("m", strconv.Itoa(i/100), strconv.Itoa(i)+".go"))
	}
	return dir
}

func locatePreviewOS(tb testing.TB, dir string) *OS {
	tb.Helper()
	m := benchOS(tb, 1)
	if _, _, err := m.locateRemote([]string{"open", "id", dir, "go test"}); err != nil {
		tb.Fatal(err)
	}
	return m
}

func locateAdd(tb testing.TB, m *OS, path string, line int) func() any {
	tb.Helper()
	_, cmd, err := m.locateRemote([]string{"add", "id", `[{"path":"` + path + `","line":` + strconv.Itoa(line) + `}]`})
	if err != nil {
		tb.Fatal(err)
	}
	if cmd == nil {
		return nil
	}
	return func() any { return cmd() }
}

// TestLocatePreviewLooksOnceForAFile: the search for a file below the folder
// runs in a command and not in the update, once for the row under the cursor
// however many locations come after it. A search that the cursor left behind
// does not run.
func TestLocatePreviewLooksOnceForAFile(t *testing.T) {
	dir := locateFolder(t, 0)
	m := locatePreviewOS(t, dir)
	first := locateAdd(t, m, "one_test.go", 2)
	if first == nil || m.locate.preview.key != "loading" {
		t.Fatalf("the first location starts no preview: %+v", m.locate.preview)
	}
	for i := range 5 {
		if locateAdd(t, m, "two_test.go", i+1) != nil {
			t.Fatal("a location below the cursor starts a new preview")
		}
	}
	m.locatePreviewLoaded(first().(locatePreviewMsg))
	want := filepath.Join(dir, "z/deep/one_test.go")
	if p := m.locate.preview; p.path != want || len(p.lines) != 3 {
		t.Fatalf("the preview is %+v, want %s", p, want)
	}

	m.locate.list.Cursor = 1
	second := m.locatePreviewCmd()
	m.locate.list.Cursor = 0
	back := m.locatePreviewCmd()
	if msg := second(); msg != nil {
		t.Fatalf("a preview that the cursor left gives %+v", msg)
	}
	if err := os.WriteFile(filepath.Join(dir, "a_first"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	late := back().(locatePreviewMsg)
	m.locate.list.Cursor = 1
	m.locatePreviewCmd()
	m.locatePreviewLoaded(late)
	if p := m.locate.preview; p.hit != "two_test.go" || p.key != "loading" {
		t.Fatalf("a late preview of another row shows: %+v", p)
	}
	m.locate.list.Cursor = 0
	m.locatePreviewLoaded(m.locatePreviewCmd()().(locatePreviewMsg))
	if p := m.locate.preview; p.path != want {
		t.Fatalf("back on the first row the preview is %+v", p)
	}

	for _, c := range []struct{ hit, path, problem string }{
		{"top.go", filepath.Join(dir, "top.go"), ""},
		{filepath.Join(dir, "top.go"), filepath.Join(dir, "top.go"), ""},
		{"gone.go", filepath.Join(dir, "gone.go"), "tuios can not read gone.go."},
	} {
		m = locatePreviewOS(t, dir)
		m.locatePreviewLoaded(locateAdd(t, m, c.hit, 1)().(locatePreviewMsg))
		if p := m.locate.preview; p.path != c.path || p.problem != c.problem {
			t.Fatalf("%s: the preview is %+v", c.hit, p)
		}
	}
}

// BenchmarkLocateNewResults: one more location while a file that is not in the
// folder is under the cursor.
func BenchmarkLocateNewResults(b *testing.B) {
	m := locatePreviewOS(b, locateFolder(b, 20_000))
	locateAdd(b, m, "gone.go", 1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		m.locate.rows = m.locate.rows[:1]
		locateAdd(b, m, "gone.go", i+2)
	}
}
