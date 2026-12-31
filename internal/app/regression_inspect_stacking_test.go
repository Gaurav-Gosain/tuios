package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestInspectPickTracksTheRaisedPane(t *testing.T) {
	first := newTestWindow(t, "first-0001", 60, 20)
	second := newTestWindow(t, "second-0002", 60, 20)
	first.IsFloating, second.IsFloating = true, true
	second.X = 20
	m := newTestOS(first)
	m.Windows = append(m.Windows, second)
	m.Width, m.Height = 100, 30
	m.inspect.pickers = []inspectWaiter{{id: "pick"}}
	for _, index := range []int{1, 0, 1} {
		m.FocusedWindow = index
		m.RecalcZOrder()
		m.inspectPickInput(tea.MouseMotionMsg{X: 30, Y: 10})
		if o := m.inspect.outline; o == nil || o.rect.X != m.Windows[index].X {
			t.Fatalf("Pane %d is in front. The outline is %v.", index, o)
		}
	}
}
