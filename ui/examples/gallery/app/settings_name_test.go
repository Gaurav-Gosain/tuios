package app

import (
	"testing"

	"tuios.dev/ui"
)

func TestDisplayNameKeys(t *testing.T) {
	d := newSettingsDemo().(*settingsDemo)
	d.name.SetValue("")
	for _, k := range []string{"j", "k"} {
		d.Update(ui.Key(k))
	}
	if d.group != 0 || d.cur != 0 || d.name.Value() != "jk" {
		t.Fatalf("group %d, row %d, name %q", d.group, d.cur, d.name.Value())
	}
	d.Update(ui.Key("down"))
	if d.cur != 1 {
		t.Fatal("Down did not move to Start page")
	}
	d.Update(ui.Key("]"))
	if d.group != 1 {
		t.Fatal("] did not move to Appearance")
	}
}
