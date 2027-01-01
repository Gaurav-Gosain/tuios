package app

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestFilesCopyDestination(t *testing.T) {
	for _, tc := range []struct {
		name, dir, final, target, want string
	}{
		{"keep both", "/in", "/in/a-2.md", "/in/a.md", "a-2.md"},
		{"linked folder", "/in", "/disk/a-2.md", "/in/a.md", "a-2.md"},
		{"renamed", "/in", "", "/in/b.md", "b.md"},
		{"inside directory", "/in/a.md", "/in/a.md/a.md", "/in/a.md/a.md", "a.md"},
		{"outside directory", "/in", "/in/a.md/a.md", "/in/a.md/a.md", ""},
		{"unresolved path", "/in", "", "", "a.md"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := new(OS)
			r := session.TransferRow{Name: "a.md", ID: "a", State: "done", Kind: "file", FilesDone: 1, Verified: true, Ended: time.Now().UnixMilli(),
				Dst: session.Endpoint{Host: "dest", Path: "/in/a.md"}, Final: tc.final, Target: tc.target}
			m.transfers.rows = []session.TransferRow{r}
			s := &filesSide{host: "dest"}
			s.Dir = tc.dir
			arrivals := m.filesArrivals(s)
			if tc.want == "" {
				if len(arrivals) != 0 {
					t.Errorf("unexpected arrival in %s", s.Dir)
				}
			} else if len(arrivals) != 1 || arrivals[0].Name != tc.want {
				t.Errorf("want arrival %q, got %v", tc.want, arrivals)
			}
			s.Entries = []fileEntry{{Name: "a.md"}, {Name: "a-2.md"}, {Name: "b.md"}}
			m.filesSettleLanded(s)
			for _, e := range s.Entries {
				if _, ok := s.landed[e.Name]; ok != (e.Name == tc.want) {
					t.Errorf("checked %q = %v, want only %q", e.Name, ok, tc.want)
				}
			}
			if m.transfers.rows[0].Name != "a.md" {
				t.Error("changed the source name")
			}
		})
	}
}
