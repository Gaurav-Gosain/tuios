package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
)

// TestSkillStatesNeverBlockAFrame is the regression test for #3112. The
// Agents page of Settings ran `tuios integration status` in every frame, and
// the command waits about two seconds on its hook socket probe, so dragging
// the scrollbar stalled. A frame now reads the cached states, and the command
// runs in the background.
//
// How this could pass wrongly: a cache that never reads again would not
// block either, so the test also checks that a stale call and the age limit
// start a new read, and that a read in flight is not started twice.
func TestSkillStatesNeverBlockAFrame(t *testing.T) {
	var in skillCache
	started := make(chan struct{}, 4)
	release := make(chan []cli.SkillState)
	read := func() []cli.SkillState {
		started <- struct{}{}
		return <-release
	}
	posted := make(chan func(), 1)
	post := func(fn func()) { posted <- fn }

	get := func(now time.Time) ([]cli.SkillState, bool) {
		t.Helper()
		type answer struct {
			states []cli.SkillState
			read   bool
		}
		done := make(chan answer, 1)
		go func() {
			s, ok := in.get(now, read, post)
			done <- answer{s, ok}
		}()
		select {
		case a := <-done:
			return a.states, a.read
		case <-time.After(5 * time.Second):
			t.Fatal("ASSERTION: get waited for the status command, so a frame stalls")
			return nil, false
		}
	}
	readStarted := func(what string) {
		t.Helper()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatalf("ASSERTION: %s started no read", what)
		}
	}
	finish := func(states []cli.SkillState) {
		t.Helper()
		release <- states
		(<-posted)()
	}

	start := time.Unix(1000, 0)
	if s, ok := get(start); ok || s != nil {
		t.Fatalf("ASSERTION: before any read finished, get = %v, %v; want nothing", s, ok)
	}
	readStarted("the first frame")
	get(start.Add(time.Second))
	if !in.at.Equal(start) {
		t.Fatal("ASSERTION: a frame started a second read while one was in flight")
	}

	finish([]cli.SkillState{{Agent: "claude-code", State: "missing"}})
	s, ok := get(start.Add(2 * time.Second))
	if !ok || len(s) != 1 || s[0].State != "missing" {
		t.Fatalf("ASSERTION: after the read, get = %v, %v; want the states it read", s, ok)
	}
	if in.reading || !in.at.Equal(start) {
		t.Fatal("ASSERTION: a frame read fresh states again")
	}

	in.stale()
	if s, _ := get(start.Add(3 * time.Second)); len(s) != 1 || s[0].State != "missing" {
		t.Fatalf("ASSERTION: while reading again after stale, get = %v; want the last states", s)
	}
	readStarted("stale")
	finish([]cli.SkillState{{Agent: "claude-code", State: "current"}})
	if s, _ := get(start.Add(4 * time.Second)); len(s) != 1 || s[0].State != "current" {
		t.Fatalf("ASSERTION: after the install, get = %v; want current", s)
	}

	get(start.Add(3*time.Second + skillCacheAge + time.Second))
	readStarted("the age limit")
	finish(nil)
}

// TestAgentsPageFramesDoNotWaitForTheStatusCommand renders the Agents page of
// Settings against a tuios whose `integration status` takes ten seconds, and
// checks that the first frames (the Tester runs them when it is made) and
// each later frame end at once, and that the page still asks for the states.
//
// How this could pass wrongly: a page that never read the states would not
// wait either, so the fake command leaves a mark when it starts. A page that
// read them on its first frame only would block inside NewTester, so that is
// timed too. A throwaway Tester made first loads the text system, so a slow
// first start does not count against the bound.
func TestAgentsPageFramesDoNotWaitForTheStatusCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tuios is a shell script")
	}
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep on the PATH for the fake tuios")
	}
	dir := t.TempDir()
	mark := filepath.Join(dir, "started")
	script := "#!/bin/sh\n: > '" + mark + "'\n'" + sleep + "' 10\necho '[]'\n"
	if err := os.WriteFile(filepath.Join(dir, "tuios"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if cli.Tuios != "tuios" {
		t.Fatalf("cli.Tuios is %q, want the default the PATH resolves", cli.Tuios)
	}
	t.Setenv("PATH", dir)

	ui.NewTester(func(c *ui.Context) { ui.Text(c, "warm") }, 100, 100)
	const bound = 7 * time.Second
	a := &App{}
	start := time.Now()
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			a.agentsPage(c, paletteFor(c))
		})
	}, 820, 620)
	if d := time.Since(start); d > bound {
		t.Fatalf("ASSERTION: the first frames of the Agents page took %v: they waited for tuios integration status", d)
	}
	for i := range 3 {
		start := time.Now()
		tester.Frame()
		if d := time.Since(start); d > bound {
			t.Fatalf("ASSERTION: frame %d of the Agents page took %v: it waited for tuios integration status", i, d)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(mark); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ASSERTION: the Agents page never ran tuios integration status")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
