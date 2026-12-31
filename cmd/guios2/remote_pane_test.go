//go:build darwin || linux

package main

import (
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"testing"
)

func TestLinkedPaneOpensAndSplitsOnItsMachine(t *testing.T) {
	p := paritySetup(t)
	t.Chdir(p.home)
	t.Setenv("ZDOTDIR", p.home)
	p.session("Local", 1)
	far := dialVC(t, p.far)
	if _, err := far.Call("new-session", map[string]any{"name": "Juniper", "cwd": p.home}); err != nil {
		t.Fatal(err)
	}
	p.mount(true)
	p.selectName("Local", 1)
	local := p.current()
	p.selectName("Juniper", 1)
	live := func() bool { return p.data().Focus != "" && p.panes.Pane(p.data().Focus).State.Peek() == term.Live }
	p.wait("linked terminal", live)
	if err := p.tt.Click("Split pane right"); err != nil {
		t.Fatal(err)
	}
	p.wait("second linked terminal", func() bool { return len(p.data().Panes) == 2 && live() })
	p.st.ClosePane(p.data().Focus)
	p.wait("one linked terminal", func() bool { return len(p.data().Panes) == 1 && live() })
	if len(local.Panes.Peek()) != 1 {
		t.Fatal("the local pane count changed")
	}
}
