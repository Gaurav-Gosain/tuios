package phone

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type tileForm int

const (
	// tileUnknown is until the first layout says how high the question is. A short
	// command does not wait for it.
	tileUnknown tileForm = iota
	tileCard
	// tileLine is a tile with too little room for the whole request. It has one
	// line, and the question opens over the tiles.
	tileLine
)

type askSizes struct {
	head, words, answers func() float32
	form                 *ui.Memo[tileForm]
}

func (z *askSizes) high() (float32, bool) {
	if z.head == nil || z.words == nil {
		return 0, false
	}
	head, words, answers := z.head(), z.words(), z.answers()
	return head + words + answers + askEdges, head > 0 && words > 0 && answers > 0
}

// tileFits chooses the form of the question of a tile. A request to allow
// something stands there only when all of it has room without a scroll.
func (q *asked) tileFits(room func() float32, small func() bool, large *ui.Signal[bool]) {
	laid := ui.NewSignal(false)
	z, a := q.sizes, q.a
	id := askID(ui.Untrack(q.row).Row)
	z.form = ui.NewMemo(func() tileForm {
		a.on()
		r := q.row()
		it := r.Item
		if !laid.Get() {
			if a.lay.Get().Panes == 1 || quickly(r.Row) {
				return tileCard
			}
			return tileUnknown
		}
		if !small() || it == nil || it.Kind != dc.AttentionApproval {
			return tileCard
		}
		high, ok := z.high()
		switch {
		case !ok:
			return tileUnknown
		case high <= room() || a.saysWhy == id && a.replying.Get():
			return tileCard
		}
		return tileLine
	})
	ui.AfterFrame(func() {
		if _, ok := z.high(); ok {
			laid.Set(true)
		}
	})
	ui.Watch(func() bool {
		a.on()
		return z.form.Get() == tileLine && (q.all.Get() || a.saysWhy == id)
	}, func(open, _ bool) {
		if open {
			large.Set(true)
		}
	})
}

// askTile is the line of a question that its tile has no room for.
func (a *App) askTile(q *asked, open func()) ui.Element {
	words := func() string {
		r := q.row()
		if tool, _ := toolOf(r.Item); risky(r.Item) && toolKinds[strings.ToLower(tool)] == toolCommand {
			return r.Name() + " asks to run a risky command"
		}
		return r.Name() + " " + kindWords(r.Item)
	}
	el := row(s.Wrap(true), s.Align(s.Center), s.Gap(10), s.Padding(10, 10, 10, 16), s.Margin(6, 0), s.Radius(22), s.NoShrink(true), raisedStyle, rises())
	el.Children(func() {
		row(s.Gap(10), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Basis(func() s.Length { return s.Px(150 * a.scale()) })).Children(func() {
			needDot()
			txt(words, font.Line, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
		})
		button("Look", lookPlain, func() {
			q.hold()
			open()
		}).Label("Look: "+ui.Untrack(q.row).Name()).Style(s.MinHeight(touch), s.Padding(8, 18))
	})
	a.lightsAsk(el, q)
	return el
}
