package term

import (
	"image"
	"math"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	cells "github.com/Gaurav-Gosain/tuios/internal/layout"
)

const (
	glanceScrollback = 1 << 16
	cellAspect       = 0.6
	cursorSettle     = 60 * time.Millisecond
)

type mute struct{ *gate }

func (mute) Write(b []byte) (int, error)               { return len(b), nil }
func (mute) ResizePixels(cols, rows, cw, ch int) error { return nil }

type glance struct {
	c      *ui.Context
	size   func() ui.Size
	term   *ui.Signal[*terminal.Terminal]
	err    *ui.Signal[string]
	at     *ui.Signal[image.Point]
	screen *ui.Signal[image.Point]
	cell   *ui.Signal[ui.Size]
	seen   cells.PiPScreen
	placed bool
	queued bool
}

// Glance shows the end of the pane id of host, live and read-only, in the
// cells that size holds. It has a stream of its own that asks the daemon for
// no size, so the pane keeps the size its own view gives it.
func (ps *Panes) Glance(host, id string, size func() ui.Size) {
	set := ps.set
	line := set.FontSize * set.LineHeight
	g := &glance{c: ui.Current(), size: size,
		term: ui.NewSignal[*terminal.Terminal](nil), err: ui.NewSignal(""),
		at: ui.NewSignal(image.Point{}), screen: ui.NewSignal(image.Point{}),
		cell: ui.NewSignal(ui.Size{Width: set.FontSize * cellAspect, Height: line})}
	dial := ps.dial
	if host != "" {
		dial = client.Host(host)
	}
	p := New(id, dial, set)
	p.light, p.dark = ps.light, ps.dark
	done := false
	go g.attach(p, func() bool { return done })
	ui.OnCleanup(func() {
		done = true
		p.Close()
	})
	ui.Watch(size, func(_, _ ui.Size) { g.follow() })
	ui.Dynamic(func() {
		t := g.term.Get()
		if t == nil {
			ui.Text(func() string {
				if e := g.err.Get(); e != "" {
					return stateText(Failed, e)
				}
				return stateText(Attaching, "")
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			return
		}
		ui.Box().Style(s.Position(s.Absolute),
			s.Left(func() float32 { return -float32(g.at.Get().X) * g.cell.Get().Width }),
			s.Top(func() float32 { return -float32(g.at.Get().Y) * g.cell.Get().Height }),
			s.Width(func() float32 { return float32(g.screen.Get().X) * g.cell.Get().Width }),
			s.Height(func() float32 { return float32(g.screen.Get().Y) * g.cell.Get().Height }),
		).Children(func() { terminal.View(t).Style(fill).TabStop(false) })
	})
}

func (g *glance) attach(p *Pane, done func() bool) {
	fail := func(err error) { g.c.Post(func() { g.err.Set(err.Error()) }) }
	l, err := p.open()
	if err != nil {
		fail(err)
		return
	}
	conn := &gate{link: l, ready: make(chan struct{})}
	o := options(p.set)
	o.Theme, o.DarkTheme = p.themes()
	o.Conn = mute{conn}
	o.Padding, o.PaddingColor = terminal.Padding{}, terminal.PaddingBackground
	o.Scrollback, o.NoBlink, o.CopyOnSelect = glanceScrollback, true, 0
	o.OnKey = func(ui.Modifiers, ui.Key) bool { return true }
	o.OnText = func(string) bool { return true }
	o.CursorPainter = g.painted
	t, err := terminal.New(o)
	if err != nil {
		_ = l.Close()
		fail(err)
		return
	}
	resize := func(cols, rows int) {
		t.Resize(cols, rows)
		g.c.Post(func() { g.screen.Set(image.Pt(cols, rows)) })
	}
	resize(l.start(resize, func(bool) {}))
	close(conn.ready)
	g.c.Post(func() {
		if done() {
			_ = t.Close()
			_ = l.Close()
			return
		}
		p.link = l
		p.term.Set(t)
		g.term.Set(t)
	})
}

func (g *glance) painted(_ *ui.Painter, c terminal.CursorPaint) {
	if c.Layer != terminal.CursorUnder || c.CellSize.Width <= 0 || c.CellSize.Height <= 0 {
		return
	}
	cell := func(v, size float32) int { return int(math.Round(float64(v / size))) }
	g.seen.Cursor = image.Pt(cell(c.Cell.X-c.Grid.X, c.CellSize.Width), cell(c.Cell.Y-c.Grid.Y, c.CellSize.Height))
	g.seen.CursorHidden = !c.Shown
	size := c.CellSize
	if !g.queued {
		g.queued = true
		g.c.Post(func() {
			g.queued = false
			g.cell.Set(size)
			g.follow()
		})
	}
}

func (g *glance) follow() {
	t := g.term.Peek()
	if t == nil {
		return
	}
	cols, rows := t.Size()
	g.seen.Size, g.seen.LastRow = image.Pt(cols, rows), 0
	for y := rows - 1; y > g.seen.Cursor.Y; y-- {
		if strings.TrimSpace(t.RowText(y)) != "" {
			g.seen.LastRow = y
			break
		}
	}
	box, cell := g.size(), g.cell.Peek()
	w, h := int(box.Width/cell.Width+0.01), int(box.Height/cell.Height+0.01)
	if w <= 0 || h <= 0 {
		return
	}
	g.at.Set(g.seen.Follow(w, h, g.at.Peek(), g.placed))
	g.placed = true
}

// CursorLine is the row of the cursor of the pane id and how many cells of
// that row hold text. It is false while the pane shows no cursor row. It
// tracks: the pane's output changes it.
func (ps *Panes) CursorLine(id string) (row, width int, ok bool) {
	ps.moved.Get()
	ps.watched.Store(&id)
	p := ps.m[id]
	if p == nil {
		return 0, 0, false
	}
	t := p.term.Get()
	if t == nil {
		return 0, 0, false
	}
	row, alt := t.CursorRow()
	if !alt {
		row -= t.Viewport().Top
	}
	if _, rows := t.Size(); row < 0 || row >= rows {
		return 0, 0, false
	}
	return row, ansi.StringWidth(strings.TrimRight(t.RowText(row), " ")), true
}

// Unwatch ends the tracking of CursorLine.
func (ps *Panes) Unwatch() { ps.watched.Store(nil) }

func (p *Pane) output() {
	if p.group == nil {
		return
	}
	p.timesStale()
	if id := p.group.watched.Load(); id == nil || *id != p.ID || !p.group.moving.CompareAndSwap(false, true) {
		return
	}
	p.ctx.Post(func() {
		p.ctx.After(cursorSettle, func() {
			p.group.moving.Store(false)
			p.group.moved.Set(p.group.moved.Peek() + 1)
		})
	})
}
