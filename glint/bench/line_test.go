//go:build crayon

package bench

import (
	"testing"

	"samouly.fun/twig/crayon"
	"tuios.dev/glint"
)

const benchLine = "func handler(w http.ResponseWriter, r *http.Request) error {"

func BenchmarkLineGlint(b *testing.B) {
	l := glint.ByName("go")
	toks := make([]glint.Token, 0, 64)
	var st glint.State
	for b.Loop() {
		_, toks = l.Line(st, benchLine, toks[:0])
	}
}

func BenchmarkLineCrayon(b *testing.B) {
	l := crayon.Lookup("go")
	s := crayon.NewScanner(l)
	buf := make([]crayon.Span, 0, 64)
	for b.Loop() {
		s.SetCursor(crayon.Cursor{})
		buf = s.ScanLine(buf[:0], benchLine)
	}
}
