package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHeadlessLayoutActions: with no TUI client on a session, run-command runs
// the layout keymap actions that were TUI only: resize_width_N and
// resize_height_N (a share of the layout in percent), the left and top edge
// steps (resize_master_grow_left and the rest), set_tiling_scheme_SCHEME and
// cycle_tiling_scheme, and layout_bsp, layout_master_stack, layout_scrolling
// and layout_off. The layout is a | (b over c), split by split-window with no
// client, so the daemon lays it out. Each step reads the state back with
// list-windows, layout-tree or get-session-info. The transcript goes to
// headless-layout.txt.
//
// How this could pass wrongly, written down first:
//   - A percent resize could land near the share by chance. Each one asks for
//     a share far from the pane's width before it, and checks the width
//     against the share of the whole row, both ways (30 and then 70).
//   - An edge step could move the far border and still change the size. The
//     checks name the edge that moved and the one that stayed.
//   - An edge step at the layout's edge must change nothing (the near border
//     of a is the screen), where a border nudge would move the other border.
//   - A scheme step could leave the tree as it was when the scheme already
//     matched. Each step names a scheme the tree did not have before.
//   - A layout step could answer success and leave the mode. Each one reads
//     the mode back, and after layout_off the size and scheme actions must
//     refuse, since no pane is tiled.
func TestHeadlessLayoutActions(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	const sess = "headless-layout"
	if out, err := tuiosCLI(t, base, "new", sess, "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}
	var log strings.Builder
	defer func() {
		if err := os.WriteFile(filepath.Join(artifactDir(t), "headless-layout.txt"), []byte(log.String()), 0o600); err != nil {
			t.Logf("write the transcript: %v", err)
		}
	}()
	type win struct {
		ID   string `json:"window_id"`
		X, Y int
		W    int `json:"width"`
		H    int `json:"height"`
	}
	type list struct {
		Focused string `json:"focused_window_id"`
		Windows []win  `json:"windows"`
	}
	read := func() list {
		t.Helper()
		out, err := tuiosCLI(t, base, "list-windows", "-s", sess, "--json")
		if err != nil {
			t.Fatalf("list-windows: %v\n%s", err, out)
		}
		var l list
		if err := json.Unmarshal([]byte(out), &l); err != nil {
			t.Fatalf("read list-windows: %v\n%s", err, out)
		}
		return l
	}
	a := read().Windows[0].ID
	b := splitSide(t, base, sess, a, "right", &log)
	c := splitSide(t, base, sess, b, "down", &log)
	label := map[string]string{a: "a", b: "b", c: "c"}
	rect := func(l list, id string) win {
		for _, w := range l.Windows {
			if w.ID == id {
				return w
			}
		}
		return win{}
	}
	show := func(l list) string {
		var parts []string
		for _, id := range []string{a, b, c} {
			r := rect(l, id)
			parts = append(parts, fmt.Sprintf("%s %d,%d %dx%d", label[id], r.X, r.Y, r.W, r.H))
		}
		return "focused " + label[l.Focused] + "; " + strings.Join(parts, "; ")
	}
	note := func(line string) {
		fmt.Fprintln(&log, line)
		t.Log(line)
	}
	run := func(action string, args ...string) error {
		t.Helper()
		out, err := tuiosCLI(t, base, append([]string{"run-command", "-s", sess, action}, args...)...)
		note(fmt.Sprintf("run-command %s %s: err %v %s", action, strings.Join(args, " "), err, strings.TrimSpace(out)))
		if strings.Contains(out, "requires an attached client") || strings.Contains(out, "needs an attached client") {
			t.Fatalf("%s still needs a client:\n%s", action, out)
		}
		return err
	}
	must := func(action string, args ...string) {
		t.Helper()
		if err := run(action, args...); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	step := func(what string, ok func(list) bool) list {
		t.Helper()
		l := read()
		note(fmt.Sprintf("  %s: %s", what, show(l)))
		if !ok(l) {
			t.Fatalf("%s: %s", what, show(l))
		}
		return l
	}
	near := func(got, want, slack int) bool { return got >= want-slack && got <= want+slack }
	type treeInfo struct {
		Mode   string `json:"mode"`
		Tiling bool   `json:"tiling"`
		Tree   struct {
			Scheme int `json:"auto_scheme"`
		} `json:"tree"`
	}
	tree := func(what string) treeInfo {
		t.Helper()
		out, err := tuiosCLI(t, base, "call", "layout-tree", `{"session":"`+sess+`"}`)
		if err != nil {
			t.Fatalf("layout-tree: %v\n%s", err, out)
		}
		var ti treeInfo
		if err := json.Unmarshal([]byte(out), &ti); err != nil {
			t.Fatalf("read layout-tree: %v\n%s", err, out)
		}
		note(fmt.Sprintf("  %s: mode %q, tiling %v, scheme %d", what, ti.Mode, ti.Tiling, ti.Tree.Scheme))
		return ti
	}

	start := step("a | (b over c)", func(l list) bool {
		ra, rb, rc := rect(l, a), rect(l, b), rect(l, c)
		return rb.X > ra.X && rc.X == rb.X && rc.Y > rb.Y
	})
	row := rect(start, b).X + rect(start, b).W - rect(start, a).X
	col := rect(start, c).Y + rect(start, c).H - rect(start, b).Y

	must("FocusWindow", a)
	must("resize_width_30")
	step("resize_width_30 makes a 30% of the row", func(l list) bool {
		r := rect(l, a)
		return r.X == rect(start, a).X && near(r.W, row*30/100, 2)
	})
	out, err := tuiosCLI(t, base, "call", "run-command", `{"session":"`+sess+`","command":"resize_width_70"}`)
	note(fmt.Sprintf("call run-command resize_width_70: err %v %s", err, strings.TrimSpace(out)))
	if err != nil {
		t.Fatalf("call run-command resize_width_70: %v\n%s", err, out)
	}
	l := step("resize_width_70 through the JSON verb makes a 70% of the row", func(l list) bool {
		return near(rect(l, a).W, row*70/100, 2)
	})
	aH := rect(l, a).H
	must("resize_height_30")
	step("resize_height_30 on a full-height pane changes nothing", func(l list) bool { return rect(l, a).H == aH })
	must("FocusWindow", c)
	must("resize_height_30")
	l = step("resize_height_30 makes c 30% of the column", func(l list) bool {
		r := rect(l, c)
		return r.Y+r.H == rect(start, c).Y+rect(start, c).H && near(r.H, col*30/100, 2)
	})

	rc := rect(l, c)
	must("resize_height_grow_top")
	l = step("resize_height_grow_top moves c's top edge up by 2 and keeps its bottom", func(l list) bool {
		r := rect(l, c)
		return r.Y+r.H == rc.Y+rc.H && near(r.Y, rc.Y-2, 1) && r.H > rc.H
	})
	rc = rect(l, c)
	must("resize_height_shrink_top")
	step("resize_height_shrink_top moves c's top edge down by 2", func(l list) bool {
		r := rect(l, c)
		return r.Y+r.H == rc.Y+rc.H && near(r.Y, rc.Y+2, 1) && r.H < rc.H
	})
	must("FocusWindow", b)
	l = read()
	rb := rect(l, b)
	must("resize_master_grow_left")
	l = step("resize_master_grow_left moves b's left edge left by 4 and keeps its right", func(l list) bool {
		r := rect(l, b)
		return r.X+r.W == rb.X+rb.W && near(r.X, rb.X-4, 1)
	})
	rb = rect(l, b)
	must("resize_master_shrink_left")
	step("resize_master_shrink_left moves b's left edge right by 4", func(l list) bool {
		r := rect(l, b)
		return r.X+r.W == rb.X+rb.W && near(r.X, rb.X+4, 1)
	})
	must("FocusWindow", a)
	before := read()
	must("resize_master_grow_left")
	step("resize_master_grow_left on a, at the left edge, changes nothing", func(l list) bool {
		return rect(l, a) == rect(before, a) && rect(l, b) == rect(before, b)
	})

	must("set_tiling_scheme_alternate")
	if ti := tree("set_tiling_scheme_alternate"); ti.Tree.Scheme != 1 {
		t.Fatalf("set_tiling_scheme_alternate: the tree's scheme is %d, want 1 (alternate)", ti.Tree.Scheme)
	}
	must("cycle_tiling_scheme")
	if ti := tree("cycle_tiling_scheme"); ti.Tree.Scheme != 3 {
		t.Fatalf("cycle_tiling_scheme after alternate: the tree's scheme is %d, want 3 (smart split)", ti.Tree.Scheme)
	}
	must("set_tiling_scheme_longest_side")
	if ti := tree("set_tiling_scheme_longest_side"); ti.Tree.Scheme != 0 {
		t.Fatalf("set_tiling_scheme_longest_side: the tree's scheme is %d, want 0", ti.Tree.Scheme)
	}
	if run("set_tiling_scheme_zigzag") == nil {
		t.Fatalf("set_tiling_scheme_zigzag, no such scheme, succeeded")
	}

	for _, c := range []struct{ action, mode string }{
		{"layout_master_stack", "master-stack"},
		{"layout_scrolling", "scrolling"},
		{"layout_bsp", "bsp"},
	} {
		must(c.action)
		if ti := tree(c.action); ti.Mode != c.mode || !ti.Tiling {
			t.Fatalf("%s: mode %q tiling %v, want %q and tiling", c.action, ti.Mode, ti.Tiling, c.mode)
		}
	}
	must("layout_off")
	if ti := tree("layout_off"); ti.Tiling {
		t.Fatalf("layout_off: tiling is still on")
	}
	if run("resize_width_30") == nil {
		t.Fatalf("resize_width_30 with tiling off succeeded")
	}
	if run("set_tiling_scheme_spiral") == nil {
		t.Fatalf("set_tiling_scheme_spiral with tiling off succeeded")
	}
}
