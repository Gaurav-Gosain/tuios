package phone_test

import (
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"slices"
	"testing"
)

func TestPreviewKeepsTheChosenAgentWhenItLeaves(t *testing.T) {
	r := openShop(t, aPhone, nil)
	r.tap("Comment on the page")
	r.tap(partHint)
	r.until("recipient list", func() bool { return r.named("Send to billing-split") })
	r.settle()
	r.Type("Look at the total")
	r.tap("Send to billing-split")
	r.until("chosen recipient", func() bool { return r.named("Tell billing-split what to change") })
	r.b.Change(func() {
		m := &r.b.Machines[0]
		m.State.Agents = slices.DeleteFunc(slices.Clone(m.State.Agents), func(a dc.Agent) bool { return a.Window == "w4" })
	})
	r.a.Redraw()
	r.settle()
	if r.named("Send") {
		t.Fatal("Send now addresses a different agent.")
	}
	r.tap("Send to rate-limits")
	r.until("another recipient", func() bool { return r.named("Tell rate-limits what to change") })
	if field, ok := r.AccessNamed("Tell rate-limits what to change"); !ok || field.Value != "Look at the total" {
		t.Fatal("The new selection lost the comment.")
	}
}

func TestPreviewKeepsTheDefaultAgentWhenItChanges(t *testing.T) {
	r := openShop(t, aPhone, nil)
	r.tap("Comment on the page")
	r.tap(partHint)
	r.until("default recipient", func() bool { return r.named("Tell rate-limits what to change") })
	r.settle()
	r.Type("Look at the total")
	r.settle()
	r.b.Change(func() {
		m := &r.b.Machines[0]
		m.State.Agents = slices.Clone(m.State.Agents)
		for i := range m.State.Agents {
			m.State.Agents[i].AgentSessionID = "replacement"
		}
	})
	r.a.Redraw()
	r.settle()
	if r.named("Send") {
		t.Fatal("Send now addresses a different agent.")
	}
}
