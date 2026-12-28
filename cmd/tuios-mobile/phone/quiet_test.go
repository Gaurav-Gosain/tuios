package phone_test

import (
	"strings"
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

// TestALowMemoryLineNamesItsPanes: the machine writes the id of a pane without a
// name. The line has the word that the lists use.
func TestALowMemoryLineNamesItsPanes(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) {
		m := &b.Machines[0]
		m.State.Agents = []dc.Agent{{Window: "008aae37-6a0c-4c1e-9d55-0f6a1f0c3a11", Session: "api", Name: "Terminal 008aae37", State: "none"},
			{Window: "11bbccdd-6a0c-4c1e-9d55-0f6a1f0c3a11", Session: "web", Harness: "codex", State: dc.AgentIdle}}
		m.State.Items = []dc.AttentionItem{{ID: "n1", Kind: dc.AttentionErrored, Name: "Low memory", Since: phonetest.Ago(time.Minute),
			Summary: "Memory is low. These panes use the most memory: api/008aae37 (1.45 GiB), web/11bbccdd (1.44 GiB), web/docs-site (1.44 GiB)."}}
		m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	})
	r.Scroll(ui.Point{X: 200, Y: 500}, 0, 2000)
	r.settle()
	r.sees("Low memory on devbox. Memory is low. These panes use the most memory: api/Shell (1.45 GiB), web/Codex (1.44 GiB), web/docs-site (1.44 GiB).")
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

// TestAnAgentAtWorkWithoutNews: Home and the page of an agent say for how long
// there is no news of it. With helpers at work they say that, and nothing in the
// first two minutes.
func TestAnAgentAtWorkWithoutNews(t *testing.T) {
	for _, c := range []struct {
		name  string
		quiet time.Duration
		help  int
		words string
	}{{"one minute", 70 * time.Second, 0, ""}, {"five minutes", 5*time.Minute + 10*time.Second, 0, "No news for 5 min"}, {"with helpers", 5 * time.Minute, 2, "2 helpers work"}} {
		prep := func(b *phonetest.Backend) {
			ag := &b.Machines[0].State.Agents[2]
			ag.QuietSince, ag.SubagentList = phonetest.Ago(c.quiet), nil
			for i := range c.help {
				ag.SubagentList = append(ag.SubagentList, dc.SubagentInfo{ID: string(rune('a' + i)), Type: "Explore", Description: "Look at the tests", State: "running", StartedAt: phonetest.Ago(time.Minute)})
			}
		}
		t.Run(c.name, func(t *testing.T) {
			for page, r := range map[string]*rig{"Home": open(t, aPhone, prep), "the page": openBilling(t, aPhone, 1, prep)} {
				said := ""
				for _, w := range r.Texts() {
					if strings.HasPrefix(w, "No news for") || strings.Contains(w, "Quiet since") || page == "Home" && strings.HasSuffix(w, "helpers work.") || page != "Home" && strings.Contains(w, "helpers work · ") {
						said = w
					}
				}
				if !strings.HasPrefix(said, c.words) || c.words == "" && said != "" {
					t.Errorf("%s says %q, want %q", page, said, c.words)
				}
			}
		})
	}
}
