package glint

import (
	"strings"
	"testing"
)

func benchStr(b *testing.B, l Lang, s string) {
	toks := make([]Token, 0, 256)
	var st State
	for b.Loop() {
		_, toks = l.Line(st, s, toks[:0])
	}
}

func BenchmarkMicroEmpty(b *testing.B)    { benchStr(b, langGo, "") }
func BenchmarkMicroX(b *testing.B)        { benchStr(b, langGo, "x") }
func BenchmarkMicroBrace(b *testing.B)    { benchStr(b, langGo, "\t}") }
func BenchmarkMicroSpaces(b *testing.B)   { benchStr(b, langGo, strings.Repeat(" ", 60)) }
func BenchmarkMicroIdent(b *testing.B)    { benchStr(b, langGo, strings.Repeat("a", 60)) }
func BenchmarkMicroIdents(b *testing.B)   { benchStr(b, langGo, strings.Repeat("ab ", 20)) }
func BenchmarkMicroPunct(b *testing.B)    { benchStr(b, langGo, strings.Repeat("(", 60)) }
func BenchmarkMicroKw(b *testing.B)       { benchStr(b, langGo, strings.Repeat("if ", 20)) }
func BenchmarkMicroJSIdents(b *testing.B) { benchStr(b, langJavaScript, strings.Repeat("ab ", 20)) }
