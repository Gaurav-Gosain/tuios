package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func addMachines(n int, up bool) func(*phonetest.Backend) {
	return func(b *phonetest.Backend) { b.AddMachines(n, up) }
}

// TestManyMachinesAwayKeepOneRow: 40 machines that are away take no more of
// Home than 2 do, and a press shows them all.
func TestManyMachinesAwayKeepOneRow(t *testing.T) {
	top := map[int]float32{}
	for _, n := range []int{2, 40} {
		r := open(t, aPhone, addMachines(n, false))
		top[n] = r.starts("Allow once").Bounds.Y
		if n == 2 {
			continue
		}
		r.tap("40 machines not connected")
		r.sees("Try again")
		r.tap("host-1 does not answer")
		r.sees("Start host-1, then try again.")
		r.hides("host-2 does not answer")
	}
	if top[2] != top[40] {
		t.Errorf("the answer is at %.0f with 2 machines away, and at %.0f with 40", top[2], top[40])
	}
}

func TestMoreShowsWorkUnderManyMachines(t *testing.T) {
	r := open(t, aPhone, addMachines(40, true))
	r.tap("More")
	if at := r.starts("Board").Bounds; at.Y > aPhone.h {
		t.Errorf("Board is at %.0f, below the window", at.Y)
	}
	r.hides("host-40")
	r.tap("Show all 43 machines")
	r.sees("host-40")
	r.hides("Show all 43 machines")
}

func TestBoardKeepsOneLineForManyMachinesAway(t *testing.T) {
	r := theBoard(t, aPhone, addMachines(40, false))
	r.shows("Cards of 40 machines are missing or old")
	r.shows("Refresh the login before it ends")
	r.hides("host-2 does not answer.")
	r.tap("Cards of 40 machines are missing or old")
	r.sees("host-2 does not answer.")
}

func TestNewOffersAFewMachines(t *testing.T) {
	r := openNew(t, aPhone, addMachines(40, true), func(b *phonetest.Backend) {
		has := b.On["agent-readiness"]
		b.On["agent-readiness"] = func(m string, p map[string]any) (any, error) {
			if m == "devbox" {
				return map[string]any{}, nil
			}
			return has(m, p)
		}
	})
	r.shows("Another machine")
	r.sees("Use laptop")
	r.sees("Use build-01")
	r.hides("Use host-1")
	r.tap("Another machine")
	r.sees("All folders on host-1")
}
