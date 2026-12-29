package app

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestCopyResultListedItem(t *testing.T) {
	for _, tc := range []struct {
		name, sent, listed string
		size, listedSize   int64
		check              bool
	}{
		{"file", "file", "file", 120, 120, true},
		{"empty-file", "file", "file", 0, 0, true},
		{"folder", "dir", "dir", 120, 4096, true},
		{"larger", "file", "file", 120, 240, false},
		{"shorter", "file", "file", 120, 60, false},
		{"now-empty", "file", "file", 120, 0, false},
		{"formerly-empty", "file", "file", 0, 60, false},
		{"now-folder", "file", "dir", 120, 120, false},
		{"now-file", "dir", "file", 120, 120, false},
		{"now-link", "file", "symlink", 120, 120, false},
		{"same-name", "file", "", 120, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := new(OS)
			r := session.TransferRow{ID: "one", Name: "item", Kind: tc.sent, Size: tc.size, Done: tc.size, FilesDone: 1, State: "done", Verified: true, Ended: time.Now().Add(-time.Second).UnixMilli(), Dst: session.Endpoint{Host: "dest", Path: "/in/item"}}
			m.transfers.rows = []session.TransferRow{r}
			s := &filesSide{host: "dest", settle: filesSettleReads}
			s.Dir = "/in"
			s.Entries = []fileEntry{{Name: r.Name, Dir: tc.listed == "dir"}}
			s.infos = []session.FileInfo{{Name: r.Name, Kind: tc.listed, Size: tc.listedSize}}
			m.filesSettleLanded(s)
			if _, ok := s.landed[r.Name]; ok != tc.check {
				t.Errorf("copied %s (%d bytes), listed %s (%d bytes), checked %t", r.Kind, r.Size, tc.listed, tc.listedSize, ok)
			}
			if rows := m.filesArrivals(s); len(rows) != 0 {
				t.Errorf("extra destination row for %s", r.Name)
			}
		})
	}
}
