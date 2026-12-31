package app

import (
	"testing"

	"tuios.dev/ui"
)

func TestPrivacyClickOutsideRows(t *testing.T) {
	d := newSettingsDemo().(*settingsDemo)
	d.setGroup(3)
	f := ui.NewFrame(120, 40, Fitted(0, 0))
	f.Begin(ShotTime)
	d.Draw(f, f.Rect())
	f.End()
	top := d.rows[0]
	before := d.flags
	d.Update(ui.Click(top.X+3, top.Y-1))
	if d.flags != before || d.cleared || !d.saved.IsZero() {
		t.Fatal("a click above the rows changed the privacy settings")
	}
	d.Update(ui.Click(top.X+3, top.Y+1))
	before[flagUsage] = !before[flagUsage]
	if d.flags != before || d.cleared {
		t.Fatal("a click on Usage data must change only that option")
	}
}
