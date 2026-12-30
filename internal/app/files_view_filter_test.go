package app

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestFilesFilterReusesNamesWhileTyping(t *testing.T) {
	m := &OS{Width: 120, Height: 24}
	m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
	s := m.filesCur()
	for i := range 6000 {
		s.Entries = append(s.Entries, fileEntry{Name: fmt.Sprintf("Take-%04d.CSV", i)})
		s.infos = append(s.infos, session.FileInfo{Size: int64(i)})
	}
	m.FilesSort(false)
	m.FilesStartPrompt(false)
	m.FilesPromptType("TA")
	n := testing.AllocsPerRun(1, func() {
		m.FilesPromptType("ke-5")
		for range 4 {
			m.FilesPromptBackspace()
		}
	})
	t.Logf("Allocations for a filter edit and four backspaces: %.0f", n)
	if n > 100 {
		t.Errorf("A filter edit made %.0f allocations for 6000 names", n)
	}
	m.FilesPromptType("ke-5")
	if len(s.rows) != 1000 || s.rows[0] != 5999 || s.rows[999] != 5000 {
		t.Fatal("The filter lost size order")
	}
	m.FilesSort(true)
	if s.rows[0] != 5000 {
		t.Fatal("The filter ignored reverse order")
	}
	m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: fileListing{Dir: s.Dir, Entries: []fileEntry{{Name: "Take-7.CSV"}}}})
	if len(s.rows) != 0 {
		t.Fatal("The filter matched a name from the old listing")
	}
}
