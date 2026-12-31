package app

import "testing"

func TestInspectPressChecksThePaneUnderThePointer(t *testing.T) {
	back := newTestWindow(t, "back-0001", 80, 30)
	front := newTestWindow(t, "front-0002", 40, 15)
	front.X, front.Y, front.IsFloating = 20, 8, true
	m := newTestOS(back)
	m.Width, m.Height = 100, 40
	m.Windows = append(m.Windows, front)
	press := []string{"pane:" + back.ID, "press"}
	if cmd, err := m.inspectAct(press); cmd != nil || err == nil {
		t.Fatal("The inspector pressed the pane in front.")
	}
	front.X = 50
	if cmd, err := m.inspectAct(press); cmd == nil || err != nil {
		t.Fatalf("The inspector rejected an uncovered pane. It returned %v.", err)
	}
	m.ContextMenu = &ContextMenu{Title: "Actions", Items: []ContextMenuItem{{Label: "Minimize"}}}
	if cmd, err := m.inspectAct(press); cmd != nil || err == nil {
		t.Fatal("The inspector sent the click to a menu.")
	}
}
