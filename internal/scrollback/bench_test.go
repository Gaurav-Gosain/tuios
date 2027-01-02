package scrollback

import (
	"fmt"
	"strings"
	"testing"

	"tuios.dev/vt"
)

func filledScrollbackEmulator(osc133 bool) vt.Terminal {
	em := vt.NewWithScrollback(100, 24, 10000)
	var b strings.Builder
	for cmd := range 50 {
		if osc133 {
			fmt.Fprintf(&b, "\x1b]133;A\x07$ \x1b]133;B\x07make target-%02d\r\n\x1b]133;C\x07", cmd)
		} else {
			fmt.Fprintf(&b, "$ make target-%02d\r\n", cmd)
		}
		for row := range 195 {
			fmt.Fprintf(&b, "\x1b[32mCC\x1b[0m src/pkg%02d/file_%03d.go:%d:12 -O2 -Wall \x1b[33mok\x1b[0m\r\n", cmd, row, row+1)
		}
		if osc133 {
			b.WriteString("\x1b]133;D;0\x07")
		}
	}
	_, _ = em.Write([]byte(b.String()))
	return em
}

func BenchmarkScrollbackBrowserOpen(b *testing.B) {
	for _, tc := range []struct {
		name   string
		osc133 bool
	}{
		{"osc133_10k", true},
		{"regex_10k", false},
	} {
		em := filledScrollbackEmulator(tc.osc133)
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				blocks := ParseBlocks(em)
				br := NewBrowser(blocks)
				if len(br.Blocks) == 0 {
					b.Fatal("no blocks")
				}
			}
		})
		_ = em.Close()
	}
}
