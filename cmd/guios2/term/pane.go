// Package term is the terminal pane of guios2: a daemon pane's stream
// shown in a terminal view, with its history, resize and end.
package term

import (
	"context"
	"io"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/transfer"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/copymode"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/hints"
)

// State is where a pane's stream is.
type State uint8

const (
	// Attaching: the stream is opening.
	Attaching State = iota
	// Live: the terminal shows the pane.
	Live
	// Failed: the stream did not open; Err says why.
	Failed
	// Ended: the pane's program ended or its window closed.
	Ended
)

// Pane is one daemon pane shown in a terminal. It outlives the views that
// show it: a layout change that mounts its view again keeps the terminal
// and the stream.
type Pane struct {
	ID   string
	host string

	State *ui.Signal[State]
	Err   *ui.Signal[string]
	Title *ui.Signal[string]

	// Keys sees the keys and text typed in the pane before the program
	// in it. Set it before the pane shows.
	Keys Keys

	term *ui.Signal[*terminal.Terminal]
	copy *ui.Signal[*copymode.Mode]

	history    *ui.Signal[*scrollback]
	historyVer *ui.Signal[int]

	finding      *ui.Signal[bool]
	findAgain    *ui.Signal[int]
	findQuery    *ui.Signal[string]
	found        *ui.Signal[terminal.SearchStatus]
	findProgress *ui.Signal[string]
	stopHistory  context.CancelFunc

	armed   *ui.Signal[string]
	waiting string

	hooks  *Hooks
	group  *Panes
	ctx    *ui.Context
	view   ui.Element
	scroll func(ui.ScrollEvent) bool
	click  func()
	set    settings.Settings
	open   func() (link, error)

	themeMu     sync.Mutex
	light, dark *terminal.Theme
	once        sync.Once
	link        link
	closed      bool
	focusing    bool

	times       times
	timesQueued atomic.Bool
}

// Keys takes keys and text typed in a pane, as the tuios key router.
type Keys interface {
	Key(pane string, mods ui.Modifiers, key ui.Key) bool
	Text(pane, text string) bool
}

type link interface {
	io.ReadWriteCloser
	start(resized func(cols, rows int), history func(ids bool)) (cols, rows int)
	fetchHistory(t client.HistoryHolder)
	clear() error
	gone() <-chan struct{}
}

type daemonLink struct{ *client.Stream }

func (d daemonLink) start(resized func(cols, rows int), history func(ids bool)) (int, int) {
	d.OnResized, d.OnHistory = resized, history
	return d.Welcome.Cols, d.Welcome.Rows
}

func (d daemonLink) fetchHistory(t client.HistoryHolder) { d.FetchHistory(t) }
func (d daemonLink) clear() error                        { return d.Clear(proto.ClearScreen) }
func (d daemonLink) gone() <-chan struct{}               { return d.Gone }

// New makes the pane for id on the daemon dial names. It attaches when a
// view first shows it.
func New(id string, dial client.Dialer, set settings.Settings) *Pane {
	return &Pane{
		ID: id, set: set,
		open: func() (link, error) {
			s, err := client.AttachVia(dial, id)
			if err != nil {
				return nil, err
			}
			return daemonLink{s}, nil
		},
		State: ui.NewSignal(Attaching),
		Err:   ui.NewSignal(""),
		Title: ui.NewSignal(""),
		term:  ui.NewSignal[*terminal.Terminal](nil),
		copy:  ui.NewSignal[*copymode.Mode](nil),

		times:      newTimes(),
		history:    ui.NewSignal[*scrollback](nil),
		historyVer: ui.NewSignal(0),

		armed:        ui.NewSignal(""),
		finding:      ui.NewSignal(false),
		findAgain:    ui.NewSignal(0),
		findQuery:    ui.NewSignal(""),
		found:        ui.NewSignal(terminal.SearchStatus{}),
		findProgress: ui.NewSignal(""),
	}
}

// Terminal returns the pane's terminal, nil until it attached. It tracks.
func (p *Pane) Terminal() *terminal.Terminal { return p.term.Get() }

