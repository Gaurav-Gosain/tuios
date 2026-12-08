package main

import (
	"slices"

	"github.com/Gaurav-Gosain/mygo"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

var idActions = map[string]bool{
	"new_session": true, "add_machine": true, "new_agent": true, "open_mailbox": true, "theme_picker": true, "edit_theme": true,
	"set_accent": true, "set_session_accent": true,
	"last_session": true, "kill_session_next": true, "next_host": true, "prev_host": true,
	"agent_reply": true, "agent_review": true, "agent_snooze": true, "inbox_ship": true,
	"screenshot_window": true, "toggle_logs": true, "debug_prefix_logs": true, "toggle_tape_manager": true, "tape_prefix_review": true,
	"toggle_focus_follows_mouse": true, "kill_session_quit": true, "toggle_cache_stats": true, "debug_prefix_cache": true,
	"start_screensaver": true, "debug_prefix_showkeys": true, "gui_celebrate": true,
}

var switchActions = []string{
	"new_window", "close_window", "next_window", "prev_window", "terminal_next_window", "terminal_prev_window",
	"toggle_zoom", "minimize_window", "restore_all", "rename_session", "restart_daemon", "reload_config", "send_prefix",
}

var digitActions = []string{"switch_workspace_", "switch_session_"}

func init() {
	for _, id := range switchActions {
		nativeActions[id] = true
	}
	for id := range idActions {
		nativeActions[id] = true
	}
}

func digitAction(action string) bool {
	return slices.ContainsFunc(digitActions, func(p string) bool {
		n, ok := digitOf(action, p)
		return ok && n >= 1 && n <= 9
	})
}

func (a *App) runIDAction(action string) bool {
	if n, ok := digitOf(action, "switch_session_"); ok {
		if ids := a.visibleOrder(); n >= 1 && n <= len(ids) {
			a.selectSession(ids[n-1])
		}
		return true
	}
	if !idActions[action] {
		return false
	}
	if slices.Contains(fileRowActions, action) {
		a.fileRowFromPalette(action)
		return true
	}
	switch action {
	case "new_session":
		a.newSession("")
	case "add_machine":
		a.openSettings("hosts")
	case "new_agent":
		a.newAgent()
	case "open_mailbox":
		a.openMailView()
	case "theme_picker":
		a.openSettings("appearance")
	case "edit_theme":
		a.editTheme(a.seenDark)
	case "set_accent":
		a.choosePaneAccent()
	case "set_session_accent":
		a.chooseSessionAccent()
	case "last_session":
		if a.session(a.lastSession) == nil {
			a.toast(locales.KeysNoLastSession())
			break
		}
		a.selectSession(a.lastSession)
	case "kill_session_next":
		a.closeSession(a.selected, true)
	case "next_host", "prev_host":
		step := 1
		if action == "prev_host" {
			step = -1
		}
		a.stepHost(step)
	case "agent_reply", "agent_review", "agent_snooze", "inbox_ship":
		a.agentAction(action)
	case "screenshot_window":
		a.screenshot()
	case "kill_session_quit":
		a.endAndQuit()
	case "open_keybind_presets":
		a.choosePreset()
	case "look_picker":
		a.openLookPicker()
	case "toggle_logs", "debug_prefix_logs", "toggle_cache_stats", "debug_prefix_cache":
		a.dbg = debugCard{on: !a.dbg.on}
	case "toggle_tape_manager", "tape_prefix_review":
		a.openTapes()
	case "start_screensaver":
		a.startScreensaver()
	case "debug_prefix_showkeys":
		a.toggleKeycast()
	case "gui_celebrate":
		a.celebrate(true)
	case "toggle_focus_follows_mouse":
		s := a.set.Clone()
		s.FocusFollowsMouse = !s.FocusFollowsMouse
		a.applySettings(s)
		if s.FocusFollowsMouse {
			a.toast(locales.KeysFocusFollowsMouseOn())
		} else {
			a.toast(locales.KeysFocusFollowsMouseOff())
		}
	}
	return true
}

func (a *App) endAndQuit() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	id, h := s.ID, a.hostOf(s.ID)
	a.confirm = &confirmation{
		open:    true,
		title:   locales.KeysEndAndQuitTitle(s.DisplayName(a.set.SessionName)),
		detail:  locales.KeysEndAndQuitDetail(),
		action:  locales.KeysEndAndQuitAction(),
		destroy: true,
		run: func() {
			a.callOn(h, "close", proto.CloseParams{ID: id}, func(err error) {
				if err != nil {
					a.toast(err.Error())
					return
				}
				go mygo.App.Quit()
			})
		},
	}
}

func (a *App) stepHost(step int) {
	at := slices.Index(a.hosts, a.selectedHost())
	for i := 1; i < len(a.hosts); i++ {
		h := a.hosts[(at+step*i+len(a.hosts)*i)%len(a.hosts)]
		if ss := a.sessionsOf(h); len(ss) > 0 {
			a.selectSession(ss[0].ID)
			return
		}
	}
	a.toast(locales.KeysNoOtherHost())
}

func (a *App) agentAction(action string) {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	j := &ckJump{pane: a.focusOf(s)}
	switch action {
	case "agent_reply":
		j.then = a.ckFocusReply
	case "agent_review":
		j.then = func() { a.ckSetTab(tabChanges) }
	case "agent_snooze":
		j.then = a.ckSnooze
	case "inbox_ship":
		j.then = a.shipSelected
	}
	if !a.ck.open {
		a.toggleCockpit()
	}
	a.ck.view = viewAgents
	a.ck.jumpTo = j
}
