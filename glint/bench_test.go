package glint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// BenchmarkLine scans one line of Go.
func BenchmarkLine(b *testing.B) {
	src := "func handler(w http.ResponseWriter, r *http.Request) error {"
	toks := make([]Token, 0, 64)
	var st State
	b.ReportAllocs()
	for b.Loop() {
		_, toks = langGo.Line(st, src, toks[:0])
	}
}

// BenchmarkFiles scans the files GLINT_BENCH names, a glob.
func BenchmarkFiles(b *testing.B) {
	glob := os.Getenv("GLINT_BENCH")
	if glob == "" {
		b.Skip("set GLINT_BENCH to a glob")
	}
	paths, _ := filepath.Glob(glob)
	type f struct {
		l     Lang
		lines []string
	}
	var fs []f
	n, size := 0, 0
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		lines := strings.Split(string(data), "\n")
		fs = append(fs, f{Detect(p, lines[0]), lines})
		n += len(lines)
		size += len(data)
	}
	b.SetBytes(int64(size))
	b.ReportAllocs()
	toks := make([]Token, 0, 256)
	for b.Loop() {
		for _, x := range fs {
			var st State
			for _, line := range x.lines {
				st, toks = x.l.Line(st, line, toks[:0])
			}
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/line")
}
