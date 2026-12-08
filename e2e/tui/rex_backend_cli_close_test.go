package tuie2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRexBackendCLIClose: a backend block that the rex CLI closes, with
// rex block close, ends its tuios pane, as a close from a Rex app does.
// The block runs tuios through a wrapper, as /usr/bin/login does in Rex for
// Mac. In the variant "killed", the wrapper ends tuios pane-view with
// SIGKILL 100 ms after the block hangs up, while pane-view still checks
// whether Rex closed the block, so pane-view cannot end the pane itself.
// The watcher must end it.
//
// How it could pass wrongly, written down first:
//   - The pane could end because the daemon reaped a dead pane-view, not
//     because of the close: the pane must be gone while the daemon runs and
//     no other pane of the session changed.
//   - The close could take the undo path, which a Rex app takes: the CLI
//     close must end the block's own process, so pane-view gets the
//     hangup.
//   - The close could take another block's pane with it: a second block and
//     its pane must stay.
//
// NEGATIVE CONTROL (e2e/tui/NEGATIVE_CONTROLS.md, "Rex backend CLI close").
func TestRexBackendCLIClose(t *testing.T) {
	requireReal(t, "it runs tuios pane-view in the blocks of a real Rex server")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	quoted := "'" + strings.ReplaceAll(tuiosBin, "'", `'\''`) + "'"
	t.Run("wrapped", func(t *testing.T) {
		rexCLIClose(t, "#!/bin/sh\n"+quoted+" \"$@\"\nexit $?\n")
	})
	t.Run("killed", func(t *testing.T) {
		rexCLIClose(t, "#!/bin/sh\n"+quoted+" \"$@\" <&0 &\nchild=$!\ntrap 'sleep 0.1; kill -9 $child' HUP TERM\nwait $child\nwait $child\nexit $?\n")
	})
}

func rexCLIClose(t *testing.T, wrapper string) {
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	wrapDir := t.TempDir()
	login := filepath.Join(wrapDir, "login")
	if err := os.WriteFile(login, []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	rex := newRexBackend(t, base, ", backend = true, bin = "+jsonString(login))
	rex.run("new", "work")

	var steps []string
	note := func(s string) { steps = append(steps, s) }
	defer func() { saveText(t, "rex-cli-close-"+filepath.Base(t.Name()), strings.Join(steps, "\n")+"\n") }()

	open := func(name string) (string, string) {
		t.Helper()
		var split struct {
			Blocks []string `json:"block_ids"`
		}
		rex.jsonOf(&split, "do", "-s", "work", "tuios_split", "direction=right", "folder="+base)
		if len(split.Blocks) != 1 {
			t.Fatalf("ASSERTION: tuios_split made %d blocks, want 1", len(split.Blocks))
		}
		block := split.Blocks[0]
		var pane string
		waitTextOf(t, name+": the block's pane in the session rex", uiTimeout*3, func() string {
			pane = rex.ownedPaneOf(block)
			return pane
		}, func(s string) bool { return s != "" && backendPanes(t, base)[s] })
		note(name + ": block " + block + " shows pane " + pane)
		return block, pane
	}

	keep, keepPane := open("keep")
	block, pane := open("close")
	rex.run("block", "close", block, "-s", "work")
	waitTextOf(t, "the closed block out of Rex's view", uiTimeout*3, func() string {
		if rex.blockGone(block) {
			return "gone"
		}
		return "open"
	}, func(s string) bool { return s == "gone" })
	waitTextOf(t, "the pane of the block that rex block close closed", uiTimeout*2, func() string {
		if backendPanes(t, base)[pane] {
			return "running"
		}
		return "gone"
	}, func(s string) bool { return s == "gone" })
	note("close: rex block close ended pane " + pane)

	if !backendPanes(t, base)[keepPane] || rex.blockGone(keep) {
		t.Fatalf("ASSERTION: the other block %s or its pane %s went away with the close", keep, keepPane)
	}
	note("keep: block " + keep + " and pane " + keepPane + " stay")
}
