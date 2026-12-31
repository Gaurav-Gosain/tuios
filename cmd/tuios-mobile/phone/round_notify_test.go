package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

func TestNotifyFromMore(t *testing.T) {
	asked := 0
	r := openSet(t, smallPages[0].device, phone.Hooks{AskNotify: func() { asked++ }, PushStatus: func() string { return "On" }}, phone.Settings{})
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	r.tap("More")
	if err := r.Click("Notifications, Off"); err != nil {
		t.Fatal(err)
	}
	r.settle()
	r.flip("An agent needs your answer")
	r.flip("Also while the app is closed")
	if asked != 1 || !r.a.Settings().PushClosed {
		t.Error("The notification choices did not take effect.")
	}
}
