package term

import (
	"slices"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/timemarks"
)

const (
	timesGap    = 500 * time.Millisecond
	timesSettle = 60 * time.Millisecond
)

var timeLabel = s.Of(s.Position(s.Absolute), s.Right(padX/2), s.Padding(0, 7), s.Radius(5), s.Justify(s.Center),
	s.Background(theme.Raised), s.TextColor(theme.Text3), s.FontSize(11.5), s.FontFeatures("tnum"), s.SingleLine(true))

type times struct {
	labels *ui.Signal[[]timemarks.Label]
	seen   *ui.Signal[terminal.Viewport]
	last   time.Time
}

func newTimes() times {
	return times{
		labels: ui.NewSignalFunc[[]timemarks.Label](nil, slices.Equal[[]timemarks.Label]),
		seen:   ui.NewSignal(terminal.Viewport{}),
	}
}

// TimeMarks reports whether each pane shows when its commands and agent turns
// ran.
func (ps *Panes) TimeMarks() bool { return ps.timed.Load() }

// ShowTimeMarks shows or hides the times on every pane.
func (ps *Panes) ShowTimeMarks(on bool) {
	ps.timed.Store(on)
	ps.timesOn.Set(on)
}

func (p *Pane) timesStale() {
	if p.group.timed.Load() && p.timesQueued.CompareAndSwap(false, true) {
		p.ctx.Post(func() {
			p.ctx.After(max(timesGap-time.Since(p.times.last), timesSettle), func() {
				p.timesQueued.Store(false)
				p.readTimes()
			})
		})
	}
}

func (p *Pane) readTimes() {
	if p.closed || !p.group.timed.Load() || p.hooks == nil || p.hooks.Times == nil || !p.view.Valid() {
		return
	}
	p.times.last = time.Now()
	p.hooks.Times(p.ID, func(marks []timemarks.Mark, scrollback int) {
		if t := p.term.Peek(); t != nil && !p.closed {
			view := t.Viewport()
			p.times.labels.Set(timemarks.Labels(marks, view.Total-view.Rows-scrollback))
			p.times.seen.Set(view)
		}
	})
}

func (p *Pane) followScroll(t *terminal.Terminal) {
	was := t.Viewport()
	p.view.DrawOver(func(*ui.Painter, ui.Rect) {
		now := t.Viewport()
		if now == was || !p.group.timed.Load() {
			return
		}
		if now.Total != was.Total {
			p.timesStale()
		}
		was = now
		p.ctx.Post(func() { p.times.seen.Set(now) })
	})
}

func (p *Pane) timesView() {
	t := p.term.Peek()
	ui.Current().Post(p.readTimes)
	ui.Dynamic(func() {
		view, labels := p.times.seen.Get(), p.times.labels.Get()
		rowH, top, ok := t.RowMetrics()
		if !ok || view.Alt {
			return
		}
		for _, l := range labels {
			y := l.Row - view.Top
			if y < 0 || y >= view.Rows || len(l.Text)+4 > view.Cols {
				continue
			}
			ui.Box().Style(timeLabel, s.Top(top+float32(y)*rowH), s.Height(rowH)).Label("Time mark").
				Tooltip(func() string { return timemarks.Full(l.At, time.Now()) }).
				Children(func() { ui.Text(l.Text) })
		}
	})
}
