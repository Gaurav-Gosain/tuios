package app

import "testing"

func TestFilesCopyDuringFailedSwitch(t *testing.T) {
	m := newNarrowOS(t, 100, 20)
	m.explorer.open = true
	s := m.newFilesSide("red")
	m.filesTabCur().sides[0] = s
	first := fileListing{Dir: "/in", Entries: []fileEntry{{Name: "report.md"}, {Name: "notes.md"}}}
	m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: first})
	m.FilesMove(1)
	m.filesShowMachine(s, "blue")
	for _, stage := range []string{"initial", "fallback", "failed"} {
		if stage != "initial" {
			m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: fileListing{Err: "Cannot read this folder. Try again."}})
		}
		m.FilesCopy(false)
		if m.FilesViewPrompt() || len(filesTargets(s)) != 0 {
			t.Errorf("%s: old selection is available on %s", stage, s.host)
			m.FilesPromptCancel()
		}
	}
	if s.loading || s.Err == "" {
		t.Error("expected a failed listing")
	}
	m.filesReadSide(s, "/in", "")
	m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: fileListing{Dir: "/in", Entries: []fileEntry{{Name: "report.md"}}}})
	m.FilesCopy(false)
	if !m.FilesViewPrompt() {
		t.Error("fresh selection cannot start a copy prompt")
	}
}
