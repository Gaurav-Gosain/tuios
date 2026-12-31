//go:build linux || darwin

package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestDailyOutputLine(t *testing.T) {
	p := paritySetup(t)
	p.session("Build", 1)
	p.write("report.txt", strings.Repeat("passed\n", 83)+"Timeout in TestRead\n"+strings.Repeat("passed\n", 40))
	id := newDaemonWindow(t, p.vc, "Build", "Tests", p.home, "printf './report.txt:84:2\\n'; exec cat", 1)
	p.mount(true)
	p.selectName("Build", 2)
	p.focus(id)
	p.wait("output", func() bool {
		tm := p.panes.Pane(id).Terminal()
		return tm != nil && strings.Contains(tm.Text(), "report.txt")
	})
	p.tt.Key(ui.Ctrl, ui.KeyB)
	p.tt.Type("F")
	p.wait("hint", p.panes.Pane(id).Copying)
	p.tt.Key(ui.Ctrl, ui.KeyA)
	p.wait("report preview", func() bool { return p.lookMounted.Peek() && p.tt.HasText("passed") })
	p.wait("line 84 in view", func() bool { return p.tt.HasText("Timeout in TestRead") })
}
