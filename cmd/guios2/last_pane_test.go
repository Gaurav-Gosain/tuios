//go:build linux || darwin

package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
)

func TestDailyLastPane(t *testing.T) {
	p := paritySetup(t)
	p.session("Build", 3)
	p.mount(true)
	p.selectName("Build", 3)
	ids := p.current().Panes.Peek()
	p.focus(ids[0])
	p.focus(ids[2])
	for _, want := range []string{ids[0], ids[2]} {
		p.wait("live pane", func() bool { return p.panes.Pane(p.data().Focus).State.Peek() == term.Live })
		p.tt.Key(ui.Ctrl, ui.KeyB)
		p.tt.Type("l")
		p.wait("previous pane", func() bool { return p.data().Focus == want })
	}
}
