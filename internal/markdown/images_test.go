package markdown

import (
	"strings"
	"testing"
)

func shown(src string, images bool) string {
	blocks, _ := ParseWith(src, Options{Images: images})
	var b strings.Builder
	var walk func([]Block)
	walk = func(bs []Block) {
		for _, bl := range bs {
			if bl.Kind == Image {
				b.WriteString("<image>")
			}
			for _, r := range Inline(bl.Text) {
				switch {
				case r.Style&CodeSpan != 0:
					b.WriteString("«")
					b.WriteString(r.Text)
					b.WriteString("»")
				case r.URL != "":
					b.WriteString("{")
					b.WriteString(r.Text)
					b.WriteString("->")
					b.WriteString(r.URL)
					b.WriteString("}")
				default:
					b.WriteString(r.Text)
				}
			}
			for _, l := range bl.Lines {
				b.WriteString("|")
				b.WriteString(l)
			}
			b.WriteString(" / ")
			walk(bl.Children)
		}
	}
	walk(blocks)
	return b.String()
}

func TestAnImageInCodeShowsAsWritten(t *testing.T) {
	for _, c := range []struct {
		src    string
		images bool
		want   string
	}{
		{"`![a](b)`", false, "«![a](b)» / "},
		{"a `x ![a](b)` b ![c](d)", false, "a «x ![a](b)» b [Image: c] / "},
		{"`a\n![x](y) b`", false, "«a ![x](y) b» / "},
		{"`a\n![x](y) b`", true, "«a ![x](y) b» / "},
		{"> `a\n> ![i](j) b`", false, " / «a ![i](j) b» / "},
		{"    ![a](b)", false, "|![a](b) / "},
		{"![`](x) `", false, "![«](x) » / "},
		{"x ![a](b) y", false, "x [Image: a] y / "},
		{"[![a](b)](u)", false, "{[Image: a]->u} / "},
		{"![*b*](c)", false, "[Image: b] / "},
		{"![a](b.png)", true, "<image>a / "},
		{"![`]`]()", false, "[Image: «]»] / "},
		{"![a `[b]` c](d)", false, "[Image: a «[b]» c] / "},
		{"<img alt=\"`]`\">", false, "[Image: `]`] / "},
	} {
		if got := shown(c.src, c.images); got != c.want {
			t.Errorf("%q (images %v) shows %q, want %q", c.src, c.images, got, c.want)
		}
	}
}
