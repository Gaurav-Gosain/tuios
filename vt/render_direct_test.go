package vt

import (
	"strings"
	"testing"
)

func TestGridRenderDirectMatchesMirrorRender(t *testing.T) {
	e := NewEmulator(80, 12)
	defer func() { _ = e.Close() }()

	samples := []string{
		"plain ascii line with trailing spaces   \r\n",
		"\x1b[1;31mbold red\x1b[0m \x1b[38;5;208morange\x1b[48;2;10;20;30mtruecolor\x1b[0m\r\n",
		"\x1b]8;;https://example.com\x07link text\x1b]8;;\x07 after\r\n",
		"wide 界中 emoji 👨‍👩‍👧‍👦 combining e\u0301 regional 🇺🇸 flags\r\n",
		"\x1b[42m   styled spaces   \x1b[0m   \r\n",
	}
	for _, s := range samples {
		if _, err := e.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}

	got := e.Render()
	g := e.scr.buf
	var ref strings.Builder
	for y := range g.rows {
		if y > 0 {
			ref.WriteByte('\n')
		}
		if !g.rows[y].live {
			for range g.width {
				ref.WriteByte(' ')
			}
			continue
		}
		renderRowBreakingClusters(&ref, g.readLine(y, g.width))
	}
	if got != ref.String() {
		t.Fatalf("direct Render mismatch:\ngot:  %q\nwant: %q", got, ref.String())
	}
}
