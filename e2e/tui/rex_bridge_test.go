package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type rexBridgeView struct {
	ActiveWindowID string `json:"active_window_id"`
	Windows        []struct {
		WindowID           string `json:"window_id"`
		FocusedBlockID     string `json:"focused_block_id"`
		TiledZoomedBlockID string `json:"tiled_zoomed_block_id"`
		Layers             []struct {
			Blocks []struct {
				BlockID string `json:"block_id"`
				Label   string `json:"label"`
			} `json:"blocks"`
		} `json:"layers"`
	} `json:"windows"`
}

func (r *rexBackend) bridgeView(session string) (rexBridgeView, string) {
	var v rexBridgeView
	out, err := r.try("api", "call", "-s", session, "session.view")
	if i := strings.Index(out, "{"); err != nil || i < 0 || json.Unmarshal([]byte(out[i:]), &v) != nil {
		return rexBridgeView{}, ""
	}
	return v, out
}

func (r *rexBackend) bridgeLabels(session string, blocks ...string) map[string]string {
	v, _ := r.bridgeView(session)
	out := map[string]string{}
	for _, b := range blocks {
		out[b] = v.label(b)
	}
	return out
}

func (v rexBridgeView) label(block string) string {
	for _, w := range v.Windows {
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if b.BlockID == block {
					return b.Label
				}
			}
		}
	}
	return ""
}

func (v rexBridgeView) focused() string {
	for _, w := range v.Windows {
		if w.WindowID == v.ActiveWindowID {
			return w.FocusedBlockID
		}
	}
	return ""
}

func (v rexBridgeView) zoomed() string {
	for _, w := range v.Windows {
		if w.WindowID == v.ActiveWindowID {
			return w.TiledZoomedBlockID
		}
	}
	return ""
}

type rexBridgePane struct {
	ID      string `json:"window_id"`
	Focused bool   `json:"focused"`
	Zoomed  bool   `json:"zoomed"`
}

func bridgePanes(t *testing.T, base string) map[string]rexBridgePane {
	t.Helper()
	out, _ := tuiosCLI(t, base, "list-windows", "-s", "rex", "--json")
	var list struct {
		Windows []rexBridgePane `json:"windows"`
	}
	panes := map[string]rexBridgePane{}
	if json.Unmarshal([]byte(out), &list) == nil {
		for _, w := range list.Windows {
			panes[w.ID] = w
		}
	}
	return panes
}

func tuiosFocused(t *testing.T, base string) string {
	for id, p := range bridgePanes(t, base) {
		if p.Focused {
			return id
		}
	}
	return ""
}

