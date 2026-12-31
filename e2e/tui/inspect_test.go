package tuie2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

type inspectNode struct {
	ID      string                   `json:"id"`
	Role    string                   `json:"role"`
	Name    string                   `json:"name"`
	Value   string                   `json:"value"`
	States  []string                 `json:"states"`
	Actions []string                 `json:"actions"`
	Rect    struct{ X, Y, W, H int } `json:"rect"`
	Kids    []inspectNode            `json:"kids"`
}

type inspectTree struct {
	Source string      `json:"source"`
	Focus  string      `json:"focus"`
	Root   inspectNode `json:"root"`
}

func (n *inspectNode) find(match func(*inspectNode) bool) *inspectNode {
	if match(n) {
		return n
	}
	for i := range n.Kids {
		if f := n.Kids[i].find(match); f != nil {
			return f
		}
	}
	return nil
}

func (n *inspectNode) has(state string) bool {
	for _, s := range n.States {
		if s == state {
			return true
		}
	}
	return false
}

func inspectTreeJSON(t *testing.T, base string, args ...string) inspectTree {
	t.Helper()
	out, err := tuiosCLI(t, base, append([]string{"inspect", "tree", "--json"}, args...)...)
	if err != nil {
		t.Fatalf("tuios inspect tree: %v\n%s", err, out)
	}
	var tr inspectTree
	if err := json.Unmarshal([]byte(out), &tr); err != nil {
		t.Fatalf("tuios inspect tree printed no JSON tree: %v\n%s", err, out)
	}
	return tr
}

type inspectRun struct {
	cmd    *exec.Cmd
	out    *syncBuffer
	errOut *syncBuffer
	done   chan error
}

func startInspect(t *testing.T, base string, args ...string) *inspectRun {
	t.Helper()
	cmd := exec.Command(tuiosBin, append([]string{"inspect"}, args...)...)
	cmd.Dir = workDirIn(t, base)
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
	for _, key := range xdgKeys {
		cmd.Env = append(cmd.Env, key+"="+xdgDir(base, key))
	}
	ownTuiosEnvGuard(t, cmd.Env)
	r := &inspectRun{cmd: cmd, out: &syncBuffer{}, errOut: &syncBuffer{}, done: make(chan error, 1)}
	cmd.Stdout, cmd.Stderr = r.out, r.errOut
	if err := cmd.Start(); err != nil {
		t.Fatalf("start tuios inspect: %v", err)
	}
	go func() { r.done <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-r.done
	})
	return r
}

func (r *inspectRun) waitErr(t *testing.T, want string) {
	t.Helper()
	waitUntil(t, "tuios inspect prints "+want, uiTimeout, func() (bool, string) {
		e := r.errOut.String()
		return strings.Contains(e, want), e
	})
}

func (r *inspectRun) wait(t *testing.T) string {
	t.Helper()
	select {
	case err := <-r.done:
		r.done <- err
		if err != nil {
			t.Fatalf("tuios inspect failed: %v\nstdout:\n%s\nstderr:\n%s", err, r.out.String(), r.errOut.String())
		}
	case <-time.After(uiTimeout):
		t.Fatalf("tuios inspect never ended\nstdout:\n%s\nstderr:\n%s", r.out.String(), r.errOut.String())
	}
	return r.out.String()
}

func startInspectSession(t *testing.T, name string) (string, *tuitest.Terminal) {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", name, "--detach"); err != nil {
		t.Fatalf("create detached session: %v: %s", err, out)
	}
	term := startIn(t, base, startOpts{args: []string{"attach", name}, cols: 120, rows: 36})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Alt(tuitest.Esc)); err != nil {
		t.Fatal(err)
	}
	waitWindowMode(t, term)
	return base, term
}

func openInspectPalette(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	if err := term.SendKeys(legacyCtrlP); err != nil {
		t.Fatal(err)
	}
	waitPaletteOpen(t, term, "after ctrl+p")
}

