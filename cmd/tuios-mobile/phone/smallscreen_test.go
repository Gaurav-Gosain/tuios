package phone_test

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

var aSmallPhone = device{"small", 320, 568, 20, 0, 0, 0}

func TestFirstStartPutsScanBeforeManualSetup(t *testing.T) {
	r := openWith(t, aPhone, newLens("").hooks(), func(b *phonetest.Backend) { b.Machines = nil })
	scan, manual := r.box("Scan the code"), r.starts("Type an address").Bounds
	if scan.H < 44 || manual.H < 44 || scan.Y+scan.H > manual.Y {
		t.Fatalf("Scan at %v, manual setup at %v", scan, manual)
	}
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	overTabs(t, r, "Scan the code", aPhone.h)
}

func overTabs(t *testing.T, r *rig, name string, high float32) {
	t.Helper()
	i, ok := r.AccessNamed(name)
	if !ok {
		t.Errorf("no %s: %q", name, r.Texts())
		return
	}
	tab, _ := r.AccessByRole(ui.RoleTab, "Home")
	end := high
	if tab.Bounds.H > 0 {
		end = tab.Bounds.Y
	}
	if b := i.Bounds; b.H < 44 || b.H < i.UnclippedBounds.H-1 || b.Y+b.H > end {
		t.Errorf("%s is at %v, and the tabs start at %v", name, b, end)
	}
}

// TestTheNextStepShowsOnASmallPhone: the button of the next step is on the screen
// without a scroll, at the first start and in each step of a pairing.
func TestTheNextStepShowsOnASmallPhone(t *testing.T) {
	for _, scale := range []float32{1, 1.3} {
		size := func(r *rig) {
			r.SetPreferences(ui.Preferences{TextScale: scale})
			r.settle()
		}
		r := openWith(t, aSmallPhone, newLens("").hooks(), func(b *phonetest.Backend) { b.Machines = nil })
		size(r)
		overTabs(t, r, "Scan the code", aSmallPhone.h)

		p := &pairing{hold: make(chan struct{})}
		r = pairRig(t, aSmallPhone, newLens("tuios://pair?x").hooks(), p)
		size(r)
		r.waits("482 913")
		overTabs(t, r, "Cancel", aSmallPhone.h)
	}
}

// TestViewOnlyChangesNoSize: a device that may only read a pane gets no switch
// that needs the right to write.
func TestViewOnlyChangesNoSize(t *testing.T) {
	r := openPane(t, aPhone, "w1", func(b *phonetest.Backend) { b.Machines[0].Rights = allows("list") })
	r.press("Pane menu")
	r.pass(time.Second)
	r.press("View, 100%")
	r.pass(time.Second)
	r.sees("Text size")
	r.hides("Fit the pane to this device")
}

// TestStopStandsApart: Stop on the keys has the width of a finger and room beside
// the arrow, on the smallest phone too.
func TestStopStandsApart(t *testing.T) {
	r := openPane(t, aSmallPhone, "w1", func(b *phonetest.Backend) { b.Machines[0].State.Agents[0].State = dc.AgentWorking })
	stop, _ := r.AccessNamed("Stop")
	right, _ := r.AccessNamed("Right")
	if stop.Bounds.W < 44 || stop.Bounds.X-right.Bounds.X-right.Bounds.W < 5 {
		t.Errorf("Stop is at %v, and Right at %v", stop.Bounds, right.Bounds)
	}
}

// TestChangesGoWithThePatch: when the machine has no change of the file any more,
// the page goes back to the file.
func TestChangesGoWithThePatch(t *testing.T) {
	r := open(t, aPhone)
	r.walk("More", "Files", "web", "Changed", "token.go", "Changes")
	clear(r.f.Patch)
	r.walk("More for token.go", "Read it again")
	r.until("the file", func() bool {
		_, tab := r.AccessByRole(ui.RoleTab, "Changes")
		return !tab
	})
	r.hides("The change starts")
	if r.HasText("git says that the file changed, and shows no lines of it.") {
		t.Error("the page stays at the change")
	}
}

// TestAnAppOutOfSightReadsNothing: a conversation that goes on while the app is
// out of sight is read when the person is back.
func TestAnAppOutOfSightReadsNothing(t *testing.T) {
	r := open(t, aPhone)
	phone.Pages()["talk"](r.a)
	r.until("the conversation is read", func() bool { return len(r.called("transcript")) > 0 })
	r.settle()
	was := len(r.called("transcript"))
	r.a.SetAway(true)
	r.settle()
	r.b.Machines[0].State.Grown = map[string]uint64{"w1": 900}
	r.a.Redraw()
	r.settle()
	if n := len(r.called("transcript")); n != was {
		t.Fatalf("%d reads out of sight", n-was)
	}
	r.a.SetAway(false)
	r.until("the conversation is read", func() bool { return len(r.called("transcript")) > was })
}
