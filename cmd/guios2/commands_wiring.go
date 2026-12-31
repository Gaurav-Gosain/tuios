package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menus"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/commands"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

const hostDisconnected = "disconnected"

var daemonActions = []string{
	"mark_pane", "join_marked_horizontal", "join_marked_vertical", "break_pane",
	"next_saved_layout", "prev_saved_layout",
	"preselect_left", "preselect_right", "preselect_up", "preselect_down",
	"new_window_ssh", "split_ssh_horizontal", "split_ssh_vertical",
	"set_tiling_scheme_spiral", "set_tiling_scheme_longest_side", "set_tiling_scheme_alternate", "set_tiling_scheme_smart_split", "set_tiling_scheme_columns",
	"set_master_position_left", "set_master_position_right", "set_master_position_top", "set_master_position_bottom", "set_master_position_center",
	"cycle_tiling_scheme", "close_workspace", "move_workspace_left", "move_workspace_right",
}

func (a *app) wireCommands() {
	for _, action := range daemonActions {
		a.ch.reg.Handle(func() { a.daemonAction(action) }, action)
	}
	a.ch.reg.Handle(a.openPrograms, "launcher")
	a.ch.reg.Handle(a.openWindowOnHost, "new_window_on_host")
	a.ch.reg.Handle(a.focusOnly, "minimize_prefix_focus_only")
	a.ch.reg.Handle(a.clearScrollback, "clear_scrollback")
	a.ch.reg.Handle(a.togglePaneLog, "toggle_pane_log")
	a.ch.reg.Handle(a.openSlowCommands, "slow_commands")
	a.ch.reg.Handle(func() { a.pickHost("disconnect") }, "host_disconnect")
	a.ch.reg.Handle(func() { a.pickHost("connect") }, "host_connect")
	a.ch.reg.Handle(func() { a.pickHost("mute") }, "host_mute")
	a.ch.reg.Handle(func() { a.pickHost("unmute") }, "host_unmute")
}

func (a *app) say(text string) {
	if a.notify != nil {
		a.notify(text)
	}
}

func (a *app) focused() (*store.Session, string) {
	sess := a.st.Active()
	if sess == nil {
		return nil, ""
	}
	return sess, sess.Focus.Peek()
}

func (a *app) ask(session, verb string, args map[string]any, done func(json.RawMessage, error)) {
	a.st.VerbRaw(session, verb, args, func(raw json.RawMessage, err error) {
		a.postUI(func() { done(raw, err) })
	})
}

func (a *app) daemonAction(action string) {
	sess, _ := a.focused()
	if sess == nil {
		return
	}
	run := func() {
		a.ask(sess.ID, "run-command", map[string]any{"command": action}, func(_ json.RawMessage, err error) {
			if err != nil {
				a.say(plainErr(err))
				return
			}
			a.refresh(sess.ID)
		})
	}
	mode := sess.Data.Peek().LayoutMode
	if a.laidOut[sess.ID] || mode == "" || mode == "floating" {
		run()
		return
	}
	if a.laidOut == nil {
		a.laidOut = map[string]bool{}
	}
	a.laidOut[sess.ID] = true
	a.ask(sess.ID, "set-layout-state", map[string]any{"mode": mode, "tiling": true}, func(json.RawMessage, error) { run() })
}

func (a *app) refresh(session string) {
	if cl := a.clientForSession(session); cl != nil {
		cl.Refresh()
	}
}

func plainErr(err error) string {
	msg := err.Error()
	if msg == "" {
		return "tuios could not do that."
	}
	msg = strings.ToUpper(msg[:1]) + msg[1:]
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	return msg
}

func (a *app) openPrograms() {
	sess, _ := a.focused()
	if sess == nil {
		return
	}
	a.ask(sess.ID, "list-programs", map[string]any{}, func(raw json.RawMessage, err error) {
		var res struct {
			Programs []struct {
				Name string `json:"name"`
				Path string `json:"path"`
			} `json:"programs"`
		}
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		if err != nil {
			a.say(plainErr(err))
			return
		}
		items := make([]*palette.Item, 0, len(res.Programs))
		for _, p := range res.Programs {
			items = append(items, (&palette.Item{
				Key: "program:" + p.Path + ":" + p.Name, Kind: palette.KindCommand, Title: p.Name, Detail: proto.ShortDir(p.Path), NoDot: true,
			}).OnRun(func() {
				a.ask(sess.ID, "new-window", map[string]any{"name": p.Name, "command": []string{p.Path}}, a.opened(sess.ID))
			}))
		}
		a.ch.palette.ShowCustom("Run a program", items)
	})
}

func (a *app) opened(session string) func(json.RawMessage, error) {
	return func(_ json.RawMessage, err error) {
		if err != nil {
			a.say(plainErr(err))
			return
		}
		a.refresh(session)
	}
}

