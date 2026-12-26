package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesCopyWidth(t *testing.T) {
	pal := theme.UIPtr()
	m := new(OS)
	for _, name := range []string{"photos.tar", "写真集.tar"} {
		row := session.TransferRow{Name: name, State: "running", Size: 60 << 20, Done: 6 << 20, Rate: 2 << 20}
		row.Src = session.Endpoint{Host: "office", Path: strings.Repeat("/写真", 50) + "/" + name}
		row.Dst = session.Endpoint{Host: "build", Path: row.Src.Path}
		for w := 60; w <= 200; w++ {
			c := new(ckCanvas).reset(w, 1, pal.Panel)
			barW := min(w/5, 32)
			m.drawFilesCopyGroup(c, pal, filesCopyJob{rows: []session.TransferRow{row}}, 0, 0, w, barW, 0)
			line := ansi.Strip(c.render())
			for _, want := range []string{name, "10%", "2 MiB/s", "pause", "cancel"} {
				if !strings.Contains(line, want) || !strings.ContainsAny(line, "━╸=-") {
					t.Fatalf("width %d, want %q and a bar in %q", w, want, line)
				}
			}
		}
	}
}
