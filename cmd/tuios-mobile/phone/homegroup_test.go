package phone_test

import (
	"strconv"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestAnAgentThatWaitsForWorkShows: an agent with nothing to do is on Home, in
// each view, so that no person thinks it is gone. A shell is not.
func TestAnAgentThatWaitsForWorkShows(t *testing.T) {
	for _, d := range devices {
		for _, v := range views {
			t.Run(d.name+"/"+v, func(t *testing.T) {
				r := open(t, d, func(b *phonetest.Backend) {
					b.Machines = b.Machines[:1]
					m := &b.Machines[0]
					m.State.Items = nil
					m.State.Agents = []dc.Agent{
						{Window: "w1", Session: "web", Name: "writer", Harness: "claude-code", State: dc.AgentIdle, StateAt: phonetest.Ago(0)},
						{Window: "w2", Session: "web", Name: "plain-shell"},
					}
					m.State.Inbox = appui.BuildInbox(m.State.Agents, nil)
				})
				r.view(v)
				r.sees("writer")
				r.hides("plain-shell")
				if v == views[0] {
					r.sees("1 ready")
				}
			})
		}
	}
}

// TestALongGroupFolds: Home shows the first agents of a long group and how many
// more there are, so that the next group is near.
func TestALongGroupFolds(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d, func(b *phonetest.Backend) {
				m := &b.Machines[0]
				for i := range 20 {
					m.State.Agents = append(m.State.Agents, dc.Agent{Window: "x" + strconv.Itoa(i), Session: "web", Name: "worker-" + strconv.Itoa(i), Harness: "claude-code", State: dc.AgentWorking, StateAt: phonetest.Ago(0)})
				}
				m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
			})
			r.sees("17 more")
			r.sees("Finished")
			n := 0
			for i := range 20 {
				if _, ok := r.Find("worker-" + strconv.Itoa(i)); ok {
					n++
				}
			}
			if n > 5 {
				t.Errorf("%d of the new agents show", n)
			}
			r.tap("17 more")
			r.settle()
			r.sees("worker-19")
			r.tap("Show less")
			r.settle()
			r.hides("worker-19")
		})
	}
}
