package session

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

func TestQueueHistoryRecovery(t *testing.T) {
	for _, path := range []string{"handoff", "log", "snapshot", "close"} {
		runHistoryCase(t, path, func(t *testing.T) {
			h := newCodexQueueTest(t)
			h.connect()
			var log string
			if path == "log" {
				log = h.cancelLog()
			}
			c := historyStart(h, "pending original")
			historyStall(h, c)
			follower := h.queueShell("unsent follower")
			h.fillPromptHistory(sentPromptsKept - 1)
			check := func(phase string) {
				t.Helper()
				h.refuseCancel(c.id)
				h.requireIDs(c.id, follower)
				p, ok := h.d.queue.sent.get(c.id)
				if !ok || p.Position.Ticket != c.ticket || !p.Pinned || !p.Stalled || p.Took {
					t.Fatalf("lost private receipt: %+v", p)
				}
				old := historyLookup(h, c)
				recent := h.d.queue.sent.snapshot()
				if len(recent) != sentPromptsKept || recent[0].ID != follower || old != ErrVerbInvalidParams {
					t.Errorf("%s: oldest=%s first=%s want=%s history=%d", phase, old, recent[0].ID, follower, len(recent))
				}
				t.Logf("phase=%s id=%s lookup=%s first=%s ticket=%s", phase, c.id, old, recent[0].ID, p.Position.Ticket)
			}
			check("expired")
			if path == "log" || path == "snapshot" {
				h.d.queue.shut(time.Second)
				saved := newSavedMessages()
				if path == "log" {
					if !h.d.log.syncedBy(time.Now().Add(5 * time.Second)) {
						t.Fatal("log did not sync")
					}
					saved = cancelSaved(t, log)
				} else {
					for _, row := range h.d.queue.savedRows(false) {
						saved.apply(decodeLogRow(encodeLogRow(nil, row)))
					}
				}
				h.successor(func(next *codexQueueTest) {
					next.d.takeSaved(saved, map[string]string{next.s.ID: next.s.Name()})
					next.d.wakeMessages(next.s, true)
				})
				h.requireIDs(c.id, follower)
				h.refuseCancel(c.id)
				p := h.d.queue.sent.snapshot()
				if len(p) != 2 || p[0].ID != c.id || p[1].ID != follower || historyLookup(h, c) != PromptAnswerUnknown {
					t.Fatalf("wrong cold restart history: %+v", p)
				}
				t.Logf("cold restart path=%s head=%s follower=%s queued_only=2", path, c.id, follower)
				h.fillPromptHistory(sentPromptsKept - 1)
				check("expired again")
			}
			if path != "close" {
				historyHandoff(h)
				check("restored")
			}
			watch := h.heldReceipt(c.id)
			h.cancelAll([]string{c.id}, []string{follower})
			h.refuseCancel(c.id)
			if watch != h.heldReceipt(c.id) {
				t.Fatal("lost watcher")
			}
			wrong := agentproto.TurnRecord{Key: c.ticket, Question: c.body, Conversation: "local", Answer: "wrong", Stop: agentproto.StopFinished}
			h.d.noteProtocolTurn(c.window, &wrong, h.pid+1)
			h.d.noteProtocolTurn("other", &wrong, h.pid)
			wrong.Conversation = "wrong"
			h.d.noteProtocolTurn(c.window, &wrong, h.pid)
			if turns, _ := h.d.protoTurns.read(c.window); len(turns) != 0 {
				t.Fatal("attributed a different receipt")
			}
			if path == "close" {
				h.d.noteQueueEvent(h.s.Name(), SessionEvent{Type: EventWindowClosed, Window: c.window})
				nextCodexEvent(t, watch)
			} else {
				h.accept(c.req, c.id)
				nextCodexEvent(t, watch)
				historyHandoff(h)
				historyFinish(h, c)
				h.requireSingleHistoryTurn(c)
				historyHandoff(h)
				h.requireSingleHistoryTurn(c)
				t.Logf("closed id=%s request=%d answer=%q", c.id, c.req, "answer "+c.id)
			}
			h.requireIDs()
			if _, ok := h.d.queue.sent.get(c.id); ok || historyLookup(h, c) != ErrVerbInvalidParams {
				t.Error("released receipt still stored")
			}
			if p, ok := h.d.queue.sent.get(follower); !ok || p.Dropped == "" {
				t.Error("lost cancelled follower")
			}
			turn := c.id
			if path == "close" {
				turn = ""
			}
			if err := matchCodexStarts(shutdownStarts(t, h), codexStart{0, 3, c.body, turn}); err != nil || len(h.wire) != 0 {
				t.Fatalf("wrong starts: %v, extra frames=%d", err, len(h.wire))
			}
		})
	}
}

func TestQueueHistoryRestart(t *testing.T) {
	h := newCodexQueueTest(t)
	saved := newSavedMessages()
	var ids []string
	for i := 1; i <= sentPromptsKept+1; i++ {
		id := fmt.Sprintf("q%d-abcdef", i)
		ids = append(ids, id)
		row := &logRow{
			Op: rowQueue, Session: h.s.ID, Window: fmt.Sprintf("window-%d", i), At: int64(i),
			Entry:    &handoffQueueEntry{ID: id, Asks: asksTyped, Submitted: new(int64(i))},
			Protocol: &promptPosition{Ticket: "qs." + id, Protocol: true, Thread: "local", PID: 73 + i},
		}
		saved.apply(decodeLogRow(encodeLogRow(nil, row)))
	}
	h.d.takeSaved(saved, map[string]string{h.s.ID: h.s.Name()})
	for n := 0; n < 2; n++ {
		var got []string
		for _, p := range h.d.queue.sent.snapshot() {
			got = append(got, p.ID)
		}
		if !slices.Equal(got, ids[1:]) {
			t.Errorf("generation=%d count=%d first=%s last=%s", n, len(got), got[0], got[len(got)-1])
		}
		for _, id := range ids {
			if p, ok := h.d.queue.sent.get(id); !ok || p.Position.Ticket != "qs."+id || !p.Pinned {
				t.Fatal("lost receipt", id)
			}
		}
		t.Logf("generation=%d public=%d first=%s last=%s receipts=%d", n, len(got), got[0], got[len(got)-1], len(ids))
		if n == 0 {
			m := newsManifest(t, h.d, h.s)
			h = newCodexQueuePane(t, h.s.ID)
			h.d.queue.restore(m.Daemon.Queue)
		}
	}

	q := &h.d.queue
	q.mu.Lock()
	q.removeLocked("window-2", q.panes["window-2"], func(*queueEntry) bool { return true })
	q.mu.Unlock()
	q.sent.forget(ids[1])
	m := newsManifest(t, h.d, h.s)
	next := newCodexQueuePane(t, h.s.ID)
	next.d.queue.restore(m.Daemon.Queue)
	recent := next.d.queue.sent.snapshot()
	old, ok := next.d.queue.sent.get(ids[0])
	if !ok || !old.Pinned || len(recent) != sentPromptsKept-1 || recent[0].ID != ids[2] {
		t.Fatalf("handing off a shorter history revived an expired ID: retained=%t count=%d", ok, len(recent))
	}
	t.Logf("after forget and restore public=%d oldest=%s", len(recent), recent[0].ID)
}
