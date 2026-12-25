package phone_test

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestAWaitingMessageIsNoQuestion: a tuios from before the notices sends a message
// that waits in the queue as a question. No title counts it, no card asks, and
// it is under Notices.
func TestAWaitingMessageIsNoQuestion(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) {
		m := &b.Machines[0]
		m.State.Agents[4].State = dc.AgentIdle
		m.State.Items = []dc.AttentionItem{{ID: "q1", Kind: dc.AttentionQuestion, Session: "api", Window: "w6", Name: "rate-limits", Harness: "claude-code",
			Summary: "your draft is in the prompt box", Since: phonetest.Ago(time.Minute)}}
		m.State.Agents[0].State, m.State.Agents[1].State = dc.AgentIdle, dc.AgentIdle
		m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	})
	r.sees("No questions")
	r.Scroll(ui.Point{X: 200, Y: 500}, 0, 2000)
	r.settle()
	r.sees("rate-limits on devbox. Your message waits, because the prompt box holds text.")
}

// TestAChildThatAsksItsLeadIsAtWork: the question of an agent that another agent
// started waits for that agent first. Until then the person sees an agent at
// work, on Home and on the live card.
func TestAChildThatAsksItsLeadIsAtWork(t *testing.T) {
	b := phonetest.New()
	m := &b.Machines[0]
	m.State.Items[1].WithParentUntil = phonetest.Now.Add(time.Minute).UnixNano()
	m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	in := phone.BuildInbox(b.Machines, "")
	if in.Count() != 2 || in.Decision == nil || len(in.Waiting) != 0 {
		t.Fatalf("%d things need the person, %d wait", in.Count(), len(in.Waiting))
	}
	found := false
	for _, r := range in.Working {
		found = found || r.Name() == "flaky-tests" && r.State == dc.AgentWorking
	}
	if !found {
		t.Fatal("the child is not at work")
	}
	keys := []phone.AgentKey{{Machine: "devbox", Session: "api", Window: "w3"}}
	if c := phone.LiveCardOf(b.Machines, keys, 3, time.UTC, phone.CardFacts{}); c.Needs != 0 || c.Working != 1 {
		t.Fatalf("the card says %d need the person and %d work", c.Needs, c.Working)
	}
	m.State.Items[1].WithParentUntil = 0
	m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	if in = phone.BuildInbox(b.Machines, ""); len(in.Waiting) != 1 {
		t.Fatal("the lead gave no answer, and the person hears nothing")
	}
}