func (a *app) hostItems(applies func(client.HostReport) bool, run func(host string)) []*palette.Item {
	var items []*palette.Item
	for _, h := range a.hm.Reports.Peek() {
		if h.Host == "" || h.Host == "local" || !applies(h) {
			continue
		}
		detail := h.Status
		if h.Muted {
			detail += ", muted"
		}
		items = append(items, (&palette.Item{
			Key: "host:" + h.Host, Kind: palette.KindMachine, Title: h.Host, Detail: detail, NoDot: true,
		}).OnRun(func() { run(h.Host) }))
	}
	return items
}

func (a *app) openWindowOnHost() {
	sess, _ := a.focused()
	if sess == nil {
		return
	}
	items := a.hostItems(func(h client.HostReport) bool { return h.Status == client.HostUp }, func(host string) {
		a.ask(sess.ID, "new-window", map[string]any{"host": host}, a.opened(sess.ID))
	})
	if len(items) == 0 {
		a.say("No other machine is connected. Add one with Add a machine.")
		return
	}
	a.ch.palette.ShowCustom("New window on another machine", items)
}

func (a *app) pickHost(kind string) {
	verb, args := map[string]string{"disconnect": "disconnect-host", "connect": "connect-host"}[kind], map[string]any{}
	if verb == "" {
		verb = "mute-host"
		args["muted"] = kind == "mute"
	}
	title := map[string]string{"disconnect": "Disconnect a machine", "connect": "Connect a machine", "mute": "Mute a machine in the Inbox", "unmute": "Unmute a machine in the Inbox"}[kind]
	items := a.hostItems(func(h client.HostReport) bool {
		off := h.Status == hostDisconnected
		return kind == "disconnect" && !off || kind == "connect" && off || kind == "mute" && !h.Muted || kind == "unmute" && h.Muted
	}, func(host string) {
		args["host"] = host
		cl := a.client()
		if cl == nil {
			a.say(errNoDaemon.Error())
			return
		}
		go func() {
			err := cl.VerbInto(verb, args, false, nil)
			a.postUI(func() {
				if err != nil {
					a.say("tuios could not " + kind + " " + host + ": " + err.Error())
					return
				}
				a.say(map[string]string{
					"disconnect": "Disconnected " + host + ". Connect it again with Connect a machine.",
					"connect":    "Connecting to " + host + ".",
					"mute":       "Muted " + host + " in the Inbox. Questions and approvals still come through.",
					"unmute":     "Unmuted " + host + ".",
				}[kind])
				a.hm.Refresh()
			})
		}()
	})
	if len(items) == 0 {
		switch kind {
		case "connect":
			a.say("No machine is disconnected.")
		case "unmute":
			a.say("No machine is muted.")
		default:
			a.say("No other machine is configured. Add one with Add a machine.")
		}
		return
	}
	a.ch.palette.ShowCustom(title, items)
}

func (a *app) focusOnly() {
	sess, focus := a.focused()
	if sess == nil || focus == "" {
		return
	}
	d := sess.Data.Peek()
	at := sess.ID + "/" + strconv.Itoa(d.Workspace)
	if hidden := a.focusHidden[at]; len(hidden) > 0 {
		delete(a.focusHidden, at)
		n := 0
		for i := range d.Minimized {
			if slices.Contains(hidden, d.Minimized[i].ID) {
				a.st.Arrange(proto.ArrangeParams{Session: sess.ID, Op: "restore", Pane: d.Minimized[i].ID})
				n++
			}
		}
		if n > 0 {
			a.st.FocusPane(sess.ID, focus)
			a.say("Restored " + countOf(n, "pane") + ".")
			return
		}
	}
	var hidden []string
	for _, id := range sess.Panes.Peek() {
		if id != focus {
			a.st.Arrange(proto.ArrangeParams{Session: sess.ID, Op: "minimize", Pane: id})
			hidden = append(hidden, id)
		}
	}
	if len(hidden) == 0 {
		a.say("No other pane to hide.")
		return
	}
	if a.focusHidden == nil {
		a.focusHidden = map[string][]string{}
	}
	a.focusHidden[at] = hidden
	a.st.FocusPane(sess.ID, focus)
	a.say("Minimized " + countOf(len(hidden), "other pane") + ". Press again to restore.")
}

func (a *app) clearScrollback() {
	sess, focus := a.focused()
	if focus == "" {
		a.say("No pane is open. Open a pane to clear its scrollback.")
		return
	}
	a.ask(sess.ID, "clear-history", map[string]any{"window": focus, "screen": true}, func(_ json.RawMessage, err error) {
		if err != nil {
			a.say(plainErr(err))
		}
	})
}

