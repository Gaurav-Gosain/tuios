package session

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

func (h *codexQueueTest) queueShell(text string) string {
	h.t.Helper()
	w := h.s.GetState().Windows[0]
	r, err := h.d.queuePrompt(h.s, &w, &queueEntry{
		text: text, by: queueByShell, origin: queueOrigin{kind: queueByShell},
		done: func(status string) { h.done <- status },
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return r.ID
}

func (h *codexQueueTest) requireIDs(want ...string) {
	h.t.Helper()
	raw, err := h.d.verbListQueued(nil, mustJSON(map[string]string{"session": h.s.Name(), "window": "pane"}))
	if err != nil {
		h.t.Fatal(err)
	}
	var ids []string
	for _, entry := range raw.(map[string]any)["entries"].([]map[string]any) {
		ids = append(ids, entry["id"].(string))
	}
	if !slices.Equal(ids, want) {
		h.t.Fatalf("remaining IDs %v, want %v", ids, want)
	}
}

func (h *codexQueueTest) refuseCancel(id string) {
	h.t.Helper()
	result, err := h.d.verbCancelQueued(nil, mustJSON(map[string]string{"session": h.s.Name(), "window": "pane", "id": id}))
	if err == nil || err.Code != ErrVerbForbidden || result != nil {
		h.t.Fatalf("cancel %s: got %v %v, want refusal", id, result, err)
	}
	h.t.Logf("cancel id=%s refused=%s", id, err.Code)
}

func (h *codexQueueTest) cancelAll(keep, drop []string) {
	h.t.Helper()
	result, err := h.d.verbCancelQueued(nil, mustJSON(map[string]any{"session": h.s.Name(), "window": "pane", "all": true}))
	if err != nil {
		h.t.Fatal(err)
	}
	r := result.(map[string]any)
	ids := r["cancelled"].([]string)
	if r["type"] != "queue_cancelled" || !slices.Equal(ids, drop) || r["queued"] != len(keep) {
		h.t.Fatalf("cancel all: got %v, want cancelled=%v remaining=%v", result, drop, keep)
	}
	h.requireIDs(keep...)
	h.t.Logf("cancel all removed=%v retained=%v", ids, keep)
}

func (h *codexQueueTest) pendingSubmit(id string) string {
	h.t.Helper()
	h.feed(nextCodexEvent(h.t, h.wire))
	a := nextCodexEvent(h.t, h.records)
	b := nextCodexEvent(h.t, h.wire)
	p, ok := h.d.queue.sent.get(id)
	if !ok || a.Turn == nil || a.Turn.QueueDraft != "queue" || a.Turn.Key != p.Position.Ticket || a.Turn.Conversation != "local" || p.Position.Staged || b != string(agentproto.QueueSubmit(a.Turn.Key, false)) {
		h.t.Fatalf("wrong submit %q for %s: %+v", b, id, p)
	}
	h.t.Logf("id=%s ticket=%s pid=%d conversation=%s submit pending", id, a.Turn.Key, p.Position.PID, a.Turn.Conversation)
	return b
}

func (h *codexQueueTest) successor(retain func(*codexQueueTest)) {
	h.t.Helper()
	old, rp, keys := h.d, h.p.pty, h.keys
	next := newCodexQueuePane(h.t, h.s.ID)
	next.d.promptStallOverride = 0
	next.p.pty = rp
	retain(next)
	h.d, h.s, h.p = next.d, next.s, next.p
	old.cancel()
	w := h.s.GetState().Windows[0]
	if h.keys != keys || h.p.pty != rp || !h.d.understandsQueue(h.s, &w, h.pid) || h.d.paneProtocol("pane") != agentproto.ProtocolCodex {
		h.t.Fatal("lost the original capable adapter")
	}
}

func (h *codexQueueTest) heldReceipt(id string) <-chan struct{} {
	h.t.Helper()
	q := &h.d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	pq := q.panes["pane"]
	if pq == nil || len(pq.entries) == 0 {
		h.t.Fatal("lost pending entry")
	}
	e := pq.entries[0]
	p, ok := q.sent.get(id)
	if e.id != id || e.state != queueStalled || e.delivery == nil || e.unwatch == nil || !ok || p.Position != e.delivery.pos || !p.Pinned || !p.Stalled || p.Took || p.Dropped != "" {
		h.t.Fatalf("lost receipt watcher for %s: %+v", id, p)
	}
	return e.unwatch
}

func (h *codexQueueTest) finishPending(id, body string, removed <-chan struct{}) {
	h.t.Helper()
	req := h.request("turn/start", body)
	h.accept(req, "original")
	nextCodexEvent(h.t, removed)
	end := h.finish("original", "exact answer")
	got := h.d.promptAnswer(h.s, id, "")
	p, ok := h.d.queue.sent.get(id)
	if !ok || !p.Took || p.Pinned || p.Dropped != "" || p.Stalled || end.Turn == nil || end.Turn.Key != p.Position.Ticket || !got.Prompt.Taken || len(got.Turns) != 1 || got.Turns[0].Answer != "exact answer" {
		h.t.Fatalf("wrong receipt for %s: %+v %+v", id, p, got)
	}
	h.requireIDs()
	h.t.Logf("late receipt id=%s ticket=%s answer=%q", id, end.Turn.Key, got.Turns[0].Answer)
	if err := matchCodexStarts(shutdownStarts(h.t, h), codexStart{0, 3, body, "original"}); err != nil {
		h.t.Fatal(err)
	}
	if len(h.wire) != 0 {
		h.t.Fatal("extra queued input")
	}
}

func TestCodexQueueCancelRetained(t *testing.T) {
	for _, when := range []string{"before resume", "after resume", "mixed"} {
		t.Run(when, func(t *testing.T) {
			h := newCodexQueueTest(t)
			h.d.promptStallOverride = 0
			h.connect()
			const body = "retained pending submit"
			id := h.queueShell(body)
			var followers []string
			if when == "mixed" {
				followers = []string{h.queueShell("second"), h.queueShell("third")}
			}
			start := time.Now()
			commit := h.pendingSubmit(id)
			q := &h.d.queue
			q.shut(time.Second)
			q.mu.Lock()
			e := q.panes["pane"].entries[0]
			active := e.id == id && e.state == queueDelivering && q.typing == 0 && e.submitted > 0
			q.mu.Unlock()
			if !active {
				t.Fatal("missed the interval after the submit write")
			}
			m := newsManifest(t, h.d, h.s)
			if m.Daemon.ProtocolPanes["pane"] != agentproto.ProtocolCodex || !m.Daemon.Queue.Panes[0].Entries[0].Stalled {
				t.Fatal("missing stalled protocol entry")
			}
			h.successor(func(next *codexQueueTest) {
				next.d.unmarkProtocolPane("pane")
				next.d.queue.restore(m.Daemon.Queue)
				next.d.restoreWindowRecords(m.Daemon)
				next.s.adoptState(m.Sessions[0].State, m.Sessions[0])
			})
			h.requireIDs(append([]string{id}, followers...)...)
			if when == "before resume" {
				h.refuseCancel(id)
				h.cancelAll([]string{id}, nil)
			}
			h.d.resumeQueues()
			watch := h.heldReceipt(id)
			h.cancelAll([]string{id}, followers)
			h.refuseCancel(id)
			if watch != h.heldReceipt(id) || len(h.wire) != 0 || time.Since(start) >= promptStallDefault {
				t.Fatal("lost watcher, replayed input or missed the draft deadline")
			}
			h.noStart()
			t.Logf("v%d original submit released at %v after cancellation refusal", m.Header.Version, time.Since(start))
			h.feed(commit)
			h.finishPending(id, body, watch)
		})
	}
}

type cancelWriter struct {
	io.Writer
	locked  chan struct{}
	release chan struct{}
}

func (w *cancelWriter) Write(b []byte) (int, error) {
	var msg struct{ ID int }
	if json.Unmarshal(b, &msg) == nil && msg.ID == 71 {
		close(w.locked)
		<-w.release
	}
	return w.Writer.Write(b)
}

func TestCodexQueueCancelBlockedWriter(t *testing.T) {
	h := newCodexQueueTest(t)
	h.d.promptStallOverride = 0
	gate := &cancelWriter{locked: make(chan struct{}), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(gate.release) })
	h.connectWith(func(in, replies io.Reader, out io.Writer) (func(context.Context) int, <-chan struct{}) {
		gate.Writer = out
		return h.currentAdapter(in, replies, gate)
	})
	defer release()
	const body = "behind the writer"
	id := h.queueShell(body)
	begin := time.Now()
	commit := h.pendingSubmit(id)
	h.send(map[string]any{"id": 71, "method": "fixture/barrier", "params": map[string]any{}})
	nextCodexEvent(t, gate.locked)
	h.feed(commit)
	h.states.until(t, "working")
	h.refuseCancel(id)
	select {
	case status := <-h.done:
		if status != PromptStalled || time.Since(begin) < promptStallDefault {
			t.Fatalf("status %s after %v", status, time.Since(begin))
		}
	case <-time.After(2 * promptStallDefault):
		t.Fatal("the submitted prompt never stalled")
	}
	watch := h.heldReceipt(id)
	h.refuseCancel(id)
	follower := h.queueShell("unsent")
	h.cancelAll([]string{id}, []string{follower})
	h.flushChecks(id)
	h.noStart()
	t.Logf("serialized writer released at %v after refusal", time.Since(begin))
	release()
	if reply := h.request("", ""); reply != 71 {
		t.Fatalf("wrong barrier reply %d", reply)
	}
	h.finishPending(id, body, watch)
}

func (h *codexQueueTest) cancelLog() string {
	h.t.Helper()
	path := filepath.Join(h.t.TempDir(), "messages.log")
	log := &h.d.log
	log.open(path, 0, h.d.messageRows)
	h.t.Cleanup(func() {
		log.freeze(time.Now().Add(5 * time.Second))
		if log.f != nil {
			_ = log.f.Close()
		}
	})
	if !log.syncedBy(time.Now().Add(5 * time.Second)) {
		h.t.Fatal("initial log did not sync")
	}
	return path
}

func cancelSaved(t *testing.T, path string) *savedMessages {
	t.Helper()
	saved := newSavedMessages()
	if _, bad, err := readMessageLog(path, saved.apply); bad || err != nil {
		t.Fatalf("bad saved messages: %t %v", bad, err)
	}
	return saved
}

func TestCodexQueueCancelStagedLog(t *testing.T) {
	h := newCodexQueueTest(t)
	h.d.promptStallOverride = 0
	h.connect()
	path := h.cancelLog()
	const body = "stale phase"
	id := h.queueShell(body)
	stage := nextCodexEvent(t, h.wire)
	if !h.d.log.syncedBy(time.Now().Add(5 * time.Second)) {
		t.Fatal("the stage did not reach the log")
	}
	prefix, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(t.TempDir(), "prefix.log")
	if err := os.WriteFile(snapshot, prefix, 0600); err != nil {
		t.Fatal(err)
	}
	h.feed(stage)
	ready := nextCodexEvent(t, h.records)
	commit := nextCodexEvent(t, h.wire)
	if ready.Turn == nil || ready.Turn.QueueDraft != "queue" || commit != string(agentproto.QueueSubmit(ready.Turn.Key, false)) {
		t.Fatal("wrong staged draft")
	}
	h.feed(commit)
	req := h.request("turn/start", body)
	h.d.queue.shut(time.Second)
	for generation := 1; generation <= 2; generation++ {
		saved := cancelSaved(t, snapshot)
		pos := saved.protocol[id].Position
		if !pos.Staged || pos.Ticket != ready.Turn.Key {
			t.Fatalf("the log did not end at the original stage: %+v", pos)
		}
		h.successor(func(next *codexQueueTest) {
			next.d.takeSaved(saved, map[string]string{next.s.ID: next.s.Name()})
			next.d.wakeMessages(next.s, true)
		})
		h.d.deliverQueued("pane")
		h.refuseCancel(id)
		h.cancelAll([]string{id}, nil)
		h.heldReceipt(id)
		q := &h.d.queue
		q.mu.Lock()
		unknown := q.panes["pane"].entries[0].submissionUnknown
		q.mu.Unlock()
		if !unknown || h.p.typedSeq.Load() != 0 || len(h.wire) != 0 || h.d.promptAnswer(h.s, id, "").Prompt.Taken {
			t.Fatal("stale stage lost uncertainty, replayed or claimed the prompt")
		}
		snapshot = h.cancelLog()
		t.Logf("restart=%d stale ticket=%s unknown=true automatic_writes=0", generation, pos.Ticket)
	}
	h.accept(req, "unproven")
	h.finish("unproven", "must stay unattributed")
	if got := h.d.promptAnswer(h.s, id, ""); got.Prompt.Taken || len(got.Turns) != 0 || got.Prompt.Status != PromptAnswerUnknown {
		t.Fatalf("staged recovery claimed a receipt: %+v", got)
	}
	h.refuseCancel(id)
	h.requireIDs(id)
	h.noStart()
	watch := h.heldReceipt(id)
	if err := matchCodexStarts(shutdownStarts(t, h), codexStart{0, 3, body, "unproven"}); err != nil {
		t.Fatal(err)
	}
	h.d.noteQueueEvent(h.s.Name(), SessionEvent{Type: EventWindowClosed, Window: "pane"})
	nextCodexEvent(t, watch)
	h.requireIDs()
	p, ok := h.d.queue.sent.get(id)
	if !ok || p.Pinned || p.Took || p.Dropped != "" || len(h.wire) != 0 {
		t.Fatalf("pane closure claimed an outcome or sent input: %+v", p)
	}
	if !h.d.log.syncedBy(time.Now().Add(5 * time.Second)) {
		t.Fatal("the end record did not sync")
	}
	for generation := 1; generation <= 2; generation++ {
		saved := cancelSaved(t, snapshot)
		if _, ok := saved.protocol[id]; ok {
			t.Fatal("the closed pane retained a ticket")
		}
		next := newCodexQueuePane(t, h.s.ID)
		next.d.takeSaved(saved, map[string]string{next.s.ID: next.s.Name()})
		next.d.wakeMessages(next.s, true)
		next.d.deliverQueued("pane")
		next.requireIDs()
		if len(next.wire) != 0 || next.p.typedSeq.Load() != 0 {
			t.Fatal("replayed after the pane closed")
		}
		snapshot = next.cancelLog()
		t.Logf("after adapter EOF and pane closure restart=%d rows=0 automatic_writes=0", generation)
	}
}

func (h *codexQueueTest) flushChecks(id string) {
	h.t.Helper()
	p, _ := h.d.queue.sent.get(id)
	for len(h.wire) > 0 {
		frame := nextCodexEvent(h.t, h.wire)
		if frame != string(agentproto.QueueSubmit(p.Position.Ticket, true)) {
			h.t.Fatalf("unexpected input %q", frame)
		}
		h.feed(frame)
	}
}

func TestCodexQueueCancelOnlyStaged(t *testing.T) {
	h := newCodexQueueTest(t)
	h.connect()
	id := h.queueShell("only staged")
	stage := nextCodexEvent(t, h.wire)
	if status := nextCodexEvent(t, h.done); status != PromptStalled {
		t.Fatal(status)
	}
	p, ok := h.d.queue.sent.get(id)
	if !ok || !p.Position.Staged || len(h.wire) != 0 {
		t.Fatal("unexpected submit")
	}
	r, err := h.d.verbCancelQueued(nil, mustJSON(map[string]string{"session": h.s.Name(), "id": id}))
	if err != nil || !slices.Equal(r.(map[string]any)["cancelled"].([]string), []string{id}) {
		t.Fatal(r, err)
	}
	h.requireIDs()
	h.feed(stage)
	if a := nextCodexEvent(t, h.records); a.Turn == nil || a.Turn.QueueDraft != "queue" || a.Turn.Key != p.Position.Ticket {
		t.Fatal("wrong draft")
	}
	if err := matchCodexStarts(shutdownStarts(t, h)); err != nil || len(h.wire) != 0 {
		t.Fatalf("a stage alone caused delivery: %v", err)
	}
}

func TestCodexQueueCancelOldLog(t *testing.T) {
	for _, kind := range []string{"codex", "terminal"} {
		t.Run(kind, func(t *testing.T) {
			h := newCodexQueueTest(t)
			if kind == "terminal" {
				h.d.unmarkProtocolPane("pane")
			}
			saved := newSavedMessages()
			apply := func(r *logRow) { saved.apply(decodeLogRow(encodeLogRow(nil, r))) }
			for _, id := range []string{"q1", "q2", "q3", "q4"} {
				by := queueByShell
				if id == "q3" {
					by = queueByHuman
				}
				e := &handoffQueueEntry{ID: id, By: by, Origin: handoffQueueOrigin{Kind: by}, Text: []byte(id)}
				apply(&logRow{Op: rowQueue, Session: h.s.ID, Window: "pane", Entry: e})
			}
			apply(&logRow{Op: rowTyping, Window: "pane", Name: "q1"})
			h.d.takeSaved(saved, map[string]string{h.s.ID: h.s.Name()})
			h.requireIDs("q1", "q2", "q3", "q4")
			h.refuseCancel("q3")
			if kind == "codex" {
				h.refuseCancel("q1")
				h.cancelAll([]string{"q1", "q3"}, []string{"q2", "q4"})
			} else {
				h.cancelAll([]string{"q3"}, []string{"q1", "q2", "q4"})
			}
			if len(h.wire) != 0 || h.p.typedSeq.Load() != 0 {
				t.Fatal("cancellation sent input")
			}
		})
	}
}

func TestCodexQueueAfterStagedRemoval(t *testing.T) {
	h := newCodexQueueTest(t)
	h.connect()
	id := h.queueShell("discard")
	nextCodexEvent(t, h.wire)
	if nextCodexEvent(t, h.done) != PromptStalled {
		t.Fatal("expected a stalled draft")
	}
	next := h.queueShell("also discard")
	h.cancelAll(nil, []string{id, next})
	fresh := h.queueShell("fresh")
	h.feed(nextCodexEvent(t, h.wire))
	h.feed(nextCodexEvent(t, h.wire))
	h.accept(h.request("turn/start", "fresh"), "fresh")
	if nextCodexEvent(t, h.done) != PromptSent {
		t.Fatal("fresh prompt stalled")
	}
	h.finish("fresh", "new answer")
	if !h.d.promptAnswer(h.s, fresh, "").Prompt.Taken {
		t.Fatal("no receipt")
	}
}

func TestCodexQueueDroppedAtCancel(t *testing.T) {
	h := newCodexQueueTest(t)
	h.connect()
	h.feed("old question\r")
	h.states.until(t, "working")
	h.accept(h.request("turn/start", "old question"), "old")
	h.feed("\x03")
	h.reply(h.request("turn/interrupt", ""), map[string]any{})
	h.screen.until(t, "cancelling the turn")
	if err := h.Report(t.Context(), "idle", "", "", ""); err != nil {
		t.Fatal(err)
	}
	id := h.queueShell("follow up")
	h.feed(nextCodexEvent(t, h.wire))
	if nextCodexEvent(t, h.done) != PromptStalled {
		t.Fatal("expected a stalled draft")
	}
	h.noStart()
	h.send(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "local", "turn": map[string]string{"id": "old", "status": "interrupted"}}})
	h.states.until(t, "idle")
	h.screen.until(t, "> type a prompt")
	h.feed(nextCodexEvent(t, h.wire))
	h.feed(nextCodexEvent(t, h.wire))
	h.accept(h.request("turn/start", "follow up"), "new")
	if nextCodexEvent(t, h.done) != PromptSent {
		t.Fatal("no receipt for the replacement draft")
	}
	h.finish("new", "new answer")
	got := h.d.promptAnswer(h.s, id, "")
	if !got.Prompt.Taken || len(got.Turns) != 1 || got.Turns[0].Answer != "new answer" {
		t.Fatalf("failed recovery: %+v", got)
	}
	h.requireIDs()
	h.noStart()
}
