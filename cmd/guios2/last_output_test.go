//go:build linux || darwin

package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestDailyLastOutput(t *testing.T) {
	p := paritySetup(t)
	p.session("Build", 1)
	id := newDaemonWindow(t, p.vc, "Build", "Tests", p.home, `printf '\033]133;A\007$ \033]133;B\007make test\n\033]133;C\00712 passed\n2 skipped\n\033]133;D;0\007\033]133;A\007$ '; exec cat`, 1)
	p.mount(true)
	p.selectName("Build", 2)
	p.focus(id)
	p.wait("test output", func() bool {
		tm := p.panes.Pane(id).Terminal()
		return tm != nil && strings.Contains(tm.Text(), "skipped")
	})
	p.tt.SetClipboard("old")
	p.tt.Key(ui.Ctrl, ui.KeyB)
	p.tt.Type("y")
	p.wait("only the command output", func() bool { return p.tt.Clipboard() == "12 passed\n2 skipped" })
	p.wait("daemon buffer", func() bool {
		b, err := p.vc.Call("show-buffer", map[string]any{})
		return err == nil && strings.Contains(string(b), "12 passed")
	})
	p.tt.Key(ui.Ctrl, ui.KeyB)
	p.tt.Type("]")
	p.wait("output in paste buffer", func() bool { return strings.Count(p.panes.Pane(id).Terminal().Text(), "12 passed") >= 2 })
}
