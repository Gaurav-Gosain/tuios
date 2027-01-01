package term

import (
	"maps"
	"sync/atomic"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

// Panes keeps a Pane per daemon pane, so that a pane keeps its terminal
// and stream when its slot is made again, as on a session switch.
type Panes struct {
	dial client.Dialer
	set  settings.Settings
	keys Keys
	m    map[string]*Pane

	multi *ui.Signal[map[string]string]

	moved   *ui.Signal[int]
	watched atomic.Pointer[string]
	moving  atomic.Bool
	due     *Pane

	timesOn *ui.Signal[bool]
	timed   atomic.Bool

	light, dark *terminal.Theme

	// Hooks are what the panes ask of the app. Set them before a pane
	// shows.
	Hooks Hooks

	Host        func(id string) string
	BufferSplit func(string, []byte) bool
	FlushSplit  func(string)

	// Gone reports whether the pane id has left the daemon. A slot that
	// ends for a gone pane frees the pane. Nil keeps every pane.
	Gone func(id string) bool
}

// NewPanes returns the panes of the daemon dial names. keys sees the keys
// typed in each, and may be nil.
func NewPanes(dial client.Dialer, set settings.Settings, keys Keys) *Panes {
	return &Panes{dial: dial, set: set, keys: keys, m: map[string]*Pane{}, moved: ui.NewSignal(0), timesOn: ui.NewSignal(false),
		multi: ui.NewSignalFunc[map[string]string](nil, maps.Equal)}
}

// SetFont applies the terminal font to current and future panes.
func (ps *Panes) SetFont(set settings.Settings) {
	old := ps.set
	if old.FontFamily == set.FontFamily && old.FontSize == set.FontSize && old.FontWeight == set.FontWeight &&
		old.LineHeight == set.LineHeight && old.Thicken == set.Thicken && old.Ligatures == set.Ligatures {
		return
	}
	update := func(dst *settings.Settings) {
		dst.FontFamily, dst.FontSize, dst.FontWeight = set.FontFamily, set.FontSize, set.FontWeight
		dst.LineHeight, dst.Thicken, dst.Ligatures = set.LineHeight, set.Thicken, set.Ligatures
	}
	update(&ps.set)
	f := Font(set)
	for _, p := range ps.m {
		update(&p.set)
		if t := p.term.Peek(); t != nil {
			t.SetFont(f)
		}
	}
}

// SetOptionAsAlt selects how new terminals handle the Option key.
func (ps *Panes) SetOptionAsAlt(enabled bool) {
	ps.set.OptionAsAlt = enabled
}

// Pane returns the pane id, made on first use.
func (ps *Panes) Pane(id string) *Pane {
	p := ps.m[id]
	if p == nil {
		dial := ps.dial
		if ps.Host != nil {
			if host := ps.Host(id); host != "" {
				dial = client.Host(host)
			}
		}
		p = New(id, dial, ps.set)
		if host, ok := dial.(client.Host); ok {
			p.host = string(host)
		}
		p.light, p.dark = ps.light, ps.dark
		p.Keys = ps.keys
		p.hooks = &ps.Hooks
		p.group = ps
		ps.m[id] = p
	}
	return p
}

// Send sends bytes to the program of the pane id, if it shows.
func (ps *Panes) Send(id string, b []byte) {
	if p := ps.m[id]; p != nil {
		if t := p.term.Peek(); t != nil {
			t.Send(b)
		}
	}
}

// Forget closes the pane id and frees its terminal.
func (ps *Panes) Forget(id string) {
	if p := ps.m[id]; p != nil {
		p.Close()
		delete(ps.m, id)
	}
}

// ForgetHost releases streams on a dropped link, including hidden panes.
func (ps *Panes) ForgetHost(host string) {
	for id, p := range ps.m {
		if p.host == host {
			ps.Forget(id)
		}
	}
}

// Reset closes every cached pane and clears multifocus state, as when the
// daemon connection drops so reconnecting opens fresh streams.
func (ps *Panes) Reset() {
	for id, p := range ps.m {
		p.Close()
		delete(ps.m, id)
	}
	ps.multi.Set(nil)
}

var body = s.Of(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))

// Slot makes a terminal pane's slot: the v3 header over the terminal. The
// terminal takes the focus when the pane has its session's focus.
func (ps *Panes) Slot(sp slot.Pane) {
	p := ps.Pane(sp.ID)
	id := sp.ID
	p.scroll, p.click = sp.Scroll, sp.Click
	sp.Multifocus = func() bool { return ps.Multifocused(id) }
	if sp.Session != nil {
		session := sp.Session.ID
		sp.ToggleMultifocus = func() { ps.ToggleMultifocus(session, id) }
	}
	ui.Column().Style(fill).Children(func() {
		slot.Header(sp)
		ui.Box().Style(body).Children(func() {
			p.show(sp.Focused.Peek)
		})
	})
	ui.OnCleanup(func() {
		if ps.Gone != nil && ps.Gone(sp.ID) {
			ps.Forget(sp.ID)
		}
	})
	ui.Watch(sp.Focused.Get, func(on, _ bool) {
		if on {
			p.Focus()
		}
	})
}
