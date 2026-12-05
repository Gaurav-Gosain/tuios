package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type hpWin struct {
	ID     string `json:"window_id"`
	Name   string `json:"display_name"`
	X, Y   int
	W      int  `json:"width"`
	H      int  `json:"height"`
	Marked bool `json:"marked"`
}

type hpList struct {
	Focused string  `json:"focused_window_id"`
	Windows []hpWin `json:"windows"`
}

func (l hpList) win(id string) hpWin {
	for _, w := range l.Windows {
		if w.ID == id {
			return w
		}
	}
	return hpWin{}
}

func (l hpList) marked() []string {
	var ids []string
	for _, w := range l.Windows {
		if w.Marked {
			ids = append(ids, w.ID)
		}
	}
	return ids
}

type hpRig struct {
	t    *testing.T
	base string
	sess string
	log  strings.Builder
}

func (r *hpRig) note(line string) {
	fmt.Fprintln(&r.log, line)
	r.t.Log(line)
}

func (r *hpRig) read() hpList {
	r.t.Helper()
	out, err := tuiosCLI(r.t, r.base, "list-windows", "-s", r.sess, "--json")
	if err != nil {
		r.t.Fatalf("list-windows: %v\n%s", err, out)
	}
	var l hpList
	if err := json.Unmarshal([]byte(out), &l); err != nil {
		r.t.Fatalf("read list-windows: %v\n%s", err, out)
	}
	return l
}

func (r *hpRig) call(action string) (map[string]any, error) {
	r.t.Helper()
	params, _ := json.Marshal(map[string]any{"session": r.sess, "command": action})
	out, err := tuiosCLI(r.t, r.base, "call", "run-command", string(params))
	r.note(fmt.Sprintf("call run-command %s: err %v %s", action, err, strings.TrimSpace(out)))
	if strings.Contains(out, "requires an attached client") || strings.Contains(out, "needs an attached client") {
		r.t.Fatalf("%s still needs a client:\n%s", action, out)
	}
	var res map[string]any
	if err == nil {
		_ = json.Unmarshal([]byte(out), &res)
	}
	return res, err
}

func (r *hpRig) must(action string, args ...string) map[string]any {
	r.t.Helper()
	if len(args) > 0 {
		out, err := tuiosCLI(r.t, r.base, append([]string{"run-command", "-s", r.sess, action}, args...)...)
		r.note(fmt.Sprintf("run-command %s %s: err %v %s", action, strings.Join(args, " "), err, strings.TrimSpace(out)))
		if err != nil {
			r.t.Fatalf("%s: %v\n%s", action, err, out)
		}
		return nil
	}
	res, err := r.call(action)
	if err != nil {
		r.t.Fatalf("%s: %v", action, err)
	}
	return res
}

func (r *hpRig) save(name string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(artifactDir(r.t), name), []byte(r.log.String()), 0o600); err != nil {
		r.t.Logf("write the transcript: %v", err)
	}
}

