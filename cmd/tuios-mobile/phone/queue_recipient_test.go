package phone

import "testing"

func TestQueueKeepsItsRecipientAfterRestart(t *testing.T) {
	for _, act := range []string{"take back", "send now", "replacement"} {
		t.Run(act, func(t *testing.T) {
			h := (&keptFiles{}).hooks()
			q := Queued{ID: "q1", Preview: "Check the plan"}
			r := newTalk(t, 0, 393, 852, h, func(b *talkBack) {
				b.queue = []Queued{q}
				b.m.State.Agents[0].AgentSessionID = "first"
				if act == "replacement" {
					b.m.State.Agents[0].AgentSessionID = "next"
				}
			})
			c := r.talk()
			c.queue.list, c.queue.opened = []Queued{q}, r.a.linkOf(readerAt.Machine)
			r.a.sendDone(Unsent{Machine: readerAt.Machine, Session: readerAt.Session, Window: readerAt.Window, Harness: readerAt.Harness, Talk: "first", Text: q.Preview}, false, true, q.ID, nil)
			r.a.unqueue(c, q, act != "take back")
			r.until("the queue reply", func() bool { return c.queue.busy == "" })
			boot := New(r.b, h, Settings{})
			d := boot.draft(talkDraft + readerAt.key())
			switch act {
			case "take back":
				if d.Peek() != q.Preview || boot.draftTo[d].agent.AgentSessionID != "first" {
					t.Errorf("The phone restored %q for %v.", d.Peek(), boot.draftTo[d])
				}
			case "send now":
				if !r.b.called("send-now "+q.Preview) || d.Peek() != "" {
					t.Errorf("After Send now the phone restored %q.", d.Peek())
				}
			default:
				if r.b.called("send-now "+q.Preview) || len(c.queue.list) == 0 {
					t.Error("The message left the queue for a different agent.")
				}
			}
		})
	}
}
