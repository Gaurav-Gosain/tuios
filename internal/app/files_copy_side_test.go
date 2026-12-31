package app

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestFilesCopyCheckStaysOnItsHost(t *testing.T) {
	m := newNarrowOS(t, 100, 20)
	m.explorer.open = true
	s := m.newFilesSide("red")
	m.filesTabCur().sides[0] = s
	list := fileListing{Dir: "/in", Entries: []fileEntry{{Name: "report.md"}}}
	m.transfers.rows = []session.TransferRow{{ID: "one", Name: "report.md", State: "done", Dst: session.Endpoint{Host: "red", Path: "/in/report.md"}, Verified: true, FilesDone: 1, Ended: time.Now().UnixMilli()}}
	show := func() { m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: list}) }
	show()
	if _, ok := s.landed["report.md"]; !ok {
		t.Fatal("the original destination lost its check")
	}
	m.filesShowMachine(s, "blue")
	if len(s.landed) != 0 {
		t.Error("the previous check is visible during the switch")
	}
	show()
	if len(s.landed) != 0 {
		t.Error("the new listing inherited the previous check")
	}
}
