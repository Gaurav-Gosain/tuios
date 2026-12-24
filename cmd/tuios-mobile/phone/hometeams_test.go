package phone_test

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// withTeam gives billing-split agents of its own: three at work, one finished
// and one that stopped.
func withTeam(b *phonetest.Backend) {
	m := &b.Machines[0]
	lead := ""
	for _, ag := range m.State.Agents {
		if ag.Name == "billing-split" {
			lead = ag.Window
		}
	}
	for i, state := range []string{dc.AgentWorking, dc.AgentWorking, dc.AgentWorking, dc.AgentIdle, dc.AgentErrored} {
		m.State.Agents = append(m.State.Agents, dc.Agent{Window: fmt.Sprint("m", i), Session: "api", Name: fmt.Sprint("part-", i+1), Harness: "claude-code", State: state,
			FinishedUnread: state == dc.AgentIdle, StateAt: phonetest.Ago(0), Parent: &dc.AgentParent{PaneRef: dc.PaneRef{Window: lead}}})
	}
	m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
}

// TestTeamIsOneThingOnHome: the agents of a lead show under it after a touch.
// One that stopped has its own row at any time.
func TestTeamIsOneThingOnHome(t *testing.T) {
	const line = "1 stopped, 5 agents, 3 at work"
	for _, d := range devices {
		for _, view := range []string{"needs-you", "ask"} {
			t.Run(d.name+"/"+view, func(t *testing.T) {
				r := open(t, d, withTeam)
				r.a.SetHome(view)
				r.settle()
				r.sees("part-5")
				r.hides("part-1")
				r.hides("part-4")
				if err := r.touch(line); err != nil {
					t.Fatal(err)
				}
				r.settle()
				r.sees("part-1")
				r.sees("part-4")
				if err := r.touch(line); err != nil {
					t.Fatal(err)
				}
				r.settle()
				r.hides("part-1")
			})
		}
	}
}

// TestTeamWithoutItsLeadShows: when the lead has no row, each of its agents has
// one.
func TestTeamWithoutItsLeadShows(t *testing.T) {
	r := open(t, aPhone, withTeam, func(b *phonetest.Backend) {
		m := &b.Machines[0]
		for i := range m.State.Agents {
			if m.State.Agents[i].Name == "billing-split" {
				m.State.Agents[i].State = dc.AgentIdle
			}
		}
		m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	})
	r.sees("part-1")
	r.sees("part-5")
}
