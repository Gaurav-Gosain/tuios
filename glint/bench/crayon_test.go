//go:build crayon

package bench

import (
	"testing"

	"samouly.fun/crayon"
)

func init() {
	crayonGrid = crayonScan
	crayonEngine = crayonBench
	crayonStrictGrid = crayonStrict
}

func crayonStrictClass(c crayon.Class) byte {
	switch c.Fallback() {
	case crayon.Keyword:
		return sKw
	case crayon.Type:
		return sType
	case crayon.Function:
		return sFunc
	case crayon.String:
		return sStr
	case crayon.Escape:
		return sEsc
	case crayon.Number:
		return sNum
	case crayon.Constant:
		return sConst
	case crayon.Boolean:
		return sBool
	case crayon.Key:
		return sKey
	case crayon.Tag:
		return sTag
	case crayon.Comment:
		return sCmt
	case crayon.Doc:
		return sDoc
	case crayon.Operator:
		return sOp
	case crayon.Punct:
		return sPunct
	}
	return sPlain
}

func crayonStrict(f file) [][]byte {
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
			c := crayonStrictClass(sp.Class)
			for j := int(sp.Start); j < int(sp.End) && j < len(g[i]); j++ {
				g[i][j] = c
			}
		}
	}
	return g
}

func crayonCoarse(c crayon.Class) byte {
	switch c {
	case crayon.Directive, crayon.Attribute, crayon.Macro:
		return cPre
	case crayon.Builtin:
		return cBuilt
	case crayon.Heading:
		return cHead
	case crayon.Keyword:
		return cKw
	case crayon.Type:
		return cType
	case crayon.Function:
		return cFunc
	case crayon.String, crayon.Escape, crayon.Regex:
		return cStr
	case crayon.Number, crayon.Constant, crayon.Boolean:
		return cNum
	case crayon.Key, crayon.Property:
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
