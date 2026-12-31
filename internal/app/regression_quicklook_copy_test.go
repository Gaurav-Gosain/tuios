package app

import "testing"

func TestFilesPreviewDropsCopyOnRowChange(t *testing.T) {
	m := &OS{}
	m.explorer.open, m.explorer.look = true, true
	s := m.filesCur()
	s.Dir = "/work"
	s.Entries = []fileEntry{{Name: "a.txt"}, {Name: "b.txt"}}
	m.filesRebuild()
	a, _ := m.filesLookTarget()
	r := &quickLookResult{target: a, kind: "text", lines: []string{"old"}}
	m.quickLook = quickLookState{open: true, files: true, inside: true, target: a, res: r, textW: 44, bodyRows: 10}
	if !m.QuickLookCopyStart() {
		t.Fatal("Copy mode did not start.")
	}
	m.QuickLookSync()
	if m.quickLook.copy == nil {
		t.Fatal("Copy mode ended on the same file.")
	}
	m.FilesMove(1)
	m.QuickLookSync()
	if m.quickLook.copy != nil || m.quickLook.target.name != "b.txt" {
		t.Fatal("The new file kept the previous text grid.")
	}
}
