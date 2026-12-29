package app

import "testing"

func TestFilesLocalSideWhileAttached(t *testing.T) {
	m := &OS{AttachedHost: "build"}
	m.explorer.open = true
	m.filesCur().host = "build"
	m.FilesStartPrompt(true)
	m.explorer.input = "local:/work"
	m.FilesPromptSubmit()
	s := m.filesCur()
	if _, here := m.filesMachineOf(s); !here || !m.filesLocal(s) || m.filesHostOf(s) != "" || s.host != "" {
		t.Fatal("The local listing and its actions must use this machine.")
	}
	s.Dir = "/work"
	s.Entries = []fileEntry{{Name: "notes"}}
	m.filesRebuild()
	if target, ok := m.filesLookTarget(); !ok || target.host != "" {
		t.Fatal("The local preview points to another machine.")
	}
	m.filesShowMachine(s, "build")
	if s.host != "build" || m.filesLocal(s) || m.filesHostOf(s) != "build" {
		t.Fatal("The picker lost the selected machine.")
	}
}
