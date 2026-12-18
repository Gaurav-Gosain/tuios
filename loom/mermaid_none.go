//go:build loom_nomermaid

package loom

// The loom_nomermaid build tag leaves sketch out of the binary, for a small
// build such as WebAssembly in a web page. A mermaid block then shows its
// source under a note.

const mermaidNone = "This build does not draw diagrams. Run the document in tuios to see the diagram."

type mermaidWidget struct {
	code *codeWidget

	content int
	view    int
	over    bool
}

func (s *Surface) buildMermaid(b *box, vars map[string]any) widget {
	return &mermaidWidget{code: s.buildCode(b, vars).(*codeWidget)}
}

type sketchCache struct{}

// Hooks are what a surface tells its host about the diagrams it draws. A
// build with the loom_nomermaid tag draws no diagrams, so it calls none.
type Hooks struct {
	Missing func(typ string)
	Drawn   func()
}

// SetHooks sets what the surface tells its host about its diagrams.
func (s *Surface) SetHooks(h Hooks) { s.hooks = h }

// RetryExternal does nothing in a build with the loom_nomermaid tag.
func RetryExternal() bool { return false }

func (w *mermaidWidget) measure(s *Surface, b *box, maxW int) (int, int) {
	_, h := w.code.measure(s, b, maxW)
	return maxW, h + 1
}

func (w *mermaidWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	if r.Dx() <= 0 || r.Dy() <= 0 {
		return
	}
	c.drawLine(r.Min.X, r.Min.Y, r.Dx(), plainLine(mermaidNone, style{fg: "mute"}), alignLeft)
	r.Min.Y++
	w.code.paint(s, b, c, r)
}