// TestHeadlessPaneActions: with no TUI client on a session, run-command runs
// the pane actions that were TUI only: mark_pane and join_marked_SIDE, with
// the mark kept in the daemon's state (list-windows marks the pane), the
// preselect_SIDE actions for the next window, and next_saved_layout and
// prev_saved_layout over the layouts saved with layout-template. Every step
// goes through the run-command JSON verb and reads the state back with
// list-windows. The transcript goes to headless-panes.txt.
//
// How this could pass wrongly, written down first:
//   - A join could leave the panes where a split would put them anyway. The
//     marked pane starts to the left of the focused one and must end below
//     it, a place no step before put it.
//   - The mark could live only in the answer. list-windows must mark the pane
//     after mark_pane and mark none after the join or a second mark_pane.
//   - A join with no mark, or onto the marked pane itself, must refuse and
//     move nothing.
//   - A preselection could match where the new pane goes by default. The
//     default for a wide pane is a split to its right; preselect_left must
//     put the new pane on the left. The window after it must not split the
//     focused pane again, since a preselection is for one window: the pane
//     keeps its rectangle.
//   - A layout step could answer a name and load nothing. Each step names the
//     layout it loaded, the next one in the list, and the pane count must
//     follow the layout: one layout has two panes, the other three.
func TestHeadlessPaneActions(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	r := &hpRig{t: t, base: base, sess: "headless-panes"}
	defer r.save("headless-panes.txt")
	if out, err := tuiosCLI(t, base, "new", r.sess, "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}
	a := r.read().Windows[0].ID
	b := splitSide(t, base, r.sess, a, "right", &r.log)

	if _, err := r.call("join_marked_left"); err == nil {
		t.Fatalf("join_marked_left with no pane marked succeeded")
	}
	r.must("FocusWindow", a)
	if res := r.must("mark_pane"); res["marked_pane"] != a {
		t.Fatalf("mark_pane answered %v, want marked_pane %s", res["marked_pane"], a)
	}
	if got := r.read().marked(); !slices.Equal(got, []string{a}) {
		t.Fatalf("after mark_pane, list-windows marks %v, want [%s]", got, a)
	}
	if _, err := r.call("join_marked_down"); err == nil {
		t.Fatalf("join_marked_down onto the marked pane itself succeeded")
	}
	r.must("FocusWindow", b)
	r.must("join_marked_down")
	l := r.read()
	r.note(fmt.Sprintf("  after join_marked_down: a %+v, b %+v", l.win(a), l.win(b)))
	if wa, wb := l.win(a), l.win(b); wa.Y <= wb.Y || wa.X != wb.X {
		t.Fatalf("join_marked_down: a %+v is not below b %+v", wa, wb)
	}
	if got := l.marked(); len(got) != 0 {
		t.Fatalf("after the join, list-windows still marks %v", got)
	}
	r.must("mark_pane")
	r.must("mark_pane")
	if got := r.read().marked(); len(got) != 0 {
		t.Fatalf("a second mark_pane did not clear the mark: %v", got)
	}

	r.must("FocusWindow", a)
	if res := r.must("preselect_left"); res["preselect"] != "left" {
		t.Fatalf("preselect_left answered %v", res)
	}
	r.must("NewWindow", "c")
	l = r.read()
	var c hpWin
	for _, w := range l.Windows {
		if w.Name == "c" {
			c = w
		}
	}
	r.note(fmt.Sprintf("  after preselect_left and NewWindow: a %+v, c %+v", l.win(a), c))
	if wa := l.win(a); c.ID == "" || c.X >= wa.X || c.Y != wa.Y {
		t.Fatalf("preselect_left: c %+v is not left of a %+v", c, wa)
	}
	r.must("NewWindow", "d")
	l = r.read()
	var d hpWin
	for _, w := range l.Windows {
		if w.Name == "d" {
			d = w
		}
	}
	r.note(fmt.Sprintf("  the next NewWindow, with no preselection: c %+v, d %+v", l.win(c.ID), d))
	if wc := l.win(c.ID); d.ID == "" || wc != c {
		t.Fatalf("the window after a preselected one split c again: c %+v was %+v, d %+v", wc, c, d)
	}

	if _, err := r.call("next_saved_layout"); err == nil {
		t.Fatalf("next_saved_layout with no saved layouts succeeded")
	}
	for _, name := range []string{"four", "two"} {
		if name == "two" {
			r.must("CloseWindow", c.ID)
			r.must("CloseWindow", d.ID)
		}
		out, err := tuiosCLI(t, base, "call", "layout-template", `{"action":"save","session":"`+r.sess+`","name":"`+name+`"}`)
		r.note(fmt.Sprintf("layout-template save %s: err %v %s", name, err, strings.TrimSpace(out)))
		if err != nil {
			t.Fatalf("save layout %s: %v\n%s", name, err, out)
		}
	}
	count := func() int { return len(r.read().Windows) }
	first := r.must("next_saved_layout")
	n1 := count()
	second := r.must("next_saved_layout")
	n2 := count()
	r.note(fmt.Sprintf("  next_saved_layout: %v (%d panes), then %v (%d panes)", first["name"], n1, second["name"], n2))
	if first["name"] == second["name"] {
		t.Fatalf("two next_saved_layout steps loaded the same layout %v", first["name"])
	}
	want := map[any]int{"four": 4, "two": 2}
	if n1 != want[first["name"]] || n2 != want[second["name"]] {
		t.Fatalf("the pane count did not follow the layout: %v gave %d, %v gave %d", first["name"], n1, second["name"], n2)
	}
	back := r.must("prev_saved_layout")
	if back["name"] != first["name"] {
		t.Fatalf("prev_saved_layout loaded %v, want %v back", back["name"], first["name"])
	}
}

// TestHeadlessSSHActions: with no TUI client, run-command runs
// new_window_ssh and split_ssh_vertical. The focused pane runs a fake ssh,
// so new_window_ssh must run ssh again to the same host in the new pane, and
// on a pane with no ssh split_ssh_vertical must open a plain split that runs
// no ssh. The fake ssh records each run.
//
// How this could pass wrongly, written down first:
//   - A new pane could open a shell, and the count of windows still go up:
//     the check is the fake ssh's record of a second run, with the host.
//   - A split of a pane with no ssh could run ssh anyway, or refuse: it must
//     open a pane, answer ssh false, and leave the run count as it was.
func TestHeadlessSSHActions(t *testing.T) {
	requireReal(t, "OS process or perf topic")
	base := t.TempDir()
	killDaemon(t, base)
	bin, runs := fakeSSH(t, base)
	env := []string{"PATH=" + bin + ":" + os.Getenv("PATH")}
	r := &hpRig{t: t, base: base, sess: "headless-ssh"}
	defer r.save("headless-ssh.txt")
	if out, err := tuiosCLIEnv(t, base, env, "new", r.sess, "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}
	plain := r.read().Windows[0].ID
	splitSide(t, base, r.sess, plain, "right", &r.log)
	out, err := tuiosCLIEnv(t, base, env, "new-window", "-s", r.sess, "--print-id", "sshpane", "--", filepath.Join(bin, "ssh"), "pollen@fakehost")
	r.note(fmt.Sprintf("new-window ssh: err %v %s", err, strings.TrimSpace(out)))
	if err != nil {
		t.Fatalf("new-window ssh: %v\n%s", err, out)
	}
	waitRun := func(n int) []string {
		t.Helper()
		path := filepath.Join(runs, fmt.Sprintf("%d.argv", n))
		deadline := time.Now().Add(uiTimeout)
		for time.Now().Before(deadline) {
			if data, err := os.ReadFile(path); err == nil {
				return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
			}
			pause(t, "poll the fake ssh", 100*time.Millisecond)
		}
		t.Fatalf("the fake ssh never made run %d", n)
		return nil
	}
	waitRun(0)
	r.must("FocusWindow", strings.TrimSpace(out))
	got := r.must("new_window_ssh")
	if got["ssh"] != true {
		t.Fatalf("new_window_ssh answered ssh %v, want true: %v", got["ssh"], got)
	}
	args := waitRun(1)
	r.note(fmt.Sprintf("  the new pane ran ssh %q", args))
	if !slices.Contains(args, "pollen@fakehost") {
		t.Fatalf("the new pane ran ssh with %q, want the host pollen@fakehost", args)
	}

	r.must("FocusWindow", plain)
	before := len(r.read().Windows)
	got = r.must("split_ssh_vertical")
	if got["ssh"] != false {
		t.Fatalf("split_ssh_vertical of a pane with no ssh answered ssh %v", got["ssh"])
	}
	if n := len(r.read().Windows); n != before+1 {
		t.Fatalf("split_ssh_vertical: %d windows, want %d", n, before+1)
	}
	if n := sshRunCount(runs); n != 2 {
		t.Fatalf("a split of a pane with no ssh ran ssh: %d runs, want 2", n)
	}
	l := r.read()
	if w := l.win(l.Focused); w.ID == plain || w.X <= l.win(plain).X {
		t.Fatalf("split_ssh_vertical did not focus a new pane right of the plain one: focused %+v, plain %+v", w, l.win(plain))
	}
	if n := sshRunCount(runs); n != 2 {
		t.Fatalf("a split of a pane with no ssh ran ssh: %d runs, want 2", n)
	}
}
