package session

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

func buildFileFindBenchTree(tb testing.TB, dirs, filesPerDir int) string {
	tb.Helper()
	root := tb.TempDir()
	for d := range dirs {
		sub := filepath.Join(root, fmt.Sprintf("pkg_%03d", d), fmt.Sprintf("sub_%02d", d%10))
		if err := os.MkdirAll(sub, 0o755); err != nil {
			tb.Fatal(err)
		}
		for f := range filesPerDir {
			name := fmt.Sprintf("module_%03d_item_%04d.go", d, f)
			if f%7 == 0 {
				name = fmt.Sprintf("Handler_%03d_Test_%04d.go", d, f)
			}
			if err := os.WriteFile(filepath.Join(sub, name), nil, 0o600); err != nil {
				tb.Fatal(err)
			}
		}
	}
	return root
}

func BenchmarkVerbFileFind(b *testing.B) {
	root := buildFileFindBenchTree(b, 200, 100)
	ctx := context.Background()

	b.Run("20k-name-all/old", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			got, capped := refFindFiles(root, nil, false, false, fileFindDefault, nil)
			if len(got) != fileFindDefault || !capped {
				b.Fatalf("got %d capped=%v", len(got), capped)
			}
		}
	})

	b.Run("20k-name-all/new", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			got, capped := findFiles(ctx, root, nil, false, false, fileFindDefault, nil)
			if len(got) != fileFindDefault || !capped {
				b.Fatalf("got %d capped=%v", len(got), capped)
			}
		}
	})

	b.Run("20k-name-query/old", func(b *testing.B) {
		words := strings.Fields(strings.ToLower("module item"))
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			got, capped := refFindFiles(root, words, false, false, fileFindDefault, nil)
			if len(got) != fileFindDefault || !capped {
				b.Fatalf("got %d capped=%v", len(got), capped)
			}
		}
	})

	b.Run("20k-name-query/new", func(b *testing.B) {
		words := strings.Fields(strings.ToLower("module item"))
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			got, capped := findFiles(ctx, root, words, false, false, fileFindDefault, nil)
			if len(got) != fileFindDefault || !capped {
				b.Fatalf("got %d capped=%v", len(got), capped)
			}
		}
	})

	b.Run("20k-name-link-denied/old", func(b *testing.B) {
		words := strings.Fields(strings.ToLower("handler test"))
		denied := func(p string) bool { return strings.Contains(p, ".ssh") }
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			got, capped := refFindFiles(root, words, false, false, fileFindDefault, denied)
			if len(got) != fileFindDefault || !capped {
				b.Fatalf("got %d capped=%v", len(got), capped)
			}
		}
	})

	b.Run("20k-name-link-denied/new", func(b *testing.B) {
		words := strings.Fields(strings.ToLower("handler test"))
		denied := func(p string) bool { return strings.Contains(p, ".ssh") }
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			got, capped := findFiles(ctx, root, words, false, false, fileFindDefault, denied)
			if len(got) != fileFindDefault || !capped {
				b.Fatalf("got %d capped=%v", len(got), capped)
			}
		}
	})

	b.Run("20k-recent", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			got, _ := findFiles(ctx, root, nil, true, false, fileFindDefault, nil)
			if len(got) != fileFindDefault {
				b.Fatalf("got %d", len(got))
			}
		}
	})
}

func refFindFiles(root string, words []string, recent, hidden bool, limit int, denied func(string) bool) ([]FoundFile, bool) {
	var out []FoundFile
	less := func(a, b FoundFile) int {
		if recent {
			return int(min(max(b.MTime-a.MTime, -1), 1))
		}
		if x, y := findScore(a.Rel, words), findScore(b.Rel, words); x != y {
			return x - y
		}
		if len(a.Rel) != len(b.Rel) {
			return len(a.Rel) - len(b.Rel)
		}
		return strings.Compare(a.Rel, b.Rel)
	}
	seen, more := 0, false
	_ = filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if p == root {
			return err
		}
		seen++
		name := de.Name()
		skip := err != nil || isPartName(name) || !hidden && strings.HasPrefix(name, ".") || de.IsDir() && fileFindSkip[name]
		if !skip && denied != nil {
			fi, lerr := os.Lstat(p)
			skip = denied(p) || (lerr == nil && fi.Mode()&fs.ModeSymlink != 0 && denied(realPath(p)))
		}
		if skip {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if recent && !de.Type().IsRegular() || !hasWords(rel, words) {
			return nil
		}
		fi, err := de.Info()
		if err != nil {
			return nil
		}
		out = append(out, FoundFile{FileInfo: describe(p, fi), Rel: rel})
		if len(out) >= 4*limit {
			sortx.SortFunc(out, less)
			out = out[:min(len(out), limit)]
			more = true
		}
		return nil
	})
	more = more || len(out) > limit
	sortx.SortFunc(out, less)
	out = out[:min(len(out), limit)]
	return out, more && !recent
}

func TestFindFilesReferenceParityCheck(t *testing.T) {
	root := buildFileFindBenchTree(t, 5, 10)
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".hidden.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Café_Ümlaut.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	secretDir := filepath.Join(t.TempDir(), ".ssh")
	if err := os.MkdirAll(secretDir, 0o700); err != nil {
		t.Fatal(err)
	}
	secretFile := filepath.Join(secretDir, "id_ed25519")
	if err := os.WriteFile(secretFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretFile, filepath.Join(root, "module_secret_link.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "Café_Ümlaut.txt"), filepath.Join(root, "module_safe_link.go")); err != nil {
		t.Fatal(err)
	}

	denied := func(p string) bool { return strings.Contains(p, ".ssh") }
	cases := []struct {
		query  string
		recent bool
		hidden bool
		limit  int
	}{
		{"", false, false, 15},
		{"module item", false, false, 15},
		{"handler_002", false, false, 10},
		{"café", false, false, 10},
		{"hidden", false, true, 10},
		{"module", false, false, 20},
		{"", true, false, 15},
	}
	for _, tc := range cases {
		words := strings.Fields(strings.ToLower(tc.query))
		got, gotCap := findFiles(context.Background(), root, words, tc.recent, tc.hidden, tc.limit, denied)
		want, wantCap := refFindFiles(root, words, tc.recent, tc.hidden, tc.limit, denied)
		if gotCap != wantCap || !reflect.DeepEqual(got, want) {
			t.Fatalf("case %+v: capped=%v want %v; len=%d want %d\ngot=%+v\nwant=%+v",
				tc, gotCap, wantCap, len(got), len(want), got, want)
		}
	}
}

func TestFindFilesDeletedDuringCheckFallsBackToNext(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a", "b", "c", "d"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removed := false
	denied := func(p string) bool {
		if !removed && filepath.Base(p) == "d" {
			removed = true
			_ = os.Remove(filepath.Join(root, "a"))
		}
		return false
	}
	got, _ := findFiles(context.Background(), root, nil, false, false, 1, denied)
	if len(got) != 1 || got[0].Rel != "b" {
		t.Fatalf("got %+v, want [b]", got)
	}
}

func TestFindFilesRecentEqualTimestampMatchesWalkOrder(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	ab := filepath.Join(root, "a", "b")
	ac := filepath.Join(root, "a-c")
	for _, p := range []string{ab, ac} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ts := time.Unix(1_700_000_000, 0)
	for _, p := range []string{ab, ac} {
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := findFiles(context.Background(), root, nil, true, false, 1, nil)
	if len(got) != 1 || got[0].Rel != "a/b" {
		t.Fatalf("got %+v, want [a/b]", got)
	}
}
