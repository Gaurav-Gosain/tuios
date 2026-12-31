package phone_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

func TestCompactPlace(t *testing.T) {
	r := open(t, smallPages[0].device)
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.a.OpenAlert(*phone.BuildInbox(r.b.Machines, "").Decision)
	r.shows("Allow once")
	r.settle()
	for _, text := range r.Texts() {
		if strings.Contains(text, "web on devbox") {
			box, ok := r.Find(text)
			if !ok || box.W < 260 || box.H > 46 {
				t.Errorf("Location %q at %v", text, box)
			}
			r.Advance(phone.AskSettle)
			r.tap("Allow once")
			r.until("allow", func() bool { return r.did("decide") })
			return
		}
	}
	t.Fatal(r.Texts())
}
