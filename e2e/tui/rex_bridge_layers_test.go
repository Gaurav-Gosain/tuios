package tuie2e

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

type rexLayersView struct {
	Windows []struct {
		Layers []struct {
			Kind   string `json:"kind"`
			State  string `json:"state"`
			Blocks []struct {
				BlockID string `json:"block_id"`
			} `json:"blocks"`
		} `json:"layers"`
	} `json:"windows"`
}

func (r *rexBackend) rexBlockMode(session, block string) string {
	out, err := r.try("api", "call", "-s", session, "session.view")
	var v rexLayersView
	if i := strings.Index(out, "{"); err != nil || i < 0 || json.Unmarshal([]byte(out[i:]), &v) != nil {
		return ""
	}
	for _, w := range v.Windows {
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if b.BlockID != block {
					continue
				}
				switch {
				case l.Kind == "tiled":
					return "tiled"
				case l.State == "minimized":
					return "minimized"
				}
				return "floating"
			}
		}
	}
	return ""
}

func (r *rexBackend) rexLayerOf(session, block string) string {
	out := r.run("api", "call", "-s", session, "session.view")
	var v struct {
		Windows []struct {
			Layers []struct {
				LayerID string `json:"layer_id"`
				Blocks  []struct {
					BlockID string `json:"block_id"`
				} `json:"blocks"`
			} `json:"layers"`
		} `json:"windows"`
	}
	_ = json.Unmarshal([]byte(out[max(strings.Index(out, "{"), 0):]), &v)
	for _, w := range v.Windows {
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if b.BlockID == block {
					return l.LayerID
				}
			}
		}
	}
	return ""
}

func (r *rexBackend) rexTiledOrder(session string) []string {
	out := r.run("api", "call", "-s", session, "session.view")
	type node struct {
		BlockID string `json:"block_id"`
		Split   *struct {
			Before *node `json:"before"`
			After  *node `json:"after"`
		} `json:"split"`
	}
	var v struct {
		Windows []struct {
			Layers []struct {
				Kind   string `json:"kind"`
				Layout *node  `json:"layout"`
			} `json:"layers"`
		} `json:"windows"`
	}
	_ = json.Unmarshal([]byte(out[max(strings.Index(out, "{"), 0):]), &v)
	var leaves []string
	var walk func(n *node)
	walk = func(n *node) {
		if n == nil {
			return
		}
		if n.BlockID != "" {
			leaves = append(leaves, n.BlockID)
		}
		if n.Split != nil {
			walk(n.Split.Before)
			walk(n.Split.After)
		}
	}
	if len(v.Windows) > 0 {
		for _, l := range v.Windows[0].Layers {
			if l.Kind == "tiled" {
				walk(l.Layout)
			}
		}
	}
	return leaves
}

