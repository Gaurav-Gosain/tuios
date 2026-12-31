//go:build linux || darwin

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/transfer"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestDailyPastePNG(t *testing.T) {
	p := paritySetup(t)
	p.session("Build", 1)
	id := newDaemonWindow(t, p.vc, "Build", "Agent", p.home, "stty raw -echo; printf Ready; exec tee input.txt", 1)
	p.mount(true)
	p.selectName("Build", 2)
	p.focus(id)
	p.wait("input", func() bool {
		tm := p.panes.Pane(id).Terminal()
		return tm != nil && strings.Contains(tm.Text(), "Ready")
	})
	t.Setenv("TMPDIR", t.TempDir())
	img := makeLakePNG()
	p.tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, img))))
	p.tt.Key(pasteModifiers(), ui.KeyV)
	p.wait("pasted image", func() bool {
		files, _ := filepath.Glob(filepath.Join(os.TempDir(), "guios-paste", "*.png"))
		if len(files) != 1 {
			return false
		}
		data, _ := os.ReadFile(files[0])
		input, _ := os.ReadFile(filepath.Join(p.home, "input.txt"))
		return bytes.Equal(data, img) && strings.Contains(string(input), filepath.Base(files[0]))
	})
}

func pasteModifiers() ui.Modifiers {
	if runtime.GOOS == "darwin" {
		return ui.Cmd
	}
	return ui.Ctrl | ui.Shift
}
