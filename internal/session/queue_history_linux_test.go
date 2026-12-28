package session

import (
	"fmt"
	"sync"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func (h *codexQueueTest) fillPromptHistory(n int) {
	h.d.markProtocolPane("other", agentproto.ProtocolCodex)
	for i := range n {
		h.d.notePrompt(h.s, "other", fmt.Sprint("background ", i))
	}
}

func (h *codexQueueTest) requireClosed(ticket, body, answer string) {
	h.t.Helper()
	turns, conv := h.d.protoTurns.read("pane")
	if len(turns) != 1 || conv != "local" {
		h.t.Fatalf("wanted one local turn, got %q %+v", conv, turns)
	}
	tr := turns[0]
	h.t.Logf("pane ticket=%s pid=%d conversation=%s question=%q end=%q answer=%q", tr.Key, tr.reporterPID, tr.Conversation, tr.Question, tr.End, tr.Answer)
	if tr.Key != ticket || tr.reporterPID != h.pid || tr.Conversation != "local" || tr.Question != body || tr.End != transcriptview.EndAnswered || tr.EndedAt == 0 || tr.Answer != answer {
		h.t.Fatalf("wrong final turn: %+v", tr)
	}
}

func TestCodexQueuePendingHistory(t *testing.T) {
	t.Run("retained", func(t *testing.T) { testPendingHistory(t, false) })
	t.Run("expired", func(t *testing.T) { testPendingHistory(t, true) })
}

func testPendingHistory(t *testing.T, expire bool) {
	h := newCodexQueueTest(t)
	h.connect()
	q := &h.d.queue
	entered, release := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	defer resume()
	q.mu.Lock()
	q.beforeType = func(string) { close(entered); <-release }
	q.mu.Unlock()
	const body = "pending at capacity"
	id := h.queueShell(body)
	nextCodexEvent(t, entered)
	size := sentPromptsKept - 1
	if expire {
		size++
	}
	h.fillPromptHistory(size - 1)
	snapshot := q.sent.snapshot()
	if len(snapshot) != size || snapshot[0].ID != id || snapshot[0].Pinned {
		t.Fatal("the queue head must be oldest and unpinned")
	}
	h.d.notePrompt(h.s, "other", "intervening")
	resume()
	h.feed(nextCodexEvent(t, h.wire))
	ready := nextCodexEvent(t, h.records)
	commit := nextCodexEvent(t, h.wire)
	if ready.Turn == nil || ready.Turn.QueueDraft != "queue" || ready.Turn.Key == "" || commit != string(agentproto.QueueSubmit(ready.Turn.Key, false)) {
		t.Fatal("missing submit for the staged ticket")
	}
	ticket := ready.Turn.Key
	p, present := q.sent.get(id)
	t.Logf("submit id=%s ticket=%s present=%t pinned=%t history=%d", id, ticket, present, p.Pinned, len(q.sent.snapshot()))
	h.feed(commit)
	h.accept(h.request("turn/start", body), "original")
	h.finish("original", "pending answer")
	status := nextCodexEvent(t, h.done)
	got := h.d.promptAnswer(h.s, id, "")
	result, err := h.d.verbReadAgent(nil, mustJSON(map[string]string{"session": h.s.Name(), "answer_to": id}))
	lookup := ErrVerbInvalidParams
	if err == nil {
		reply := result.(*ReadAgentResult)
		lookup = reply.Prompt.Status
		if reply.Prompt.ID != id || !reply.Prompt.Taken || reply.Window != "pane" || len(reply.Turns) != 1 || reply.Turns[0].Key != ticket || reply.Turns[0].Answer != "pending answer" {
			t.Fatalf("wrong public answer: %+v", reply)
		}
	} else if err.Code != ErrVerbInvalidParams || result != nil {
		t.Fatal(err)
	}
	t.Logf("id=%s expired=%t public=%s", id, expire, lookup)
	turns, _ := h.d.protoTurns.read("pane")
	t.Logf("receipt status=%s taken=%t answers=%d pane_turns=%d queued=%d", status, got.Prompt.Taken, len(got.Turns), len(turns), q.count("pane"))
	if err := matchCodexStarts(shutdownStarts(t, h), codexStart{0, 3, body, "original"}); err != nil {
		t.Fatal(err)
	}
	if !present || !p.Pinned || p.Position.Ticket != ticket || status != PromptSent || q.count("pane") != 0 {
		t.Fatal("lost the pending prompt or its answer")
	}
	h.requireClosed(ticket, body, "pending answer")
	if expire {
		if _, ok := q.sent.get(id); ok || lookup != ErrVerbInvalidParams {
			t.Fatal("staging restored an expired ID")
		}
		kept := q.sent.snapshot()
		if len(kept) != sentPromptsKept || kept[0].ID != snapshot[1].ID {
			t.Fatal("staging displaced a newer prompt")
		}
		return
	}
	if lookup != PromptAnswerAnswered || !got.Prompt.Taken || len(got.Turns) != 1 || got.Turns[0].Answer != "pending answer" {
		t.Fatal("lost the retained answer")
	}
	if p, ok := q.sent.get(id); !ok || p.Pinned || !p.Took || len(q.sent.snapshot()) != sentPromptsKept {
		t.Fatal("wrong history after acceptance")
	}
}

func TestCodexQueueEvictedTurn(t *testing.T) {
	h := newCodexQueueTest(t)
	h.connect()
	const body = "accepted at capacity"
	id := h.queueShell(body)
	req, ticket := h.start(id, body)
	h.accept(req, "original")
	if status := nextCodexEvent(t, h.done); status != PromptSent {
		t.Fatal(status)
	}
	q := &h.d.queue
	turns, _ := h.d.protoTurns.read("pane")
	p, ok := q.sent.get(id)
	if !ok || p.Pinned || !p.Took || len(turns) != 1 || turns[0].Key != ticket || turns[0].End != "" || q.count("pane") != 0 {
		t.Fatalf("missing accepted open turn: %+v %+v", p, turns)
	}
	h.fillPromptHistory(sentPromptsKept)
	_, present := q.sent.get(id)
	t.Logf("accepted id=%s ticket=%s history=%d evicted=%t", id, ticket, len(q.sent.snapshot()), !present)
	if present || len(q.sent.snapshot()) != sentPromptsKept {
		t.Fatal("the accepted ID outlived the prompt limit")
	}
	wrong := agentproto.TurnRecord{Key: ticket, Conversation: "local", Question: body, Answer: "wrong", Stop: agentproto.StopFinished}
	h.d.noteProtocolTurn("pane", &wrong, h.pid+1)
	h.d.noteProtocolTurn("other", &wrong, h.pid)
	wrong.Conversation = "other"
	h.d.noteProtocolTurn("pane", &wrong, h.pid)
	wrong.Conversation = "local"
	wrong.Key = "qs.unknown"
	h.d.noteProtocolTurn("pane", &wrong, h.pid)
	after, _ := h.d.protoTurns.read("pane")
	other, _ := h.d.protoTurns.read("other")
	if len(after) != 1 || after[0].End != "" || len(other) != 0 {
		t.Fatal("a mismatched or unproven receipt changed history")
	}
	end := h.finish("original", "after eviction")
	if end.Turn == nil || end.Turn.Key != ticket || end.Turn.Answer != "after eviction" {
		t.Fatalf("adapter completion missing: %+v", end)
	}
	t.Logf("adapter completion ticket=%s answer=%q", ticket, end.Turn.Answer)
	if err := matchCodexStarts(shutdownStarts(t, h), codexStart{0, 3, body, "original"}); err != nil {
		t.Fatal(err)
	}
	h.requireClosed(ticket, body, "after eviction")
	if _, ok := q.sent.get(id); ok || len(q.sent.snapshot()) != sentPromptsKept {
		t.Fatal("completion reinserted the evicted ID")
	}
}
