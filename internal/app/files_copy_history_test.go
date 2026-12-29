package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesHistoricalArrival(t *testing.T) {
	m := newNarrowOS(t, 100, 20)
	pal := theme.UIPtr()
	s := &filesSide{host: "dest"}
	s.Dir = "/in"
	r := session.TransferRow{ID: "1", Name: "a.md", Kind: "file", State: "done", FilesDone: 1, Verified: true, Dst: session.Endpoint{Host: s.host, Path: "/in/a.md"}}
	for _, age := range []time.Duration{0, time.Hour} {
		r.Ended = time.Now().Add(-age).UnixMilli()
		m.transfers.rows = []session.TransferRow{r}
		c := new(ckCanvas).reset(100, 2, pal.Panel)
		m.drawFilesRows(c, pal, s, filesBox{w: 100, h: 2}, 0, 2, 3, 48, 68, 98, true, true, false)
		text := ansi.Strip(c.render())
		t.Logf("age %s, empty listing: %q", age, strings.TrimSpace(text))
		if strings.Contains(text, "a.md") != (age == 0) || strings.Contains(text, "checked") != (age == 0) {
			t.Errorf("age %s: an empty listing should show only a recent arrival", age)
		}
	}
	if m.filesSettleLanded(s) != nil {
		t.Error("an old copy caused another read of an empty directory")
	}
}
