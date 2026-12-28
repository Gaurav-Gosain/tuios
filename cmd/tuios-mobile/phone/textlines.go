package phone

import (
	"math"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

func inkOf(run termview.Run) s.Color {
	c := col(run.Fg)
	if run.Faint {
		c = c.Alpha(0.55)
	}
	return c
}

func drawTextLines(pt *ui.Painter, cell ui.Rect, run termview.Run) {
	if run.Link && run.Underline == uv.UnderlineNone {
		run.Underline, run.UnderlineColor, run.Faint = uv.UnderlineDotted, run.Fg, true
	}
	if run.Underline == uv.UnderlineNone && !run.Strike {
		return
	}
	scale := pt.Scale()
	snap := func(v float32) float32 { return float32(math.Round(float64(v*scale))) / scale }
	thick := max(1/scale, snap(cell.H/18))
	if run.Strike {
		pt.Fill(ui.Rect{X: cell.X, Y: snap(cell.Y + cell.H*0.52), W: cell.W, H: thick}, inkOf(run), 0)
	}
	if run.Underline == uv.UnderlineNone {
		return
	}
	ink := col(run.UnderlineColor)
	if run.Faint {
		ink = ink.Alpha(0.55)
	}
	low := cell.Y + cell.H - thick
	base := snap(cell.Y + cell.H*0.88)
	steps := func(on, gap, radius float32) {
		n := max(1, int(math.Round(float64(cell.W/(on+gap)))))
		step := cell.W / float32(n)
		for i := range n {
			pt.Fill(ui.Rect{X: snap(cell.X + float32(i)*step), Y: min(base, low), W: max(snap(step*on/(on+gap)), 1/scale), H: thick}, ink, radius)
		}
	}
	unit := cell.W / float32(run.Cells)
	switch run.Underline {
	case uv.UnderlineDouble:
		pt.Fill(ui.Rect{X: cell.X, Y: min(base-thick, low-2*thick), W: cell.W, H: thick}, ink, 0)
		pt.Fill(ui.Rect{X: cell.X, Y: min(base+thick, low), W: cell.W, H: thick}, ink, 0)
	case uv.UnderlineDotted:
		round := thick / 2
		if thick*scale < 4 {
			round = 0
		}
		steps(thick, thick*1.5, round)
	case uv.UnderlineDashed:
		steps(unit*0.6, unit*0.4, 0)
	case uv.UnderlineCurly:
		wave := min(thick*1.3, cell.H*0.08)
		mid := min(base+thick/2, cell.Y+cell.H-wave-thick/2)
		half := unit / 2
		path := new(ui.Path).MoveTo(cell.X, mid)
		for i := range run.Cells * 2 {
			x, up := cell.X+float32(i)*half, 2*wave
			if i%2 == 1 {
				up = -up
			}
			path.QuadTo(x+half/2, mid-up, x+half, mid)
		}
		pt.StrokePath(path, thick, ink)
	default:
		pt.Fill(ui.Rect{X: cell.X, Y: min(base, low), W: cell.W, H: thick}, ink, 0)
	}
}

// drawCursor draws the shape that the program asks for. It says if that hides
// the character in the cell.
func drawCursor(pt *ui.Painter, cell ui.Rect, cur *termview.Cursor, paint s.Color) bool {
	thick := max(2, cell.H/12)
	switch cur.Shape {
	case vt.CursorBar:
		pt.Fill(ui.Rect{X: cell.X, Y: cell.Y, W: thick, H: cell.H}, paint, 1)
	case vt.CursorUnderline:
		pt.Fill(ui.Rect{X: cell.X, Y: cell.Y + cell.H - thick, W: cell.W, H: thick}, paint, 1)
	default:
		pt.Fill(cell, paint, 1)
		return true
	}
	return false
}

// runAt is the character in column x of a line. A blank cell has none.
func runAt(line termview.Line, x int) (termview.Run, bool) {
	for _, run := range line.Runs {
		at := x - run.Col
		if at < 0 || at >= run.Cells {
			continue
		}
		if run.Cells == len(run.Text) {
			run.Text = run.Text[at : at+1]
		}
		run.Col, run.Cells = x, 1
		return run, strings.TrimSpace(run.Text) != ""
	}
	return termview.Run{}, false
}
