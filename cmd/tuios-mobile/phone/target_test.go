package phone

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type nextPage struct{ *talkBack }

func (b nextPage) Transcript(m, s, w, _, _ string) (appui.Page, error) {
	p, err := b.talkBack.Transcript(m, s, w, "", "")
	p.Reset = true
	return p, err
}

func TestReplyKeepsItsFirstRecipient(t *testing.T) {
	for _, tc := range []struct {
		name, first, now string
		restart, send    bool
	}{
		{"first reply without an ID", "", "", false, true},
		{"same conversation", "A", "A", true, true},
		{"page changes", "A", "B", false, false},
		{"restart with another agent", "A", "B", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := (&keptFiles{}).hooks()
			open := func(id string) *talkRig {
				r := newTalk(t, 1, 393, 852, h, func(b *talkBack) {
					b.m.State.Agents[0].AgentSessionID = id
				})
				r.a.start(TabHome, readerAt)
				r.until("live page", func() bool { return r.talk().round > 0 && r.HasText(lineOf(1)) })
				r.settle()
				return r
			}
			r := open(tc.first)
			if err := r.Focus("Message reader"); err != nil {
				t.Fatal(err)
			}
			r.Type("Review this")
			r.settle()
			if tc.restart {
				if err := r.a.saveDrafts(); err != nil {
					t.Fatal(err)
				}
				r = open(tc.now)
			} else if tc.first != tc.now {
				r.b.set(func(m *Machine) { m.State.Agents[0].AgentSessionID = tc.now })
				r.until("new agent", func() bool { return r.a.sawAgent(readerAt).AgentSessionID == tc.now })
				r.a.B = nextPage{r.b}
				r.b.grow(1)
				r.b.mark(2)
				r.until("new page", func() bool { return r.HasText(lineOf(2)) })
			}
			r.tap("Send")
			sent := func() bool { return r.b.called("queue Review this") }
			if tc.send {
				r.until("ordinary reply", sent)
			} else if sent() || len(r.a.out.all()) != 0 || r.a.draft(talkDraft+readerAt.key()).Peek() != "Review this" {
				t.Fatal("the draft left its conversation")
			}
		})
	}
}

func TestReplyChecksTheLastSnapshot(t *testing.T) {
	r := newSendRig(t, func(dc.QueuedPrompt) (string, error) { return "q", nil })
	r.b.set(func(m *Machine) { m.State.Agents[0].AgentSessionID = "A" })
	r.a.step()
	r.a.Hooks.KeepRunning = func(string) func() {
		r.b.set(func(m *Machine) { m.State.Agents[0].AgentSessionID = "B" })
		return func() {}
	}
	id := r.add("For A")
	r.until("the reply stays on the phone", func() bool { return r.state(id) == sendOther || r.b.tries() != 0 })
	if r.b.tries() != 0 || r.a.out.all()[0].Talk != "A" {
		t.Fatal("the replacement agent received the reply")
	}
}
