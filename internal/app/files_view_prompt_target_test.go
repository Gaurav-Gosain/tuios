package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFilesPromptRejectsADifferentTarget(t *testing.T) {
	for _, change := range []string{"other side", "folder", "hidden row", "replacement", "partial marks"} {
		t.Run(change, func(t *testing.T) {
			m := &OS{Settings: config.Global, Width: 120, Height: 24}
			m.explorer.open = true
			tab := m.filesTabCur()
			s := m.newFilesSide("red")
			tab.sides[0] = s
			s.Dir = "/in"
			s.Entries = []fileEntry{{Name: ".dot"}, {Name: "alpha"}, {Name: "beta"}}
			s.hidden = change == "hidden row"
			m.filesRebuild()
			switch change {
			case "other side":
				other := m.newFilesSide("blue")
				other.fileListing = s.fileListing
				tab.two, tab.sides[1] = true, other
				m.filesRebuildSide(other)
				m.FilesAction(config.ActionFilesRename)
				m.FilesPromptType(".ok")
				other.box = filesBox{x: 61, y: 2, w: 59, h: 20}
				other.rowsTop, other.rowsN = 6, 12
				m.putFilesHits(1)
				m.FilesClick(66, 7)
				m.FilesDragRelease(66, 7, false)
				if m.filesCur() != other || other.cursor != 1 {
					t.Fatal("click missed the other side")
				}
			case "folder":
				m.FilesAction(config.ActionFilesRename)
				m.FilesPromptType(".ok")
				m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: fileListing{Dir: "/next", Entries: s.Entries}})
			case "hidden row":
				m.FilesAction(config.ActionFilesMove)
				m.FilesPromptType("/out")
				m.FilesAction(config.ActionFilesHidden)
			case "replacement", "partial marks":
				if change == "partial marks" {
					m.FilesMark()
					m.FilesMark()
				}
				m.FilesAction(config.ActionFilesMove)
				m.FilesPromptType("/out")
				m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: fileListing{Dir: s.Dir, Entries: []fileEntry{{Name: "beta"}}}})
			}
			if !m.FilesViewPrompt() {
				t.Fatal("expected an open prompt before Enter")
			}
			if m.FilesPromptSubmit() != nil {
				t.Fatal("Enter requested an operation after the target changed")
			}
			if change == "partial marks" && !s.marked("beta") {
				t.Fatal("a refused move cleared a mark")
			}
		})
	}
}