type rexLayersPane struct {
	ID        string `json:"window_id"`
	Workspace int    `json:"workspace"`
	Minimized bool   `json:"minimized"`
	Floating  bool   `json:"floating"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	W         int    `json:"width"`
	H         int    `json:"height"`
}

func tuiosPaneMode(t *testing.T, base, pane string) (string, rexLayersPane) {
	t.Helper()
	out, _ := tuiosCLI(t, base, "list-windows", "-s", "rex", "--json")
	var list struct {
		Windows []rexLayersPane `json:"windows"`
	}
	_ = json.Unmarshal([]byte(out), &list)
	for _, w := range list.Windows {
		if w.ID != pane {
			continue
		}
		switch {
		case w.Minimized:
			return "minimized", w
		case w.Floating:
			return "floating", w
		}
		return "tiled", w
	}
	return "", rexLayersPane{}
}

// TestRexBridgeLayers: with [rex] bridge = true, a pane that floats or is
// minimized in tuios has its block in a floating layer, or a minimized one,
// in Rex, and the other way round. A pane put back in the tiling goes back
// beside the block it sat beside.
//
// How it could pass wrongly, written down first:
//   - The Rex state could come from something other than the bridge: the
//     test starts with the bridge off, and a tuios minimize changes nothing
//     in Rex.
//   - A change could bounce: after each move both sides must keep the state
//     for a second.
//   - A float back into the tiling could land anywhere: block A, the middle
//     one, must come back between the plain block and block B. The fallback
//     place, after the last tiled block, is a different place.
//   - The Rex to tuios direction could look mirrored because tuios was
//     already in that state: each Rex move goes to a state tuios is not in.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Rex bridge layers").
func TestRexBridgeLayers(t *testing.T) {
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
	mustCLI(t, base, "set-window", "-s", "rex", "-w", paneB, "--name", "beta-9l")

	var transcript []map[string]any
	record := func(step string) {
		ma, _ := tuiosPaneMode(t, base, paneA)
		mb, _ := tuiosPaneMode(t, base, paneB)
		transcript = append(transcript, map[string]any{"step": step,
			"rex":   map[string]string{"A": rex.rexBlockMode("work", blockA), "B": rex.rexBlockMode("work", blockB), "plain": rex.rexBlockMode("work", plain)},
			"tuios": map[string]string{"A": ma, "B": mb}})
	}
	t.Cleanup(func() {
		b, _ := json.MarshalIndent(transcript, "", "  ")
		saveText(t, "rex-bridge-layers-transcript", string(b))
		saveRexDaemonLog(t, base, "rex-bridge-layers-daemon-log")
	})

	float := func(pane string, on bool) {
		t.Helper()
		_, p := tuiosPaneMode(t, base, pane)
		rect := fmt.Sprintf(`{"window":%q,"x":%d,"y":%d,"width":%d,"height":%d,"floating":%t}`, pane, p.X, p.Y, max(p.W, 20), max(p.H, 8), on)
		mustCLI(t, base, "call", "set-layout-state", fmt.Sprintf(`{"session":"rex","workspace":%d,"windows":[%s]}`, max(p.Workspace, 1), rect))
	}
	wantRex := func(what, block, want string) {
		t.Helper()
		waitTextOf(t, what, uiTimeout*3, func() string { return rex.rexBlockMode("work", block) }, func(s string) bool { return s == want })
	}
	wantTuios := func(what, pane, want string) {
		t.Helper()
		waitTextOf(t, what, uiTimeout*3, func() string { m, _ := tuiosPaneMode(t, base, pane); return m }, func(s string) bool { return s == want })
	}
	steady := func(what, block, pane, want string) {
		t.Helper()
		stayTrue(t, what, time.Second, func() (bool, string) {
			r := rex.rexBlockMode("work", block)
			m, _ := tuiosPaneMode(t, base, pane)
			return r == want && m == want, "rex " + r + ", tuios " + m
		})
	}
	record("bridge off")

	mustCLI(t, base, "set-window", "-s", "rex", "-w", paneB, "--minimize")
	wantTuios("pane B minimized in tuios", paneB, "minimized")
	stayTrue(t, "NEGATIVE CONTROL: no bridge, so block B stays tiled", time.Second, func() (bool, string) {
		m := rex.rexBlockMode("work", blockB)
		return m == "tiled", m
	})
	mustCLI(t, base, "set-window", "-s", "rex", "-w", paneB, "--restore")
	wantTuios("pane B restored in tuios", paneB, "tiled")
	record("bridge off, after a minimize")

	bridgeConfig(true)
	waitTextOf(t, "block B labelled by the bridge", uiTimeout*3, func() string {
		v, _ := rex.bridgeView("work")
		return v.label(blockB)
	}, func(s string) bool { return s == "beta-9l" })

	float(paneA, true)
	wantRex("block A floating after a tuios float", blockA, "floating")
	steady("both sides keep A floating", blockA, paneA, "floating")
	record("tuios float")

	float(paneA, false)
	wantRex("block A tiled after a tuios unfloat", blockA, "tiled")
	steady("both sides keep A tiled", blockA, paneA, "tiled")
	if order := rex.rexTiledOrder("work"); !slices.Equal(order, []string{plain, blockA, blockB}) {
		t.Errorf("ASSERTION: after the unfloat the tiled blocks are %v, want block A back between the plain block and block B: %v", order, []string{plain, blockA, blockB})
	}
	record("tuios unfloat")

	mustCLI(t, base, "set-window", "-s", "rex", "-w", paneB, "--minimize")
	wantRex("block B minimized after a tuios minimize", blockB, "minimized")
	steady("both sides keep B minimized", blockB, paneB, "minimized")
	record("tuios minimize")

	mustCLI(t, base, "set-window", "-s", "rex", "-w", paneB, "--restore")
	wantRex("block B tiled after a tuios restore", blockB, "tiled")
	steady("both sides keep B tiled", blockB, paneB, "tiled")
	record("tuios restore")

	rex.run("api", "call", "-s", "work", "session.float_block", `{"block_id":"`+blockA+`","bounds":[0.2,0.2,0.5,0.5]}`)
	wantTuios("pane A floating after a Rex float", paneA, "floating")
	steady("both sides keep A floating", blockA, paneA, "floating")
	record("Rex float")

	layer := rex.rexLayerOf("work", blockA)
	rex.run("api", "call", "-s", "work", "session.set_layer_state", `{"layer_id":"`+layer+`","state":"minimized"}`)
	wantTuios("pane A minimized after a Rex minimize", paneA, "minimized")
	steady("both sides keep A minimized", blockA, paneA, "minimized")
	record("Rex minimize")

	rex.run("api", "call", "-s", "work", "session.set_layer_state", `{"layer_id":"`+layer+`","state":"normal"}`)
	wantTuios("pane A floating after a Rex restore", paneA, "floating")
	steady("both sides keep A floating after the restore", blockA, paneA, "floating")
	record("Rex restore")

	rex.run("api", "call", "-s", "work", "session.move_block", `{"block_id":"`+blockA+`","anchor_block_id":"`+plain+`","side":"after"}`)
	wantTuios("pane A tiled after a Rex move into the tiling", paneA, "tiled")
	steady("both sides keep A tiled after the Rex move", blockA, paneA, "tiled")
	record("Rex unfloat")

	if m := rex.rexBlockMode("work", plain); m != "tiled" {
		t.Errorf("ASSERTION: the plain Rex block, which shows no tuios pane, is %q, want tiled", m)
	}
}