func (a *app) togglePaneLog() {
	sess, focus := a.focused()
	if focus == "" {
		a.say("No pane is open. Open a pane to log it.")
		return
	}
	a.ask(sess.ID, "pipe-pane", map[string]any{"window": focus, "log": true, "toggle": true}, func(raw json.RawMessage, err error) {
		var res struct {
			Type string `json:"type"`
			Path string `json:"path"`
		}
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		switch {
		case err != nil:
			a.say("tuios cannot change the pane log: " + err.Error())
		case res.Type == "pipe_open":
			a.say("The pane log is on. File: " + proto.ShortDir(res.Path))
		case res.Path != "":
			a.say("The pane log is off. File: " + proto.ShortDir(res.Path))
		default:
			a.say("The pane pipe is off.")
		}
	})
}

func (a *app) openSlowCommands() {
	cl := a.client()
	if cl == nil {
		a.say(errNoDaemon.Error())
		return
	}
	go func() {
		var res struct {
			Commands []struct {
				Session    string `json:"session"`
				Window     string `json:"window"`
				Name       string `json:"name"`
				Cmdline    string `json:"cmdline"`
				DurationMS int64  `json:"duration_ms"`
				ExitCode   *int   `json:"exit_code"`
				At         int64  `json:"at"`
			} `json:"commands"`
		}
		err := cl.VerbInto("list-slow-commands", map[string]any{}, false, &res)
		a.postUI(func() {
			if err != nil {
				a.say("tuios did not read the slow commands: " + err.Error())
				return
			}
			now := time.Now()
			items := make([]*palette.Item, 0, len(res.Commands))
			for i, c := range res.Commands {
				status := "no status"
				if c.ExitCode != nil {
					if status = "ok"; *c.ExitCode != 0 {
						status = "exit " + strconv.Itoa(*c.ExitCode)
					}
				}
				items = append(items, (&palette.Item{
					Key: "slow:" + strconv.Itoa(i), Kind: palette.KindCommand, Title: c.Cmdline, NoDot: true,
					Detail: fmt.Sprintf("%s · %s", c.Name, units.Duration(time.Duration(c.DurationMS)*time.Millisecond)),
					Trail:  status + " · " + units.Waited(c.At, now) + " ago",
				}).OnRun(func() {
					for _, sid := range a.st.Sessions.Peek() {
						if s := a.st.Session(sid); s != nil && s.Host == "" && s.Name.Peek() == c.Session {
							a.st.Select(sid)
							a.st.FocusPane(sid, c.Window)
						}
					}
				}))
			}
			if len(items) == 0 {
				a.say("No slow commands yet.")
				return
			}
			a.ch.palette.ShowCustom("Slow commands", items)
		})
	}()
}

func countOf(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

func (a *app) commandFacts() commands.Facts {
	f := commands.Facts{Agents: len(a.ag.Rows.Peek()) > 0}
	sess, _ := a.focused()
	f.Local = sess == nil || sess.Host == ""
	f.LocalDaemon = f.Local
	for _, sid := range a.st.Sessions.Peek() {
		s := a.st.Session(sid)
		if s == nil {
			continue
		}
		for _, id := range s.Panes.Peek() {
			if a.panes.Multifocused(id) {
				f.Multifocus = true
			}
			if p := a.st.Pane(id); p != nil && (p.Agent.Peek() != "" || p.Data.Peek().AgentState != "") {
				f.Agents = true
			}
		}
	}
	return f
}

func (a *app) paneMenu(m *ui.Menu, session, pane string) {
	sess, p := a.st.Session(session), a.st.Pane(pane)
	if sess == nil || p == nil {
		return
	}
	d := sess.Data.Peek()
	light, dark := a.pr.ThemeIDs()
	swatches := light
	if theme.Pane().R < 128 {
		swatches = dark
	}
	selected := false
	if t := a.panes.Pane(pane); t != nil && t.Terminal() != nil {
		selected = t.Terminal().Selection().Text != ""
	}
	menus.PaneMenu(func() menus.Pane {
		return menus.Pane{
			Run: func(id string) {
				a.st.FocusPane(session, pane)
				a.ch.reg.Run(actions.Entry{ID: id})
			},
			Runs:       func(id string) bool { return a.ch.reg.Runs(actions.Entry{ID: id}) },
			Key:        a.keyOf,
			Selection:  selected,
			Tiling:     d.LayoutMode != "floating",
			Accent:     p.Accent.Peek(),
			Theme:      swatches,
			SetAccent:  func(name string) { a.st.SetPaneAccent(pane, name) },
			Workspaces: d.Workspaces,
			Shown:      d.Workspace,
			Scratch:    proto.BoxOwner(session) != session,
			Send: func(n int) {
				a.st.FocusPane(session, pane)
				a.ch.reg.Run(actions.Entry{ID: "send_to_workspace_" + strconv.Itoa(n)})
			},
		}
	})(m)
}

func (a *app) keyOf(id string) string {
	for _, e := range actions.Catalog() {
		if e.ID == id || slices.Contains(e.Names(), id) {
			window, leader := actions.Keys(a.router.Registry(), a.cfg, e)
			return cmp.Or(window, leader)
		}
	}
	return ""
}