func paletteRow(t *testing.T, base string) (*inspectNode, *inspectNode) {
	t.Helper()
	var dialog, row *inspectNode
	waitUntil(t, "the tree shows the palette as a dialog with a selected, focused row", uiTimeout, func() (bool, string) {
		tr := inspectTreeJSON(t, base)
		dialog, row = nil, nil
		dialog = tr.Root.find(func(n *inspectNode) bool { return n.Role == "dialog" && n.ID == "panel:palette" })
		if dialog != nil {
			row = dialog.find(func(n *inspectNode) bool { return n.Role == "list item" && n.has("selected") })
		}
		b, _ := json.MarshalIndent(tr, "", "  ")
		return row != nil && tr.Focus == row.ID, string(b)
	})
	return dialog, row
}

// TestInspectTreeShowsPaletteAsDialog: with the palette open, tuios inspect
// tree prints it as a dialog whose selected row has the focus, with a rect
// on the screen, in JSON and in text. Negative control: drop the selected
// state from the rows in inspect.FromA11y.
func TestInspectTreeShowsPaletteAsDialog(t *testing.T) {
	base, term := startInspectSession(t, "e2e-insp-tree")
	openInspectPalette(t, term)
	dialog, row := paletteRow(t, base)
	if dialog.Name == "" || row.Name == "" || row.Rect.W <= 0 || row.Rect.H <= 0 {
		t.Fatalf("the dialog %+v or its row %+v has no name or no rect", dialog, row)
	}
	waitUntil(t, "the selected row "+row.Name+" is on the screen", uiTimeout, func() (bool, string) {
		text := strings.Join(strings.Fields(term.Screen().Text()), " ")
		return strings.Contains(text, row.Name), term.Snapshot()
	})
	out, err := tuiosCLI(t, base, "inspect", "tree")
	if err != nil {
		t.Fatalf("tuios inspect tree: %v\n%s", err, out)
	}
	if !strings.Contains(out, "dialog \""+dialog.Name+"\"  panel:palette") || !strings.Contains(out, "list item \""+row.Name+"\"  "+row.ID) ||
		!strings.Contains(out, "(focused, selected)") {
		t.Fatalf("the text tree does not show the dialog %q and its selected row %q:\n%s", dialog.Name, row.Name, out)
	}
	if out, err := tuiosCLI(t, base, "inspect", "find", "role:dialog"); err != nil || !strings.Contains(out, "panel:palette") {
		t.Fatalf("tuios inspect find role:dialog: %v\n%s", err, out)
	}
}

// TestInspectWatchReportsFocusChange: tuios inspect watch prints the move of
// the focus when the selection in the palette moves down. Negative control:
// skip the inspectFrame call in View, so no watcher hears of a new frame.
func TestInspectWatchReportsFocusChange(t *testing.T) {
	base, term := startInspectSession(t, "e2e-insp-watch")
	openInspectPalette(t, term)
	_, row := paletteRow(t, base)
	w := startInspect(t, base, "watch", "--count", "1")
	w.waitErr(t, "Watching the tree.")
	if err := term.SendKeys(tuitest.Down); err != nil {
		t.Fatal(err)
	}
	out := w.wait(t)
	if !strings.Contains(out, "focus "+row.ID+" -> panel:palette:") {
		t.Fatalf("watch did not report the focus leaving %s:\n%s", row.ID, out)
	}
}

