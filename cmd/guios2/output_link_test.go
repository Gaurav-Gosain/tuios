//go:build linux || darwin

package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestDailyOutputLink(t *testing.T) {
	for _, target := range []string{"./report.txt:12", "https://example.invalid/summary"} {
		t.Run(target, func(t *testing.T) {
			p := paritySetup(t)
			p.session("Build", 1)
			p.write("report.txt", "All tests passed.\n")
			id := newDaemonWindow(t, p.vc, "Build", "Tests", p.home, "printf '%s\\n' '"+target+"'; exec cat", 1)
			p.mount(true)
			p.selectName("Build", 2)
			p.focus(id)
			p.wait("output", func() bool {
				tm := p.panes.Pane(id).Terminal()
				return tm != nil && strings.Contains(tm.Text(), target)
			})
			p.tt.Key(ui.Ctrl, ui.KeyB)
			p.tt.Type("F")
			p.wait("hint", p.panes.Pane(id).Copying)
			p.tt.Key(ui.Ctrl, ui.KeyA)
			if strings.HasPrefix(target, "https:") {
				p.wait("URL", func() bool { return slices.Contains(p.tt.OpenedURLs(), target) })
			} else {
				p.wait("file preview", func() bool { return p.lookMounted.Peek() && p.tt.HasText("All tests passed.") })
				p.tt.Key(0, ui.KeyEscape)
				p.tt.Frame()
				p.tt.Type("back")
				p.wait("typing resumes", func() bool { return strings.Contains(p.panes.Pane(id).Terminal().Text(), "back") })
			}
		})
	}
}
