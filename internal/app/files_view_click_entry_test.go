package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFilesDoubleClickNeedsTheSameEntry(t *testing.T) {
	m := &OS{Settings: config.Global, UserConfig: config.DefaultConfig(), Width: 110, Height: 18}
	m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
	tab := m.filesTabCur()
	tab.two, tab.sides[1] = true, m.newFilesSide("")
	for _, s := range tab.sides {
		s.Dir = "/studio"
		s.Entries = []fileEntry{{Name: "takes", Dir: true}, {Name: "voices", Dir: true}}
		m.filesRebuildSide(s)
	}
	m.renderFilesView()
	m.putFilesHits(1)
	click := func(s *filesSide) bool {
		x, y := s.box.x+4, s.rowsTop+s.cursor
		cmd := m.FilesClick(x, y)
		m.FilesDragRelease(x, y, false)
		return cmd != nil
	}
	left, right := tab.sides[0], tab.sides[1]
	if click(left) || click(right) || m.filesCur() != right || right.loading {
		t.Fatalf("One click per side must only select the row. Requested %q", right.want)
	}
	m.FilesMove(1)
	if click(right) || right.loading {
		t.Fatal("Moving the cursor made a single click open another folder")
	}
	if !click(right) || right.want != "/studio/voices" {
		t.Fatal("A double click on the same row must open its folder")
	}
}
