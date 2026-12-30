package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFilesFindRevealsHiddenOrFilteredResult(t *testing.T) {
	for _, name := range []string{".notes", "schedule.csv"} {
		cfg := config.DefaultConfig()
		m := &OS{UserConfig: cfg, Settings: config.Global, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: 120, Height: 24}
		m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
		s := m.filesCur()
		s.Dir = "/studio"
		s.Entries = []fileEntry{{Name: "brief.txt"}, {Name: name}}
		s.filter = "brief"
		m.filesRebuild()
		s.pick = name
		m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: s.fileListing})
		if en, _, ok := filesSideEntry(s); !ok || en.Name != name {
			t.Errorf("Chose %q, cursor on %q", name, en.Name)
		}
	}
}
