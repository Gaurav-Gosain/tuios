package phone_test

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

// TestStartStaysOnItsMachine: the machine goes away while a finger is on Start.
// The agent starts on no other machine, and Start works again when the machine
// is back.
func TestStartStaysOnItsMachine(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			var on []string
			r := openNew(t, d, func(b *phonetest.Backend) {
				start := b.On["start-agent"]
				b.On["start-agent"] = func(m string, p map[string]any) (any, error) {
					on = append(on, m+" "+p["cwd"].(string))
					return start(m, p)
				}
			})
			r.shows("62% left. Full again at 18:00.")
			r.write(newField, "Fix devbox")
			p := middle(r.box("Start"))
			r.Press(p, 0)
			r.Frame()
			var was phone.Machine
			r.b.Change(func() { was, r.b.Machines[0] = r.b.Machines[0], phonetest.Down(r.b.Machines[0]) })
			r.a.Redraw()
			r.Advance(50 * time.Millisecond)
			r.Release(p)
			r.settle()
			r.shows("devbox does not answer. Wait for it, or choose another folder.")
			if len(on) > 0 {
				t.Fatalf("Start for devbox went to %q", on)
			}
			r.b.Change(func() { r.b.Machines[0] = was })
			r.a.Redraw()
			r.until("Start is on", func() bool { i, ok := r.AccessNamed("Start"); return ok && !i.Disabled })
			r.tap("Start")
			r.until("the agent starts", func() bool { return len(on) == 1 })
			if on[0] != "devbox /home/me/src/web" {
				t.Errorf("started on %q", on)
			}
		})
	}
}

// TestAnotherMachineTakesOneTouch: New offers the machines that answer when the
// chosen one does not, and only a touch changes the machine.
func TestAnotherMachineTakesOneTouch(t *testing.T) {
	var calls []caught
	r := openNew(t, aPhone, func(b *phonetest.Backend) { catch(b, "start-agent", &calls) })
	r.shows("62% left. Full again at 18:00.")
	r.write(newField, "Fix it")
	r.b.Change(func() { r.b.Machines[0] = phonetest.Down(r.b.Machines[0]) })
	r.a.Redraw()
	r.shows("Use laptop")
	r.tap("Use laptop")
	r.until("Start is on", func() bool { i, ok := r.AccessNamed("Start"); return ok && !i.Disabled })
	r.tap("Start")
	r.until("the agent starts", func() bool { return len(calls) == 1 })
}