// TestInspectPickSelectsClickedCell: tuios inspect pick prints the node of
// the cell the person clicks, and the click does not reach the palette.
// Negative control: make inspectPickInput ignore a click.
func TestInspectPickSelectsClickedCell(t *testing.T) {
	base, term := startInspectSession(t, "e2e-insp-pick")
	openInspectPalette(t, term)
	dialog, row := paletteRow(t, base)
	var target *inspectNode
	for i := range dialog.Kids {
		if k := &dialog.Kids[i]; k.ID != row.ID && k.Role == "list item" && k.Name != "" {
			target = k
			break
		}
	}
	if target == nil {
		t.Fatalf("the palette has one row only: %+v", dialog)
	}
	p := startInspect(t, base, "pick", "--json")
	if err := term.WaitForText("Click a part of the screen", uiTimeout); err != nil {
		t.Fatalf("tuios did not ask for a click: %v\n%s", err, term.Snapshot())
	}
	x, y := target.Rect.X+target.Rect.W/2, target.Rect.Y
	if err := term.SendMouse(tuitest.MouseEvent{Col: x, Row: y, Button: tuitest.MouseLeft, Action: tuitest.MousePress}); err != nil {
		t.Fatal(err)
	}
	_ = term.SendMouse(tuitest.MouseEvent{Col: x, Row: y, Button: tuitest.MouseLeft, Action: tuitest.MouseRelease})
	out := p.wait(t)
	var got struct {
		Path string      `json:"path"`
		Node inspectNode `json:"node"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("pick printed no JSON: %v\n%s", err, out)
	}
	if got.Node.ID != target.ID || !strings.HasSuffix(got.Path, "/panel:palette/"+target.ID) {
		t.Fatalf("pick at %d,%d gave %s (%s), want %s", x, y, got.Node.ID, got.Path, target.ID)
	}
	waitPaletteOpen(t, term, "after the pick click")
}

// TestInspectActPressesButton: the inspector runs in a pane as a tuios/ui
// app. tuios inspect -w reads its tree from the pane's socket, and act
// presses its Pick button, which starts a pick in tuios. Negative control:
// drop the TUIOS_UI_SOCKET entry from the pane environment.
func TestInspectActPressesButton(t *testing.T) {
	base, term := startInspectSession(t, "e2e-insp-act")
	out, err := tuiosCLI(t, base, "new-window", "-s", "e2e-insp-act", "--print-id", "inspector", "--", tuiosBin, "inspect")
	if err != nil {
		t.Fatalf("open the inspector in a pane: %v\n%s", err, out)
	}
	pane := strings.TrimSpace(out)
	if err := term.WaitForText("p  Pick", bootTimeout); err != nil {
		t.Fatalf("the inspector never drew: %v\n%s", err, term.Snapshot())
	}
	var pick *inspectNode
	waitUntil(t, "the inspector's tree has a pick button", uiTimeout, func() (bool, string) {
		out, err := tuiosCLI(t, base, "inspect", "tree", "--json", "-s", "e2e-insp-act", "-w", pane)
		var tr inspectTree
		if err == nil && json.Unmarshal([]byte(out), &tr) == nil {
			pick = tr.Root.find(func(n *inspectNode) bool { return n.ID == "pick" && n.Role == "button" })
		}
		return pick != nil, out
	})
	if pick.has("checked") {
		t.Fatalf("the pick button is on before the press: %+v", pick)
	}
	if out, err := tuiosCLI(t, base, "inspect", "act", "-s", "e2e-insp-act", "-w", pane, "pick", "press"); err != nil {
		t.Fatalf("tuios inspect act: %v\n%s", err, out)
	}
	if err := term.WaitForText("Click a part of the screen", uiTimeout); err != nil {
		t.Fatalf("the press did not start a pick: %v\n%s", err, term.Snapshot())
	}
	tr := inspectTreeJSON(t, base, "-s", "e2e-insp-act", "-w", pane)
	if p := tr.Root.find(func(n *inspectNode) bool { return n.ID == "pick" }); p == nil || !p.has("checked") {
		t.Fatalf("the pick button is not on after the press: %+v", p)
	}
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatal(err)
	}
}

func TestInspectFillPreservesKeyOrder(t *testing.T) {
	const sess = "e2e-inspect-order"
	base, term := startInspectSession(t, sess)
	id, err := tuiosCLI(t, base, "new-window", "-s", sess, "--print-id", "inspector", "--", tuiosBin, "inspect")
	if err != nil {
		t.Fatalf("Could not open the inspector. Got %v and %s.", err, id)
	}
	pane := strings.TrimSpace(id)
	if err := term.WaitForText("p  Pick", bootTimeout); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"123456789012345678901234567890", "87654321"} {
		out, err := tuiosCLI(t, base, "inspect", "act", "-s", sess, "-w", pane, "search", "fill", want)
		if err != nil {
			t.Fatalf("Could not fill the search field. Got %v and %s.", err, out)
		}
		tr := inspectTreeJSON(t, base, "-s", sess, "-w", pane)
		field := tr.Root.find(func(n *inspectNode) bool { return n.ID == "search" })
		if field == nil || field.Value != want {
			t.Fatalf("Expected %q in the search field. Got %+v.", want, field)
		}
	}
}
