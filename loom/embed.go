package loom

import (
	"tuios.dev/cell"
	"tuios.dev/tml"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

// embedRows is the most rows a TML document inside Markdown takes.
const embedRows = 200

// MarkdownEmbed returns a hook for kit.Markdown's Embed field that draws a
// tml fence as a live TML document, in the frame's theme. Other fences, and
// a document with errors, stay code blocks. limits bound each document; nil
// means tml.DefaultLimits.
//
// A document inside Markdown does not draw tml fences of its own Markdown
// again: they stay code.
func MarkdownEmbed(limits *tml.Limits) func(lang, src string) kit.Embed {
	return func(lang, src string) kit.Embed {
		if lang != "tml" {
			return nil
		}
		doc, _, err := tml.Check([]byte(src), &tml.ValidateOptions{Limits: limits})
		if err != nil {
			return nil
		}
		return &tmlEmbed{doc: doc, limits: limits}
	}
}

type tmlEmbed struct {
	doc    *tml.Node
	limits *tml.Limits
	s      *Surface
	theme  *token.Fitted
	ascii  bool
	w, h   int
}

func (e *tmlEmbed) surface(f *ui.Frame) *Surface {
	ascii := f.Glyph == &ui.ASCIIGlyphs
	if e.s != nil && e.theme == f.Theme && e.ascii == ascii {
		return e.s
	}
	pal := ThemePalette(f.Theme, ascii)
	if e.s == nil {
		s, err := New(e.doc, &Options{Palette: pal, Limits: e.limits, Placement: "markdown"})
		if err != nil {
			return nil
		}
		s.embedded = true
		e.s = s
	} else {
		e.s.SetPalette(pal)
	}
	e.theme, e.ascii, e.w = f.Theme, ascii, 0
	return e.s
}

// Height lays the document out at width w and gives the
// natural height of its content.
func (e *tmlEmbed) Height(f *ui.Frame, w int) int {
	s := e.surface(f)
	if s == nil {
		return 1
	}
	if e.w == w && e.h > 0 {
		return e.h
	}
	s.Render(w, 1)
	if s.root == nil {
		return 1
	}
	e.w, e.h = w, min(max(s.pageHeight(w), 1), embedRows)
	return e.h
}

// Draw draws the document in r.
func (e *tmlEmbed) Draw(f *ui.Frame, r cell.Rect) {
	s := e.surface(f)
	if s == nil || r.Empty() {
		return
	}
	src := s.Render(r.W, r.H).b
	src.TouchAll()
	src.Blit(f.Buf, r.X, r.Y, cell.Rect{W: r.W, H: r.H})
}
