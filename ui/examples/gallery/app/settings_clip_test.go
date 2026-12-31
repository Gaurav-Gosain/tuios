package app

import (
	"testing"

	"tuios.dev/ui"
)

func TestDisplayNameClipboardActions(t *testing.T) {
	d := newSettingsDemo().(*settingsDemo)
	name := d.name.Value()
	d.Update(ui.Key("ctrl+a"))
	if got := d.Update(ui.Key("ctrl+c")); got.Kind != ui.Copy || got.Text != name {
		t.Fatalf("copy gave %+v", got)
	}
	d.Update(ui.Key("ctrl+a"))
	if got := d.Update(ui.Key("ctrl+x")); got.Kind != ui.Cut || got.Text != name || d.name.Value() != "" {
		t.Fatalf("cut gave %+v", got)
	}
	if got := d.Update(ui.Key("ctrl+v")); got.Kind != ui.Paste {
		t.Fatalf("paste gave %+v", got)
	}
}
