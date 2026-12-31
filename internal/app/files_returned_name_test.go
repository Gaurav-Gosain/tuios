package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFilesPromptAfterNameReturns(t *testing.T) {
	for _, step := range []string{"gone", "folder", "partial", "error", "unchanged"} {
		t.Run(step, func(t *testing.T) {
			m := &OS{Settings: config.Global}
			m.explorer.open = true
			s := m.filesCur()
			list := fileListing{Dir: "/work", Entries: []fileEntry{{Name: "score"}}}
			show := func(l fileListing) {
				m.filesRead(l.Dir, "")
				m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: l})
			}
			show(list)
			m.FilesRename()
			m.FilesPromptType(".old")
			switch step {
			case "gone":
				show(fileListing{Dir: list.Dir})
			case "folder":
				show(fileListing{Dir: list.Dir, Entries: []fileEntry{{Name: "score", Dir: true}}})
			case "partial":
				show(fileListing{Dir: list.Dir, Capped: true})
			case "error":
				show(fileListing{Dir: list.Dir, Err: "Cannot read the folder."})
			}
			show(list)
			if !m.FilesViewPrompt() {
				t.Fatal("The prompt closed before Enter")
			}
			if got, want := m.FilesPromptSubmit() != nil, step != "gone" && step != "folder"; got != want {
				t.Errorf("After %s, rename proposed = %t, want %t", step, got, want)
			}
		})
	}
}
