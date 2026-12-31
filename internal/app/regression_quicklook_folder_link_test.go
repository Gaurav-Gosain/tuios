package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestFilesPreviewUsesTheTargetOfAFolderLink(t *testing.T) {
	for _, host := range []string{"", "build"} {
		m := &OS{}
		m.explorer.open = true
		s := m.filesCur()
		s.host, s.Dir = host, "/proj"
		s.Entries = []fileEntry{{Name: "latest"}}
		s.infos = []session.FileInfo{{Name: "latest", Kind: "symlink", LinkKind: "dir"}}
		m.filesRebuild()
		target, ok := m.filesLookTarget()
		if !ok || !target.dir || target.host != host || target.name != "latest" {
			t.Fatalf("The preview does not follow the folder link on %q.", host)
		}
		s.infos[0].LinkKind = "file"
		if target, ok = m.filesLookTarget(); !ok || target.dir {
			t.Fatal("The preview treats a file link as a folder.")
		}
		s.infos = nil
		if target, ok = m.filesLookTarget(); !ok || target.dir {
			t.Fatal("Missing details changed a file into a folder.")
		}
	}
}
