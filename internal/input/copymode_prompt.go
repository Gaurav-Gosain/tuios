package input

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

type promptMarks interface {
	SemanticMarkers() *vt.SemanticMarkerList
}

func moveToPrompt(cm *terminal.CopyMode, grid terminal.CopyGrid, count int, back bool) {
	text, ok := grid.Text().(promptMarks)
	if !ok || text.SemanticMarkers() == nil {
		return
	}
	var lines []int
	for _, m := range text.SemanticMarkers().Markers() {
		if m.Type == vt.MarkerPromptStart {
			lines = append(lines, m.AbsLine)
		}
	}
	slices.Sort(lines)
	lines = slices.Compact(lines)
	cur := getAbsoluteY(cm, grid)
	target := -1
	if back {
		i, _ := slices.BinarySearch(lines, cur)
		if i > 0 {
			target = lines[max(i-count, 0)]
		}
	} else {
		i, found := slices.BinarySearch(lines, cur)
		if found {
			i++
		}
		if i < len(lines) {
			target = lines[min(i+count-1, len(lines)-1)]
		}
	}
	if target < 0 {
		return
	}
	diff := target - cur
	for range diff {
		moveDown(cm, grid)
	}
	for range -diff {
		moveUp(cm, grid)
	}
	cm.CursorX = 0
}
