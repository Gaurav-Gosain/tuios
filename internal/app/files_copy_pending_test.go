package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesPendingStart(t *testing.T) {
	m := newNarrowOS(t, 60, 20)
	j := m.filesNewJob("source", "/work", []string{"a", "b"}, "dest", "/in", false)
	pal := theme.UIPtr()
	draw := func() string {
		c := new(ckCanvas).reset(60, 2, pal.Panel)
		m.drawFilesCopies(c, pal, 0, 60, 2, 0)
		return ansi.Strip(c.render())
	}
	for i, name := range j.names {
		r := session.TransferRow{ID: name, Name: name, State: "done", FilesDone: 1, Verified: true}
		m.HandleFilesJobCall(filesJobCallMsg{job: j.id, call: transferCallMsg{Verb: "transfer-start", Name: name, Row: &r}})
		text := draw()
		if i == 0 {
			if j.noticed || strings.Contains(text, "done") || strings.Contains(text, "checked") || strings.Contains(text, "cancel") || !strings.Contains(text, "pending") {
				t.Errorf("waiting for a second reply: %q", text)
			}
		} else if !j.noticed || !strings.Contains(text, "2 files done, checked") {
			t.Errorf("both confirmed: %q", text)
		}
	}
}
