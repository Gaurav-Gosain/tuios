package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestFilesCopyRefreshDuringNavigation(t *testing.T) {
	for _, state := range []string{"done", "failed", "cancelled"} {
		t.Run(state, func(t *testing.T) {
			m := newNarrowOS(t, 100, 20)
			m.explorer.open = true
			s := m.newFilesSide("red")
			m.filesTabCur().sides[0] = s
			s.Dir = "/work/in"
			m.FilesParent()
			gen := s.gen
			r := session.TransferRow{ID: "one", Name: "report.md", State: state, Dst: session.Endpoint{Host: "red", Path: "/work/in/report.md"}}
			m.filesTransferLanded(r)
			if s.gen != gen || s.want != "/work" || s.pick != "in" {
				t.Errorf("parent request became %q, pick %q, generation %d instead of %d", s.want, s.pick, s.gen, gen)
			}
			m.HandleFilesList(filesListMsg{id: s.id, gen: gen, l: fileListing{Dir: "/work", Entries: []fileEntry{{Name: "docs", Dir: true}, {Name: "in", Dir: true}}}})
			if s.Dir != "/work" || s.cursor != 1 || s.loading {
				t.Errorf("parent %q, cursor %d, loading %v", s.Dir, s.cursor, s.loading)
			}
			m.filesRereadDirs("red", []string{"/work"})
			if !s.loading || s.gen != gen+1 {
				t.Error("the displayed folder did not refresh")
			}
		})
	}
}
