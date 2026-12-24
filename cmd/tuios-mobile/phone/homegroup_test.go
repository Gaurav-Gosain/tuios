package phone_test

import (
	"strconv"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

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
