package changes

import (
	"math"
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/editreview"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
)

const (
	editGutter = 16
	editPad    = 12
)

type line struct {
	i int
	editreview.Line
}

// EditReview shows an edit an agent holds for approval, one line per row,
// and counts the lines the person saw.
type EditReview struct {
	body   integration.EditBody
	mono   string
	size   float32
	review *editreview.Review
	cols   int
	left   *ui.Signal[int]
	done   *ui.Signal[bool]
}

// NewEditReview returns the review of body in the mono font at size.
func NewEditReview(body integration.EditBody, mono string, size float32) *EditReview {
	if size == 0 {
		size = 12
	}
	return &EditReview{body: body, mono: mono, size: size, left: ui.NewSignal(-1), done: ui.NewSignal(false)}
}

// Complete reports whether every line was in view at the current width. It
// is reactive.
func (r *EditReview) Complete() bool { return r.done.Get() }

// Left is how many lines were not in view yet, -1 before the first layout.
// It is reactive.
func (r *EditReview) Left() int { return r.left.Get() }

func (r *EditReview) rowH() float32 { return float32(math.Round(float64(r.size) * 1.5)) }

// View shows the lines. It fills its parent.
func (r *EditReview) View() ui.Element {
	box := ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	size := box.Size()
	cols := ui.NewMemo(func() int {
		w := size.Get().Width
		if w <= 0 {
			return 0
		}
		return max(editreview.MinWidth, int((w-2*editPad-editGutter)/(r.size*0.6)))
	})
	lines := ui.NewMemoFunc(func() []line {
		n := cols.Get()
		if n == 0 {
			return nil
		}
		ls := editreview.Lines(r.body, n)
		out := make([]line, len(ls))
		for i, l := range ls {
			out[i] = line{i, l}
		}
		return out
	}, slices.Equal[[]line])
	sc := ui.NewScrollState()
	ui.Watch(func() [3]float32 {
		return [3]float32{float32(cols.Get()), sc.Y(), size.Get().Height}
	}, func(k, _ [3]float32) {
		n := int(k[0])
		if n == 0 {
			return
		}
		ls := lines.Peek()
		if r.review == nil || r.cols != n {
			r.review, r.cols = editreview.New(len(ls), n), n
		}
		h := r.rowH()
		r.review.Shown(n, int(k[1]/h), int(math.Ceil(float64((k[1]+k[2])/h))))
		r.left.Set(r.review.Left())
		r.done.Set(r.review.Complete())
	})
	box.Label("Edit").Children(func() {
		ui.List(lines, func(l line) int { return l.i }, func(l line, _ ui.ListRow) { r.row(l.Line) }).RowHeight(r.rowH()).TrackScroll(sc).Label("Lines of the edit").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	})
	return box
}

func (r *EditReview) row(l editreview.Line) {
	bg := func() s.Color { return s.Transparent }
	fg := theme.Text
	switch l.Kind {
	case editreview.KindOld:
		bg = func() s.Color { return theme.Err().Alpha(0.12) }
	case editreview.KindNew:
		bg = func() s.Color { return theme.Ok().Alpha(0.12) }
	case editreview.KindHead:
		fg = theme.Text3
	case editreview.KindNote:
		fg = theme.Text4
	}
	ui.Row().Style(s.Height(r.rowH()), s.Width(s.Fill), s.Padding(0, editPad), s.Align(s.Center), s.Background(bg)).Children(func() {
		ui.Box().Style(s.Width(editGutter), s.NoShrink(true)).Children(func() {
			if l.Cont {
				ui.Text("↳").Style(s.FontSize(11), s.TextColor(theme.Text4))
			}
		})
		if l.Kind == editreview.KindHead {
			ui.Text(l.Text).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(fg), s.SingleLine(true))
			return
		}
		ui.Text(l.Text).Style(s.Font(r.mono), s.FontSize(r.size), s.TextColor(fg), s.SingleLine(true))
	})
}