// Close ends the stream and frees the terminal.
func (p *Pane) Close() {
	p.closed = true
	p.stopFindHistory()
	if t := p.term.Peek(); t != nil {
		t.Close()
	}
	if p.link != nil {
		p.link.Close()
	}
}

var fill = s.Of(s.Width(s.Fill), s.Height(s.Fill))

// View shows the pane: the terminal once attached, else a line that says
// where the stream is. The terminal takes the focus as it shows.
func (p *Pane) View() ui.Element { return p.show(func() bool { return true }) }

// Focus gives the pane's terminal the keyboard focus. While a dialog, a menu
// or the palette has the focus, the pane takes it after that closes.
func (p *Pane) Focus() {
	if p.view == (ui.Element{}) {
		return
	}
	over := p.ctx != nil && p.ctx.FocusInOverlay()
	if p.group != nil {
		p.group.due = nil
		if over {
			p.group.due = p
		}
	}
	if over {
		p.focusAfter()
		return
	}
	p.view.Focus()
}

const focusRetry = 30 * time.Millisecond

func (p *Pane) focusAfter() {
	if p.focusing {
		return
	}
	p.focusing = true
	p.ctx.After(focusRetry, func() {
		p.focusing = false
		if !p.closed && (p.group == nil || p.group.due == p) {
			p.Focus()
		}
	})
}

func (p *Pane) show(focus func() bool) ui.Element {
	c := ui.Current()
	p.ctx = c
	p.once.Do(func() { go p.attach(c, p.set) })
	box := ui.Box().Style(fill, s.Overflow(s.Clip))
	box.Children(func() {
		ui.Box().Style(liftBox, s.Top(func() float32 { return -p.lift() }), s.Bottom(p.lift)).Children(func() {
			p.body(c, focus)
			if p.group != nil {
				ui.Show(func() bool { return p.group.timesOn.Get() && p.term.Get() != nil && p.copy.Get() == nil }, p.timesView)
			}
		})
		p.decisionBar()
		p.scrollbackDialog()
		ui.Show(func() bool { return p.finding.Get() && p.term.Get() != nil && p.copy.Get() == nil }, func() {
			p.findBar(p.term.Peek())
		})
	})
	return box
}

var liftBox = s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0))

func (p *Pane) body(c *ui.Context, focus func() bool) {
	ui.Dynamic(func() {
		t := p.term.Get()
		if t == nil {
			ui.Text(func() string { return stateText(p.State.Get(), p.Err.Get()) }).
				Style(s.Margin(14), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			return
		}
		if m := p.copy.Get(); m != nil {
			p.view = p.copyView(c, t, m)
		} else {
			p.view = terminal.View(t).Style(fill)
			p.outer(p.view)
			if p.group != nil {
				p.followScroll(t)
			}
		}
		if focus() {
			p.Focus()
		}
	})
}

func (p *Pane) outer(view ui.Element) {
	if p.click != nil {
		var from ui.Point
		down := false
		view.OnPointer(func(e ui.PointerEvent) {
			switch e.Kind {
			case ui.PointerPress:
				from, down = e.Window, e.Button == 0
			case ui.PointerRelease:
				if down && max(e.Window.X-from.X, from.X-e.Window.X, e.Window.Y-from.Y, from.Y-e.Window.Y) < 4 {
					p.click()
				}
				down = false
			}
		})
	}
	if p.scroll != nil {
		view.Children(func() { ui.Box().Style(cover).OnScroll(p.scroll) })
	}
}

var cover = s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0))

func stateText(st State, err string) string {
	switch st {
	case Failed:
		return "Cannot open the pane: " + err
	case Ended:
		return "The pane ended."
	}
	return "Opening the pane."
}

type gate struct {
	link
	ready  chan struct{}
	output func()
}

func (g *gate) Read(b []byte) (int, error) {
	<-g.ready
	n, err := g.link.Read(b)
	if g.output != nil {
		g.output()
	}
	return n, err
}

