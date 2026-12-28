package phone_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// busyHelpers opens the list of n helpers. news gives each of them other work, as
// a machine reports it many times in a minute.
func busyHelpers(t *testing.T, n int, prep ...func(*phonetest.Backend)) (r *rig, news func()) {
	t.Helper()
	r = openBilling(t, thePhone, 1, append(prep, func(b *phonetest.Backend) { b.AddCrew(n) })...)
	for _, i := range r.AccessAll() {
		if strings.HasPrefix(i.Name, fmt.Sprint(n, " helpers")) || strings.HasSuffix(i.Name, "at work") {
			r.tap(i.Name)
			break
		}
	}
	r.settle()
	if !r.HasText("Helpers") {
		t.Fatalf("no list: %q", r.Texts())
	}
	turn := 0
	return r, func() {
		turn++
		st := &r.b.Machines[0].State
		agents := append([]dc.Agent(nil), st.Agents...)
		for i := range agents {
			ag := &agents[i]
			if ag.Parent != nil && ag.State == dc.AgentWorking {
				ag.Message = fmt.Sprint("Reading file ", turn)
			}
			list := append([]dc.SubagentInfo(nil), ag.SubagentList...)
			for j := range list {
				list[j].Now = fmt.Sprint("Reading page ", turn)
			}
			ag.SubagentList = list
		}
		r.b.Change(func() { st.Agents = agents })
		r.a.Redraw()
	}
}

// TestAHelperKeepsItsRow: a helper that tells what it does now keeps its row. A
// button that a finger holds still acts, and the new words show.
func TestAHelperKeepsItsRow(t *testing.T) {
	k := &keysSent{}
	r, news := busyHelpers(t, 16, k.on)
	i, ok := r.AccessNamed("Stop parser-tests")
	if !ok {
		t.Fatalf("no Stop: %q", r.Texts())
	}
	at := ui.Point{X: i.Bounds.X + i.Bounds.W/2, Y: i.Bounds.Y + i.Bounds.H/2}
	r.FingerDown(at)
	r.Advance(50 * time.Millisecond)
	news()
	r.Advance(50 * time.Millisecond)
	if !r.HasText("Reading file 1") || !r.HasText("Reading page 1") {
		t.Fatalf("the new words do not show: %q", r.Texts())
	}
	r.FingerUp(at)
	r.settle()
	r.until("the key", func() bool { return k.all() != "" })
	if got := k.all(); got != "Escape true" {
		t.Errorf("the machine got %q", got)
	}
}

// TestScrollBusyHelpers scrolls the list while each of 16 helpers tells something
// new in each eighth frame. No row is made again for that.
func TestScrollBusyHelpers(t *testing.T) {
	r, news := busyHelpers(t, 16)
	news()
	r.settle()
	before := r.Stats()
	for i := range 240 {
		dy := float32(-12)
		if i/30%2 == 1 {
			dy = 12
		}
		if i%8 == 0 {
			news()
		}
		r.Scroll(ui.Point{X: 200, Y: 600}, 0, dy)
		r.Advance(8 * time.Millisecond)
	}
	if made := r.Stats().Made - before.Made; made > 16 {
		t.Errorf("30 updates made %d elements", made)
	}
}
