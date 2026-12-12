// Package plugins shows the questions of the tuios daemon about plugins:
// the dialog that allows or denies a native plugin before it runs.
package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/herdrcli"
	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const maxRuns = 4

// Deps are what the dialog needs.
type Deps struct {
	Store  *store.Store
	Notify func(string)
	// Post runs fn on the UI thread, from another goroutine.
	Post func(fn func())
	// Approve sends the answer to the daemon. Nil sends it on the
	// daemon's plugin socket.
	Approve func(id, trust string, allow, admin bool) error
}

// Approvals shows the plugins that wait for an answer, one at a time.
type Approvals struct {
	d     Deps
	asks  []session.PluginApprovalAsk
	later map[string]bool
	// Open tells whether the dialog shows.
	Open    *ui.Signal[bool]
	cur     *ui.Signal[*session.PluginApprovalAsk]
	typed   *ui.Signal[string]
	note    *ui.Signal[string]
	busy    *ui.Signal[bool]
	armed   bool
	waiting int
}

// New returns the dialog and listens for the daemon's plugin events.
func New(d Deps) *Approvals {
	if d.Approve == nil {
		d.Approve = approve
	}
	a := &Approvals{d: d, later: map[string]bool{}, Open: ui.NewSignal(false), cur: ui.NewSignal[*session.PluginApprovalAsk](nil),
		typed: ui.NewSignal(""), note: ui.NewSignal(""), busy: ui.NewSignal(false)}
	if d.Store != nil {
		d.Store.Listen(func(m proto.Message) {
			if m.Event == "daemon" && m.Daemon != nil && m.Daemon.Type == "plugin-ui" {
				a.Event(m.Daemon.PluginUI)
			}
		})
	}
	return a
}

func key(x session.PluginApprovalAsk) string { return x.ID + "\x00" + x.Trust }

func word(x *session.PluginApprovalAsk) string {
	if slices.Contains(x.Grants, "admin") {
		return "admin"
	}
	return "allow"
}

// Event reads a plugin-ui event of the daemon: a notice shows as a toast,
// and the list of plugins that wait replaces the one held.
func (a *Approvals) Event(raw json.RawMessage) {
	var ev session.PluginUIEvent
	if len(raw) == 0 || json.Unmarshal(raw, &ev) != nil {
		return
	}
	if ev.Notice != "" {
		a.d.Notify(ev.Notice)
		return
	}
	a.asks = ev.Asks
	a.sync()
}

func (a *Approvals) sync() {
	if c := a.cur.Peek(); c != nil && !slices.ContainsFunc(a.asks, func(x session.PluginApprovalAsk) bool { return key(x) == key(*c) }) {
		a.cur.Set(nil)
		a.Open.Set(false)
	}
	a.waiting = len(a.asks)
	if a.cur.Peek() != nil {
		return
	}
	for i := range a.asks {
		if x := a.asks[i]; !a.later[key(x)] {
			a.typed.Set("")
			a.note.Set("")
			a.busy.Set(false)
			a.armed = false
			a.cur.Set(&x)
			a.Open.Set(true)
			return
		}
	}
}

func (a *Approvals) notNow() {
	if c := a.cur.Peek(); c != nil {
		a.later[key(*c)] = true
	}
	a.cur.Set(nil)
	a.Open.Set(false)
	a.sync()
}

func (a *Approvals) answer(allow bool) {
	c := a.cur.Peek()
	if c == nil || a.busy.Peek() {
		return
	}
	ask := *c
	a.busy.Set(true)
	a.note.Set(locales.PluginSending())
	admin := allow && word(&ask) == "admin"
	go func() {
		err := a.d.Approve(ask.ID, ask.Trust, allow, admin)
		a.d.Post(func() {
			a.busy.Set(false)
			if err != nil {
				a.note.Set(locales.PluginAnswerFailed(err.Error()))
				return
			}
			a.asks = slices.DeleteFunc(a.asks, func(x session.PluginApprovalAsk) bool { return key(x) == key(ask) })
			if allow {
				a.d.Notify(locales.PluginAllowed(ask.ID))
			} else {
				a.d.Notify(locales.PluginDenied(ask.ID))
			}
			a.cur.Set(nil)
			a.Open.Set(false)
			a.sync()
		})
	}()
}

