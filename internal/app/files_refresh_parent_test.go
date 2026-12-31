package app

import "testing"

func TestFilesRefreshParent(t *testing.T) {
	m := &OS{}
	m.explorer.open = true
	s := m.filesCur()
	s.Dir = "/work/sub"
	s.Entries = []fileEntry{{Name: "notes"}}
	m.filesRebuild()
	m.FilesParent()
	parent := filesListMsg{id: s.id, gen: s.gen, l: fileListing{
		Dir: "/work", Entries: []fileEntry{{Name: "other", Dir: true}, {Name: "sub", Dir: true}},
	}}
	m.HandleFilesOp(filesOpMsg{dirs: []string{"/work/sub"}})
	m.HandleFilesList(parent)
	if s.Dir != "/work" || s.cursor != 1 || s.loading {
		t.Fatalf("After the parent reply, folder = %q, cursor = %d, loading = %t", s.Dir, s.cursor, s.loading)
	}
	if m.HandleFilesOp(filesOpMsg{dirs: []string{"/work"}}) == nil || !s.loading || s.want != "/work" {
		t.Fatal("Expected a refresh of the current folder")
	}
}

func TestFilesRefreshParentError(t *testing.T) {
	m := &OS{}
	m.explorer.open = true
	s := m.filesCur()
	s.Dir = "/work/sub"
	s.Entries = []fileEntry{{Name: "notes"}}
	m.filesRebuild()
	m.FilesParent()
	fail := filesListMsg{id: s.id, gen: s.gen, l: fileListing{Err: "Cannot open the parent folder."}}
	m.HandleFilesOp(filesOpMsg{dirs: []string{s.Dir}})
	if m.HandleFilesList(fail) == nil || !s.loading || s.want != s.Dir || s.Err != fail.l.Err {
		t.Fatal("Expected a refresh of the previous folder after the parent request failed")
	}
	fail.gen = s.gen
	if m.HandleFilesList(fail) != nil || s.loading {
		t.Fatal("The refresh retried after a second failure")
	}
}
