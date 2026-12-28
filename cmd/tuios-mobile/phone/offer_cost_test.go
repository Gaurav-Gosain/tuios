package phone

import (
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestFreshStartChoicesKeepThePage(t *testing.T) {
	a := New(&artBackend{}, Hooks{}, Settings{})
	now := time.Now()
	a.Now = func() time.Time { return now }
	a.snap.Machines = []Machine{{Name: "dev", Status: dc.TransportStatus{State: dc.TransportUp}}}
	for _, o := range []*offer{{loading: true}, {at: now}} {
		a.form.offers["dev"] = o
		ver := a.ver.Peek()
		a.readOffers()
		if n := a.ver.Peek() - ver; n != 0 {
			t.Errorf("The app changed with a current or pending offer. The version increased by %d.", n)
		}
	}
}
