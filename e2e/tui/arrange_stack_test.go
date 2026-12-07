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

type stackWin struct {
	ID         string `json:"window_id"`
	Minimized  bool   `json:"minimized"`
	Focused    bool   `json:"focused"`
	Stack      string `json:"stack"`
	StackIndex int    `json:"stack_index"`
}

type stackRig struct {
	t    *testing.T
	base string
	sess string
	log  strings.Builder
}

func newStackRig(t *testing.T, sess, artifact string) *stackRig {
	r := &stackRig{t: t, base: t.TempDir(), sess: sess}
	killDaemon(t, r.base)
	if out, err := tuiosCLI(t, r.base, "new", sess, "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(artifactDir(t), artifact), []byte(r.log.String()), 0o644)
	})
	return r
}

func (r *stackRig) windows() map[string]stackWin {
	r.t.Helper()
	out, err := tuiosCLI(r.t, r.base, "list-windows", "-s", r.sess, "--json")
	if err != nil {
		r.t.Fatalf("list-windows: %v\n%s", err, out)
	}
	var l struct {
		Windows []stackWin `json:"windows"`
	}
	_ = json.Unmarshal([]byte(out), &l)
	m := map[string]stackWin{}
	for _, w := range l.Windows {
		m[w.ID] = w
	}
	fmt.Fprintf(&r.log, "  windows: %+v\n", l.Windows)
	return m
}

func (r *stackRig) call(verb string, params map[string]any) error {
	params["session"] = r.sess
	b, _ := json.Marshal(params)
	out, err := tuiosCLI(r.t, r.base, "call", verb, string(b))
	fmt.Fprintf(&r.log, "%s %s: err %v %s\n", verb, b, err, strings.TrimSpace(out))
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func (r *stackRig) arrange(params map[string]any) error { return r.call("arrange", params) }

func (r *stackRig) leaves() []string {
	r.t.Helper()
	out, err := tuiosCLI(r.t, r.base, "call", "layout-tree", `{"session":"`+r.sess+`"}`)
	if err != nil {
		r.t.Fatalf("layout-tree: %v\n%s", err, out)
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
	fmt.Fprintf(&r.log, "  leaves in the tree: %v\n", ids)
	return ids
}

func (r *stackRig) want(step string, got []string, shown ...string) {
	r.t.Helper()
	slices.Sort(shown)
	if !slices.Equal(got, shown) {
		r.t.Fatalf("%s: the tree holds %v, want the shown panes %v", step, got, shown)
	}
}

func (r *stackRig) member(step string, w stackWin, key string, index int, hidden bool) {
	r.t.Helper()
	if w.Stack != key || w.StackIndex != index || w.Minimized != hidden {
		r.t.Fatalf("%s: pane %s has stack %q index %d minimized %v, want %q %d %v", step, w.ID, w.Stack, w.StackIndex, w.Minimized, key, index, hidden)
	}
}

func (r *stackRig) threePanes() (a, b, c string) {
	for id := range r.windows() {
		a = id
	}
	if err := r.arrange(map[string]any{"op": "mode", "mode": "bsp"}); err != nil {
		r.t.Fatalf("arrange mode bsp: %v", err)
	}
	b = splitSide(r.t, r.base, r.sess, a, "right", &r.log)
	c = splitSide(r.t, r.base, r.sess, b, "right", &r.log)
	r.want("three panes", r.leaves(), a, b, c)
	return a, b, c
}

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
	r := newStackRig(t, "stacks", "arrange-stack.txt")
	a, b, c := r.threePanes()
	windows, arrange, leaves, want, member := r.windows, r.arrange, r.leaves, r.want, r.member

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
	if err := arrange(map[string]any{"op": "stack", "pane": b, "target": a}); err == nil || !strings.Contains(err.Error(), "split layout only") {
		t.Fatalf("stack in master-stack: %v, want the refusal that names the split layout", err)
	}
}

// TestArrangeStackKeepsFocusAndMinimizeRestore covers the follow-ups to the
// stack ops. Its transcript goes to arrange-stack-follow.txt.
//
//   - Stacking a pane that does not have focus leaves focus where it is,
//     as the TUI does. Stacking the focused pane moves focus to the open
//     member.
//   - set-window has no stack field: the stack ops are the only way in.
//   - Minimizing the open member opens the nearest hidden member in its
//     tile and takes the minimized pane out of the stack.
//   - Restoring a hidden member takes it out of the stack, and a stack left
//     with one member ends.
//
// How this could pass wrongly, written down first:
//   - Focus could already be on the open member. The test focuses a third
//     pane first and reads focus back before the op.
//   - The minimize could hide the open member and open nothing. The test
//     checks the hidden member is open and holds the tile.
//
// NEGATIVE CONTROL: with stackJoin moving focus whenever the pane is the
// one asked for, the focus step fails. With SetDaemonWindowMinimized not
// stack aware, the minimize step fails.
func TestArrangeStackKeepsFocusAndMinimizeRestore(t *testing.T) {
	r := newStackRig(t, "stackfollow", "arrange-stack-follow.txt")
	a, b, c := r.threePanes()

	if err := r.call("focus-window", map[string]any{"window": c}); err != nil {
		t.Fatalf("focus c: %v", err)
	}
	if !r.windows()[c].Focused {
		t.Fatalf("focus is not on c before the op")
	}
	if err := r.arrange(map[string]any{"op": "stack", "pane": b, "target": a}); err != nil {
		t.Fatalf("stack b onto a: %v", err)
	}
	if w := r.windows(); !w[c].Focused {
		t.Fatalf("stacking b, which had no focus, moved focus off c: %+v", w)
	}

	if err := r.call("set-window", map[string]any{"window": c, "stack": a}); err == nil {
		t.Fatalf("set-window took a stack field, want a refusal")
	}

	if err := r.arrange(map[string]any{"op": "stack", "pane": c, "target": a}); err != nil {
		t.Fatalf("stack c onto a: %v", err)
	}
	w := r.windows()
	r.member("c joins", w[c], a, 2, true)
	if !w[a].Focused {
		t.Fatalf("stacking c, which had focus, did not move focus to the open member a: %+v", w)
	}
	r.want("c joins", r.leaves(), a)

	if err := r.call("set-window", map[string]any{"window": a, "minimized": true}); err != nil {
		t.Fatalf("minimize a: %v", err)
	}
	w = r.windows()
	r.member("a is minimized", w[a], "", 0, true)
	r.member("a is minimized", w[b], a, 1, false)
	r.member("a is minimized", w[c], a, 2, true)
	r.want("a is minimized", r.leaves(), b)

	if err := r.call("set-window", map[string]any{"window": c, "minimized": false}); err != nil {
		t.Fatalf("restore c: %v", err)
	}
	w = r.windows()
	r.member("c is restored, the stack ends", w[c], "", 0, false)
	r.member("c is restored, the stack ends", w[b], "", 0, false)
}
