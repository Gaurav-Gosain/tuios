package phone_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func downAt(i int) func(*phonetest.Backend) {
	return func(b *phonetest.Backend) { b.Machines[i] = phonetest.Down(b.Machines[i]) }
}

func allDown(b *phonetest.Backend) {
	for i := range b.Machines {
		downAt(i)(b)
		b.Machines[i].NoRoute = true
		b.Machines[i].State.Refreshed = phonetest.Now.Add(-4 * time.Minute)
	}
}

func (r *rig) machine(name string) {
	r.t.Helper()
	r.tap("More")
	r.a.OpenMachine(name)
	r.settle()
}

// TestTheMachinePageCountsAgentsAsMoreDoes: a terminal is no agent, on the
// page of the machine as in its row, and a tablet shows the whole page at once.
func TestTheMachinePageCountsAgentsAsMoreDoes(t *testing.T) {
	r := open(t, aTablet)
	m := &r.b.Machines[0]
	m.State.Agents = []dc.Agent{{Window: "w1", Session: "web", Name: "reader", Harness: "claude-code", State: dc.AgentIdle}, {Window: "w2", Session: "web", Name: "zsh"}, {Window: "w3", Session: "web", Name: "zsh"}}
	m.Status.DaemonVersion = "dev"
	m.Rights.May = map[string]bool{"list": true, "write": true, "open": true, "respond": true, "mail": true, "transcripts": true, "preview": true}
	r.a.Redraw()
	r.tap("More")
	r.starts("devbox, 1 agent, ")
	r.a.OpenMachine("devbox")
	r.settle()
	r.sees("Test build")
	r.hides("3")
	if b, size := r.starts("Forget this machine").Bounds, aTablet.h; b.Y+b.H > size {
		t.Errorf("Forget this machine ends at %v on a screen of %v", b.Y+b.H, size)
	}
}

// TestPagesOfOneColumnShareAPlace: on a tablet, a page with one column stands
// in the middle, as the pages to pair and to sign in do. No part of it is as
// wide as the window.
func TestPagesOfOneColumnShareAPlace(t *testing.T) {
	r := open(t, aTablet)
	r.a.OpenMachine("laptop")
	r.settle()
	forget := r.starts("Forget this machine").Bounds
	r.back()
	r.a.OpenPair()
	r.settle()
	address := r.starts("Type an address").Bounds
	if address.W > 600 || address.X != forget.X {
		t.Errorf("Type an address is at %v and %v wide. Forget this machine is at %v", address.X, address.W, forget.X)
	}
	if right := aTablet.w - address.X - address.W; right > address.X {
		t.Errorf("the column has %v at its left and %v at its right", address.X, right)
	}
}

// TestLongPressOnAMachine: the menu offers what the person does with a
// machine. Try again is there only while the machine is away, and Forget asks
// before it forgets.
func TestLongPressOnAMachine(t *testing.T) {
	r := open(t, aPhone)
	r.tap("More")
	r.hold(mid(r.starts("laptop, ").Bounds))
	r.sees("Copy the address")
	r.hides("Try again")
	r.tap("Forget this machine")
	r.sees("Forget laptop?")
	if got := r.called("forget"); len(got) != 0 {
		t.Fatalf("forgot %q with no question", got)
	}
	r.tap("Cancel")
	downAt(1)(r.b)
	r.a.Redraw()
	r.settle()
	r.hold(mid(r.starts("laptop, ").Bounds))
	r.tap("Try again")
	if got := r.called("retry"); len(got) != 1 || got[0] != "laptop" {
		t.Fatalf("retried %q", got)
	}
}

// TestConnectedOverShowsOnlyWhileConnected: the page names the address in use,
// and a machine that is away uses none.
func TestConnectedOverShowsOnlyWhileConnected(t *testing.T) {
	r := open(t, aPhone)
	r.machine("laptop")
	r.sees("SSH, 192.168.1.20:22")
	downAt(1)(r.b)
	r.a.Redraw()
	r.settle()
	r.hides("Connected over")
	r.sees("laptop does not answer")
	r.sees("Start laptop, then try again.")
	r.sees("laptop.example.ts.net:22")
}

// TestRetryShowsProgressUntilTheLinkRecovers: a retry that fails at once still
// shows for a second, and one that works takes the card away.
func TestRetryShowsProgressUntilTheLinkRecovers(t *testing.T) {
	r := open(t, aPhone, downAt(0))
	r.machine("devbox")
	if err := r.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	r.Frame()
	r.sees("Connecting")
	if err := r.Click("Connecting"); err == nil {
		r.Frame()
	}
	if got := r.called("retry"); len(got) != 1 || got[0] != "devbox" {
		t.Fatalf("retried %q", got)
	}
	r.Advance(2 * time.Second)
	r.tap("Try again")
	if got := r.called("retry"); len(got) != 2 {
		t.Fatalf("retried %q", got)
	}
	r.b.Machines[0].Status.State = dc.TransportUp
	r.a.Redraw()
	r.settle()
	r.hides("Try again")
	r.hides("Connecting")
	r.sees("Connected")
}

