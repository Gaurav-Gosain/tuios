package phone

import (
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestTheScreenStaysOnForWork follows one conversation: the screen stays on after
// a touch and while the agent works, and turns off as always in each other case.
func TestTheScreenStaysOnForWork(t *testing.T) {
	on, low, holds := false, false, 0
	r := askAppWith(t, 393, 852, Hooks{KeepOn: func(v bool) { on = v; holds++ }, LowBattery: func() bool { return low }})
	agent := func(state string) {
		r.set(func(m *Machine) {
			m.State.Agents = []dc.Agent{{Window: "w1", Session: "web", Name: "reader", Harness: "claude-code", State: state}}
		})
		r.settle()
	}
	is := func(what string, want bool) {
		t.Helper()
		if on != want {
			t.Fatalf("%s: on is %v", what, on)
		}
	}
	long := func() { r.pass(awakeFor + awakeLook + time.Second) }
	agent(dc.AgentWorking)
	is("Home with an agent at work", false)
	r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1", Title: "reader", Harness: "claude-code"}, false)
	r.settle()
	long()
	is("its conversation while it works", true)
	was := holds
	r.settle()
	if holds != was {
		t.Errorf("the app told the device %d times more", holds-was)
	}
	agent(dc.AgentIdle)
	is("an agent at rest, long after a touch", false)
	r.tap("Conversation menu")
	is("a touch", true)
	long()
	is("two minutes after the touch", false)
	agent(dc.AgentWorking)
	is("work again", true)
	r.a.SetAway(true)
	r.settle()
	is("out of sight", false)
	r.a.SetAway(false)
	r.settle()
	is("back", true)
	low = true
	r.pass(awakeLook + time.Second)
	is("a low battery", false)
	low = false
	r.pass(awakeLook + time.Second)
	is("a charged battery", true)
	r.a.Set(func(x *Settings) { x.NoAwake = true })
	r.settle()
	r.a.Redraw()
	r.settle()
	is("the switch off", false)
}

// TestAFirstPressEnds: a request that needs two presses needs both again after
// the person left it, left the app, or waited.
func TestAFirstPressEnds(t *testing.T) {
	const w, h = 393, 852
	it := heldBash("r1", "echo one")
	it.Risk = []string{"outside the worktree"}
	for name, leave := range map[string]func(*askRig){
		"back": func(r *askRig) { r.a.back() },
		"away": func(r *askRig) { r.a.SetAway(true); r.settle(); r.a.SetAway(false) },
		"wait": func(r *askRig) { r.pass(againFor + time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			r := askApp(t, w, h, it)
			r.b.approval = dc.Approval{Target: "echo one"}
			r.openItem("a1")
			r.until("the command", func() bool { return r.HasText("echo one") })
			r.settle()
			r.allow(w, h)
			r.tap("Allow once")
			r.at(pressAgain)
			leave(r)
			r.settle()
			r.openItem("a1")
			r.settle()
			r.allow(w, h)
			r.tap("Allow once")
			r.at(pressAgain)
			r.answers()
		})
	}
}
