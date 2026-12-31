package app

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestFilesCopyRefreshInNewFolder(t *testing.T) {
	m := newNarrowOS(t, 100, 20)
	m.explorer.open = true
	s := m.newFilesSide("red")
	m.filesTabCur().sides[0] = s
	row := func(dir string) session.TransferRow {
		return session.TransferRow{ID: dir, Name: "report.md", Kind: "file", State: "done", Dst: session.Endpoint{Host: "red", Path: dir + "/report.md"}, Final: dir + "/report.md", Verified: true, FilesDone: 1, Ended: time.Now().UnixMilli()}
	}
	m.transfers.rows = []session.TransferRow{row("/in"), row("/archive")}
	show := func(dir string) bool {
		return m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: fileListing{Dir: dir}}) != nil
	}
	for i := 0; i < filesSettleReads; i++ {
		if !show("/in") {
			t.Fatalf("stopped after %d retries", i)
		}
	}
	m.filesReadSide(s, "/archive", "")
	if !show("/archive") || !s.loading || s.settle != 1 {
		t.Errorf("new folder inherited old retries: count %d loading %v", s.settle, s.loading)
	}
	for i := 1; i < filesSettleReads; i++ {
		show("/archive")
	}
	if show("/archive") {
		t.Error("the same listing exceeded its retry limit")
	}
}
