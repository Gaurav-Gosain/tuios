package edit

import (
	"strings"
	"testing"
)

// benchDesign builds a valid TML document with exactly parts nodes (within
// DefaultLimits: <= 5000 nodes, < 256 KiB).
func benchDesign(parts int) []byte {
	var sb strings.Builder
	sb.WriteString("<tml version=\"1\" title=\"Bench\">\n  <state>{\"n\": 42}</state>\n  <col gap=\"1\">\n")
	rem := parts - 4 // <tml> + <state> + state text + <col>
	for rem >= 5 {
		sb.WriteString("    <row gap=\"1\">\n")
		sb.WriteString("      <stat label=\"S\" value=\"42\"/>\n")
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
	return []byte(sb.String())
}

func BenchmarkOpen(b *testing.B) {
	for _, tc := range []struct {
		name  string
		parts int
	}{
		{"20", 20},
		{"500", 500},
		{"5000", 5000},
	} {
		src := benchDesign(tc.parts)
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := Open(src); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkEditAttr(b *testing.B) {
	labels := [2]string{"Alpha", "Beta"}
	for _, tc := range []struct {
		name  string
		parts int
	}{
		{"20", 20},
		{"500", 500},
		{"5000", 5000},
	} {
		src := benchDesign(tc.parts)
		b.Run(tc.name, func(b *testing.B) {
			d, err := Open(src)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				if err := d.Set("/children/0/children/0/children/0", "label", labels[i&1]); err != nil {
					b.Fatal(err)
				}
				i++
			}
		})
	}
}
