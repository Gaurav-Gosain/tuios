//go:build linux || darwin

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestParityPower(t *testing.T) {
	if os.Getenv("GUIOS_CHECK_DIR") == "" {
		t.Skip("Run out/check.sh.")
	}
	parityPowerStub(t)
	p := paritySetup(t)
	p.session("Lab", 1)
	p.mount(true)
	p.selectName("Lab", 1)
	read := func() keepAwakeReply {
		var rep keepAwakeReply
		if err := p.cl.VerbInto("get-keep-awake", map[string]any{}, false, &rep); err != nil {
			t.Fatal(err)
		}
		return rep
	}
	at := func(mode string, held bool) bool {
		rep := read()
		cfg, err := config.LoadUserConfig()
		return err == nil && cfg.Daemon.KeepAwake == mode && rep.Mode == mode && rep.Held == held
	}
	waitMode := func(mode string, held bool) {
		p.wait(mode, func() bool { return at(mode, held) && p.ch.keepAwakeMode() == mode })
		t.Log("daemon and saved configuration", mode, "held", held)
	}
	if read().Mode != config.KeepAwakeOff {
		t.Fatal("Expected the test daemon to start in off mode.")
	}
	cycled := false
	p.perform(parityRow{"machine.keepAwake", "Off, no working agent", "", "Save agents, on and off in turn. Acquire and release the test inhibitor.", func() bool { return cycled && at(config.KeepAwakeOff, false) && p.keepAwakeLoaded }}, func() string {
		waitMode(config.KeepAwakeAgents, false)
		p.desk.ClickMenuItem("machine.keepAwake")
		waitMode(config.KeepAwakeOn, true)
		p.shot("keep-awake")
		p.desk.ClickMenuItem("machine.keepAwake")
		waitMode(config.KeepAwakeOff, false)
		cycled = true
		return " three times"
	})
}

func TestParityTemplates(t *testing.T) {
	p := paritySetup(t)
	p.session("Design", 2)
	p.mount(true)
	p.selectName("Design", 2)
	p.layoutMode("bsp")
	p.wait("two tiles", func() bool { return p.tree() != nil && !p.tree().Leaf() })
	for i, via := range []struct{ save, load, name string }{{"layout.save", "layout.load", "Blueprint"}, {"layout_prefix_save", "layout_prefix_load", "Columns"}} {
		name := via.name
		if p.tree() == nil {
			p.layoutMode("bsp")
			p.wait("tiled again", func() bool { return p.tree() != nil && !p.tree().Leaf() })
		}
		row := p.tree().Row
		if i == 1 {
			p.arrange("rotate", "", func() bool { return p.tree().Row != row })
			row = !row
		}
		saved := func() bool {
			var list []proto.SavedLayout
			err := p.cl.Call("layout.list", proto.LayoutTemplateParams{Session: p.data().ID}, &list)
			return err == nil && slices.ContainsFunc(list, func(v proto.SavedLayout) bool { return v.Name == name && v.Panes == 2 && v.Mode == "bsp" })
		}
		p.perform(parityRow{via.save, "Two tiled panes", "", "Find " + name + " with two tiled panes in the daemon list", saved}, func() string {
			p.wait("save command", func() bool { return p.ch.palette.Open.Peek() && p.tt.HasText("Save this layout") })
			p.tt.Key(0, ui.KeyEnter)
			p.wait("layout name", func() bool { return p.ch.asker.Shown.Peek() != nil })
			p.tt.Type(name)
			p.tt.Key(0, ui.KeyEnter)
			return " then Enter, " + name + " and Enter"
		})
		p.arrange("rotate", "", func() bool { return p.tree().Row != row })
		p.perform(parityRow{via.load, "Divider rotated since save", "", "Restore the divider from " + name, func() bool {
			return p.tree() != nil && !p.tree().Leaf() && p.tree().Row == row && len(p.data().Panes) == 2
		}}, func() string {
			p.wait("list "+name, func() bool { return p.ch.palette.Open.Peek() && p.tt.HasText(name) })
			if i == 0 {
				p.shot("saved-layouts")
			}
			if err := p.tt.Click(name); err != nil {
				t.Fatal(err)
			}
			return " then click " + name
		})
		if i == 0 {
			p.shot("layout-restored")
		}
	}
}

func TestParityHistory(t *testing.T) {
	p := paritySetup(t)
	p.session("Notes", 1)
	id := newDaemonWindow(t, p.vc, "Notes", "Recorder", p.home, "stty raw -echo; printf 'Ready'; exec tee received.txt", 1)
	p.mount(true)
	p.selectName("Notes", 2)
	p.focus(id)
	p.wait("recorder ready", func() bool {
		x := p.panes.Pane(id)
		return x.State.Peek() == term.Live && strings.Contains(x.Terminal().Text(), "Ready")
	})
	for _, s := range []string{"earlier entry", "newest entry"} {
		if _, err := p.vc.Call("set-buffer", map[string]any{"data": s}); err != nil {
			t.Fatal(err)
		}
	}
	p.perform(parityRow{"choose_buffer", "Two entries in history", "", "Only the older text reaches the focused terminal", func() bool {
		b, err := os.ReadFile(filepath.Join(p.home, "received.txt"))
		return err == nil && string(b) == "earlier entry"
	}}, func() string {
		p.wait("history entries", func() bool { return p.tt.HasText("earlier entry") && p.tt.HasText("newest entry") })
		p.shot("history")
		if err := p.tt.Click("earlier entry"); err != nil {
			t.Fatal(err)
		}
		return " then click earlier entry"
	})
	if _, err := p.vc.Call("set-buffer", map[string]any{"data": "third entry"}); err != nil {
		t.Fatal(err)
	}
	p.trigger("choose_buffer", "ctrl+b #")
	p.wait("history from leader", func() bool { return p.tt.HasText("third entry") })
	p.tt.Key(0, ui.KeyEscape)
	p.tt.Frame()
}
