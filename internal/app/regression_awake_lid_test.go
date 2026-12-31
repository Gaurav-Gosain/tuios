package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestKeepAwakeTooltipDropsOldPowerSourceAfterRelease(t *testing.T) {
	p := session.KeepAwakePayload{Mode: config.KeepAwakeBusy, OS: "darwin", Power: "ac", Held: true}
	if awakeLidLine(p) == "" {
		t.Fatal("The active hold lost its lid message.")
	}
	p.Held = false
	for _, power := range []string{"ac", "battery"} {
		p.Power = power
		if s := awakeLidLine(p); s != "" {
			t.Fatalf("After release the tooltip still says %q.", s)
		}
	}
}