func (a *Approvals) allow() {
	c := a.cur.Peek()
	if c == nil {
		return
	}
	if w := word(c); strings.TrimSpace(a.typed.Peek()) != w {
		a.note.Set(locales.PluginTypeFirst(w))
		return
	}
	a.answer(true)
}

func (a *Approvals) deny() {
	if !a.armed {
		a.armed = true
		a.note.Set(locales.PluginDenyAgain())
		return
	}
	a.answer(false)
}

// View shows the dialog of the plugin that waits first. Call it once in
// the window's view.
func (a *Approvals) View() {
	ui.Watch(a.Open.Get, func(open, was bool) {
		if was && !open && a.cur.Peek() != nil {
			a.notNow()
		}
	})
	ui.DynamicOn(a.cur.Get, func(ask *session.PluginApprovalAsk) {
		if ask == nil {
			return
		}
		name := herdrplugin.ShownName(ask.Name)
		if name == "" {
			name = ask.ID
		}
		w := word(ask)
		dialog.Show(a.Open, dialog.Frame{
			Icon:     dialog.IconPlugin,
			Title:    locales.PluginAllowTitle(name),
			Subtitle: subtitle(ask),
			Danger:   &dialog.Button{Label: locales.PluginDeny(), Run: a.deny, Keep: true},
			Cancel:   locales.PluginNotNow(),
			Primary: &dialog.Button{Label: locales.PluginAllow(), Run: a.allow, Keep: true,
				Disabled: func() bool { return a.busy.Get() || strings.TrimSpace(a.typed.Get()) != w }},
			FocusBody: true,
		}, func() { a.body(ask, w) })
	})
}

func subtitle(ask *session.PluginApprovalAsk) string {
	src := ask.Source
	if folder, ok := strings.CutPrefix(src, "folder "); ok {
		src = folder
	}
	head := strings.TrimSpace(ask.ID + " " + herdrplugin.ShownName(ask.Version))
	if src == "" {
		return head
	}
	return head + " · " + proto.ShortDir(src)
}

func (a *Approvals) body(ask *session.PluginApprovalAsk, w string) {
	dialog.Label(strings.TrimSuffix(locales.PluginRunsHead(), ":"))
	dialog.Well(func() {
		if len(ask.Runs) == 0 {
			dialog.Note(locales.PluginRunsNothing())
		}
		for i, r := range ask.Runs {
			if i == maxRuns {
				dialog.Note(locales.PluginRunsMore(fmt.Sprint(len(ask.Runs)-maxRuns), ask.ID))
				break
			}
			kind, cmd, ok := strings.Cut(r, "  ")
			if !ok {
				kind, cmd = "", r
			}
			dialog.Pair(strings.TrimSpace(kind), strings.TrimSpace(cmd), true)
		}
	})
	if len(ask.Grants) == 0 {
		dialog.Label(locales.PluginGrantsNone())
	} else {
		dialog.Label(strings.TrimSuffix(locales.PluginGrantsHead(), ":"))
		dialog.Well(func() {
			for _, g := range ask.Grants {
				dialog.Pair(g, herdrplugin.GrantMeaning(g), false)
			}
		})
	}
	dialog.Warn(locales.PluginNoSandbox())
	dialog.Label("To allow it, type ", w)
	dialog.Input(a.typed, w, true).OnSubmit(a.allow)
	ui.Dynamic(func() {
		n := a.note.Get()
		if n == "" && a.waiting > 1 {
			n = locales.PluginWaitCount(a.waiting)
		}
		if n == "" {
			dialog.Note("Not now leaves it off. You can answer later with ", "tuios plugins approve", ".")
			return
		}
		dialog.Note(n)
	})
}

func approve(id, trust string, allow, admin bool) error {
	sock, err := session.GetSocketPath()
	if err != nil {
		return err
	}
	resp, err := herdrcli.Request(session.HerdrSocketPath(sock), "plugin.approve",
		map[string]any{"plugin_id": id, "trust": trust, "allow": allow, "admin": admin}, 30*time.Second)
	if err != nil {
		return errors.New(locales.PluginNoDaemon())
	}
	if e, ok := resp["error"].(map[string]any); ok {
		return fmt.Errorf("%v", e["message"])
	}
	return nil
}
