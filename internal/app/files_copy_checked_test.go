package app

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestFilesArrivalCheck(t *testing.T) {
	for _, tc := range []struct {
		name    string
		row     session.TransferRow
		checked bool
	}{
		{"unverified", session.TransferRow{}, false},
		{"different", session.TransferRow{ConflictsSkipped: 1}, false},
		{"unresolved", session.TransferRow{ConflictsLeft: 1}, false},
		{"link", session.TransferRow{Kind: "dir", Skipped: 1, Verified: true}, false},
		{"denied", session.TransferRow{Kind: "dir", Denied: 1, Verified: true}, false},
		{"partial", session.TransferRow{Kind: "dir", FilesDone: 1, ConflictsLeft: 1, Verified: true}, false},
		{"cancelled", session.TransferRow{State: "cancelled"}, false},
		{"verified", session.TransferRow{Verified: true, FilesDone: 1}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := new(OS)
			r := tc.row
			if r.State == "" {
				r.State = "done"
			}
			r.Name, r.ID, r.Ended = "a", "a", time.Now().UnixMilli()
			r.Dst = session.Endpoint{Host: "dest", Path: "/in/a"}
			m.transfers.rows = []session.TransferRow{r}
			s := &filesSide{host: "dest"}
			s.Dir = "/in"
			if got := len(m.filesArrivals(s)); (got == 1) != tc.checked {
				t.Errorf("empty listing shows %d arrivals, verified copy %v", got, tc.checked)
			}
			s.Entries = []fileEntry{{Name: r.Name}}
			m.filesSettleLanded(s)
			if _, ok := s.landed[r.Name]; ok != tc.checked {
				t.Errorf("existing entry checked %v, want %v", ok, tc.checked)
			}
		})
	}
}