// TestRexBridge: with [rex] bridge = true, the tuios daemon keeps the Rex
// blocks that show its panes in step with them. Rex focus moves the tuios
// focus and the other way round, a zoom on either side zooms the other, and
// each block's label is its pane's name with the agent state while it needs
// a person. The bridge comes back after a Rex server restart and after a
// live daemon upgrade.
//
// How it could pass wrongly, written down first:
//   - The labels could come from Rex itself (a terminal title): the panes get
//     names that no title holds, the label must carry the agent state, and the
//     label must go back to Rex's own when the bridge is turned off.
//   - Focus could look mirrored because both sides start on the same pane:
//     each move goes to the pane or block that does not have the focus.
//   - A focus change could bounce between the two sides: after each move both
//     sides must stay on the target for a second.
//   - The bridge could write to any block: the plain Rex shell in the session
//     keeps its label throughout.
//   - A restart could seem to work because the label was written before it:
//     each restart is followed by a new agent state that only a working bridge
//     can carry to the label.
//   - The bridge connection could hold rex.ui questions that no Rex app can
//     show: with the bridge on, a question still fails with no_client at once,
//     as it does with the bridge off.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Rex bridge"). The test
// starts with the bridge off: a Rex focus move and a tuios focus move change
// nothing on the other side, and a needs_input state changes no label. Then
// it turns the bridge on in config.toml. At the end it turns the bridge off
// again, and the labels go back to what Rex had.
func TestRexBridge(t *testing.T) {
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

	var made struct {
		ID      string `json:"session_id"`
		Windows []struct {
			Blocks []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	rex.jsonOf(&made, "new", "work", "--json")
	if len(made.Windows) != 1 || len(made.Windows[0].Blocks) != 1 {
		t.Fatalf("rex new gave %+v", made)
	}
	plain := made.Windows[0].Blocks[0]
	split := func(anchor string) (string, string) {
		t.Helper()
		var res struct {
			Blocks []string `json:"block_ids"`
		}
		rex.jsonOf(&res, "do", "-b", anchor, "tuios_split", "direction=right", "folder="+base)
		if len(res.Blocks) != 1 {
			t.Fatalf("ASSERTION: tuios_split made %d blocks, want 1", len(res.Blocks))
		}
		var pane string
		waitTextOf(t, "the new block's pane", uiTimeout*3, func() string {
			pane = rex.ownedPane(res.Blocks[0])
			return pane
		}, func(s string) bool { return s != "" && backendPanes(t, base)[s] })
		return res.Blocks[0], pane
	}
	blockA, paneA := split(plain)
	blockB, paneB := split(blockA)
	mustCLI(t, base, "set-window", "-s", "rex", "-w", paneA, "--name", "alpha-7q")
	mustCLI(t, base, "set-window", "-s", "rex", "-w", paneB, "--name", "beta-7q")

	var transcript []map[string]any
	record := func(step string) {
		_, raw := rex.bridgeView("work")
		var view any
		_ = json.Unmarshal([]byte(raw[max(strings.Index(raw, "{"), 0):]), &view)
		transcript = append(transcript, map[string]any{"step": step, "rex_view": view, "tuios_panes": bridgePanes(t, base)})
	}
	t.Cleanup(func() {
		b, _ := json.MarshalIndent(transcript, "", "  ")
		saveText(t, "rex-bridge-transcript", string(b))
		saveRexDaemonLog(t, base, "rex-bridge-daemon-log")
	})

	view0, _ := rex.bridgeView("work")
	before := map[string]string{plain: view0.label(plain), blockA: view0.label(blockA), blockB: view0.label(blockB)}
	record("bridge off")

	steady := func(what string, ok func() (bool, string)) {
		t.Helper()
		stayTrue(t, what, time.Second, ok)
	}

	rex.run("focus", "-s", "work", blockA)
	mustCLI(t, base, "focus-window", "-s", "rex", paneB)
	mustCLI(t, base, "set-agent-state", "needs_input", "-s", "rex", "-w", paneA, "-m", "Run make?")
	steady("NEGATIVE CONTROL: no bridge, so Rex keeps its focus and labels", func() (bool, string) {
		v, _ := rex.bridgeView("work")
		if v.focused() != blockA {
			return false, "Rex focus moved to " + v.focused()
		}
		if v.label(blockA) != before[blockA] {
			return false, "block A got the label " + v.label(blockA)
		}
		return true, "unchanged"
	})
	if got := tuiosFocused(t, base); got != paneB {
		t.Fatalf("NEGATIVE CONTROL: with no bridge, the tuios focus is on %q, want %q", got, paneB)
	}
	record("bridge off, after moves")
	var prompts []string
	promptFails := func(step string) {
		t.Helper()
		start := time.Now()
		out, _ := rex.try("--timeout", "20s", "do", "-b", plain, "tuios_switch_session")
		took := time.Since(start)
		prompts = append(prompts, step+": "+took.Round(10*time.Millisecond).String()+"\n"+out)
		if !strings.Contains(out, "(no_client)") || took > 8*time.Second {
			t.Fatalf("ASSERTION: %s: a rex.ui question with no Rex app took %s and gave %q, want (no_client) at once", step, took, out)
		}
	}
	t.Cleanup(func() { saveText(t, "rex-bridge-prompts", strings.Join(prompts, "\n")) })
	promptFails("bridge off")

	bridgeConfig(true)
	wantLabel := func(what, block, want string) {
		t.Helper()
		waitTextOf(t, what, uiTimeout*3, func() string {
			v, _ := rex.bridgeView("work")
			return v.label(block)
		}, func(s string) bool { return s == want })
	}
	wantLabel("block A labelled with its pane and the question", blockA, "alpha-7q: needs you")
	wantLabel("block B labelled with its pane", blockB, "beta-7q")
	record("bridge on, labels")
	rex.saveLabelledFrame("rex-bridge-labels", rex.bridgeLabels("work", blockA, blockB), blockA, blockB)
	promptFails("bridge on")

	mustCLI(t, base, "set-agent-state", "working", "-s", "rex", "-w", paneA)
	wantLabel("block A label without the question once the agent works", blockA, "alpha-7q")

	if f := tuiosFocused(t, base); f != paneB {
		t.Fatalf("the tuios focus is on %q before the focus steps, want pane B", f)
	}
	mustCLI(t, base, "focus-window", "-s", "rex", paneA)
	waitTextOf(t, "the Rex focus on block A after a tuios focus move", uiTimeout*3, func() string {
		v, _ := rex.bridgeView("work")
		return v.focused()
	}, func(s string) bool { return s == blockA })
	rex.run("focus", "-s", "work", blockB)
	waitTextOf(t, "the tuios focus on pane B after a Rex focus move", uiTimeout*3, func() string { return tuiosFocused(t, base) },
		func(s string) bool { return s == paneB })
	steady("both sides on B, with no bounce", func() (bool, string) {
		v, _ := rex.bridgeView("work")
		if f := v.focused(); f != blockB {
			return false, "Rex on " + f
		}
		if f := tuiosFocused(t, base); f != paneB {
			return false, "tuios on " + f
		}
		return true, "B"
	})
	record("focus both ways")

	rex.run("api", "call", "-s", "work", "session.zoom_block", `{"block_id":"`+blockB+`","zoom":true}`)
	waitTextOf(t, "pane B zoomed after a Rex zoom", uiTimeout*3, func() string {
		if bridgePanes(t, base)[paneB].Zoomed {
			return "zoomed"
		}
		return ""
	}, func(s string) bool { return s == "zoomed" })
	mustCLI(t, base, "zoom-window", "-s", "rex", "-w", paneA, "--on")
	waitTextOf(t, "block A zoomed after a tuios zoom", uiTimeout*3, func() string {
		v, _ := rex.bridgeView("work")
		return v.zoomed()
	}, func(s string) bool { return s == blockA })
	mustCLI(t, base, "zoom-window", "-s", "rex", "-w", paneA, "--off")
	waitTextOf(t, "the Rex zoom ended after a tuios zoom off", uiTimeout*3, func() string {
		v, _ := rex.bridgeView("work")
		return "zoom=" + v.zoomed()
	}, func(s string) bool { return s == "zoom=" })
	record("zoom both ways")

	rex.waitSaved()
	rex.stop()
	rex.start()
	waitTextOf(t, "block B back on its pane after the Rex restart", uiTimeout*4, func() string { return rex.ownedPane(blockB) },
		func(s string) bool { return s == paneB })
	mustCLI(t, base, "set-agent-state", "needs_input", "-s", "rex", "-w", paneB, "-m", "Deploy?")
	wantLabel("block B label from the bridge after the Rex restart", blockB, "beta-7q: needs you")
	record("after Rex restart")

	if out, err := handoffCLI(t, base, 90*time.Second, "daemon", "upgrade", "--binary", tuiosBin); err != nil {
		t.Fatalf("daemon upgrade: %v\n%s", err, out)
	}
	mustCLI(t, base, "set-agent-state", "errored", "-s", "rex", "-w", paneA, "-m", "Build failed")
	wantLabel("block A label from the bridge after a daemon upgrade", blockA, "alpha-7q: error")
	rex.run("focus", "-s", "work", blockB)
	waitTextOf(t, "the tuios focus follows Rex after the daemon upgrade", uiTimeout*3, func() string { return tuiosFocused(t, base) },
		func(s string) bool { return s == paneB })
	record("after daemon upgrade")
	rex.saveLabelledFrame("rex-bridge-after-restarts", rex.bridgeLabels("work", blockA, blockB), blockA, blockB)

	if v, _ := rex.bridgeView("work"); v.label(plain) != before[plain] {
		t.Errorf("ASSERTION: the plain Rex block, which shows no tuios pane, got the label %q, want %q", v.label(plain), before[plain])
	}

	bridgeConfig(false)
	wantLabel("block A label back to Rex's own once the bridge is off", blockA, before[blockA])
	wantLabel("block B label back to Rex's own once the bridge is off", blockB, before[blockB])
	mustCLI(t, base, "focus-window", "-s", "rex", paneA)
	steady("NEGATIVE CONTROL: with the bridge off again, Rex keeps its focus", func() (bool, string) {
		v, _ := rex.bridgeView("work")
		if v.focused() != blockB {
			return false, "Rex focus moved to " + v.focused()
		}
		return true, "B"
	})
	record("bridge off again")
}

func saveRexDaemonLog(t *testing.T, base, name string) {
	t.Helper()
	log, err := os.ReadFile(filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "daemon.log"))
	if err != nil {
		return
	}
	var rexLines []string
	for line := range strings.SplitSeq(string(log), "\n") {
		if strings.Contains(line, "[REX]") {
			rexLines = append(rexLines, line)
		}
	}
	saveText(t, name, strings.Join(rexLines, "\n"))
}
