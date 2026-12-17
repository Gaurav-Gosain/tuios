package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
)

// TestAgentsPageDoesNotWaitForIntegrationStatus draws Settings > Agents with
// a tuios whose integration status takes two seconds, as the hook socket
// probe can. A drag on the scrollbar draws a frame per pointer move, so no
// frame may wait for the command.
//
// How this could pass wrongly: the page could skip the status read
// altogether. The fake tuios writes a file when it runs, and the test waits
// for that file, so the read must still start.
func TestAgentsPageDoesNotWaitForIntegrationStatus(t *testing.T) {
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	fake := filepath.Join(dir, "tuios")
	script := "#!/bin/sh\ntouch '" + ran + "'\nsleep 2\necho '[]'\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	fakeOnPath(t, dir)

	a := &App{}
	tester := ui.NewTester(func(c *ui.Context) { a.agentsPage(c, paletteFor(c)) }, 640, 480)
	start := time.Now()
	for range 10 {
		tester.Frame()
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("ASSERTION: 10 frames of the agents page took %v; a frame waits for tuios integration status", took)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(ran); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ASSERTION: the agents page never read the integration status")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestAgentsPageButtonsDoNotWaitForTheirCommand clicks Update on a row of
// Settings > Agents with a tuios whose integration install runs until the
// test lets it end. The window must not freeze for the length of the
// command, and a click on the same harness while it runs must start nothing.
//
// How this could pass wrongly: the click could start no command at all. The
// fake tuios logs each run, and the test waits for the install in that log.
func TestAgentsPageButtonsDoNotWaitForTheirCommand(t *testing.T) {
	log, release := fakeSlowTuios(t, "[]")
	a := &App{}
	a.skills.states = []cli.SkillState{{Agent: "codex", Name: "Codex", Dir: "/nowhere", State: "outdated"}}
	a.skills.reading = true
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			a.agentsPage(c, paletteFor(c))
		})
	}, 820, 1200)

	click := func(label string) {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- tester.Click(label) }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("ASSERTION: the %s click waited for tuios integration", label)
		}
	}
	click(locales.CommonUpdate())
	waitForRuns(t, log, "integration install codex")
	click(locales.CommonUpdate())
	click(locales.CommonRemove())
	tester.Frame()
	time.Sleep(300 * time.Millisecond)
	if runs := fakeRuns(t, log); len(runs) != 1 {
		t.Fatalf("ASSERTION: clicks on codex while its install ran started more commands: %q", runs)
	}
	release()
}

// TestTurnOnApprovalsDoesNotWaitForTheInstall presses Turn on approvals in
// the cockpit with a tuios that reports the Claude Code integration missing
// and whose install runs until the test lets it end. The press must return
// at once, and a second press while the install runs must start nothing.
//
// How this could pass wrongly: the press could skip the install. The test
// waits for the fake tuios to log it.
func TestTurnOnApprovalsDoesNotWaitForTheInstall(t *testing.T) {
	status := `[{"harness":"claude-code","name":"Claude Code","path":"/nowhere","config_dir_exists":true}]`
	log, release := fakeSlowTuios(t, status)
	a := &App{}
	press := func() {
		t.Helper()
		done := make(chan struct{})
		go func() {
			a.ckTurnOnApprovals()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("ASSERTION: Turn on approvals waited for tuios integration")
		}
	}
	press()
	waitForRuns(t, log, "integration status --json", "integration install claude-code")
	press()
	time.Sleep(300 * time.Millisecond)
	if runs := fakeRuns(t, log); len(runs) != 2 {
		t.Fatalf("ASSERTION: a second press while the install ran started more commands: %q", runs)
	}
	release()
}

func fakeSlowTuios(t *testing.T, status string) (string, func()) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "runs")
	gate := filepath.Join(dir, "release")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\n" +
		"if [ \"$1 $2\" = 'integration status' ]; then echo '" + status + "'; exit 0; fi\n" +
		"i=0\nwhile [ ! -e '" + gate + "' ] && [ $i -lt 200 ]; do sleep 0.05; i=$((i+1)); done\n"
	if err := os.WriteFile(filepath.Join(dir, "tuios"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	fakeOnPath(t, dir)
	release := func() { _ = os.WriteFile(gate, nil, 0o644) }
	t.Cleanup(release)
	return log, release
}

func fakeOnPath(t *testing.T, dir string) {
	t.Helper()
	if cli.Tuios != "tuios" {
		t.Fatalf("cli.Tuios is %q, want the default the PATH resolves", cli.Tuios)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func fakeRuns(t *testing.T, log string) []string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if s := strings.TrimSpace(string(b)); s != "" {
		return strings.Split(s, "\n")
	}
	return nil
}

func waitForRuns(t *testing.T, log string, want ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Equal(fakeRuns(t, log), want) {
		if time.Now().After(deadline) {
			t.Fatalf("ASSERTION: tuios ran %q, want %q", fakeRuns(t, log), want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
