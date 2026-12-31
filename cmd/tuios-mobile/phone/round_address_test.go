package phone_test

import (
	"errors"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func TestAddressAboveKeys(t *testing.T) {
	r := open(t, smallPages[0].device, func(b *phonetest.Backend) {
		b.OnAdd = func(string, string) (string, error) { return "", errors.New("Check the address.") }
	})
	r.walk("More", "Add a machine", "Type an address")
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	r.into("Address", "studio.local")
	r.SetInsets(24, 0, 336, 0)
	r.settle()
	r.over(304, "Address", "Connect")
	r.into("User", "me")
	r.settle()
	r.over(304, "User", "Connect")
	r.tap("Connect")
	r.until("address request", func() bool { return r.did("add") })
	r.sees("Check the address.")
	r.settle()
	r.over(304, "User", "Connect")
	if got := r.called("add"); len(got) != 1 || got[0] != "studio.local me" {
		t.Fatal(got)
	}
}
