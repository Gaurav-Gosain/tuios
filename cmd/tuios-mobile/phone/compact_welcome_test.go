package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func TestCompactWelcome(t *testing.T) {
	r := openSet(t, smallPages[0].device, newLens("").hooks(), phone.Settings{ChooseMode: true}, func(b *phonetest.Backend) { b.Machines = nil })
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	for _, name := range []string{"Terminals and agents", "Only terminals"} {
		v, ok := r.AccessNamed(name)
		if !ok || v.Bounds.H < v.UnclippedBounds.H-1 || v.Bounds.H < 44 {
			t.Errorf("%s at %v of %v", name, v.Bounds, v.UnclippedBounds)
		}
	}
	if err := r.Click("Only terminals"); err != nil {
		t.Fatal(err)
	}
	r.settle()
	r.noAgents()
}
