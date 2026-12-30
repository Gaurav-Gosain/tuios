// Package mdview shows a Markdown document as GitHub does: the README of a
// project, a note, a reply. It is the markdown view of MyGo with the look of
// guios, links that open files, local images, and the HTML blocks that
// READMEs use for banners, badges and tables of screenshots.
package mdview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown"

	"github.com/Gaurav-Gosain/tuios/internal/guios/preview"
)

// Options say where a document lives and what its links do.
type Options struct {
	// Dir is the folder of the document. Relative links and images resolve
	// from it. Images load only from inside the git work tree around it.
	Dir string
	// Mono is the font of code. Empty is the system's monospaced font.
	Mono string
	// OnOpen opens a local file that a link names. Nil leaves such links
	// inert.
	OnOpen func(path string)
	// FontSize is the size of body text, 14 when zero.
	FontSize float32
}

// Doc is one document view's state: its options, its anchor and the HTML
// trees and pictures it has made. Make one per document, outside the view.
type Doc struct {
	o      Options
	md     markdown.Options
	anchor *ui.Signal[string]
	trees  map[string]*hNode
	pics   map[string]*pic
	load   func(url string) (ui.ImageSource, error)
}

// New makes the state of a document view.
func New(o Options) *Doc {
	if o.FontSize == 0 {
		o.FontSize = 14
	}
	d := &Doc{o: o, anchor: ui.NewSignal(""), trees: map[string]*hNode{}, pics: map[string]*pic{}}
	d.load = docImages(o.Dir)
	d.md = markdown.Options{
		Theme:     Theme(o.FontSize, o.Mono),
		LoadImage: d.load,
		OnLink:    d.link,
		Anchor:    d.anchor.Get,
		HTML:      d.html,
	}
	return d
}

// Prepare returns the source as the view reads it: HTML elements that
// blank lines split joined back into one block, and tabs in code fences
// set to four columns.
func Prepare(src string) string {
	return mergeHTMLBlocks(detabFences(strings.ToValidUTF8(src, "\uFFFD")))
}

// View shows the document that src returns in a column at most 760 wide,
// centred. The caller puts it in a scroll view.
func (d *Doc) View(src func() string) *markdown.ViewElement {
	prepared := ui.NewMemo(func() string { return Prepare(src()) })
	var v *markdown.ViewElement
	ui.Column().Style(s.Width(s.Fill), s.Padding(24, 28, 40, 28), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760)).Children(func() {
			v = markdown.View(prepared, &d.md)
		})
	})
	return v
}

// Theme returns the look of a document in guios: GitHub's sizes, the
// window's colours.
func Theme(size float32, mono string) *markdown.Theme {
	t := &markdown.Theme{
		FontSize:            size,
		LineHeight:          1.6,
		CodeFont:            mono,
		Text:                s.Palette.Text,
		Muted:               s.Palette.TextMuted,
		Link:                s.Palette.Accent,
		Strong:              s.Palette.Text,
		Code:                s.Palette.Text,
		CodeBackground:      s.Palette.Surface,
		CodeSize:            0.86,
		BlockSpacing:        0.9,
		QuoteBar:            s.Palette.Border,
		QuoteText:           s.Palette.TextMuted,
		Rule:                s.Palette.Border,
		CodeBlockBackground: s.Palette.Surface,
		CodeBlockRadius:     8,
		TableBorder:         s.Palette.Border,
		TableHeader:         s.Palette.Surface,
		Checkbox:            s.Palette.Accent,
	}
	sizes := [6]float32{2, 1.5, 1.25, 1.05, 0.95, 0.9}
	for i := range t.Headings {
		h := &t.Headings[i]
		h.Size, h.Weight = sizes[i], s.Semibold
		h.Top, h.Bottom = 1.5, 0.6
		h.Rule = i < 2
		if i == 5 {
			h.Color = s.Palette.TextMuted
		}
	}
	return t
}

func (d *Doc) link(url string) bool {
	switch {
	case strings.HasPrefix(url, "#"):
		d.anchor.Set(url)
	case strings.Contains(url, "://") || strings.HasPrefix(url, "mailto:"):
		if ui.SafeToOpen(url) {
			ui.Current().OpenURL(url)
		}
	default:
		p := url
		if i := strings.IndexAny(p, "#?"); i >= 0 {
			p = p[:i]
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(d.o.Dir, filepath.FromSlash(p))
		}
		if _, err := os.Stat(p); err == nil && d.o.OnOpen != nil {
			d.o.OnOpen(p)
		}
	}
	return true
}

const imageFileMax = 4 << 20

func docImages(dir string) func(url string) (ui.ImageSource, error) {
	root := dir
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			root = d
			break
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return func(url string) (ui.ImageSource, error) {
		if strings.Contains(url, "://") || strings.HasPrefix(url, "data:") || strings.HasPrefix(url, "//") {
			return nil, errors.New("web images do not load")
		}
		p := strings.TrimPrefix(url, "file:")
		if i := strings.IndexAny(p, "?#"); i >= 0 {
			p = p[:i]
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, filepath.FromSlash(p))
		}
		p = filepath.Clean(p)
		if rel, err := filepath.Rel(root, p); err != nil || strings.HasPrefix(rel, "..") {
			return nil, errors.New("the image is outside the document's folder")
		}
		if strings.EqualFold(filepath.Ext(p), ".svg") {
			fi, err := os.Stat(p)
			if err != nil {
				return nil, err
			}
			if fi.Size() > imageFileMax {
				return nil, preview.ErrTooLarge
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return nil, err
			}
			return ui.ParseSVG(data)
		}
		pic, err := preview.DecodeImage(context.Background(), p, 2048)
		if err != nil {
			return nil, err
		}
		if pic.Data != nil {
			return ui.DecodeBitmap(pic.Data)
		}
		return ui.NewBitmap(pic.Img), nil
	}
}
