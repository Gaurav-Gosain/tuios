package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestPrefixSwapHint(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.UserConfig.Keybindings = config.DefaultKeybindingsFor("tmux")
	m.UserConfig.Keybindings.Preset = "tmux"
	m.KeybindRegistry = config.NewKeybindRegistry(m.UserConfig)
	m.PrefixActive = true
	out, _, _ := m.renderWhichKey()
	plain := ansi.Strip(out)
	for _, want := range []string{"Swap", "Resize", "Focus", "Close window", "t H"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("lost %q in %s", want, plain)
		}
	}
}
