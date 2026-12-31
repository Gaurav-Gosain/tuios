package app_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/apptest"
)

func TestHintsMinimize(t *testing.T) {
	f := apptest.New(t, apptest.Panes(1))
	f.Keys("ctrl+b", "?")
	lines := f.Screen()
	for i, row := range lines {
		if strings.Contains(row, "Close window") && i+2 < len(lines) && strings.Contains(lines[i+1], "Minimize keeps the program running") && strings.Contains(lines[i+2], "Restore all minimized") {
			return
		}
	}
	t.Fatal(f.Text())
}
