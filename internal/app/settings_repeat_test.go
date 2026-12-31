package app

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestAddRepeatKeepsDefaultActions(t *testing.T) {
	m := searchOS(t)
	k, ok := config.LookupFileKey("keybindings.repeat")
	if !ok {
		t.Fatal("Missing keybindings.repeat")
	}
	rows := m.listRows(k, k.Path, nil)
	add := rows[len(rows)-1]
	if add.Label != "Add an item" {
		t.Fatalf("Got %q", add.Label)
	}
	want := append(slices.Clone(config.DefaultPrefixRepeat), "open_settings")
	add.setStr(m, "open_settings")
	if got := m.UserConfig.Keybindings.Repeat; !slices.Equal(got, want) {
		t.Fatalf("Got %v, want %v", got, want)
	}
	m.UserConfig.Keybindings.Repeat = []string{}
	if got := m.effectiveItems(k, k.Path); len(got) != 0 {
		t.Fatalf("An empty list now contains %v.", got)
	}
}
