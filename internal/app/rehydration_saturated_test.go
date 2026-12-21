package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"tuios.dev/vt"
)

func TestSaturatedSwitchWithHiddenOutput(t *testing.T) {
	r := newRig(t, 1)
	if !r.client.HasFeature(session.FeatureRemoteHistory) {
		t.Skip("this backend does not number its history")
	}
	w := r.win(0)
	r.feedPTY(w.PTYID, `i=1; while [ $i -le 10200 ]; do echo "line $i"; i=$((i+1)); done; echo F""ULL`, "FULL")
	r.settle()
	w.RLockIO()
	n := w.Terminal.ScrollbackLen()
	w.RUnlockIO()
	if n != vt.DefaultScrollbackSize {
		t.Fatalf("before hiding the pane: got %d history lines, want a full ring", n)
	}

	r.m.SwitchToWorkspace(2)
	r.feedPTY(w.PTYID, `i=1; while [ $i -le 100 ]; do echo "hidden $i"; i=$((i+1)); done; echo D""ONE`, "DONE")
	r.m.SwitchToWorkspace(1)
	r.settle()
	compareSides(t, r, w.PTYID)
	w.RLockIO()
	n = w.Terminal.ScrollbackLen()
	w.RUnlockIO()
	if n != vt.DefaultScrollbackSize {
		t.Fatalf("after catching up: local ring holds %d rows, want %d", n, vt.DefaultScrollbackSize)
	}

	state, _, _, err := r.m.fetchPaneSnapshot(w, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Unpack(); err != nil {
		t.Fatal(err)
	}
	if got := len(state.Scrollback); got != 0 {
		t.Fatalf("an idle resnapshot carried %d history rows", got)
	}
}

// TestSaturatedSwitchNoResize isolates the workspace-switch route over a pane
// whose scrollback cap is already full, with no resize anywhere. If the two
// copies come back offset here, the shift the resized-while-producing shape
// reports is a property of priming a saturated survivor, not of the resize
// ordering that shape exists to test.
func TestSaturatedSwitchNoResize(t *testing.T) {
	r := newRig(t, 1)
	ptyID := r.win(0).PTYID
	r.feedPTY(ptyID, `printf 'SA''T-READY\n'`, "SAT-READY")
	r.feedPTY(ptyID, `A=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA; `+
		`i=1; while [ $i -le 20000 ]; do echo "SAT-$i-$A$A$A$A-END"; i=$((i+1)); done; `+
		`echo SAT-""DONE`, "SAT-DONE")
	r.settle()

	r.m.SwitchToWorkspace(2)
	r.m.SwitchToWorkspace(1)

	r.settle()
	r.converge(ptyID)
	compareSides(t, r, ptyID)
}
