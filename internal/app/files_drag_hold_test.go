package app

import (
	"testing"
)

func TestAHoldOfTheLastDragDoesNotActInTheNextOne(t *testing.T) {
	for name, end := range map[string]func(*OS){
		"release": func(m *OS) { m.FilesDragRelease(0, 0, false) },
		"cancel":  func(m *OS) { m.CancelFilesDrag() },
		"none":    func(*OS) {},
	} {
		t.Run(name, func(t *testing.T) {
			m := &OS{}
			m.explorer.open = true
			s := &filesSide{}
			s.Dir, s.Entries, s.rows = "/a", []fileEntry{{Name: "b"}}, []int{0}
			d := &m.explorer.drag
			m.filesArmDrag(s, 0, 0, 0)
			d.dragging = true
			d.gen += 2
			old := d.gen
			end(m)
			m.filesArmDrag(s, 0, 0, 0)
			d.dragging = true
			for range 4 {
				d.at = filesDropTarget{kind: filesDropFolder, dir: "/a/b", open: "b", row: 1, crumb: -1}
				m.HandleFilesDragTick(filesDragTickMsg{gen: old, spring: true})
				if d.at.open != "b" {
					t.Fatalf("the hold %d of the last drag acted at %d", old, d.gen)
				}
				d.gen++
			}
		})
	}
}
