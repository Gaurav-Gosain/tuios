package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/mygo/ui/markdown/parser"
)

var shownTag = regexp.MustCompile(`(?i)</?(a|img|picture|source|p|div|br|h[1-6])\b[^>]*>`)

func tagsShown(src string) []string {
	d := parser.Parse(src)
	var out []string
	for i := 0; i < d.Len(); i++ {
		b := d.Block(i)
		if b.Kind != parser.Paragraph && b.Kind != parser.Heading {
			continue
		}
		if t := d.Source()[b.Start:b.End]; shownTag.MatchString(t) {
			out = append(out, t)
		}
	}
	return out
}

func walkHTML(t *testing.T, src string, fn func(n *hNode)) {
	t.Helper()
	d := parser.Parse(src)
	var visit func(n *hNode)
	visit = func(n *hNode) {
		fn(n)
		for _, k := range n.kids {
			visit(k)
		}
	}
	for i := 0; i < d.Len(); i++ {
		if b := d.Block(i); b.Kind == parser.HTMLBlock {
			visit(parseHTMLBlock(d.Source()[b.Start:b.End]))
		}
	}
}

func TestReadmeHTMLShowsNoTags(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	raw := string(data)

	if got := tagsShown(raw); len(got) == 0 {
		t.Fatal("negative control: the raw README shows no tags, so the check cannot fail")
	}

	src := mergeHTMLBlocks(raw)
	if got := tagsShown(src); len(got) > 0 {
		t.Fatalf("tags show as text in %d blocks, first: %q", len(got), got[0])
	}

	var imgs []*hImg
	var hrefs []string
	walkHTML(t, src, func(n *hNode) {
		for _, it := range n.items {
			if strings.ContainsAny(it.text, "<>") || strings.Contains(it.text, "href=") {
				t.Errorf("an HTML block draws a tag as text: %q", it.text)
			}
			if it.img != nil {
				imgs = append(imgs, it.img)
				if it.href != "" {
					hrefs = append(hrefs, it.href)
				}
			}
		}
	})
	if len(imgs) < 7 {
		t.Fatalf("found %d images, want the banner, 5 badges, Ko-fi and the demo", len(imgs))
	}
	banner := imgs[0]
	if banner.pct != 100 || banner.w != 0 {
		t.Errorf("banner width: %v px, %v%%; want 100%% of the column", banner.w, banner.pct)
	}
	if got := banner.pick(true); len(got) == 0 || got[0] != "./assets/brand/banner-dark.svg" {
		t.Errorf("banner in the dark theme: %q", got)
	}
	if got := banner.pick(false); len(got) == 0 || got[0] != "./assets/brand/banner-light.svg" {
		t.Errorf("banner in the light theme: %q", got)
	}
	if len(hrefs) < 6 || hrefs[0] != "https://github.com/Gaurav-Gosain/tuios/releases" {
		t.Errorf("image links: %q", hrefs)
	}
}

func TestHTMLBlockElements(t *testing.T) {
	cases := []struct {
		name, src string
		check     func(t *testing.T, root *hNode)
	}{
		{"heading centred", `<h1 align="center">Title <b>here</b></h1>`, func(t *testing.T, root *hNode) {
			h := root.kids[0]
			if h.kind != hHeading || h.level != 1 || h.align != ui.Center {
				t.Fatalf("got kind %v level %d align %v", h.kind, h.level, h.align)
			}
			items := h.kids[0].items
			if len(items) != 2 || items[1].style&hBold == 0 {
				t.Fatalf("items %+v", items)
			}
		}},
		{"line break", `<p>one<br>two<br/>three</p>`, func(t *testing.T, root *hNode) {
			if got := hLines(root.kids[0].kids[0].items); len(got) != 3 {
				t.Fatalf("%d lines, want 3", len(got))
			}
		}},
		{"unknown tag keeps text", `<p><custom-tag x="1">kept</custom-tag> <span>too</span></p>`, func(t *testing.T, root *hNode) {
			lines := hLines(root.kids[0].kids[0].items)
			if len(lines) != 1 || lines[0][0].text != "kept too" {
				t.Fatalf("lines %+v", lines)
			}
		}},
		{"script drops", `<div>a<script>alert(1)</script><style>p{}</style>b</div>`, func(t *testing.T, root *hNode) {
			if got := root.kids[0].kids[0].items[0].text; got != "ab" {
				t.Fatalf("text %q", got)
			}
		}},
		{"image sizes", `<img src="a.png" width="250" height="55"><img src="b.png" style="width: 120px;"><img src="c.png" height="40">`, func(t *testing.T, root *hNode) {
			items := root.kids[0].items
			if items[0].img.w != 250 || items[0].img.h != 55 || items[1].img.w != 120 || items[2].img.h != 40 {
				t.Fatalf("sizes %+v %+v %+v", *items[0].img, *items[1].img, *items[2].img)
			}
		}},
		{"picture skips formats it cannot show", `<picture><source srcset="d.avif" type="image/avif"><img src="d.gif" alt="demo"></picture>`, func(t *testing.T, root *hNode) {
			if got := root.kids[0].items[0].img.pick(true); len(got) != 1 || got[0] != "d.gif" {
				t.Fatalf("sources %q", got)
			}
		}},
		{"link around image", `<a href="https://x.dev"><img src="b.svg" alt="B"></a>`, func(t *testing.T, root *hNode) {
			it := root.kids[0].items[0]
			if it.img == nil || it.href != "https://x.dev" {
				t.Fatalf("item %+v", it)
			}
		}},
		{"table row", `<table><tr><td width="50%">a</td><td>b</td></tr></table>`, func(t *testing.T, root *hNode) {
			var row *hNode
			var find func(n *hNode)
			find = func(n *hNode) {
				if n.kind == hTableRow {
					row = n
				}
				for _, k := range n.kids {
					find(k)
				}
			}
			find(root)
			if row == nil || len(row.kids) != 2 || row.kids[0].kind != hTableCell {
				t.Fatalf("row %+v", row)
			}
		}},
		{"right inherits", `<div align="right"><p>x</p></div>`, func(t *testing.T, root *hNode) {
			if root.kids[0].kids[0].align != ui.End {
				t.Fatal("the inner block does not inherit align=right")
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { c.check(t, parseHTMLBlock(c.src)) })
	}
}

func TestMergeHTMLBlocksLeavesMarkdown(t *testing.T) {
	for _, src := range []string{
		"<div>\n\n**bold** text\n\n</div>\n",
		"```html\n<div>\n\n<a href=x>y</a>\n\n</div>\n```\n",
		"Some text <a href=\"x\">link</a>.\n",
		"<a href=\"x\">[md](y)</a>\n",
	} {
		if got := mergeHTMLBlocks(src); got != src {
			t.Errorf("changed %q to %q", src, got)
		}
	}
	got := mergeHTMLBlocks("<p align=\"center\">\n\n<a href=\"x\"><img src=\"y\"></a>\n\n</p>\n\nAfter.\n")
	if want := "<p align=\"center\">\n<a href=\"x\"><img src=\"y\"></a>\n</p>\n\nAfter.\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
