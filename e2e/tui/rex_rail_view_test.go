package tuie2e

import (
	"encoding/json"
	"math"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

type rexNode struct {
	Block string `json:"block_id"`
	Split *struct {
		Direction string   `json:"direction"`
		Ratio     float64  `json:"ratio"`
		Before    *rexNode `json:"before"`
		After     *rexNode `json:"after"`
	} `json:"split"`
}

func (n *rexNode) blocks() int {
	if n == nil {
		return 0
	}
	if n.Split == nil {
		return 1
	}
	return n.Split.Before.blocks() + n.Split.After.blocks()
}

func (n *rexNode) first() string {
	for n != nil && n.Split != nil {
		n = n.Split.Before
	}
	if n == nil {
		return ""
	}
	return n.Block
}

func (r *rexBackend) tiled(sid string) *rexNode {
	var v struct {
		Windows []struct {
			Layers []struct {
				Kind   string   `json:"kind"`
				Layout *rexNode `json:"layout"`
			} `json:"layers"`
		} `json:"windows"`
	}
	out, err := r.try("api", "call", "session.view", `{"session_id":"`+sid+`"}`)
	if err != nil || json.Unmarshal([]byte(out), &v) != nil || len(v.Windows) == 0 {
		return nil
	}
	for _, l := range v.Windows[0].Layers {
		if l.Kind == "tiled" {
			return l.Layout
		}
	}
	return nil
}

func (r *rexBackend) autobalance(sid string) *atomic.Int32 {
	var n atomic.Int32
	done, stopped := make(chan struct{}), make(chan struct{})
	last := r.tiled(sid).blocks()
	if last == 0 {
		r.t.Fatalf("session.view shows no blocks in %s", sid)
	}
	go func() {
		defer close(stopped)
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			root := r.tiled(sid)
			count := root.blocks()
			if count > last {
				var even func(*rexNode)
				even = func(node *rexNode) {
					if node == nil || node.Split == nil {
						return
					}
					s := node.Split
					want := float64(s.Before.blocks()) / float64(node.blocks())
					if math.Abs(s.Ratio-want) > 0.001 {
						_, _ = r.try("api", "call", "session.resize_pane", `{"session_id":"`+sid+`","direction":"`+s.Direction+`","before_block_id":"`+s.Before.first()+`","after_block_id":"`+s.After.first()+`","ratio":`+strconv.FormatFloat(want, 'f', -1, 64)+`}`)
					}
					even(s.Before)
					even(s.After)
				}
				even(root)
				n.Add(1)
			}
			if count > 0 {
				last = count
			}
		}
	}()
	r.t.Cleanup(func() { close(done); <-stopped })
	return &n
}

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

	var sess struct {
		Results []struct {
			Target struct {
				Session string `json:"session_id"`
			} `json:"target"`
		} `json:"results"`
	}
	rex.jsonOf(&sess, "api", "call", "target.resolve", `{"kinds":["session"],"queries":["`+antBlock+`"]}`)
	if len(sess.Results) == 0 {
		t.Fatalf("rex could not resolve the session of the split")
	}
	sid := sess.Results[0].Target.Session
	balanced := rex.autobalance(sid)
	railRatio := func() float64 {
		if root := rex.tiled(sid); root != nil && root.Split != nil {
			return root.Split.Ratio
		}
		return 0
	}
	holds := func(what string) {
		t.Helper()
		waitTextOf(t, "the rail back at 0.4 of the width, "+what, uiTimeout*3, func() string {
			return strconv.FormatFloat(railRatio(), 'f', 3, 64)
		}, func(s string) bool { return s == "0.400" })
		stayTrue(t, what, time.Second, func() (bool, string) {
			got := railRatio()
			return math.Abs(got-0.4) < 0.001, "the rail has " + strconv.FormatFloat(got, 'f', 3, 64) + " of the width, want 0.4, " + what
		})
	}

	var rv struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&rv, "do", "-b", antBlock, "tuios_rail_view", "ratio=0.4")
	if len(rv.Blocks) != 1 {
		t.Fatalf("ASSERTION: tuios_rail_view made %d blocks, want 1", len(rv.Blocks))
	}
	rail := rv.Blocks[0]
	holds("after tuios_rail_view")
	if out, err := tuiosCLI(t, base, "send-text", "-s", "side", "-w", bee, "echo bee-$((6*7))\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	hasRow := func(s, name string) bool {
		for _, line := range strings.Split(s, "\n") {
			if slices.Contains(strings.Fields(line), name) {
				return true
			}
		}
		return false
	}
	railCapture := func() string {
		out, _ := rex.try("capture", "-b", rail)
		return out
	}
	railText := waitTextOf(t, "both agents in the rail", uiTimeout*3, railCapture, func(s string) bool { return hasRow(s, "ant") && hasRow(s, "side/bee") })
	saveText(t, "rex-rail-view", railText)
	rex.saveRexFrame("rex-rail-view", rail, antBlock)

	at := func(label string) (int, int, bool) {
		for y, line := range strings.Split(strings.TrimRight(railCapture(), "\n"), "\n") {
			if strings.Contains(line, "sessions") {
				continue
			}
			for x := 0; x+len(label) <= len(line); x++ {
				if line[x:x+len(label)] != label || (x > 0 && line[x-1] != ' ') || (x+len(label) < len(line) && line[x+len(label)] != ' ') {
					continue
				}
				return utf8.RuneCountInString(line[:x]), y, true
			}
		}
		return 0, 0, false
	}
	clickAt := func(x, y int) {
		t.Helper()
		for _, action := range []string{"press", "release"} {
			rex.run("api", "call", "block.event", `{"session_id":"`+sid+`","block_id":"`+rail+`","event":{"type":"mouse","payload":{"action":"`+action+`","button":"left","x":`+strconv.Itoa(x)+`,"y":`+strconv.Itoa(y)+`}}}`)
		}
	}
	click := func(label string) {
		t.Helper()
		x, y, ok := at(label)
		if !ok {
			t.Fatalf("no row %q in the rail:\n%s", label, railCapture())
		}
		clickAt(x, y)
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
		return railCapture()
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
	holds("after the click on side/bee")
	if n := balanced.Load(); n < 2 {
		t.Errorf("the stand-in for Rex for Mac evened out the panes %d times, want 2: the rail was never pushed", n)
	}

	click("ant")
	waitTextOf(t, "a click on ant focuses the block that shows ant", uiTimeout*3, focused, func(s string) bool { return s == antBlock })
	if got := len(placed()); got != before+1 {
		t.Errorf("ASSERTION: the click on a shown pane made a block: %d blocks, want %d", got, before+1)
	}

	click("side/bee")
	waitTextOf(t, "a second click on side/bee focuses the block the first click opened", uiTimeout*3, focused, func(s string) bool { return s == beeBlock })
	stayTrue(t, "no second block for side/bee", time.Second, func() (bool, string) {
		got := len(placed())
		return got == before+1, "the second click on side/bee made another block: " + strconv.Itoa(got-before) + " new blocks, want 1"
	})
	rex.saveRexFrame("rex-rail-view-after", rail, antBlock, beeBlock)

	terminals := func(s string) []string {
		lines := strings.Split(s, "\n")
		var rows []string
		for i, line := range lines {
			if !strings.HasPrefix(strings.TrimSpace(line), "terminals") {
				continue
			}
			for _, l := range lines[i+1:] {
				f := strings.Fields(l)
				if len(f) == 0 || f[0] == "───" || f[0] == "agents" {
					break
				}
				rows = append(rows, f[len(f)-1])
			}
		}
		return rows
	}
	if got := terminals(railCapture()); !slices.Contains(got, "ant") || slices.Contains(got, "bee") {
		t.Errorf("ASSERTION: at the start the rail lists the panes of the session rex, got %v", got)
	}
	click("side")
	waitTextOf(t, "a click on the session side lists its panes", uiTimeout*3, railCapture, func(s string) bool {
		got := terminals(s)
		return slices.Contains(got, "bee") && !slices.Contains(got, "ant")
	})
	rex.saveRexFrame("rex-rail-view-session", rail)

	if _, _, ok := at("all"); !ok {
		t.Fatalf("no filter chip in the agents header:\n%s", railCapture())
	}
	click("all")
	waitTextOf(t, "a click on the filter keeps the agents of the selected session", uiTimeout*3, railCapture, func(s string) bool {
		return hasRow(s, "here") && hasRow(s, "bee") && !hasRow(s, "rex/ant")
	})
	click("here")
	waitTextOf(t, "a second click on the filter shows every agent", uiTimeout*3, railCapture, func(s string) bool { return hasRow(s, "all") && hasRow(s, "rex/ant") })

	for range 30 {
		if out, err := tuiosCLI(t, base, "new-window", "-s", "side"); err != nil {
			t.Fatalf("new-window: %v\n%s", err, out)
		}
	}
	first := func(s string) string {
		if rows := terminals(s); len(rows) > 0 {
			return rows[0]
		}
		return ""
	}
	top := waitTextOf(t, "the 31 panes of side in the rail", uiTimeout*3, railCapture, func(s string) bool { return len(terminals(s)) > 3 && first(s) != "" })
	_, ty, _ := at("terminals")
	rex.run("send", "-b", rail, "\x1b[<65;3;"+strconv.Itoa(ty+3)+"M\x1b[<65;3;"+strconv.Itoa(ty+3)+"M")
	waitTextOf(t, "the wheel scrolls the panes of the rail", uiTimeout*3, railCapture, func(s string) bool { return first(s) != "" && first(s) != first(top) })

	known = map[string]bool{}
	for _, b := range placed() {
		known[b] = true
	}
	panesBefore := strings.Count(func() string { out, _ := tuiosCLI(t, base, "list-windows", "-s", "side", "--json"); return out }(), `"window_id"`)
	line := strings.Split(railCapture(), "\n")[ty]
	clickAt(utf8.RuneCountInString(strings.TrimRight(line, " "))-1, ty)
	waitTextOf(t, "the + of the terminals section opens a pane of side in a new block", uiTimeout*3, func() string {
		out, _ := tuiosCLI(t, base, "list-windows", "-s", "side", "--json")
		n := 0
		for _, b := range placed() {
			if !known[b] {
				n++
			}
		}
		return strconv.Itoa(strings.Count(out, `"window_id"`)-panesBefore) + " " + strconv.Itoa(n)
	}, func(s string) bool { return s == "1 1" })
}
