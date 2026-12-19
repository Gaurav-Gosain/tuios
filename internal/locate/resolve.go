package locate

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const resolveBudget = 20000

// Resolve turns the path of a hit into a file of this machine. A relative
// path is read from dir. go test names a failing test's file relative to its
// package, so a relative path that is not under dir is looked for below dir:
// the first file whose path ends with it wins. It returns the path and
// whether a file is there.
func Resolve(dir, p string) (string, bool) {
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	p = filepath.Clean(p)
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p, true
	}
	rel, err := filepath.Rel(dir, p)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return p, false
	}
	want := string(filepath.Separator) + rel
	found, seen := "", 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		seen++
		if seen > resolveBudget {
			return filepath.SkipAll
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor", "target", ".cache":
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, want) {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	if found == "" {
		return p, false
	}
	return found, true
}
