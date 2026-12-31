package app_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/apptest"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestHintsTmux(t *testing.T) {
	f := apptest.New(t, apptest.Panes(1), apptest.Size(80, 24))
	f.Keys("ctrl+b", "esc", "U")
	for range slices.Index(config.Presets(), "tmux") {
		f.Keys("down")
	}
	if !strings.Contains(f.Text(), "only the prefix from tmux") {
		t.Fatal(f.Text())
	}
}
