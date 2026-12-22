package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
)

// TestA11yTreeHoldsTheMenu: the pane menu is in the tree with its name, its
// rows and its selected row, and the selected row has the focus. Negative
// control: return no menu from a11yMenu.
func TestA11yTreeHoldsTheMenu(t *testing.T) {
	m := newTestOS(newTestWindow(t, "probe-0001", 40, 10))
	m.OpenPaneMenu()
	cm := m.ContextMenu
	read := func() (row, menu *a11y.Node) {
		t.Helper()
		tr := m.a11yTree()
		row, parent, ok := tr.Find(tr.Focus)
		if !ok || !tr.Own {
			t.Fatalf("the menu does not hold the focus %q, own %v", tr.Focus, tr.Own)
		}
		menu, _, _ = tr.Find(parent)
		return row, menu
	}
	row, menu := read()
	if pane, _ := m.a11yPaneName(m.Windows[0]); menu.Role != a11y.RoleMenu || menu.Name != pane {
		t.Fatalf("the menu is %v %q", menu.Role, menu.Name)
	}
	want := cm.Items[cm.List.Cursor]
	if row.Role != a11y.RoleMenuItem || row.Name != want.Label || !row.States.Has(a11y.Selected) || !row.States.Has(a11y.Focused) {
		t.Fatalf("the selected row is %+v, want %q", row, want.Label)
	}
	rows := 0
	for _, it := range cm.Items {
		if !it.Sep {
			rows++
		}
	}
	if len(menu.Kids) != rows {
		t.Fatalf("the menu has %d rows, want %d", len(menu.Kids), rows)
	}
	m.ContextMenuMove(1)
	if next, _ := read(); next.Name != cm.Items[cm.List.Cursor].Label || next.Name == want.Label {
		t.Fatalf("after down the selected row is %q", next.Name)
	}
}

// TestA11yTreeHoldsThePathPicker: the path picker is in the tree with its
// rows and its selected row. Negative control: drop the pathPicker case from
// a11yMenu.
func TestA11yTreeHoldsThePathPicker(t *testing.T) {
	w := newTestWindow(t, "probe-0001", 40, 10)
	m := newTestOS(w)
	m.pathPicker = &pathPicker{windowID: w.ID, dir: "/src", visible: true, cursor: 1,
		entries: []fileEntry{{Name: "cmd", Dir: true}, {Name: "go.mod"}}, matches: []int{0, 1}, rowIdx: []int{-1, 1, 0}}
	tr := m.a11yTree()
	row, parent, ok := tr.Find(tr.Focus)
	if !ok || !tr.Own || row.Name != "go.mod" || !row.States.Has(a11y.Selected) {
		t.Fatalf("own %v, the selected row is %+v", tr.Own, row)
	}
	if list, _, _ := tr.Find(parent); list.Name != "Pick a path" || len(list.Kids) != 2 {
		t.Fatalf("the picker is %+v", list)
	}
}
