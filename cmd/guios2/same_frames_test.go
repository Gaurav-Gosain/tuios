//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestSameFrames(t *testing.T) {
	dir := os.Getenv("GUIOS_SAME_FRAMES")
	if dir == "" {
		t.Skip("Set GUIOS_SAME_FRAMES to write the frames.")
	}
	for _, dark := range []bool{true, false} {
		t.Run(map[bool]string{true: "dark", false: "light"}[dark], func(t *testing.T) { sameFrames(t, dir, dark) })
	}
}

func sameFrames(t *testing.T, dir string, dark bool) {
	p := paritySetup(t)
	p.dir = dir
	p.session("Atlas", 1)
	for i, name := range []string{"api", "web", "logs", "tests"} {
		newDaemonWindow(t, p.vc, "Atlas", name, p.home, fmt.Sprintf("printf '\\033[32m%s\\033[0m ready on port 40%d0\\n\\n$ '; exec cat", name, i), 1)
	}
	p.prefs = testPrefs()
	set := p.prefs.Settings.Peek().Clone()
	set.CursorBlink = false
	p.prefs.Settings.Set(set)
	p.mount(dark)
	p.selectName("Atlas", 5)
	suffix := map[bool]string{true: "-dark", false: "-light"}[dark]
	shot := func(name string) {
		p.tt.Advance(400 * time.Millisecond)
		p.tt.Frame()
		p.shot(name + suffix)
	}
	settle := func() {
		for range 6 {
			time.Sleep(60 * time.Millisecond)
			p.tt.Frame()
			p.tt.Advance(120 * time.Millisecond)
		}
	}
	panes := func() []string { return p.current().Panes.Peek() }
	settle()

	fill := p.ch.palette.ShowLate("Run a program", "Scanning for programs…", "No program matches")
	shot("programs-scan")
	fill(nil)
	settle()
	p.trigger("launcher", "")
	p.wait("the programs", func() bool { return p.ch.palette.Chosen.Peek() != "" })
	shot("programs")
	p.ch.palette.Open.Set(false)
	settle()

	p.ch.palette.Show()
	shot("palette-open")
	for _, q := range []string{"split", "layout", "scratch"} {
		p.ch.palette.Query.Set(q)
		shot("palette-" + q)
	}
	p.ch.palette.Open.Set(false)
	p.ch.start.OpenHelp()
	shot("key-help")
	p.ch.start.Help.Set(false)
	p.tt.Frame()
	for _, c := range []struct{ keys, name string }{{"ctrl+b", "which-key"}, {"ctrl+b L", "which-key-layout"}, {"ctrl+b t", "which-key-window"}} {
		p.trigger("", c.keys)
		p.tt.Advance(900 * time.Millisecond)
		shot(c.name)
		p.router.Cancel()
		p.tt.Frame()
	}

	p.tt.SetScale(2)
	p.tt.SetSystemMenus(false)
	p.tt.Frame()
	for _, m := range []struct {
		name string
		at   ui.Point
	}{{"pane-menu", ui.Point{X: 420, Y: 80}}, {"session-menu", ui.Point{X: 140, Y: 244}}, {"workspace-menu", ui.Point{X: 571, Y: 29}}} {
		p.tt.RightClickAt(m.at)
		p.tt.Advance(300 * time.Millisecond)
		saveStagePNG(t, dir, m.name+suffix+".png", p.tt)
		p.tt.Key(0, ui.KeyEscape)
		settle()
	}
	p.tt.SetSystemMenus(true)
	p.tt.SetScale(1)
	p.tt.Key(0, ui.KeyEscape)
	p.tt.Frame()

	p.layoutMode("scrolling")
	for _, i := range []int{0, 2, 4} {
		p.focus(panes()[i])
		settle()
		shot(fmt.Sprintf("scrolling-%d", i))
	}
	p.trigger("prev_window", "")
	settle()
	p.trigger("prev_window", "")
	settle()
	shot("scrolling-peek")
	if b, ok := frameBox(p, p.current().Focus.Peek()); ok {
		at := ui.Point{X: b.X + 80, Y: b.Y + 14}
		p.tt.Press(at, 0)
		p.tt.MoveTo(ui.Point{X: at.X + 40, Y: at.Y + 10})
		p.tt.MoveTo(ui.Point{X: 930, Y: at.Y + 40})
		p.tt.Frame()
		shot("scrolling-drag")
		p.tt.Release(ui.Point{X: 930, Y: at.Y + 40})
		settle()
	}
	p.layoutMode("bsp")
	p.focus(panes()[1])
	p.trigger("window_prefix_float", "")
	settle()
	shot("float-over-tiles")
	p.trigger("window_prefix_float", "")
	settle()
	p.trigger("toggle_pip", "")
	p.focus(panes()[0])
	settle()
	settle()
	shot("picture-in-picture")
	p.trigger("toggle_pip", "")
	p.layoutMode("floating")
	settle()
	shot("tiling-off")
	if b, ok := frameBox(p, p.current().Focus.Peek()); ok {
		at := ui.Point{X: b.X + 80, Y: b.Y + 14}
		p.tt.MoveTo(ui.Point{X: b.X + b.W, Y: b.Y + b.H/2})
		p.tt.Frame()
		shot("resize-edge")
		p.tt.Press(at, 0)
		p.tt.MoveTo(ui.Point{X: at.X + 40, Y: at.Y + 10})
		p.tt.MoveTo(ui.Point{X: 1270, Y: 420})
		p.tt.Frame()
		shot("snap-preview")
		p.tt.MoveTo(at)
		p.tt.Release(at)
		settle()
	}
	p.trigger("new_window", "")
	settle()
	p.trigger("new_window", "")
	settle()
	shot("floats")
	for range 2 {
		p.trigger("close_window", "")
		settle()
	}
	p.layoutMode("bsp")
	settle()
	p.trigger("toggle_scratch", "")
	settle()
	settle()
	shot("scratch")
	for _, id := range []string{"new_window", "new_window"} {
		p.trigger(id, "")
		settle()
	}
	settle()
	shot("scratch-panes")
	p.trigger("toggle_scratch", "")
	settle()
	p.trigger("toggle_pip", "")
	p.trigger("toggle_scratch", "")
	settle()
	shot("scratch-pip")
	p.trigger("toggle_pip", "")
	p.trigger("toggle_zoom", "")
	settle()
	shot("scratch-zoom")
	p.tt.Key(0, ui.KeyEscape)
}

func frameBox(p *parityRig, id string) (ui.Rect, bool) {
	var best ui.Rect
	for _, n := range p.tt.AccessAll() {
		if b := n.Bounds; n.Name == p.st.Pane(id).Title.Peek() && b.W*b.H > best.W*best.H {
			best = b
		}
	}
	return best, best.W > 100 && best.H > 100
}
