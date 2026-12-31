package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func TestLockedCardFits(t *testing.T) {
	r := theBoard(t, smallPages[0].device, func(b *phonetest.Backend) {
		b.Machines[0].Rights = phone.Rights{May: map[string]bool{"write": false, "open": false}, Table: "[hosts.my-phone]"}
	})
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	c := r.starts("Answer: Fix the upload test").UnclippedBounds
	if c.Y+c.H > r.box("Home").Y {
		t.Errorf("The card at %v extends under the tabs.", c)
	}
	r.tap("More for Fix the upload test that fails now and then")
	r.shows("devbox does not let this device change its cards.")
}
