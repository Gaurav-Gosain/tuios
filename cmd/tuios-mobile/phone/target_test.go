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

type firstIDBack struct{ *talkBack }

func (b firstIDBack) Queue(m string, q dc.QueuedPrompt) (string, error) {
	b.note("recipient", q.Expect.AgentSessionID)
	return b.talkBack.Queue(m, q)
}

func TestReplyConfirmsFirstID(t *testing.T) {
	for _, change := range []bool{false, true} {
		r := newTalk(t, 1, 320, 568, Hooks{})
		r.a.B = firstIDBack{r.b}
		r.a.start(TabHome, readerAt)
		r.until("live page", func() bool { return r.talk().round > 0 && r.HasText(lineOf(1)) })
		r.settle()
		if err := r.Focus("Message reader"); err != nil {
			t.Fatal(err)
		}
		r.Type("My first reply")
		r.settle()
		setID := func(id string) {
			r.b.set(func(m *Machine) { m.State.Agents[0].AgentSessionID = id })
			r.until("agent ID", func() bool { return r.a.sawAgent(readerAt).AgentSessionID == id })
		}
		setID("first")
		r.tap("Send")
		sent := func() bool { return r.b.called("queue My first reply") }
		if sent() || len(r.a.out.all()) != 0 {
			t.Fatal("sent before confirmation")
		}
		if change {
			setID("second")
		}
		r.tap("Confirm and send")
		if change {
			if sent() || len(r.a.out.all()) != 0 || r.a.draft(talkDraft+readerAt.key()).Peek() != "My first reply" {
				t.Fatal("lost draft after recipient changed")
			}
		} else {
			r.until("one confirmation sends the reply", sent)
			if !r.b.called("recipient first") {
				t.Fatal("the reply has no confirmed ID")
			}
		}
	}
}

func TestReplyFileBeforeFirstID(t *testing.T) {
	h := (&keptFiles{}).hooks()
	open := func(id string) *talkRig {
		r := newTalk(t, 1, 393, 852, h, func(b *talkBack) { b.m.State.Agents[0].AgentSessionID = id })
		r.a.B = firstIDBack{r.b}
		r.a.start(TabHome, readerAt)
		r.until("live page", func() bool { return r.talk().round > 0 && r.HasText(lineOf(1)) })
		r.settle()
		return r
	}
	r := open("")
	r.a.change(func() {
		r.a.setAttached(readerAt, nil, []sentFile{{Machine: readerAt.Machine, Path: "report.md", Name: "report.md"}}, nil)
	})
	x := r.a.attachedAt(readerAt)
	r.until("attachment", func() bool { return x.busy == "" && x.id != "" })
	r.settle()
	r = open("first")
	if err := r.Focus("Message reader"); err != nil {
		t.Fatal(err)
	}
	r.Type("Review this")
	r.settle()
	r.tap("Send")
	if r.b.called("recipient first") {
		t.Fatal("sent before confirmation")
	}
	r.tap("Confirm and send")
	r.until("reply and attachment", func() bool { return r.b.called("queue Review this\nreport.md") })
	if !r.b.called("recipient first") {
		t.Fatal("missing recipient")
	}
}
