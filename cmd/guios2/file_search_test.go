//go:build linux || darwin

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
)

func TestDailyFileSearch(t *testing.T) {
	p := paritySetup(t)
	if err := os.Mkdir(filepath.Join(p.home, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	p.write("src/router.go", "package routes\n")
	p.write("src/config.go", "package config\n")
	p.session("Atlas", 1)
	p.mount(true)
	p.selectName("Atlas", 1)
	p.wait("live", func() bool { return p.panes.Pane(p.data().Focus).State.Peek() == term.Live })
	p.tt.Key(ui.Ctrl, ui.KeyB)
	p.tt.Type("f")
	p.wait("files", func() bool { _, ok := p.tt.Find("Files and folders"); return ok })
	p.tt.Key(ui.Ctrl, ui.KeyF)
	p.tt.Type("router")
	p.tt.Advance(150 * time.Millisecond)
	p.wait("matching nested file", func() bool { return p.tt.HasText("src/router.go") && !p.tt.HasText("src/config.go") })
	p.tt.Key(0, ui.KeyEnter)
	p.wait("selected file", func() bool {
		return p.Files().Selected.Peek() == filepath.Join(p.home, "src/router.go") && p.tt.HasText("Edit") && p.tt.HasText("config.go")
	})
}

func TestDailyRemoteFileSearch(t *testing.T) {
	p := paritySetup(t)
	p.write("forecast.txt", "Juniper reports 42 active jobs.\n")
	p.session("Atlas", 1)
	p.mount(true)
	p.selectName("Atlas", 1)
	p.wait("live", func() bool { return p.panes.Pane(p.data().Focus).State.Peek() == term.Live })
	p.tt.Key(ui.Ctrl, ui.KeyB)
	p.tt.Type("f")
	p.wait("machines", func() bool { return len(p.Files().Machines.Peek()) == 2 })
	if err := p.tt.Click("juniper-lab"); err != nil {
		t.Fatal(err)
	}
	p.wait("remote files", func() bool { return p.Files().Active.Peek() == "juniper-lab" && p.tt.HasText("forecast.txt") })
	p.tt.Key(ui.Ctrl, ui.KeyF)
	p.tt.Type("forecast")
	p.tt.Advance(150 * time.Millisecond)
	p.wait("remote search", func() bool { return p.ch.palette.Chosen.Peek() == "forecast.txt" })
	p.tt.Key(0, ui.KeyEnter)
	p.wait("remote preview", func() bool {
		return p.Files().Active.Peek() == "juniper-lab" && p.tt.HasText("Juniper reports 42 active jobs.")
	})
}
