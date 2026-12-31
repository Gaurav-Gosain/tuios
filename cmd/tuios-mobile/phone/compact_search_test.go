package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestCompactSearch(t *testing.T) {
	r := serverPhone(t)
	r.Resize(360, 640)
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.SetInsets(24, 0, 16, 0)
	r.Key(ui.Ctrl|ui.Shift, ui.KeyF)
	r.settle()
	r.Type("server")
	r.settle()
	r.tap("Previous match")
	var end float32
	for _, name := range []string{"Copy match", "Previous match", "Next match", "Close the search"} {
		b := r.box(name)
		if b.X < end+8 || b.W < 44 || b.X+b.W > 360 {
			t.Errorf("%s at %v after %g", name, b, end)
		}
		end = b.X + b.W
	}
	r.tap("Copy match")
	if r.Clipboard() != "server" {
		t.Error("The wrong match was copied.")
	}
}
