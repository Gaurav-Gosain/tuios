package app

import (
	"image"
	"testing"
)

func TestInspectPicksPaneInCroppedView(t *testing.T) {
	left := newTestWindow(t, "probe-0001", 80, 20)
	right := newTestWindow(t, "probe-0002", 80, 20)
	right.X = 80
	m := newTestOS(left)
	m.Windows = append(m.Windows, right)
	m.FocusedWindow = 1
	m.Width, m.Height = 80, 20
	m.sessionView = sessionView{on: true, dx: -80, clip: image.Rect(0, 0, 80, 20)}
	tree := m.inspectTree()
	n, ok := tree.At(20, 5)
	if !ok || n.ID != "pane:"+right.ID || n.Rect.X != 0 || n.Rect.W != 80 {
		t.Fatalf("The right pane fills the screen. Got %+v.", n)
	}
	if _, err := m.inspectAct([]string{"pane:" + left.ID, "press"}); err == nil {
		t.Fatal("The inspector accepted a click on a hidden pane.")
	}
	if err := m.inspectSetOutline([]string{right.ID, "2", "3", "8", "2"}); err != nil {
		t.Fatal(err)
	}
	if o := m.inspect.outline; o == nil || o.rect.X != 2+right.BorderOffset() {
		t.Fatalf("The outline misses the visible part. Got %+v.", o)
	}
}
