package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

const fakeFolderClaude = `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn": true}'; exit 0; fi
"__TUIOS__" set-agent-state idle --harness claude-code -m ready
exec sleep 600
`

// TestNewAgentSheetStartsInAChosenFolder is #2664. The New agent sheet has a
// Folder field. It starts as the focused pane's folder, and down lists the
// folders of the open panes. An agent started in "This folder" after a pick
// from that list works in the picked folder. An [agents.presets.NAME] entry
// with cwd starts its agent in that folder when the caller names none.
//
// How this could pass wrongly, written down first:
//   - The sheet could show the picked folder and still start the agent in the
//     pane's folder. The new pane's folder is read from the daemon.
//   - The list could hold only the focused pane's folder. The test picks the
//     second row, the folder of the other pane, which no other row names.
//   - The preset's agent could start in the other folder because the caller
//     is there. The CLI runs from the test's own folder, which is neither.
//
// Negative control: in spawnStart, send m.spawnFolder() as cwd in place of
// s.folder, and the sheet's agent starts in the pane's folder. Drop Cwd from
// the presetParams in expandAgentPreset, and the preset's agent starts in the
// caller's folder.
func TestNewAgentSheetStartsInAChosenFolder(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	useShippedLooks(base)
	work, other, bin := filepath.Join(base, "work"), filepath.Join(base, "other"), filepath.Join(base, "bin")
	for _, d := range []string{work, other, bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	claude := filepath.Join(bin, "claude")
	script := strings.ReplaceAll(fakeFolderClaude, "__TUIOS__", tuiosBin)
	if err := os.WriteFile(claude, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, base, "[agents.presets.inother]\nagent = \""+claude+"\"\ncwd = \""+other+"\"\n")
	if out, err := tuiosCLI(t, base, "new", "home", "--detach", "--cwd", work); err != nil {
		t.Fatalf("create session home: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "split-window", "right", "-s", "home", "--name", "right", "--cwd", other, "--no-focus"); err != nil {
		t.Fatalf("open the pane in the other folder: %v\n%s", err, out)
	}
	waitPaneCwd(t, base, "right", other)

	term := startIn(t, base, startOpts{args: []string{"attach", "home"}, cols: 200, rows: 55, shippedLooks: true,
		env: []string{"PATH=" + bin + string(os.PathListSeparator) + agentFreePath("/usr/bin", "/bin"), "TERM=xterm-256color", "COLORTERM=truecolor", "TUIOS_KITTY_GRAPHICS=0"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) >= 2 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	waitText(t, term, "the agents view", "Agents", "New agent")
	sendKeys(t, term, "n")
	waitText(t, term, "the sheet", "Task", "Folder", "Where it works", "claude ready", "Start agent")
	sendKeys(t, term, "Say hello there")
	_ = term.WaitStable(uiTimeout)
	saveCockpitFrames(t, term, "sheet-open")
	sendKeys(t, term, tuitest.Key("\x1b[Z"), tuitest.Down)
	waitText(t, term, "the folder list", "this pane", "open pane")
	_ = term.WaitStable(uiTimeout)
	saveCockpitFrames(t, term, "sheet-folder-list")
	sendKeys(t, term, tuitest.Down, tuitest.Enter)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		return strings.Contains(text, filepath.Base(base)+"/other") && !strings.Contains(text, "open pane") && !strings.Contains(text, "Reading the folder")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the sheet did not take the picked folder %s: %v\n%s", other, err, term.Snapshot())
	}
	saveCockpitFrames(t, term, "sheet-folder-picked")
	sendKeys(t, term, tuitest.Enter)
	waitPaneCwd(t, base, "say-hello-there", other)
	waitText(t, term, "the started agent", "say-hello-there")
	_ = term.WaitStable(uiTimeout)
	saveCockpitFrames(t, term, "agent-started")

	if out, err := tuiosCLI(t, base, "start-agent", "--preset", "inother", "-s", "home", "--name", "from-preset", "--no-wait"); err != nil {
		t.Fatalf("start the preset's agent: %v\n%s", err, out)
	}
	waitPaneCwd(t, base, "from-preset", other)
	alive(t, term, "after the agents in the chosen folder")
}

func waitPaneCwd(t *testing.T, base, name, want string) {
	t.Helper()
	wantReal, _ := filepath.EvalSymlinks(want)
	waitUntil(t, "the pane "+name+" works in "+want, uiTimeout, func() (bool, string) {
		out, _ := tuiosCLI(t, base, "list-windows", "-s", "home", "--json")
		var res struct {
			Windows []struct {
				Name string `json:"display_name"`
				Cwd  string `json:"cwd"`
			} `json:"windows"`
		}
		_ = json.Unmarshal([]byte(out), &res)
		for _, w := range res.Windows {
			if w.Name != name {
				continue
			}
			got, _ := filepath.EvalSymlinks(w.Cwd)
			return got == wantReal, "the pane works in " + w.Cwd
		}
		return false, out
	})
}
