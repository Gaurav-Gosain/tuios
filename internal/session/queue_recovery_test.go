package session

import (
	"bufio"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

func TestQueueProtocolRecovery(t *testing.T) {
	d, s, _, wire, in := protocolQueueFixture(t)
	wire.lost = true
	path := filepath.Join(t.TempDir(), "messages.log")
	d.log.open(path, 0, d.messageRows)
	t.Cleanup(func() {
		d.log.freeze(time.Now().Add(5 * time.Second))
		if d.log.f != nil {
			_ = d.log.f.Close()
		}
	})
	syncLog := func() {
		t.Helper()
		if !d.log.syncedBy(time.Now().Add(5 * time.Second)) {
			t.Fatal("log not saved")
		}
	}
	syncLog()
	w := s.GetState().Windows[0]
	done := make(chan string, 1)
	result, err := d.queuePrompt(s, &w, &queueEntry{text: "one", origin: queueOrigin{kind: queueByHuman}, by: queueByHuman, done: func(status string) { done <- status }})
	if err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(in)
	for _, phase := range []string{"staged", "submitted"} {
		for range 2 {
			if _, err := rd.ReadString('~'); err != nil {
				t.Fatal(err)
			}
		}
		if phase == "submitted" {
			d.queue.shut(time.Second)
		}
		sent, ok := d.queue.sent.get(result.ID)
		if !ok || sent.Position.Ticket == "" {
			t.Fatal("missing ticket")
		}
		syncLog()
		for _, via := range []string{"handoff", "append", "snapshot"} {
			t.Run(phase+"/"+via, func(t *testing.T) {
				target, session, pty, _, _ := protocolQueueFixture(t)
				q := &target.queue
				if via == "handoff" {
					raw, err := json.Marshal(d.queue.handoffState())
					if err != nil {
						t.Fatal(err)
					}
					var h handoffQueue
					if err := json.Unmarshal(raw, &h); err != nil {
						t.Fatal(err)
					}
					q.restore(h)
					target.resumeQueues()
				} else {
					saved := newSavedMessages()
					if via == "append" {
						if _, bad, err := readMessageLog(path, saved.apply); err != nil || bad {
							t.Fatalf("bad log %v %v", bad, err)
						}
					} else {
						for _, row := range d.queue.savedRows(false) {
							saved.apply(decodeLogRow(encodeLogRow(nil, row)))
						}
					}
					target.takeSaved(saved, map[string]string{s.ID: session.Name()})
					target.wakeMessages(session, true)
				}
				q.mu.Lock()
				e := q.panes["window"].entries[0]
				state, a, removed := e.state, e.delivery, e.unwatch
				q.mu.Unlock()
				got, ok := q.sent.get(result.ID)
				if !ok || state != queueStalled || a == nil || a.pos.Ticket != sent.Position.Ticket || got.Position.Ticket != sent.Position.Ticket || got.Took || !got.Stalled || len(q.sent.snapshot()) != 1 {
					t.Fatalf("restore state %s, delivery %v, prompt %+v", state, a, got)
				}
				target.deliverQueued("window")
				target.noteQueueEvent(session.Name(), SessionEvent{Type: EventAgentState, Window: "window", State: AgentStateWorking.Name()})
				if q.count("window") != 1 || pty.typedSeq.Load() != 0 {
					t.Fatal("restore replayed or retired the body")
				}
				receipt := &agentproto.TurnRecord{Key: a.pos.Ticket, Conversation: "thread", Question: "one", Stop: agentproto.StopFinished, Answer: "only"}
				if phase == "staged" {
					target.noteProtocolTurn("window", receipt, 42)
					if target.promptAnswer(session, result.ID, "").Prompt.Taken {
						t.Fatal("a staged draft matched a turn")
					}
					select {
					case <-a.accepted:
						t.Fatal("accepted before submit")
					default:
					}
					return
				}
				target.noteProtocolTurn("window", receipt, 42)
				select {
				case <-removed:
				case <-time.After(3 * time.Second):
					t.Fatal("late receipt did not settle the matching head")
				}
				if q.count("window") != 0 {
					t.Fatal("receipt did not retire the entry")
				}
				answer := target.promptAnswer(session, result.ID, "")
				if !answer.Prompt.Taken || len(answer.Turns) != 1 || answer.Turns[0].Answer != "only" || pty.typedSeq.Load() != 0 {
					t.Fatalf("wrong restored answer %+v", answer)
				}
			})
		}
		if phase == "staged" {
			d.queue.protocolReceipt("window", &agentproto.TurnRecord{Key: sent.Position.Ticket, Conversation: "thread", QueueDraft: "queue"}, 42)
		} else {
			d.noteProtocolTurn("window", &agentproto.TurnRecord{Key: sent.Position.Ticket, Conversation: "thread", Question: "one"}, 42)
		}
	}
	if status := <-done; status != PromptSent {
		t.Fatal(status)
	}
	wire.mu.Lock()
	defer wire.mu.Unlock()
	if len(wire.frames) != 2 {
		t.Fatalf("expected stage and submit, got %d frames", len(wire.frames))
	}
}
