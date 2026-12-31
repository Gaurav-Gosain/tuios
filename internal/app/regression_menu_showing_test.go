package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

func TestContextMenuShowingFollowsScroll(t *testing.T) {
	cm := &ContextMenu{Title: "Actions", drawn: true, Items: []ContextMenuItem{{Label: "Rename"}, {Label: "Close pane"}}}
	m := &OS{ContextMenu: cm}
	for _, visible := range []int{0, 1, 0} {
		cm.ScrollFrom, cm.List.Cursor = visible, visible
		m.hits.put(hitMenu).add(overlay.Rect{X0: 2, Y0: 3, X1: 22, Y1: 4}, 1, visible)
		menu := m.a11yContextMenu(cm)
		if len(menu.Kids) != 2 {
			t.Fatalf("The tree has %d items.", len(menu.Kids))
		}
		for i, row := range menu.Kids {
			if row.States.Has(a11y.Showing) != (i == visible) || row.States.Has(a11y.Selected) != (i == visible) {
				t.Errorf("Row %d has states %v when row %d is on screen.", i, row.States.Names(), visible)
			}
		}
	}
}
