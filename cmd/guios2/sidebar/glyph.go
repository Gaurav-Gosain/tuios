package sidebar

import (
	"math"
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// GlyphSize is the side of a session's layout glyph, in DIPs.
const GlyphSize = 16

const glyphGap = 1.5

type cell struct {
	r     layout.Rect
	state proto.Status
}

func glyphCells(tree *proto.Layout, panes []string, zoomed string, arr *proto.Arrange, size float32, state func(string) proto.Status) []cell {
	res := layout.Compute(layout.Input{Tree: tree, Panes: panes, Zoomed: zoomed, Arrange: arr, W: size, H: size, Gap: glyphGap})
	out := make([]cell, 0, len(res.Rects))
	thin := false
	for _, id := range panes {
		r, ok := res.Rects[id]
		if !ok {
			continue
		}
		thin = thin || r.W < minCell || r.H < minCell
		out = append(out, cell{r: r, state: state(id)})
	}
	if thin {
		return gridCells(out, size)
	}
	return out
}

const (
	minCell   = 3
	gridLimit = 9
)

func gridCells(cs []cell, size float32) []cell {
	byNeed := slices.Clone(cs)
	slices.SortStableFunc(byNeed, func(a, b cell) int { return urgency(a.state) - urgency(b.state) })
	byNeed = byNeed[:min(len(byNeed), gridLimit)]
	n := len(byNeed)
	cols := int(math.Ceil(math.Sqrt(float64(n))))
	rows := (n + cols - 1) / cols
	w := (size - glyphGap*float32(cols-1)) / float32(cols)
	h := (size - glyphGap*float32(rows-1)) / float32(rows)
	for i := range byNeed {
		x, y := i%cols, i/cols
		byNeed[i].r = layout.Rect{X: float32(x) * (w + glyphGap), Y: float32(y) * (h + glyphGap), W: w, H: h}
	}
	return byNeed
}

func urgency(st proto.Status) int {
	switch st {
	case proto.Waiting:
		return 0
	case proto.Failed:
		return 1
	case proto.Working:
		return 2
	}
	return 3
}

func cellColor(p *theme.Palette, st proto.Status, accent s.Color, hasAccent bool) s.Color {
	switch st {
	case proto.Waiting:
		return p.Need
	case proto.Working:
		return p.Work
	case proto.Failed:
		return p.Err.Alpha(0.85)
	}
	if hasAccent {
		return accent.Alpha(0.8)
	}
	return p.Text4.Alpha(0.75)
}

func glyph(st *store.Store, sess *store.Session) {
	cells := ui.NewMemoFunc(func() []cell {
		return glyphCells(sess.Layout.Get(), sess.Panes.Get(), sess.Zoomed.Get(), sess.Arrange.Get(), GlyphSize, func(id string) proto.Status {
			if p := st.Pane(id); p != nil {
				return p.Status.Get()
			}
			return proto.Idle
		})
	}, sameCells)
	var box ui.Element
	ui.Box().Ref(&box).Style(glyphStyle).Draw(func(p *ui.Painter, r ui.Rect) {
		l, d := theme.Palettes(theme.Hue.Peek())
		acc, hasAcc := accentColor(sess.Accent.Peek())
		cs := cells.Peek()
		if len(cs) == 0 {
			p.Fill(r, s.LightDark(l.Text4.Alpha(0.75), d.Text4.Alpha(0.75)), 2)
			return
		}
		for _, c := range cs {
			cr := ui.Rect{X: r.X + c.r.X, Y: r.Y + c.r.Y, W: c.r.W, H: c.r.H}
			p.Fill(cr, s.LightDark(cellColor(&l, c.state, acc, hasAcc), cellColor(&d, c.state, acc, hasAcc)), 2)
		}
	})
	ui.Effect(func() {
		cells.Get()
		sess.Accent.Get()
		theme.Hue.Get()
		box.Repaint()
	})
}

func sameCells(a, b []cell) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

var glyphStyle = s.Of(s.Width(GlyphSize), s.Height(GlyphSize), s.NoShrink(true))
