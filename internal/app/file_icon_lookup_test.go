package app

import (
	"io/fs"
	"strings"
	"testing"

	devicons "github.com/epilande/go-devicons"
)

type iconInfo struct {
	fs.FileInfo
	name string
	dir  bool
}

func (i iconInfo) Name() string { return i.name }
func (i iconInfo) IsDir() bool  { return i.dir }
func (i iconInfo) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir
	}
	return 0
}

func TestFileIconsMatchDevicons(t *testing.T) {
	check := func(name string) {
		for _, dir := range []bool{false, true} {
			s := devicons.IconForInfo(iconInfo{name: name, dir: dir})
			want := fileIconFit(fileIcon{Glyph: s.Icon, Hex: s.Color})
			if got := fileIconFor(name, dir); got != want {
				t.Fatalf("%q (dir %t): got %+v, want %+v", name, dir, got, want)
			}
		}
	}
	for _, name := range []string{"", ".", "..", "Makefile", "abc.", "unknown", "main.go", "résumé.GO", "a.b.c", "missing/random"} {
		check(name)
	}
	for key := range readFileIcons(fileNames) {
		check(key)
	}
	for ext := range readFileIcons(fileExtensions) {
		check(ext)
		check("." + ext)
		check("example." + ext)
		check("example." + strings.ToUpper(ext))
	}
}
