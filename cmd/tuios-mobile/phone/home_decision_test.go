package phone

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func smallDecision(t *testing.T) *askRig {
	t.Helper()
	r := askApp(t, 320, 568, heldBash("check", "ls private"))
	r.SetInsets(20, 0, 0, 0)
	r.SetPreferences(ui.Preferences{TextScale: 1.6})
	r.settle()
	return r
}

func TestHomeShowsBothAnswersAboveTabs(t *testing.T) {
	r := smallDecision(t)
	edge := r.at("Projects").Bounds.Y
	for _, name := range []string{"Reject", "Allow once"} {
		b := r.at(name).Bounds
		if min(b.H, b.W) < touch || b.Y+b.H > edge {
			t.Errorf("%s at %v meets the tabs at %g", name, b, edge)
		}
	}
}

func TestHomeReceiptLeavesNextCommandVisible(t *testing.T) {
	r := smallDecision(t)
	r.items()
	r.settle()
	r.a.say("Allowed once for manual", nil)
	r.settle()
	r.items(otherAgent(heldBash("next", "ls private")))
	r.settle()
	box, ok := r.Find("Allowed once for manual")
	if !ok {
		t.Fatal("missing confirmation")
	}
	cmd, ok := r.Find("ls private")
	if !ok {
		t.Fatal("missing command")
	}
	if box.Y+box.H > cmd.Y {
		t.Errorf("confirmation at %v covers the next decision at %v", box, cmd)
	}
}

func TestHomeWaitsForConnectionBeforeReportingCounts(t *testing.T) {
	r := askApp(t, 320, 568)
	r.set(func(m *Machine) { m.State.Agents = nil })
	r.link(dc.TransportConnecting, 0)
	r.settle()
	if !r.HasText("Checking for questions") || !r.HasText("Show agents") || r.HasText("No questions") || r.HasText("0\u00a0at\u00a0work") || r.HasText("0 at work") {
		t.Fatalf("unknown counts: %q", r.Texts())
	}
	r.link(dc.TransportUp, 1)
	r.settle()
	if !r.HasText("What do you need done?") {
		t.Fatalf("after reconnect: %q", r.Texts())
	}
}

func TestTabletReceiptLeavesAgentVisible(t *testing.T) {
	r := askApp(t, 1024, 768, heldBash("check", "ls private"))
	r.SetInsets(24, 0, 20, 0)
	r.SetPreferences(ui.Preferences{TextScale: 1.6})
	r.settle()
	r.a.say("Allowed once for manual", nil)
	r.settle()
	box, ok := r.Find("Allowed once for manual")
	search := r.at("Search").Bounds
	if !ok || box.X < railWidth || box.X+box.W > railWidth+r.a.listWidth() || box.Y < search.Y+search.H {
		t.Errorf("confirmation at %v reaches the detail pane or the list heading", box)
	}
}
