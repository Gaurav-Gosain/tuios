package tuie2e

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestRexOpenCloseKeepsBlock: tuios rex open shows a Rex block in a tuios
// pane. Closing that pane with tuios close-window ends the view only. The
// Rex block and its shell keep running. The variant "client" closes the pane
// after an attached client showed it. The variant "noclient" closes it with
// no client attached.
//
// How it could pass wrongly, written down first:
//   - The check could run before the view process ends, and so before it
//     could close the block: the test waits until no rex-attach process for
//     the block runs.
//   - The pane might never show the block, so the view never reaches the
//     point where it closes a block: the block must echo text typed into the
//     pane before the close, and in "client" the screen must show it.
//   - The block could be gone and come back: its shell must answer a new
//     line typed through Rex after the close.
//
// NEGATIVE CONTROL (e2e/tui/NEGATIVE_CONTROLS.md, "Rex open close keeps the block").
func TestRexOpenCloseKeepsBlock(t *testing.T) {
	requireReal(t, "it runs a Rex server and a rex-attach process in a pane")
	t.Run("client", func(t *testing.T) { rexOpenClose(t, true) })
	t.Run("noclient", func(t *testing.T) { rexOpenClose(t, false) })
}

func rexOpenClose(t *testing.T, client bool) {
	base := t.TempDir()
	rex := startRexLocal(t, base)
	var term *tuitest.Terminal
	if client {
		term = startIn(t, base, startOpts{args: []string{"new", "work"}})
		waitBoot(t, term)
	} else {
		killDaemon(t, base)
		if out, err := tuiosCLI(t, base, "new", "-d", "work"); err != nil {
			t.Fatalf("new -d work: %v\n%s", err, out)
		}
	}

	var made struct {
		SessionID string `json:"session_id"`
		Windows   []struct {
			BlockIDs []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	if err := json.Unmarshal([]byte(rex.run("new", "--json")), &made); err != nil || len(made.Windows) == 0 || len(made.Windows[0].BlockIDs) == 0 {
		t.Fatalf("rex new gave no block: %v", err)
	}
	block := made.Windows[0].BlockIDs[0]
	rex.label(made.SessionID, block, "keepme")
	waitTextOf(t, "the Rex block in tuios rex ls", uiTimeout*3, func() string {
		label, _, _ := rexDirBlock(rexDirList(t, base), block)
		return label
	}, func(s string) bool { return s == "keepme" })

	if out, err := tuiosCLI(t, base, "rex", "open", "keepme", "-s", "work"); err != nil {
		t.Fatalf("rex open: %v\n%s", err, out)
	}
	pane := waitTextOf(t, "the pane that shows the block", uiTimeout*3, func() string {
		_, pane, _ := rexDirBlock(rexDirList(t, base), block)
		return pane
	}, func(s string) bool { return s != "" })
	if out, err := tuiosCLI(t, base, "send-text", "-s", "work", "-w", pane, "echo VIEW-'4'2\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	capture := func() string {
		cmd := exec.Command(rex.rex, "--autostart=false", "-S", "unix://"+rex.sock, "capture", "-b", block)
		cmd.Env = rex.env
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	waitTextOf(t, "the typed text in the Rex block", uiTimeout*3, capture, func(s string) bool { return strings.Contains(s, "VIEW-42") })
	if client {
		if err := term.WaitForText("VIEW-42", uiTimeout*3); err != nil {
			t.Fatalf("the client does not show the pane: %v\n%s", err, term.Snapshot())
		}
		saveFrame(t, term, "rex-open-before-close")
	}

	if out, err := tuiosCLI(t, base, "close-window", "-s", "work", pane); err != nil {
		t.Fatalf("close-window: %v\n%s", err, out)
	}
	waitTextOf(t, "the rex-attach process of the closed pane to end", uiTimeout*3, func() string {
		if err := exec.Command("pgrep", "-f", "rex-attach .*--block "+block).Run(); err == nil {
			return "running"
		}
		return "ended"
	}, func(s string) bool { return s == "ended" })

	if _, _, inRex := rexDirBlock(rexDirList(t, base), block); !inRex {
		t.Fatalf("ASSERTION: closing the tuios view ended the Rex block %s (client attached: %v)", block, client)
	}
	rex.run("send", "-b", block, "--submit", "echo AFTER-'4'3")
	got := waitTextOf(t, "the shell of the block after the close", uiTimeout*3, capture, func(s string) bool { return strings.Contains(s, "AFTER-43") })
	saveText(t, "rex-open-close-"+t.Name()[strings.LastIndex(t.Name(), "/")+1:], got)
}
