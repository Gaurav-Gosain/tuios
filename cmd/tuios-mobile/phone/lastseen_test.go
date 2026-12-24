package phone_test

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

// TestLastSeenSurvivesARestart: the app says when a machine last answered, also
// after a start without any answer. It forgets the time with the machine.
func TestLastSeenSurvivesARestart(t *testing.T) {
	kept := map[string][]byte{}
	hooks := phone.Hooks{
		Kept: func(n string) []byte { return kept[n] },
		Keep: func(n string, data []byte) error { kept[n] = data; return nil },
	}
	start := func(b *phonetest.Backend) *rig {
		a := phone.New(b, hooks, phone.Settings{})
		a.Now = func() time.Time { return phonetest.Now }
		tt := ui.NewTesterWith(a.View, aPhone.w, aPhone.h, ui.TesterOptions{})
		t.Cleanup(tt.Close)
		r := &rig{Tester: tt, t: t, a: a, b: b}
		r.settle()
		return r
	}
	seen := []time.Time{phonetest.Now.Add(-10 * time.Minute), phonetest.Now.AddDate(0, 0, -1), {}}
	b := phonetest.New()
	for i := range b.Machines {
		b.Machines[i].Seen = seen[i]
	}
	r := start(b)
	r.hides("Last seen")

	b = phonetest.New()
	for i := range b.Machines {
		b.Machines[i] = phonetest.Down(b.Machines[i])
	}
	r = start(b)
	r.tap("New")
	r.sees("No machine answers now. Start one, then try again. Your text stays here.")
	r.sees("Last seen " + seen[0].Format("15:04"))
	r.sees("Last seen yesterday, " + seen[1].Format("15:04"))
	r.sees("Not connected")

	b = phonetest.New()
	b.Machines = b.Machines[1:]
	start(b)
	b = phonetest.New()
	downAt(0)(b)
	r = start(b)
	r.machine("devbox")
	r.sees("devbox does not answer")
	r.hides("Last seen " + seen[0].Format("15:04"))
}
