package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func (r *rexBackend) floatingBlocks(session string) []string {
	out, err := r.try("api", "call", "-s", session, "session.view")
	var v rexLayersView
	if i := strings.Index(out, "{"); err != nil || i < 0 || json.Unmarshal([]byte(out[i:]), &v) != nil {
		return nil
	}
	var blocks []string
	for _, w := range v.Windows {
		for _, l := range w.Layers {
			if l.Kind == "tiled" {
				continue
			}
			for _, b := range l.Blocks {
				blocks = append(blocks, b.BlockID)
			}
		}
	}
	return blocks
}

type rexPopupPane struct {
	ID        string   `json:"window_id"`
	Popup     bool     `json:"popup"`
	RexBlocks []string `json:"rex_blocks"`
}

func rexPopupPanes(t *testing.T, base string) []rexPopupPane {
	t.Helper()
	out, _ := tuiosCLI(t, base, "list-windows", "-s", "rex", "--json")
	var list struct {
		Windows []rexPopupPane `json:"windows"`
	}
	_ = json.Unmarshal([]byte(out), &list)
	var popups []rexPopupPane
	for _, w := range list.Windows {
		if w.Popup {
			popups = append(popups, w)
		}
	}
	return popups
}

// TestRexBridgePopups: with [rex] bridge = true and no tuios client
// attached, tuios popup and tuios tml show --popup open in a floating Rex
// layer whose block runs tuios pane-view on the popup. Typing in the block
// reaches the popup's command, --wait returns when the command ends or the
// surface closes, and the layer closes with the popup. Closing the block in
// Rex closes the popup.
//
// How it could pass wrongly, written down first:
//   - A popup could open for another reason than the bridge: with the bridge
//     off the same popup must be refused with the needs-an-attached-client
//     error, as before.
//   - The floating layer could be some other block: the popup pane's
//     rex_blocks, which only a pane-view in that block reports, must name it.
//   - The typed line could reach another pane: the popup's command writes
//     what it read to a file, and only that file is checked.
//   - The layer could stay after the popup ends: each popup's block must be
//     gone afterwards.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Rex bridge popups").
func TestRexBridgePopups(t *testing.T) {
	requireReal(t, "it runs tuios pane-view in the blocks of a real Rex server")
	base := t.TempDir()
	sock := xdgDir(base, "XDG_RUNTIME_DIR") + "/rex/server.sock"
	bridgeConfig := func(on bool) {
		body := "[rex]\nbridge = false\n"
		if on {
			body = "[rex]\nbridge = true\nserver = \"unix://" + sock + "\"\n"
		}
		writeConfig(t, base, body)
	}
	bridgeConfig(false)
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	rex := newRexBackend(t, base, ", backend = true")
	t.Cleanup(func() { saveRexDaemonLog(t, base, "rex-bridge-popups-daemon-log") })

	var made struct {
		Windows []struct {
			Blocks []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	rex.jsonOf(&made, "new", "work", "--json")
	if len(made.Windows) != 1 || len(made.Windows[0].Blocks) != 1 {
		t.Fatalf("rex new gave %+v", made)
	}
	var split struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&split, "do", "-b", made.Windows[0].Blocks[0], "tuios_split", "direction=right", "folder="+base)
	if len(split.Blocks) != 1 {
		t.Fatalf("tuios_split made %d blocks, want 1", len(split.Blocks))
	}
	blockA := split.Blocks[0]
	var paneA string
	waitTextOf(t, "the split's pane", uiTimeout*3, func() string {
		paneA = rex.ownedPane(blockA)
		return paneA
	}, func(s string) bool { return s != "" && backendPanes(t, base)[s] })
	mustCLI(t, base, "set-window", "-s", "rex", "-w", paneA, "--name", "alpha-p3")

	out, err := tuiosCLI(t, base, "popup", "-s", "rex", "--", "true")
	if err == nil || !strings.Contains(out, "needs an attached client") {
		t.Fatalf("ASSERTION: NEGATIVE CONTROL: with the bridge off, tuios popup gave %v: %s, want the needs-an-attached-client error", err, out)
	}
	if fl := rex.floatingBlocks("work"); len(fl) != 0 {
		t.Fatalf("ASSERTION: NEGATIVE CONTROL: with the bridge off, Rex has floating blocks %v", fl)
	}

	bridgeConfig(true)
	waitTextOf(t, "block A labelled by the bridge", uiTimeout*3, func() string {
		v, _ := rex.bridgeView("work")
		return v.label(blockA)
	}, func(s string) bool { return s == "alpha-p3" })

	layerOf := func(what string) string {
		t.Helper()
		var block string
		waitUntil(t, what+" in a floating Rex layer shown by pane-view", uiTimeout*3, func() (bool, string) {
			fl := rex.floatingBlocks("work")
			popups := rexPopupPanes(t, base)
			if len(fl) == 1 && len(popups) == 1 && slices.Contains(popups[0].RexBlocks, fl[0]) {
				block = fl[0]
				return true, ""
			}
			b, _ := json.Marshal(map[string]any{"floating": fl, "popups": popups})
			return false, string(b)
		})
		return block
	}
	layerGone := func(what, block string) {
		t.Helper()
		waitUntil(t, what, uiTimeout*3, func() (bool, string) {
			fl := rex.floatingBlocks("work")
			return rex.blockGone(block) && len(fl) == 0, strings.Join(fl, " ")
		})
	}
	returned := func(what string, run <-chan askRun) askRun {
		t.Helper()
		select {
		case r := <-run:
			return r
		case <-time.After(scaled(uiTimeout * 3)):
			t.Fatalf("ASSERTION: %s never returned", what)
		}
		return askRun{}
	}

	typed := filepath.Join(t.TempDir(), "typed")
	asked := startCLIBackground(t, base, "popup", "-s", "rex", "--wait", "--name", "ask-p3", "--",
		"sh", "-c", `read x; echo "got:$x" > "$0"`, typed)
	popBlock := layerOf("the popup")
	rex.run("send", "-b", popBlock, "hello-p3\n")
	if r := returned("tuios popup --wait", asked); r.err != nil {
		t.Fatalf("ASSERTION: tuios popup --wait failed: %v\n%s", r.err, r.out)
	}
	if b, _ := os.ReadFile(typed); strings.TrimSpace(string(b)) != "got:hello-p3" {
		t.Fatalf("ASSERTION: the popup's command read %q, want got:hello-p3", b)
	}
	layerGone("the popup's layer closed once its command ended", popBlock)

	doc := writeTMLDoc(t, base, "p3.tml", `<tml version="1" title="P3"><col>
  <text>P3-DOC-READY</text>
  <button key="e" on-press="close('p3-yes')">Yes</button>
</col></tml>`)
	shown := startCLIBackground(t, base, "tml", "show", doc, "--wait", "-s", "rex", "--width", "50", "--height", "10")
	tmlBlock := layerOf("the TML popup")
	waitTextOf(t, "the document in the popup's block", uiTimeout*3, func() string {
		out, _ := rex.try("block", "capture", "-b", tmlBlock)
		return out
	}, func(s string) bool { return strings.Contains(s, "P3-DOC-READY") })
	rex.run("send", "-b", tmlBlock, "e")
	r := returned("tuios tml show --wait", shown)
	if r.err != nil || strings.TrimSpace(r.out) != `"p3-yes"` {
		t.Fatalf("ASSERTION: tuios tml show --wait gave %v: %q, want \"p3-yes\"", r.err, r.out)
	}
	layerGone("the TML popup's layer closed with the surface", tmlBlock)

	held := startCLIBackground(t, base, "popup", "-s", "rex", "--wait", "--", "sleep", "600")
	heldBlock := layerOf("the long popup")
	rex.run("block", "close", heldBlock, "-s", "work")
	returned("tuios popup --wait after its Rex block closed", held)
	waitUntil(t, "the popup closed with its Rex block", uiTimeout*3, func() (bool, string) {
		popups := rexPopupPanes(t, base)
		b, _ := json.Marshal(popups)
		return len(popups) == 0, string(b)
	})
}