func TestForgetNeedsConfirmation(t *testing.T) {
	r := open(t, aPhone)
	r.machine("laptop")
	r.tap("Forget this machine")
	r.tap("Cancel")
	if len(r.called("forget")) != 0 {
		t.Fatal("Cancel lost the machine")
	}
	r.sees("192.168.1.20:22")
	r.tap("Forget this machine")
	r.tap("Forget")
	r.until("the page stays", func() bool { return r.HasText("Search all actions") })
	if got := r.called("forget"); len(got) != 1 || got[0] != "laptop" {
		t.Fatalf("forgot %q", got)
	}
}

func TestAFailedForgetStays(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) { b.Fail = phonetest.ErrOffline })
	r.machine("laptop")
	r.tap("Forget this machine")
	r.tap("Forget")
	r.until("no reason", func() bool { return r.HasText("Could not forget laptop. Try again.") })
	r.sees("192.168.1.20:22")
}

// TestMachineShowsItsRights: the page lists what this device may do there, and
// a right that is missing leads to the line to change.
func TestMachineShowsItsRights(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) { b.Machines[0].Rights = allows("list", "mail") })
	r.machine("devbox")
	for _, words := range []string{"What this device may do", "See terminals and agents", "Type in terminals or change them", "Yes", "No"} {
		r.sees(words)
	}
	r.tap("Start programs, No")
	r.sees("devbox does not let this device start programs.")
}

// TestHomeBeforeTheFirstMachine: Home is the next step alone, on a tablet too.
func TestHomeBeforeTheFirstMachine(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d, func(b *phonetest.Backend) { b.Machines = nil })
			r.sees("Connect a machine")
			r.sees("tuios pair")
			r.hides("Open an agent to read")
			r.hides("No questions")
			r.tap("Paste the link")
			r.sees("Copy the link below the code")
			r.back()
			r.tap("Type an address")
			r.sees("Your user name on the machine.")
		})
	}
}

// TestNoMachineAnswers: Home says so, never that nothing waits, keeps the last
// state in sight, and holds its shape while the app tries again.
func TestNoMachineAnswers(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d, allDown)
			r.sees("No machine answers")
			r.sees("They are asleep, off, or on another network.")
			r.sees("5 agents, seen 4 minutes ago")
			r.hides("No questions")
			r.sees("auth-refresh")
			r.tap("Try again")
			if got := strings.Join(r.called("retry"), " "); got != "devbox laptop build-01" {
				t.Fatalf("retried %q", got)
			}
			for i := range r.b.Machines {
				r.b.Machines[i].Status.State = dc.TransportConnecting
			}
			r.a.Redraw()
			r.settle()
			r.sees("Connecting")
			r.sees("5 agents, seen 4 minutes ago")
			r.b.Machines[0].Status.State = dc.TransportUp
			r.a.Redraw()
			r.settle()
			r.hides("No machine answers")
			r.hides("Try again")
			r.sees("2 need you")
		})
	}
}

// TestOneMachineAwayLeadsToItsPage: with others that answer, a row says which
// machine is away and leads to the reason.
func TestOneMachineAwayLeadsToItsPage(t *testing.T) {
	r := open(t, aPhone, downAt(2))
	r.sees("2 need you")
	r.tap("build-01 does not answer, Its agents show as they were.")
	r.sees("Start build-01, then try again.")
}

// TestHomeWithoutAgents: a machine and no agent is a next step, and not "No
// questions" on an empty page.
func TestHomeWithoutAgents(t *testing.T) {
	bare := func(b *phonetest.Backend) {
		b.Machines = b.Machines[1:2]
		b.Machines[0].State.Agents, b.Machines[0].State.Inbox = nil, appui.Inbox{}
	}
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d, bare)
			r.sees("No agents yet")
			r.sees("Open tuios")
			r.tap("Describe the work")
			r.sees("New agent")
			r = open(t, d, bare, func(b *phonetest.Backend) { b.Machines[0].State.Sessions = nil })
			r.sees("What do you need done?")
			r.tap("Open a terminal on laptop, For work without an agent")
			r.until("no terminal", func() bool { return len(r.called("new-session")) == 1 })
		})
	}
}

// TestARefusedDeviceCanPairAgain: a machine that refuses the key of this
// device does answer, and the way back is to pair again.
func TestARefusedDeviceCanPairAgain(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) {
		downAt(1)(b)
		b.Machines[1].NoRoute, b.Machines[1].PairAgain = false, true
		b.Machines[1].Advice = "laptop does not accept the key of this device. Pair the machine again."
	})
	r.sees("laptop is not connected")
	r.machine("laptop")
	r.hides("does not answer")
	r.tap("Pair again")
	r.sees("Copy the link below the code")
}

// TestOneLostMachineSaysWhy: with one machine, its reason is on Home itself.
func TestOneLostMachineSaysWhy(t *testing.T) {
	r := open(t, aPhone, allDown, func(b *phonetest.Backend) { b.Machines = b.Machines[1:2] })
	r.sees("laptop does not answer")
	r.sees("Start laptop, then try again.")
}

// TestDifferentReasonsAreNotOne: a refused key is no matter of the network.
func TestDifferentReasonsAreNotOne(t *testing.T) {
	r := open(t, aPhone, allDown, func(b *phonetest.Backend) { b.Machines[2].NoRoute = false })
	r.sees("No machine is connected")
	r.sees("Open a machine to see why.")
	r.hides("another network")
}
