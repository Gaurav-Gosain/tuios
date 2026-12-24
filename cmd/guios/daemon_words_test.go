package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// TestDaemonToastsReadAsGuiosSentences is a regression test. Toasts
// showed the daemon's errors as the CLI gets them: lowercase, with an
// error code at the end, window for a pane, and CLI terms. The messages
// are the ones the palette sweep of that day got.
//
// How this could pass wrongly: a toast of guios's own could be changed
// too. The last cases must come out as they went in, and so must a toast
// that starts with the name of an agent, as "api-server gets the notes."
// did not.
func TestDaemonToastsReadAsGuiosSentences(t *testing.T) {
	a := &App{hosts: []*host{{conn: connConnecting}}}
	a.st.Sessions = []proto.Session{{ID: "session-9e984392", Name: "session-9e984392"}}
	a.ck.agents = []client.Agent{{Session: "agents", Window: "w1", Name: "api-server"}}
	cases := []struct{ in, want string }{
		{"no pane down of the focused one (window_not_found)", "No pane down of the focused one."},
		{"workspace 1 has 3 windows, so there is no window 4 (window_not_found)", "Workspace 1 has 3 panes, so there is no pane 4."},
		{"tiling is off, so there is no tiling scheme to set. Turn tiling on first (command_failed)", "Tiling is off, so there is no tiling scheme to set. Turn tiling on first."},
		{"no pane is marked. Mark a pane with mark_pane first (command_failed)", "No pane is marked. Mark a pane first, with \"Mark the focused pane, or clear the mark\" in the command palette."},
		{"there are no saved layouts. Save one with layout-template save (command_failed)", "There are no saved layouts. Save one first, with \"Save layout\" in the command palette."},
		{"the session session-9e984392 is last in the list already (command_failed)", "The session \"session-9e984392\" is last in the list already."},
		{"Copied", "Copied"},
		{"guios could not reach the daemon", "guios could not reach the daemon"},
		{"Open this session in the tuios TUI to use this key.", "Open this session in the tuios TUI to use this key."},
		{"api-server gets the notes.", "api-server gets the notes."},
		{"api-server has no unsent review notes (command_failed)", "api-server has no unsent review notes."},
	}
	for _, c := range cases {
		a.toast(c.in)
		if a.lastToast != c.want {
			t.Errorf("ASSERTION: toast %q shows %q, want %q", c.in, a.lastToast, c.want)
		}
		for _, bad := range []string{"_not_found", "_failed", "mark_pane", "layout-template", "window"} {
			if strings.Contains(a.lastToast, bad) {
				t.Errorf("ASSERTION: toast %q still says %q", a.lastToast, bad)
			}
		}
	}
}

func TestDaemonSessionIdentity(t *testing.T) {
	a := &App{hosts: []*host{{}}, selected: "sid"}
	a.st.Sessions = []proto.Session{{ID: "sid", Name: "label"}}
	if !a.sessionNamed("sid") || a.sessionNamed("label") {
		t.Error("session lookup must use the daemon identity")
	}
	if _, got := a.spawnFolder(false); got != "sid" {
		t.Errorf("spawn session = %q, want sid", got)
	}
	a.goToAgent(client.Agent{Session: "label", Window: "w"})
	if a.lastToast == "" {
		t.Error("a display label selected a pane")
	}
}

func TestOpenAgentOverridesPendingSplitFocus(t *testing.T) {
	a := &App{hosts: []*host{{}}, selected: "s", focus: map[string]string{"s": "new"}, wantFocus: "new"}
	a.st.Sessions = []proto.Session{{ID: "s", Workspace: 1, Focus: "new", Panes: []proto.Pane{{ID: "waiting"}, {ID: "new"}}}}
	a.ck.open = true
	a.goToAgent(client.Agent{Session: "s", Window: "waiting", Workspace: 1})
	if a.ck.open || a.wantFocus != "waiting" || a.session("s").Focus != "waiting" {
		t.Fatalf("Open pane left focus at %q with %q pending", a.session("s").Focus, a.wantFocus)
	}
}
