package page

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// TestReadmes: the README of four projects keep their words, their pictures
// and their form, and nothing of their HTML shows.
func TestReadmes(t *testing.T) {
	for name, want := range map[string][]string{
		"tuios.md":     {"(center) [picture tuios: a terminal window manager", "(center) TUIOS: Terminal UI Operating System", "[picture Latest Release] [picture GoDoc] [picture Ask DeepWiki]", "##Documentation"},
		"bubbletea.md": {"#Bubble Tea", "[picture Latest Release] [picture GoDoc] [picture Build Status]", "[alert tip]\n  Upgrading from v1?", "[code bash", "[code go"},
		"ripgrep.md":   {"##ripgrep (rg)", "[picture Build status] [picture Crates.io] [picture Packaging status]", "###Quick examples comparing tools", "[table "},
		"react.md":     {"#React · [picture GitHub license] [picture npm version]", "Declarative: React makes it painless", "[code jsx"},
	} {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			got := Markdown(string(src)).Outline()
			for _, w := range want {
				if !strings.Contains(got, w) {
					t.Errorf("no %q in\n%.3000s", w, got)
				}
			}
			for _, w := range []string{"<p", "<img", "<a ", "</", "<!--", "<br", "<source"} {
				if strings.Contains(got, w) {
					t.Errorf("%q shows in %s", w, name)
				}
			}
		})
	}
}

// TestGitHubParts: each part that GitHub adds to Markdown, and the HTML that
// people write in it.
func TestGitHubParts(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"html around markdown", "<div align=\"center\">\n\n# A\n\n**b**\n\n</div>\n\nc", "#(center) A\n(center) b\nc\n"},
		{"comment", "a <!-- no --> b\n\n<!-- hidden\n\nlines -->\n\nc", "a b\nc\n"},
		{"tasks", "- [x] a\n- [ ] b\n", "[list]\n  [item •]\n    a\n  [item •]\n    b\n"},
		{"lists", "3. a\n   1. b\n4. c\n   - d\n     - e\n", "[list]\n  [item 3.]\n    a\n    [list]\n      [item i.]\n        b\n  [item 4.]\n    c\n    [list]\n      [item •]\n        d\n        [list]\n          [item ◦]\n            e\n"},
		{"details", "<details open><summary>S</summary>\n\n- a\n\n</details>", "[details]\n  S\n  [list]\n    [item •]\n      a\n"},
		{"footnote", "a[^n]\n\n[^n]: b\n", "a1\n[list]\n  [item 1.]\n    b ↩\n"},
		{"emoji", "a :rocket: b:c:d `:rocket:`", "a 🚀 b:c:d :rocket:\n"},
		{"front matter", "---\ntitle: x\n---\n\na", "[code yaml 8]\na\n"},
		{"table", "| a | b |\n|:-:|--:|\n| <b>c</b> | d |\n", "[table 2 by 2]\n  (center) a\n  b\n  (center) c\n  d\n"},
	} {
		if got := Markdown(c.src).Outline(); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	if got := HTML("a<script>alert(1)</script><style>p{}</style> b").Outline(); got != "a b\n" {
		t.Errorf("a page with a script shows %q", got)
	}
}

// TestPictureOfTheLook: picture, source and the old names of GitHub choose the
// picture of the light or the dark look, and skip a kind that no device draws.
func TestPictureOfTheLook(t *testing.T) {
	for src, want := range map[string][2]string{
		`<picture><source media="(prefers-color-scheme: dark)" srcset="d.png 2x"><img src="l.png"></picture>`: {"l.png", "d.png"},
		`<picture><source srcset="a.avif" type="image/avif"><img src="a.gif"></picture>`:                      {"a.gif", "a.gif"},
		"![x](a.png#gh-dark-mode-only)![x](b.png#gh-light-mode-only)":                                         {"", "a.png"},
	} {
		p := Markdown(src).parts[0].runs[0].pic
		if got := [2]string{p.pick(false), p.pick(true)}; got != want {
			t.Errorf("%s: got %q, want %q", src, got, want)
		}
	}
}

// TestLinksAndPictures: a link gives its address as the document writes it, a
// link to a heading scrolls to it, and pictures come through Load.
func TestLinksAndPictures(t *testing.T) {
	src := "[Docs](docs/a.md) and [end](#the-end-1)\n\n![P](p.png)\n\n" + strings.Repeat("line\n\n", 60) + "## The end\n\nx\n\n## The end\n\nlast\n"
	var opened []string
	loaded := make(chan string, 9)
	tt := ui.NewTester(func() {
		View(Markdown(src), &Options{Size: 17, Open: func(to string) { opened = append(opened, to) }, Load: func(_ context.Context, from string) ([]byte, error) {
			loaded <- from
			return nil, errors.New("away")
		}})
	}, 400, 500)
	tt.Frame()
	if err := tt.Click("Docs"); err != nil || len(opened) != 1 || opened[0] != "docs/a.md" {
		t.Fatalf("the link gave %q, %v", opened, err)
	}
	if got := <-loaded; got != "p.png" {
		t.Errorf("loaded %q", got)
	}
	if err := tt.Click("end"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r, ok := tt.Find("last"); !ok || r.Y > 500 || r.Y < 0 {
		t.Errorf("the heading is not in view: %v %v", r, ok)
	}
}

// TestNotebook: a notebook shows its words, its code and its output, without
// the colour codes of a terminal.
func TestNotebook(t *testing.T) {
	d, err := Notebook([]byte(`{"cells":[{"cell_type":"markdown","source":["# T\n","a"]},{"cell_type":"code","source":"1/0","outputs":[{"output_type":"error","traceback":["Zero"]},{"output_type":"display_data","data":{"text/html":"<b>x</b>"}}]}],"metadata":{"language_info":{"name":"python"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := d.Outline(), "#T\na\n[code python 3]\n[code  4]\nx\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := plainText("\x1b[31mZero\x1b[0m"); got != "Zero" {
		t.Errorf("got %q", got)
	}
}

// TestDeepPage: a page that nests without end is read at once.
func TestDeepPage(t *testing.T) {
	if HTML(strings.Repeat("<div><blockquote><ul><li>", 100000) + "x").Empty() {
		t.Error("nothing to show")
	}
}

// TestWordsOfABadge: the words that a badge holds in HTML show as SVG text.
func TestWordsOfABadge(t *testing.T) {
	got := string(drawWords([]byte(`<svg><foreignObject x="6" y="10" width="198" style="font-size: 9px;color: #432787;text-align: center"><div>GITHUB &amp; MORE</div></foreignObject></svg>`)))
	for _, w := range []string{"<text x=\"105\"", "fill=\"#432787\"", ">GITHUB &amp; MORE</text>"} {
		if !strings.Contains(got, w) {
			t.Errorf("no %s in %s", w, got)
		}
	}
}
