package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFilesPromptChecksFolderFlag(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		action                 string
		oldDir, newDir, marked bool
	}{
		{"rename file", config.ActionFilesRename, false, true, false},
		{"rename folder", config.ActionFilesRename, true, false, false},
		{"move file", config.ActionFilesMove, false, true, false},
		{"copy marked", config.ActionFilesCopy, true, false, true},
		{"move marked", config.ActionFilesMove, false, true, true},
		{"same file", config.ActionFilesRename, false, false, false},
		{"same folder", config.ActionFilesMove, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &OS{Settings: config.Global}
			m.explorer.open = true
			s := m.newFilesSide("red")
			m.filesTabCur().sides[0] = s
			show := func(dir bool) {
				l := fileListing{Dir: "/in", Entries: []fileEntry{{Name: "alpha", Dir: dir}, {Name: "beta"}, {Name: "gamma"}}}
				m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: l})
			}
			show(tc.oldDir)
			if tc.marked {
				m.FilesMark()
				m.FilesMark()
			}
			m.FilesAction(tc.action)
			if !m.FilesViewPrompt() {
				t.Fatal("prompt did not open")
			}
			text := "/out"
			if tc.action == config.ActionFilesRename {
				text = ".ok"
			}
			if tc.action == config.ActionFilesCopy {
				text = "gold:/out"
			}
			m.FilesPromptType(text)
			show(tc.newDir)
			if got, want := m.FilesPromptSubmit() != nil, tc.oldDir == tc.newDir; got != want {
				t.Fatalf("command returned = %v, want %v", got, want)
			}
			if tc.oldDir != tc.newDir && tc.marked && len(s.marks) != 2 {
				t.Fatal("lost marks on refusal")
			}
		})
	}
}
