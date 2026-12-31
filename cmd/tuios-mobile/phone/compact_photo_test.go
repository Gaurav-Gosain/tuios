package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

func TestCompactPhoto(t *testing.T) {
	pic := pngOf(t, 320, 240)
	p := plusAt(t, smallPages[0].device, phone.Hooks{Pick: func(int) ([][]byte, error) { return [][]byte{pic}, nil }, Dictate: func() (string, error) { return "", nil }})
	p.SetPreferences(ui.Preferences{TextScale: 2})
	p.talk()
	p.tap(talkField)
	p.Type("Check this.")
	p.settle()
	p.tap("Add photos")
	p.until("the attachment", func() bool { return p.named("Remove the picture") })
	if p.named("Add photos") || !p.named(plusName) {
		t.Fatal("The attachment controls changed.")
	}
	p.sees("Check this.")
}
