package app

import "testing"

func TestFilesRefreshKeepsFindRow(t *testing.T) {
	m := &OS{}
	m.explorer.open = true
	s := m.filesCur()
	s.Dir = "/work"
	s.Entries = []fileEntry{{Name: "notes"}, {Name: "score"}}
	m.filesRebuild()
	m.fileSearch, m.fileSearchView, m.ShowCommandPalette = true, true, true
	m.handleFileSearch(fileSearchMsg{Root: "/work", Paths: []string{"/work/score"}})
	if len(m.PaletteItems) != 1 {
		t.Fatal("Expected one Find result")
	}
	if _, cmd := m.PaletteItems[0].Action(m); cmd == nil || s.pick != "score" {
		t.Fatal("Find did not request the selected file")
	}
	first := filesListMsg{id: s.id, gen: s.gen, l: s.fileListing}
	if m.HandleFilesOp(filesOpMsg{dirs: []string{s.Dir}}) == nil || first.gen == s.gen {
		t.Fatal("Expected a fresh listing after the rename")
	}
	m.HandleFilesList(first)
	m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: fileListing{
		Dir: "/work", Entries: []fileEntry{{Name: "notes.old"}, {Name: "score"}},
	}})
	if row, _, ok := m.filesCursorEntry(); !ok || row.Name != "score" {
		t.Errorf("Find requested score, but the cursor is on %q", row.Name)
	}
}