func (g *gate) ResizePixels(cols, rows, cellW, cellH int) error {
	if r, ok := g.link.(interface {
		ResizePixels(cols, rows, cellW, cellH int) error
	}); ok {
		return r.ResizePixels(cols, rows, cellW, cellH)
	}
	return nil
}

var _ io.ReadWriteCloser = (*gate)(nil)

func (p *Pane) attach(c *ui.Context, set settings.Settings) {
	l, err := p.open()
	if err != nil {
		c.Post(func() { p.Err.Set(err.Error()); p.State.Set(Failed) })
		return
	}
	g := &gate{link: l, ready: make(chan struct{}), output: p.output}
	o := options(set)
	o.Theme, o.DarkTheme = p.themes()
	o.Conn = g
	var t *terminal.Terminal
	o.OnTitle = func(title string) { c.Post(func() { p.Title.Set(title) }) }
	o.OnNearTop = func() {
		if t != nil {
			go l.fetchHistory(t)
		}
	}
	o.OnKey = p.onKey
	o.OnText = p.onText
	o.OnSearch = func(st terminal.SearchStatus) { p.found.Set(st) }
	o.OnPaste = p.onPaste
	o.OnDrop = p.rejectDrop
	o.OpenLink = p.openLink
	o.OnClear = func(terminal.Clear) bool {
		go func() { _ = l.clear() }()
		return true
	}
	t, err = terminal.New(o)
	if err != nil {
		l.Close()
		c.Post(func() { p.Err.Set(err.Error()); p.State.Set(Failed) })
		return
	}
	if light, dark := p.themes(); light != o.Theme || dark != o.DarkTheme {
		t.SetTheme(light, dark)
	}
	cols, rows := l.start(t.Resize, func(ids bool) { t.SetScrollback(set.PaneScrollback(ids)) })
	t.Resize(cols, rows)
	close(g.ready)
	go func() {
		<-l.gone()
		c.Post(func() { p.State.Set(Ended) })
	}()
	c.Post(func() {
		if p.closed {
			_ = t.Close()
			_ = l.Close()
			p.State.Set(Ended)
			return
		}
		t.SetFont(Font(p.set))
		p.link = l
		p.term.Set(t)
		p.State.Set(Live)
		if p.group != nil && p.group.FlushSplit != nil {
			p.group.FlushSplit(p.ID)
		}
	})
}

func (p *Pane) woke() bool {
	return p.hooks != nil && p.hooks.Wake != nil && p.hooks.Wake()
}

func (p *Pane) onKey(mods ui.Modifiers, key ui.Key) bool {
	if p.woke() || p.barKey(mods, key) || p.Keys != nil && p.Keys.Key(p.ID, mods, key) {
		return true
	}
	if runtime.GOOS == "darwin" && !p.set.OptionAsAlt && mods&ui.Alt != 0 && mods&^(ui.Alt|ui.Shift) == 0 {
		return false
	}
	if p.group != nil {
		if p.group.BufferSplit != nil && !keys.TypesText(mods, key) && p.group.BufferSplit(p.ID, keys.Input(mods, key)) {
			return true
		}
		p.group.mirrorKey(p.ID, mods, key)
	}
	return false
}

func (p *Pane) onText(text string) bool {
	if p.woke() || p.Keys != nil && p.Keys.Text(p.ID, text) {
		return true
	}
	if p.group != nil {
		if p.group.BufferSplit != nil && p.group.BufferSplit(p.ID, []byte(text)) {
			return true
		}
		p.group.mirrorText(p.ID, text)
	}
	return false
}

func (p *Pane) onPaste(d transfer.Data) bool {
	if p.woke() || p.pasteImage(d, false) {
		return true
	}
	if p.group != nil {
		p.group.mirrorPaste(p.ID, d)
	}
	return false
}

func (p *Pane) openLink(link string) bool {
	if p.hooks != nil && p.hooks.Open != nil && p.hooks.Open(p.ID, link) {
		return true
	}
	if hints.OpenableScheme(link) {
		return false
	}
	if scheme, _, ok := strings.Cut(link, ":"); ok && scheme != "" {
		p.notify(locales.LinkRefused(strings.ToLower(scheme)))
	}
	return true
}
