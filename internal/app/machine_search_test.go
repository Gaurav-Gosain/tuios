package app_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/apptest"
)

func TestHintsMachineSearch(t *testing.T) {
	f := apptest.New(t, apptest.Panes(1))
	for _, q := range []string{"host", "machine", "ssh", "remote"} {
		f.Action("command_palette")
		f.Type(q)
		screen := f.Text()
		if i, j := strings.Index(screen, "Connect a machine"), strings.Index(screen, "Disconnect a machine"); i < 0 || i >= j {
			t.Errorf("%s\n%s", q, screen)
		}
		f.Keys("esc")
	}
}
