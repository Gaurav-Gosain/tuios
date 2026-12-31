package app

import (
	"testing"
	"time"
	"tuios.dev/ui"
)

func TestMusicArrowKeys(t *testing.T) {
	d := newMusicDemo().(*musicDemo)
	d.Update(ui.Key("space"))
	pos, volume := d.pos, d.volume.Value
	d.Update(ui.Key("right"))
	d.Update(ui.Key("down"))
	if d.pos != pos+5*time.Second || d.cursor != 1 || d.volume.Value != volume {
		t.Fatalf("Got position %v, row %d and volume %g.", d.pos, d.cursor, d.volume.Value)
	}
	d.Update(ui.Key("left"))
	d.Update(ui.Key("up"))
	d.Update(ui.Key("+"))
	if d.pos != pos || d.cursor != 0 || d.volume.Value != volume+5 {
		t.Fatalf("Got position %v, row %d and volume %g.", d.pos, d.cursor, d.volume.Value)
	}
}
