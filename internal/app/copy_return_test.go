package app_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/apptest"
)

func TestHintsCopyReturn(t *testing.T) {
	f := apptest.New(t, apptest.Panes(1))
	for _, exit := range []string{"q", "esc", "ctrl+c", "i"} {
		f.Keys("ctrl+b", "[")
		if !f.M.GetFocusedWindow().InCopyMode() {
			t.Fatal("copy mode did not start")
		}
		f.Keys(exit)
		want := "Window mode"
		if f.M.Mode == app.TerminalMode {
			want = "Terminal mode"
		}
		if f.M.GetFocusedWindow().InCopyMode() || !strings.Contains(f.Text(), want) {
			t.Fatalf("%s: %s", exit, f.Text())
		}
	}
}
