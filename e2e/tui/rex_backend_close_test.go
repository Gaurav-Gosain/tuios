package tuie2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (r *rexBackend) ownedPaneOf(block string) string {
	var recs struct {
		Records []struct {
			Command []string `json:"command"`
		} `json:"records"`
	}
	out, err := r.try("block", "call", "-b", block, "program_resume_records")
	if err != nil || json.Unmarshal([]byte(out), &recs) != nil {
		return ""
	}
	for _, rec := range recs.Records {
		if c := rec.Command; len(c) >= 7 && c[1] == "pane-view" && c[2] == "--own" && c[5] == "-w" {
			return c[6]
		}
	}
	return ""
}

func (r *rexBackend) blockGone(block string) bool {
	out, _ := r.try("api", "call", "target.resolve", `{"kinds":["session"],"queries":["`+block+`"]}`)
	return strings.Contains(out, "not_found")
}

// TestRexBackendCloseAndDetach: a Rex block that a person closes ends its
// tuios pane at once, also while Rex holds the block for Undo Close, and
// tuios_detach_block keeps the pane, also when a wrapper process sits
// between Rex and tuios pane-view, as /usr/bin/login does in Rex for Mac.
//
// How it could pass wrongly, written down first:
//   - The pane could end only when Rex frees the held block, a minute later
//     or when the closing client leaves: the client that closed the block
//     stays connected, and the pane must be gone while it still is.
//   - The block could run tuios directly, so the wrapper shape is not
//     tested: the block's own process must be the wrapper, not tuios,
//     and tuios pane-view must run under it.
//   - Detach could pass because nothing ends a pane at all: the undoable
//     close above must end its pane first, and the detached pane must stay
//     after the block is gone.
//   - A Rex stop could end the panes through the same watch: the last
//     block's pane must stay after the server stops.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Rex backend close and
// detach").
func TestRexBackendCloseAndDetach(t *testing.T) {
	requireReal(t, "it runs tuios pane-view in the blocks of a real Rex server")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	wrapDir := t.TempDir()
	login := filepath.Join(wrapDir, "login")
	wrapper := "#!/bin/sh\n'" + strings.ReplaceAll(tuiosBin, "'", `'\''`) + "' \"$@\"\nexit $?\n"
	if err := os.WriteFile(login, []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	rex := newRexBackend(t, base, ", backend = true, bin = "+jsonString(login))
	rex.run("new", "work")

	var steps []string
	note := func(s string) { steps = append(steps, s) }
	defer func() { saveText(t, "rex-close-detach", strings.Join(steps, "\n")+"\n") }()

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

	first, firstPane := open("close")
	var proc struct {
		Child struct {
			PID  int    `json:"pid"`
			Name string `json:"name"`
		} `json:"child"`
	}
	rex.jsonOf(&proc, "block", "call", "-b", first, "process")
	if proc.Child.Name == "" || strings.Contains(proc.Child.Name, "tuios") {
		t.Fatalf("ASSERTION: the block's own process is %q, want the wrapper", proc.Child.Name)
	}
	kids, _ := exec.Command("ps", "-o", "args=", "--ppid", itoa(proc.Child.PID)).Output()
	if !strings.Contains(string(kids), "pane-view") {
		t.Fatalf("ASSERTION: tuios pane-view does not run under the wrapper: %q", kids)
	}
	note("close: the block's own process is " + proc.Child.Name + ", and pane-view runs under it")

	hold := filepath.Join(wrapDir, "hold.lua")
	script := "local r, e = rex.call(\"block.close\", { session_id = rex.session_id, block_id = " + jsonString(first) + ", undoable = true })\n" +
		"if r == nil then error(e, 0) end\nrex.sleep(120)\n"
	if err := os.WriteFile(hold, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	holder := exec.Command(rex.rex, "--autostart=false", "do", "-s", "work", hold)
	holder.Env = rex.env
	if err := holder.Start(); err != nil {
		t.Fatalf("start the client that closes the block: %v", err)
	}
	holderDone := make(chan struct{})
	go func() { _ = holder.Wait(); close(holderDone) }()
	t.Cleanup(func() { _ = holder.Process.Kill(); <-holderDone })
	waitTextOf(t, "the closed block out of Rex's view", uiTimeout*3, func() string {
		if rex.blockGone(first) {
			return "gone"
		}
		return "open"
	}, func(s string) bool { return s == "gone" })
	waitTextOf(t, "the pane of the closed block ended while Rex holds the block", uiTimeout*2, func() string {
		if backendPanes(t, base)[firstPane] {
			return "running"
		}
		return "gone"
	}, func(s string) bool { return s == "gone" })
	select {
	case <-holderDone:
		t.Fatalf("ASSERTION: the closing client left before the pane ended, so Rex freed the block")
	default:
	}
	note("close: an undoable close ended pane " + firstPane + " while the closing client still held the block")

	second, secondPane := open("detach")
	if out, err := rex.try("do", "-b", second, "tuios_detach_block"); err != nil {
		t.Fatalf("ASSERTION: tuios_detach_block in a block that runs the wrapper: %v\n%s", err, out)
	}
	waitTextOf(t, "the detached block gone from Rex", uiTimeout*3, func() string {
		if rex.blockGone(second) {
			return "gone"
		}
		return "open"
	}, func(s string) bool { return s == "gone" })
	stayTrue(t, "the pane kept after tuios_detach_block", 2*time.Second, func() (bool, string) {
		if backendPanes(t, base)[secondPane] {
			return true, "running"
		}
		return false, "tuios_detach_block ended the pane"
	})
	note("detach: tuios_detach_block closed the block and kept pane " + secondPane)

	_, thirdPane := open("stop")
	rex.stop()
	stayTrue(t, "the pane kept after Rex stops", 3*time.Second, func() (bool, string) {
		if backendPanes(t, base)[thirdPane] {
			return true, "running"
		}
		return false, "a Rex stop ended the pane"
	})
	note("stop: pane " + thirdPane + " kept after rex server stop")
}
