package loom

import (
	"strings"
	"testing"

	"tuios.dev/tml"
)

func benchEditorDesign(parts int, label string) string {
	var sb strings.Builder
	sb.WriteString("<tml version=\"1\" title=\"Bench\">\n  <state>{\"n\": 42}</state>\n  <col gap=\"1\">\n")
	rem := parts - 4 // <tml> + <state> + state text + <col>
	first := true
	for rem >= 5 {
		l := "S"
		if first {
			l = label
			first = false
		}
		sb.WriteString("    <row gap=\"1\">\n")
		sb.WriteString("      <stat label=\"" + l + "\" value=\"42\"/>\n")
		sb.WriteString("      <stat label=\"T\" value=\"{state.n}\"/>\n")
		sb.WriteString("      <gauge value=\"50\" w=\"16\"/>\n")
		sb.WriteString("      <spacer/>\n")
		sb.WriteString("    </row>\n")
		rem -= 5
	}
	for range rem {
		sb.WriteString("    <spacer/>\n")
	}
	sb.WriteString("  </col>\n</tml>\n")
	return sb.String()
}

func BenchmarkRenderFull(b *testing.B) {
	for _, tc := range []struct {
		name  string
		parts int
	}{
		{"20", 20},
		{"500", 500},
		{"5000", 5000},
	} {
		s := mustSurface(b, benchEditorDesign(tc.parts, "Alpha"))
		s.Render(150, 44)
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				s.Invalidate()
				s.Render(150, 44)
			}
		})
	}
}

func BenchmarkRenderAfterAttrChange(b *testing.B) {
	for _, tc := range []struct {
		name  string
		parts int
	}{
		{"20", 20},
		{"500", 500},
		{"5000", 5000},
	} {
		docA, _, err := tml.Check([]byte(benchEditorDesign(tc.parts, "Alpha")), nil)
		if err != nil {
			b.Fatal(err)
		}
		docB, _, err := tml.Check([]byte(benchEditorDesign(tc.parts, "Beta")), nil)
		if err != nil {
			b.Fatal(err)
		}
		docs := [2]*tml.Node{docA, docB}
		s, err := New(docA, nil)
		if err != nil {
			b.Fatal(err)
		}
		s.Render(150, 44)
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			i := 1
			for b.Loop() {
				if err := s.Replace(docs[i&1], true); err != nil {
					b.Fatal(err)
				}
				s.Render(150, 44)
				i++
			}
		})
	}
}
