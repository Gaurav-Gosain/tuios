package tuie2e

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

type rexTabView struct {
	ActiveWindowID string `json:"active_window_id"`
	Windows        []struct {
		WindowID string `json:"window_id"`
		Label    string `json:"label"`
		Layers   []struct {
			Kind   string        `json:"kind"`
			Layout rexLayoutNode `json:"layout"`
			Blocks []struct {
				ID string `json:"block_id"`
			} `json:"blocks"`
		} `json:"layers"`
	} `json:"windows"`
}

type rexLayoutNode struct {
	Rect    [4]float64 `json:"rect"`
	BlockID string     `json:"block_id"`
	Split   *struct {
		Before *rexLayoutNode `json:"before"`
		After  *rexLayoutNode `json:"after"`
	} `json:"split"`
}

func (n *rexLayoutNode) rects(out map[string][4]float64) {
	if n == nil {
		return
	}
	if n.BlockID != "" {
		out[n.BlockID] = n.Rect
	}
	if n.Split != nil {
		n.Split.Before.rects(out)
		n.Split.After.rects(out)
	}
}

func (r *rexBackend) tabView(session string) rexTabView {
	var v rexTabView
	out, err := r.try("api", "call", "-s", session, "session.view")
	if i := strings.Index(out, "{"); err == nil && i >= 0 {
		_ = json.Unmarshal([]byte(out[i:]), &v)
	}
	return v
}

func (v rexTabView) windowOf(block string) (id, label string) {
	for _, w := range v.Windows {
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if b.ID == block {
					return w.WindowID, w.Label
				}
			}
		}
	}
	return "", ""
}

func (v rexTabView) rects() map[string][4]float64 {
	out := map[string][4]float64{}
	for _, w := range v.Windows {
		for _, l := range w.Layers {
			if l.Kind == "tiled" {
				l.Layout.rects(out)
			}
		}
	}
	return out
}

type tabPane struct {
	ID        string   `json:"window_id"`
	Workspace int      `json:"workspace"`
	X         int      `json:"x"`
	Y         int      `json:"y"`
	Width     int      `json:"width"`
	Height    int      `json:"height"`
	Blocks    []string `json:"rex_blocks"`
}

func tabPanes(t *testing.T, base string) map[string]tabPane {
	t.Helper()
	out, _ := tuiosCLI(t, base, "list-windows", "-s", "rex", "--json")
	var list struct {
		Windows []tabPane `json:"windows"`
	}
	got := map[string]tabPane{}
	if i := strings.Index(out, "{"); i >= 0 && json.Unmarshal([]byte(out[i:]), &list) == nil {
		for _, w := range list.Windows {
			got[w.ID] = w
		}
	}
	return got
}

func workspaceName(t *testing.T, base string, ws int) string {
	t.Helper()
	out, _ := tuiosCLI(t, base, "list-workspaces", "-s", "rex", "--json")
	var list struct {
		Workspaces []struct {
			Number int    `json:"workspace"`
			Name   string `json:"name"`
		} `json:"workspaces"`
	}
	if i := strings.Index(out, "{"); i >= 0 && json.Unmarshal([]byte(out[i:]), &list) == nil {
		for _, w := range list.Workspaces {
			if w.Number == ws {
				return w.Name
			}
		}
	}
	return ""
}

