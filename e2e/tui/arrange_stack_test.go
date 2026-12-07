package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestArrangeStacksPanes: the arrange verb stacks panes with no TUI
// attached, as the TUI's stack does (internal/app/stack.go), so guios can
// offer stacks. Three panes split in a row: b joins the stack of a, c joins
// it too, c opens, c leaves the stack and b opens in its place, and a
// leaves, which ends the stack. Each step is read back from list-windows
// (stack, stack_index, minimized) and from layout-tree (the leaves). The
// transcript goes to arrange-stack.txt.
//
// How this could pass wrongly, written down first:
//   - An op could answer success and change nothing. Each step checks a
//     field the step before it did not have.
//   - A pane could be hidden and still hold a tile, or be shown with none.
//     Each step checks that the leaves are the shown panes, no more.
func TestArrangeStacksPanes(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	const sess = "stacks"
	if out, err := tuiosCLI(t, base, "new", sess, "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}
	var log strings.Builder
	defer func() {
		_ = os.WriteFile(filepath.Join(artifactDir(t), "arrange-stack.txt"), []byte(log.String()), 0o644)
	}()
	type win struct {
		ID         string `json:"window_id"`
		Minimized  bool   `json:"minimized"`
		Focused    bool   `json:"focused"`
		Stack      string `json:"stack"`
		StackIndex int    `json:"stack_index"`
	}
	windows := func() map[string]win {
		t.Helper()
		out, err := tuiosCLI(t, base, "list-windows", "-s", sess, "--json")
		if err != nil {
			t.Fatalf("list-windows: %v\n%s", err, out)
		}
		var l struct {
			Windows []win `json:"windows"`
		}
		_ = json.Unmarshal([]byte(out), &l)
		m := map[string]win{}
		for _, w := range l.Windows {
			m[w.ID] = w
		}
		fmt.Fprintf(&log, "  windows: %+v\n", l.Windows)
		return m
	}
	arrange := func(params map[string]any) error {
		params["session"] = sess
		b, _ := json.Marshal(params)
		out, err := tuiosCLI(t, base, "call", "arrange", string(b))
		fmt.Fprintf(&log, "arrange %s: err %v %s\n", b, err, strings.TrimSpace(out))
		return err
	}
	leaves := func() []string {
		t.Helper()
		out, err := tuiosCLI(t, base, "call", "layout-tree", `{"session":"`+sess+`"}`)
		if err != nil {
			t.Fatalf("layout-tree: %v\n%s", err, out)
		}
		var lt struct {
			Leaves map[string]string `json:"leaves"`
			Tree   *struct {
				Root json.RawMessage `json:"root"`
			} `json:"tree"`
		}
		_ = json.Unmarshal([]byte(out), &lt)
		var ids []string
		if lt.Tree != nil {
			for n, id := range lt.Leaves {
				if strings.Contains(string(lt.Tree.Root), `"window_id":`+n+`,`) || strings.Contains(string(lt.Tree.Root), `"window_id":`+n+`}`) {
					ids = append(ids, id)
				}
			}
		}
		slices.Sort(ids)
		fmt.Fprintf(&log, "  leaves in the tree: %v\n", ids)
		return ids
	}
	want := func(step string, got []string, shown ...string) {
		t.Helper()
		slices.Sort(shown)
		if !slices.Equal(got, shown) {
			t.Fatalf("%s: the tree holds %v, want the shown panes %v", step, got, shown)
		}
	}
	member := func(step string, w win, key string, index int, hidden bool) {
		t.Helper()
		if w.Stack != key || w.StackIndex != index || w.Minimized != hidden {
			t.Fatalf("%s: pane %s has stack %q index %d minimized %v, want %q %d %v", step, w.ID, w.Stack, w.StackIndex, w.Minimized, key, index, hidden)
		}
	}

	var a string
	for id := range windows() {
		a = id
	}
	if err := arrange(map[string]any{"op": "mode", "mode": "bsp"}); err != nil {
		t.Fatalf("arrange mode bsp: %v", err)
	}
	b := splitSide(t, base, sess, a, "right", &log)
	c := splitSide(t, base, sess, b, "right", &log)
	want("three panes", leaves(), a, b, c)

	if err := arrange(map[string]any{"op": "stack", "pane": b, "target": a}); err != nil {
		t.Fatalf("stack b onto a: %v", err)
	}
	w := windows()
	member("b joins a", w[a], a, 0, false)
	member("b joins a", w[b], a, 1, true)
	want("b joins a", leaves(), a, c)

	if err := arrange(map[string]any{"op": "stack", "pane": c, "target": b}); err != nil {
		t.Fatalf("stack c onto b: %v", err)
	}
	member("c joins the stack through b", windows()[c], a, 2, true)
	want("c joins", leaves(), a)

	if err := arrange(map[string]any{"op": "stack.open", "pane": c}); err != nil {
		t.Fatalf("stack.open c: %v", err)
	}
	w = windows()
	member("c opens", w[c], a, 2, false)
	member("c opens", w[a], a, 0, true)
	if !w[c].Focused {
		t.Fatalf("c opens: focus is not on c: %+v", w)
	}
	want("c opens", leaves(), c)

	if err := arrange(map[string]any{"op": "unstack", "pane": c}); err != nil {
		t.Fatalf("unstack c: %v", err)
	}
	w = windows()
	member("c leaves", w[c], "", 0, false)
	member("c leaves", w[b], a, 1, false)
	member("c leaves", w[a], a, 0, true)
	want("c leaves", leaves(), b, c)

	if err := arrange(map[string]any{"op": "unstack", "pane": a}); err != nil {
		t.Fatalf("unstack a: %v", err)
	}
	w = windows()
	for _, id := range []string{a, b, c} {
		member("a leaves, the stack ends", w[id], "", 0, false)
	}
	want("a leaves", leaves(), a, b, c)

	for _, bad := range []map[string]any{
		{"op": "stack", "pane": a, "target": a},
		{"op": "stack", "pane": a},
		{"op": "stack.open", "pane": a},
		{"op": "unstack", "pane": a},
	} {
		if err := arrange(bad); err == nil {
			t.Fatalf("arrange %v succeeded, want a refusal", bad)
		}
	}
	if err := arrange(map[string]any{"op": "mode", "mode": "master-stack"}); err != nil {
		t.Fatalf("arrange mode master-stack: %v", err)
	}
	if err := arrange(map[string]any{"op": "stack", "pane": b, "target": a}); err == nil || !strings.Contains(err.Error()+log.String(), "split layout only") {
		t.Fatalf("stack in master-stack: %v, want the refusal that names the split layout", err)
	}
}
