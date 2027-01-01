package session

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

func refNaturalLess(a, b string) bool {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		ca, wa := utf8.DecodeRuneInString(a[i:])
		cb, wb := utf8.DecodeRuneInString(b[j:])
		if unicode.IsDigit(ca) && unicode.IsDigit(cb) {
			si := i
			for i < len(a) {
				r, w := utf8.DecodeRuneInString(a[i:])
				if !unicode.IsDigit(r) {
					break
				}
				i += w
			}
			sj := j
			for j < len(b) {
				r, w := utf8.DecodeRuneInString(b[j:])
				if !unicode.IsDigit(r) {
					break
				}
				j += w
			}
			na := strings.TrimLeft(a[si:i], "0")
			nb := strings.TrimLeft(b[sj:j], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		la, lb := unicode.ToLower(ca), unicode.ToLower(cb)
		if la != lb {
			return la < lb
		}
		i += wa
		j += wb
	}
	ra, rb := utf8.RuneCountInString(a[i:]), utf8.RuneCountInString(b[j:])
	if ra != rb {
		return ra < rb
	}
	return a < b
}

func TestFileListLazyStatParity(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"Dir2", "dir10", ".hidden_dir", "α2", "α10"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{
		"file1.txt", "file2.txt", "file10.txt", "file02.txt", "File2.txt",
		".hidden_file", ".tmp.tuios-part", ".tmp.tuios-part-1234",
		"café1", "café2", "café10", "1٢a", "12a", "13a",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "Dir2"), filepath.Join(dir, "link_to_dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "file1.txt"), filepath.Join(dir, "link_to_file")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "missing_target"), filepath.Join(dir, "broken_link")); err != nil {
		t.Fatal(err)
	}

	rawNames, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, showHidden := range []bool{true, false} {
		var want []FileInfo
		for _, de := range rawNames {
			name := de.Name()
			if !showHidden && strings.HasPrefix(name, ".") {
				continue
			}
			if isPartName(name) {
				continue
			}
			full := filepath.Join(dir, name)
			fi, err := os.Lstat(full)
			if err != nil {
				continue
			}
			want = append(want, describe(full, fi))
		}
		sort.Slice(want, func(i, j int) bool {
			a, b := want[i], want[j]
			da, db := a.isDirLike(), b.isDirLike()
			if da != db {
				return da
			}
			return a.Name != b.Name && refNaturalLess(a.Name, b.Name)
		})

		d := new(Daemon)
		var got []FileInfo
		offset := 0
		for {
			params, _ := jsonx.Marshal(map[string]any{
				"dir":    dir,
				"offset": offset,
				"limit":  5,
				"hidden": showHidden,
			})
			res, verr := d.verbFileList(nil, params)
			if verr != nil {
				t.Fatalf("verbFileList hidden=%v offset=%d: %v", showHidden, offset, verr)
			}
			m := res.(map[string]any)
			if m["total"].(int) != len(want) {
				t.Fatalf("hidden=%v total=%d want=%d", showHidden, m["total"], len(want))
			}
			page := m["entries"].([]FileInfo)
			got = append(got, page...)
			next, hasNext := m["next"].(int)
			if !hasNext {
				break
			}
			offset = next
		}
		if !slices.Equal(got, want) {
			t.Fatalf("hidden=%v mismatch:\ngot:  %+v\nwant: %+v", showHidden, got, want)
		}
	}

	samples := []string{
		"a", "A", "a1", "a2", "a02", "a10", "a100", "A2", "A10",
		"file_1.go", "file_2.go", "file_10.go", "café2", "café10", "1٢a", "12a", "13a", "α2", "α10", "",
	}
	for _, a := range samples {
		for _, b := range samples {
			if got, want := naturalLess(a, b), refNaturalLess(a, b); got != want {
				t.Fatalf("naturalLess(%q, %q) = %v, want %v", a, b, got, want)
			}
		}
	}
}

func makeLargeBenchDir(b *testing.B, n int) string {
	b.Helper()
	dir := b.TempDir()
	for i := range 50 {
		if err := os.Mkdir(filepath.Join(dir, fmt.Sprintf("dir-%04d", i)), 0o700); err != nil {
			b.Fatal(err)
		}
	}
	for i := range n - 50 {
		f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("file-%05d.txt", i)), os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			b.Fatal(err)
		}
		_ = f.Close()
	}
	return dir
}

func BenchmarkVerbFileList(b *testing.B) {
	dir := makeLargeBenchDir(b, 20000)
	d := new(Daemon)

	b.Run("20k-page1-limit500", func(b *testing.B) {
		params, _ := jsonx.Marshal(map[string]any{"dir": dir, "offset": 0, "limit": 500})
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			res, verr := d.verbFileList(nil, params)
			if verr != nil {
				b.Fatal(verr)
			}
			if len(res.(map[string]any)["entries"].([]FileInfo)) != 500 {
				b.Fatal("unexpected page size")
			}
		}
	})

	b.Run("20k-4pages-limit500", func(b *testing.B) {
		pages := make([][]byte, 4)
		for i := range pages {
			pages[i], _ = jsonx.Marshal(map[string]any{"dir": dir, "offset": i * 500, "limit": 500})
		}
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			for _, params := range pages {
				res, verr := d.verbFileList(nil, params)
				if verr != nil {
					b.Fatal(verr)
				}
				if len(res.(map[string]any)["entries"].([]FileInfo)) != 500 {
					b.Fatal("unexpected page size")
				}
			}
		}
	})
}
