//go:build crayon

package bench

import (
	"testing"

	"samouly.fun/twig/crayon"
)

func init() {
	crayonGrid = crayonScan
	crayonEngine = crayonBench
}

func crayonCoarse(c crayon.Class) byte {
	switch c {
	case crayon.Keyword:
		return cKw
	case crayon.Type:
		return cType
	case crayon.Function:
		return cFunc
	case crayon.String, crayon.Escape:
		return cStr
	case crayon.Number, crayon.Constant, crayon.Boolean:
		return cNum
	case crayon.Key:
		return cAttr
	case crayon.Tag:
		return cTag
	case crayon.Comment, crayon.Doc:
		return cCmt
	case crayon.Operator, crayon.Punct:
		return cOp
	}
	return cPlain
}

func crayonScan(f file) [][]byte {
	g := plainGrid(f.lines)
	l := crayon.Detect(f.path, f.lines[0])
	if l == nil {
		return g
	}
	s := crayon.NewScanner(l)
	var spans []crayon.Span
	for i, line := range f.lines {
		spans = s.ScanLine(spans[:0], line)
		for _, sp := range spans {
			c := crayonCoarse(sp.Class)
			for j := int(sp.Start); j < int(sp.End) && j < len(g[i]); j++ {
				g[i][j] = c
			}
		}
	}
	return g
}

func crayonBench(b *testing.B, fs []file, bytes, lines int) {
	b.SetBytes(int64(bytes))
	b.ReportAllocs()
	buf := make([]crayon.Span, 0, 256)
	ls := make([]*crayon.Language, len(fs))
	for i, f := range fs {
		ls[i] = crayon.Detect(f.path, f.lines[0])
	}
	for b.Loop() {
		for i, f := range fs {
			s := crayon.NewScanner(ls[i])
			for _, line := range f.lines {
				buf = s.ScanLine(buf[:0], line)
			}
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(lines), "ns/line")
}
