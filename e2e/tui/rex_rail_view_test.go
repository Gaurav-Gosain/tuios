package tuie2e

import (
	"encoding/json"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// TestRexRailView runs tuios rail-view in a narrow block of a real Rex server
// and clicks its agent rows. A click on a pane that a block shows focuses that
// block. A click on a pane that no block shows opens it in a new split beside
// the other blocks, so the rail stays narrow on the left.
func TestRexRailView(t *testing.T) {
	requireReal(t, "it runs tuios rail-view in a block of a real Rex server")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	rex := newRexBackend(t, base, ", backend = true")
	rex.run("new", "work")

	var split struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&split, "do", "-s", "work", "tuios_split", "direction=right", "folder="+base)
	if len(split.Blocks) != 1 {
		t.Fatalf("ASSERTION: tuios_split made %d blocks, want 1", len(split.Blocks))
	}
	antBlock := split.Blocks[0]
	var ant string
	waitTextOf(t, "the pane of the split", uiTimeout*3, func() string {
		ant = rex.ownedPane(antBlock)
		return ant
	}, func(s string) bool { return s != "" })
	if out, err := tuiosCLI(t, base, "new", "side", "--detach"); err != nil {
		t.Fatalf("new side: %v\n%s", err, out)
	}
	for _, p := range []struct{ session, window, name, state string }{
		{"rex", ant, "ant", "working"},
		{"side", "0", "bee", "needs_input"},
	} {
		if out, err := tuiosCLI(t, base, "set-window", "-s", p.session, "-w", p.window, "--name", p.name); err != nil {
			t.Fatalf("set-window %s: %v\n%s", p.name, err, out)
		}
		if out, err := tuiosCLI(t, base, "set-agent-state", p.state, "-s", p.session, "-w", p.window); err != nil {
			t.Fatalf("set-agent-state %s: %v\n%s", p.name, err, out)
		}
	}
	var bee string
	waitTextOf(t, "the pane id of bee", uiTimeout*3, func() string {
		out, _ := tuiosCLI(t, base, "list-windows", "-s", "side", "--json")
		var l struct {
			Windows []struct {
				ID   string `json:"window_id"`
				Name string `json:"custom_name"`
			} `json:"windows"`
		}
		if i := strings.Index(out, "{"); i >= 0 && json.Unmarshal([]byte(out[i:]), &l) == nil {
			for _, p := range l.Windows {
				if p.Name == "bee" {
					bee = p.ID
				}
			}
		}
		return bee
	}, func(s string) bool { return s != "" })

	var rv struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&rv, "do", "-b", antBlock, "tuios_rail_view", "ratio=0.4")
	if len(rv.Blocks) != 1 {
		t.Fatalf("ASSERTION: tuios_rail_view made %d blocks, want 1", len(rv.Blocks))
	}
	rail := rv.Blocks[0]
	if out, err := tuiosCLI(t, base, "send-text", "-s", "side", "-w", bee, "echo bee-$((6*7))\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	var sess struct {
		Results []struct {
			Target struct {
				Session string `json:"session_id"`
			} `json:"target"`
		} `json:"results"`
	}
	rex.jsonOf(&sess, "api", "call", "target.resolve", `{"kinds":["session"],"queries":["`+rail+`"]}`)
	if len(sess.Results) == 0 {
		t.Fatalf("rex could not resolve the session of the rail block")
	}
	sid := sess.Results[0].Target.Session
	railText := waitTextOf(t, "both agents in the rail", uiTimeout*3, func() string {
		out, _ := rex.try("capture", "-b", rail)
		return out
	}, func(s string) bool { return strings.Contains(s, "rex/ant") && strings.Contains(s, "side/bee") })
	saveText(t, "rex-rail-view", railText)
	rex.saveRexFrame("rex-rail-view", rail, antBlock)

	click := func(label string) {
		t.Helper()
		out, _ := rex.try("capture", "-b", rail)
		for y, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
			x := strings.Index(line, label)
			if x < 0 || strings.Contains(line, "sessions") {
				continue
			}
			for _, action := range []string{"press", "release"} {
				rex.run("api", "call", "block.event", `{"session_id":"`+sid+`","block_id":"`+rail+`","event":{"type":"mouse","payload":{"action":"`+action+`","button":"left","x":`+strconv.Itoa(x)+`,"y":`+strconv.Itoa(y)+`}}}`)
			}
			return
		}
		t.Fatalf("no row %q in the rail:\n%s", label, out)
	}
	type blk struct {
		ID    string `json:"block_id"`
		Place string `json:"placement"`
	}
	placed := func() []string {
		var l struct {
			Blocks []blk `json:"blocks"`
		}
		rex.jsonOf(&l, "api", "call", "session.list_blocks", `{"session_id":"`+sid+`"}`)
		var ids []string
		for _, b := range l.Blocks {
			if b.Place == "placed" {
				ids = append(ids, b.ID)
			}
		}
		return ids
	}
	focused := func() string {
		var v struct {
			Windows []struct {
				Focused string `json:"focused_block_id"`
			} `json:"windows"`
		}
		rex.jsonOf(&v, "api", "call", "session.view", `{"session_id":"`+sid+`"}`)
		if len(v.Windows) == 0 {
			return ""
		}
		return v.Windows[0].Focused
	}
	known := map[string]bool{}
	for _, b := range placed() {
		known[b] = true
	}
	before := len(known)
	railCols := func() int {
		var size struct{ Columns int }
		rex.jsonOf(&size, "block", "call", "-b", rail, "size")
		return size.Columns
	}
	narrow := railCols()

	click("side/bee")
	var beeBlock string
	waitTextOf(t, "a click on side/bee shows its pane in a new block", uiTimeout*3, func() string {
		for _, b := range placed() {
			if known[b] {
				continue
			}
			if got, _ := rex.try("capture", "-b", b); strings.Contains(got, "bee-42") {
				beeBlock = b
			}
		}
		out, _ := rex.try("capture", "-b", rail)
		return out
	}, func(s string) bool { return beeBlock != "" })
	if focused() != beeBlock {
		t.Errorf("ASSERTION: the new block of bee does not have the focus")
	}
	if got := len(placed()); got != before+1 {
		t.Errorf("ASSERTION: the click made %d blocks, want 1", got-before)
	}
	if got := railCols(); got != narrow {
		t.Errorf("ASSERTION: the new split took its room from the rail: %d columns, want %d", got, narrow)
	}

	click("rex/ant")
	waitTextOf(t, "a click on rex/ant focuses the block that shows ant", uiTimeout*3, focused, func(s string) bool { return s == antBlock })
	if got := len(placed()); got != before+1 {
		t.Errorf("ASSERTION: the click on a shown pane made a block: %d blocks, want %d", got, before+1)
	}
	rex.saveRexFrame("rex-rail-view-after", rail, antBlock, beeBlock)
}
