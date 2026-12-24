//go:build crayon

package bench

import (
	"path/filepath"
	"slices"
	"sort"
	"testing"

	"samouly.fun/crayon"
	"tuios.dev/glint"
)

func TestCrayonCounts(t *testing.T) {
	t.Logf("Glint lists %d languages. Crayon lists %d.", len(slices.Collect(glint.Langs())), len(crayon.Languages()))
	spans := map[string]int{}
	lines := map[string]int{}
	for _, f := range loadFiles(t) {
		lang := filepath.Base(filepath.Dir(f.path))
		l := crayon.Detect(f.path, f.lines[0])
		if l == nil {
			continue
		}
		s := crayon.NewScanner(l)
		var buf []crayon.Span
		for _, line := range f.lines {
			buf = s.ScanLine(buf[:0], line)
			spans[lang] += len(buf)
		}
		lines[lang] += len(f.lines)
	}
	var ks []string
	for k := range lines {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		t.Logf("CRAYON %s %.2f", k, float64(spans[k])/float64(lines[k]))
	}
}
