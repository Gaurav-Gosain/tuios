package glint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGolden writes the class of every byte of the GLINT_BENCH files to
// GLINT_GOLDEN, one file per input, with blanks as '.', so two runs diff
// byte by byte whatever the token boundaries are.
func TestGolden(t *testing.T) {
	out := os.Getenv("GLINT_GOLDEN")
	if out == "" {
		t.Skip("GLINT_GOLDEN not set")
	}
	fs, _, _ := loadBench(t)
	paths, _ := filepath.Glob(os.Getenv("GLINT_BENCH"))
	k := 0
	for _, p := range paths {
		if strings.HasSuffix(p, ".ref") {
			continue
		}
		f := fs[k]
		k++
		var b strings.Builder
		var st State
		var toks []Token
		for _, line := range f.lines {
			st, toks = f.l.Line(st, line, toks[:0])
			start := 0
			for _, tk := range toks {
				for j := start; j < tk.End(); j++ {
					if line[j] == ' ' || line[j] == '\t' || line[j] == '\r' {
						b.WriteByte('.')
					} else {
						b.WriteByte(byte('0' + tk.Class()%64))
					}
				}
				start = tk.End()
			}
			b.WriteByte('\n')
		}
		name := filepath.Base(filepath.Dir(p)) + "-" + filepath.Base(p) + ".g"
		if err := os.WriteFile(filepath.Join(out, name), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
