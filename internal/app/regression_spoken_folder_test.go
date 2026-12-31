package app

import "testing"

func TestSpokenPaneFolderUsesLinkedMachine(t *testing.T) {
	w := newTestWindow(t, "probe-0001", 40, 10)
	w.SetHost("build")
	w.SetTitle("/old/project")
	w.ForegroundCmd = "sleep"
	w.Cwd = "/work/checkout"
	m := newTestOS(w)
	tree := m.a11yChrome()
	n, _, ok := tree.Find(tree.Focus)
	if !ok || n.Name != "sleep in checkout" || n.Desc != w.Cwd {
		t.Fatalf("The linked pane has the wrong name or folder. Got %+v.", n)
	}
	w.Cwd = ""
	if _, dir := m.a11yPaneName(w); dir != "/old/project" {
		t.Fatalf("The title gives /old/project. Got %q.", dir)
	}
}
