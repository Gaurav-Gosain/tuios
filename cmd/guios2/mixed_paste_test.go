//go:build linux || darwin

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/transfer"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestDailyMixedPaste(t *testing.T) {
	p := paritySetup(t)
	p.session("Build", 1)
	id := newDaemonWindow(t, p.vc, "Build", "Agent", p.home, "stty raw -echo; printf Ready; exec tee reply.txt", 1)
	p.mount(true)
	p.selectName("Build", 2)
	p.focus(id)
	p.wait("input", func() bool {
		tm := p.panes.Pane(id).Terminal()
		return tm != nil && strings.Contains(tm.Text(), "Ready")
	})
	t.Setenv("TMPDIR", t.TempDir())
	p.tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("caption")), transfer.Bytes(transfer.PNG, makeLakePNG()))))
	reply := func() string { b, _ := os.ReadFile(filepath.Join(p.home, "reply.txt")); return string(b) }
	p.tt.Key(pasteModifiers(), ui.KeyV)
	p.wait("plain paste", func() bool { return reply() == "caption" })
	p.tt.Key(ui.Ctrl, ui.KeyB)
	p.tt.Type("V")
	p.wait("image paste", func() bool { return strings.Contains(reply(), ".png") && strings.Count(reply(), "caption") == 1 })
}
