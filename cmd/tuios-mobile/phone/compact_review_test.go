package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func TestCompactReview(t *testing.T) {
	for _, scale := range []float32{1, 2} {
		r := openReview(t, smallPages[0].device, 0, phonetest.Added("token.go", 1, 14))
		r.SetPreferences(ui.Preferences{TextScale: scale})
		r.settle()
		r.press("Added line 2: text 2 of token.go")
		r.press("Write note")
		r.Type("Keep the old format.")
		r.settle()
		for _, name := range []string{"Discard", "Save note", "Send note"} {
			b := r.box(name)
			if b.W < 44 || b.H < 44 || b.X+b.W > 360 {
				t.Errorf("%s at %v", name, b)
			}
		}
		r.press("Send note")
		r.until("send one note", func() bool { return len(r.arrived()) == 1 })
	}
}
