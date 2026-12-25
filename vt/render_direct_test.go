package vt

import (
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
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

func renderRowBreakingClusters(b *strings.Builder, line uv.Line) {
	var pen uv.Style
	var link uv.Link
	blanks := 0
	prev := ""
	for x := range line {
		c := &line[x]
		if c.IsZero() {
			continue
		}
		if isBlankCell(c) {
			if !pen.IsZero() {
				b.WriteString(ansi.ResetStyle)
				pen = uv.Style{}
			}
			if link.URL != "" {
				b.WriteString(ansi.ResetHyperlink())
				link = uv.Link{}
			}
			blanks++
			prev = " "
			continue
		}
		for ; blanks > 0; blanks-- {
			b.WriteByte(' ')
		}
		if clustersJoin(prev, c.Content) {
			b.WriteString(clusterBreak)
		}
		if c.Style.IsZero() && !pen.IsZero() {
			b.WriteString(ansi.ResetStyle)
			pen = uv.Style{}
		}
		if !penStyleEqual(&c.Style, &pen) {
			b.WriteString(penDiff(&pen, &c.Style))
			pen = c.Style
		}
		if c.Link != link && link.URL != "" {
			b.WriteString(ansi.ResetHyperlink())
			link = uv.Link{}
		}
		if c.Link != link {
			b.WriteString(ansi.SetHyperlink(c.Link.URL, c.Link.Params))
			link = c.Link
		}
		b.WriteString(c.String())
		prev = c.Content
	}
	for ; blanks > 0; blanks-- {
		b.WriteByte(' ')
	}
	if link.URL != "" {
		b.WriteString(ansi.ResetHyperlink())
	}
	if !pen.IsZero() {
		b.WriteString(ansi.ResetStyle)
	}
}