// TestRexBridgeTabs: with [rex] bridge = true, a Rex tab whose tuios blocks
// all show panes of one tuios workspace follows that workspace. Its label is
// the workspace name, a Rex rename names the workspace, a tuios workspace
// switch shows the tab, and a swap of two panes on either side swaps them on
// the other.
//
// How it could pass wrongly, written down first:
//   - The tab label could be the label tuios_sync gave the tab: the workspace
//     gets its name only after the sync.
//   - A Rex rename could reach tuios through the tab label the bridge wrote:
//     the Rex name is one that tuios never had.
//   - The workspace switch could look mirrored because Rex already shows the
//     tab: the test shows the other tab in Rex first.
//   - A swap could bounce back: after each swap, both sides must keep the new
//     order for a second.
//   - The bridge could label a tab with no tuios block: the first Rex tab, a
//     plain shell, keeps its label.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Rex bridge tabs").
func TestRexBridgeTabs(t *testing.T) {
	requireReal(t, "it runs tuios pane-view in the blocks of a real Rex server")
	base := t.TempDir()
	sock := xdgDir(base, "XDG_RUNTIME_DIR") + "/rex/server.sock"
	writeConfig(t, base, "[rex]\nbridge = true\nserver = \"unix://"+sock+"\"\n")
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	rex := newRexBackend(t, base, ", backend = true")
	mustCLI(t, base, "new", "rex", "--detach")
	p1 := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", "rex", "one", "--print-id", "--no-focus"))
	p3 := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", "rex", "three", "--workspace", "2", "--print-id", "--no-focus"))
	for id := range tabPanes(t, base) {
		if id != p1 && id != p3 {
			mustCLI(t, base, "close-window", "-s", "rex", id)
		}
	}
	var split struct {
		ID string `json:"window_id"`
	}
	if out := mustCLI(t, base, "split-window", "right", "-s", "rex", "-w", p1, "--name", "two", "--no-focus", "--json"); json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &split) != nil || split.ID == "" {
		t.Fatalf("split-window gave no pane id: %s", out)
	}
	p2 := split.ID

	var made struct {
		Windows []struct {
			ID string `json:"window_id"`
		} `json:"initial_windows"`
	}
	rex.jsonOf(&made, "new", "work", "--json")
	plainTab := made.Windows[0].ID
	rex.run("do", "-s", "work", "tuios_sync")
	var b1, b2, b3 string
	waitTextOf(t, "one Rex block for each pane", uiTimeout*4, func() string {
		ps := tabPanes(t, base)
		if len(ps[p1].Blocks) != 1 || len(ps[p2].Blocks) != 1 || len(ps[p3].Blocks) != 1 {
			return ""
		}
		b1, b2, b3 = ps[p1].Blocks[0], ps[p2].Blocks[0], ps[p3].Blocks[0]
		return "shown"
	}, func(s string) bool { return s == "shown" })
	v := rex.tabView("work")
	tab1, _ := v.windowOf(b1)
	tab2, _ := v.windowOf(b3)
	if other, _ := v.windowOf(b2); other != tab1 || tab1 == tab2 || tab1 == "" {
		t.Fatalf("tuios_sync gave tabs %q %q %q, want panes one and two in one tab and three in another", tab1, other, tab2)
	}
	plainLabel := ""
	for _, w := range v.Windows {
		if w.WindowID == plainTab {
			plainLabel = w.Label
		}
	}

	var transcript []map[string]any
	record := func(step string) {
		transcript = append(transcript, map[string]any{"step": step, "rex_view": rex.tabView("work"), "tuios_panes": tabPanes(t, base)})
	}
	t.Cleanup(func() {
		b, _ := json.MarshalIndent(transcript, "", "  ")
		saveText(t, "rex-bridge-tabs-transcript", string(b))
		saveRexDaemonLog(t, base, "rex-bridge-tabs-daemon-log")
	})
	record("synced")

	tabLabel := func(id string) string {
		for _, w := range rex.tabView("work").Windows {
			if w.WindowID == id {
				return w.Label
			}
		}
		return ""
	}
	mustCLI(t, base, "set-workspace-name", "-s", "rex", "2", "deploy-7q")
	waitTextOf(t, "the Rex tab of workspace 2 named after it", uiTimeout*3, func() string { return tabLabel(tab2) },
		func(s string) bool { return s == "deploy-7q" })

	rex.run("api", "call", "-s", "work", "session.set_window_label", `{"window_id":"`+tab1+`","label":"edit-7q"}`)
	waitTextOf(t, "tuios workspace 1 named after a Rex tab rename", uiTimeout*3, func() string { return workspaceName(t, base, 1) },
		func(s string) bool { return s == "edit-7q" })
	record("names")

	rex.run("focus", "-s", "work", plainTab)
	mustCLI(t, base, "select-workspace", "-s", "rex", "2")
	waitTextOf(t, "Rex shows the tab of workspace 2 after a tuios switch", uiTimeout*3, func() string { return rex.tabView("work").ActiveWindowID },
		func(s string) bool { return s == tab2 })
	record("workspace switch")

	before := tabPanes(t, base)
	if before[p1].X == before[p2].X && before[p1].Y == before[p2].Y {
		t.Fatalf("panes one and two sit at the same place, so a swap cannot be seen: %+v %+v", before[p1], before[p2])
	}
	rex.run("api", "call", "-s", "work", "session.swap_blocks", `{"block_id":"`+b1+`","other_block_id":"`+b2+`"}`)
	swapped := func(ps map[string]tabPane) bool {
		return ps[p1].X == before[p2].X && ps[p1].Y == before[p2].Y && ps[p2].X == before[p1].X && ps[p2].Y == before[p1].Y
	}
	waitTextOf(t, "tuios panes one and two swapped after a Rex swap", uiTimeout*3, func() string {
		ps := tabPanes(t, base)
		if swapped(ps) {
			return "swapped"
		}
		return fmt.Sprintf("one at %d,%d, two at %d,%d, Rex %v", ps[p1].X, ps[p1].Y, ps[p2].X, ps[p2].Y, rex.tabView("work").rects())
	}, func(s string) bool { return s == "swapped" })
	rexBefore := rex.tabView("work").rects()
	stayTrue(t, "the Rex swap does not bounce back", time.Second, func() (bool, string) {
		if !swapped(tabPanes(t, base)) {
			return false, "tuios swapped back"
		}
		r := rex.tabView("work").rects()
		if r[b1] != rexBefore[b1] {
			return false, "Rex moved block one again"
		}
		return true, "swapped"
	})
	record("Rex swap")
	rex.saveLabelledFrame("rex-bridge-tabs-swapped", map[string]string{b1: tabLabel(tab1) + ": one", b2: tabLabel(tab1) + ": two"}, b2, b1)

	mustCLI(t, base, "swap-window", "-s", "rex", "-w", p1, p2)
	waitTextOf(t, "Rex blocks one and two swapped after a tuios swap", uiTimeout*3, func() string {
		r := rex.tabView("work").rects()
		if r[b1] == rexBefore[b2] && r[b2] == rexBefore[b1] {
			return "swapped"
		}
		return ""
	}, func(s string) bool { return s == "swapped" })
	stayTrue(t, "the tuios swap does not bounce back", time.Second, func() (bool, string) {
		if swapped(tabPanes(t, base)) {
			return false, "tuios swapped back to the Rex order"
		}
		return true, "kept"
	})
	record("tuios swap")

	if got := tabLabel(plainTab); got != plainLabel {
		t.Errorf("ASSERTION: the plain Rex tab got the label %q, want %q", got, plainLabel)
	}
	if got := tabLabel(tab1); got != "edit-7q" {
		t.Errorf("ASSERTION: the renamed tab has the label %q, want edit-7q", got)
	}
}
