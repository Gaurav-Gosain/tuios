package app

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestCopyResultRecentName(t *testing.T) {
	m := new(OS)
	s := &filesSide{host: "dest"}
	s.Dir = "/in"
	r := session.TransferRow{ID: "one", Name: "a", State: "done", FilesDone: 1, Verified: true, Ended: time.Now().Add(-time.Second).UnixMilli(), Final: "/in/b", Dst: session.Endpoint{Host: "dest", Path: "/in/a"}}
	m.transfers.rows = []session.TransferRow{r}
	if rows := m.filesArrivals(s); len(rows) != 1 || rows[0].Name != "b" {
		t.Error("wrong destination")
	}
	s.Entries = []fileEntry{{Name: "a"}, {Name: "b"}}
	m.filesSettleLanded(s)
	if len(s.landed) != 1 || s.landed["b"].IsZero() {
		t.Error("missing destination check")
	}
	next := r
	next.ID, next.Verified, next.Ended = "two", false, r.Ended+500
	m.transfers.rows = []session.TransferRow{next, r}
	m.filesSettleLanded(s)
	if len(s.landed) != 0 {
		t.Error("old check remains on a newer result")
	}
	s.Entries = nil
	r.Ended -= 60000
	m.transfers.rows = []session.TransferRow{r}
	if len(m.filesArrivals(s)) != 0 {
		t.Error("old arrival in an empty list")
	}
}
