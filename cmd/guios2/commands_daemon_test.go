//go:build linux || darwin

package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// The commands that guios hands to the daemon reach it and do their work.
func TestCommandsRunInTheDaemon(t *testing.T) {
	p := paritySetup(t)
	p.session("Demo", 3)
	p.mount(true)
	p.selectName("Demo", 3)
	var said []string
	p.notify = func(text string) { said = append(said, text) }
	run := func(id string) {
		t.Helper()
		p.tt.Frame()
		p.ch.reg.Run(actions.Entry{ID: id})
		for range 6 {
			time.Sleep(25 * time.Millisecond)
			p.tt.Frame()
		}
	}
	last := func() string {
		if len(said) == 0 {
			return ""
		}
		return said[len(said)-1]
	}

	for _, action := range daemonActions {
		if strings.Contains(action, "ssh") || strings.Contains(action, "marked") || action == "break_pane" || action == "close_workspace" || strings.Contains(action, "saved_layout") {
			continue
		}
		said = nil
		run(action)
		if len(said) > 0 {
			t.Errorf("%s says %q", action, said)
		}
	}

	p.tt.RightClickAt(ui.Point{X: 420, Y: 80})
	want := []string{"Copy selection", "Paste", "-", "Split right", "Split down", "-", "Rename", "Accent color", "Move to", "Toggle zoom", "Screenshot this window", "Minimize", "Close window"}
	if got := p.tt.Menu(); !slices.Equal(got, want) {
		t.Errorf("the pane menu has %q, want %q", got, want)
	}
	if m := p.tt.SystemMenu(); m != nil {
		for _, it := range m.Items {
			if it.Label != "Copy selection" && it.Label != "" && !it.Enabled {
				t.Errorf("the pane menu offers %q, which does nothing", it.Label)
			}
		}
	}
	p.tt.Key(0, ui.KeyEscape)
	p.tt.Frame()

	run("minimize_prefix_focus_only")
	p.wait("the other panes hide", func() bool { return len(p.data().Panes) == 1 })
	if !strings.HasPrefix(last(), "Minimized") {
		t.Errorf("focus only says %q", said)
	}
	run("minimize_prefix_focus_only")
	p.wait("the other panes come back", func() bool { return len(p.data().Minimized) == 0 })
	if !strings.HasPrefix(last(), "Restored") {
		t.Errorf("focus only again says %q", said)
	}

	run("toggle_pane_log")
	p.wait("the pane log starts", func() bool { return strings.HasPrefix(last(), "The pane log is on.") })
	run("toggle_pane_log")
	p.wait("the pane log stops", func() bool { return strings.HasPrefix(last(), "The pane log is off.") })

	said = nil
	run("clear_scrollback")
	if len(said) > 0 {
		t.Errorf("clear the scrollback says %q", said)
	}

	run("launcher")
	if !p.ch.palette.Open.Peek() || !p.tt.HasText("Run a program") {
		t.Error("the program list does not open at once")
	}
	p.tt.Type("zsh")
	stageWaitUntil(t, p.tt, 30*time.Second, "the program in the list", func() bool {
		return strings.HasPrefix(p.ch.palette.Chosen.Peek(), "program:") && !p.tt.HasText("Scanning for programs…")
	})
	if got := p.ch.palette.Query.Peek(); got != "zsh" {
		t.Errorf("the search field has %q after the programs came, want what was typed", got)
	}
	p.ch.palette.Open.Set(false)

	before := p.data().Panes
	run("pane.new")
	p.wait("a new window", func() bool { return len(p.data().Panes) == len(before)+1 })
	fresh := p.data().Focus
	if slices.ContainsFunc(before, func(x proto.Pane) bool { return x.ID == fresh }) {
		t.Error("the new window has no focus")
	}
}
