package session

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

func (h *codexQueueTest) start(id, text string) (int, string) {
	h.t.Helper()
	stage := nextCodexEvent(h.t, h.wire)
	if !strings.Contains(stage, "queue/") || strings.Count(stage, text) != 1 {
		h.t.Fatalf("wrong stage for %s: %q", id, stage)
	}
	h.feed(stage)
	commit := nextCodexEvent(h.t, h.wire)
	p, _ := h.d.queue.sent.get(id)
	if p.Position.Ticket == "" || commit != string(agentproto.QueueSubmit(p.Position.Ticket, false)) {
		h.t.Fatalf("wrong submit for %s: %q", id, commit)
	}
	h.feed(commit)
	req := h.request("turn/start", text)
	h.t.Logf("queue %s ticket %s request %d", id, p.Position.Ticket, req)
	return req, p.Position.Ticket
}

func TestCodexQueueIdentical(t *testing.T) {
	h := newCodexQueueTest(t)
	h.connect()
	const body = "same\n  café 界"
	ids := []string{h.enqueue(body), h.enqueue(body)}
	var last agentproto.Activity
	for i, id := range ids {
		req, ticket := h.start(id, body)
		if req != i+3 {
			t.Fatalf("request %d for %s", req, id)
		}
		if i > 0 {
			if last.Turn.Key == ticket || ids[0] == id {
				t.Fatal("duplicate ticket or queue ID")
			}
			h.d.noteProtocolTurn("pane", last.Turn, 73)
		}
		h.d.noteProtocolTurn("pane", &agentproto.TurnRecord{Key: "manual", Conversation: "local", Question: "same", Stop: agentproto.StopFinished, Answer: "unrelated"}, 73)
		if got := h.d.promptAnswer(h.s, id, ""); got.Prompt.Taken || len(got.Turns) != 0 || h.d.queue.count("pane") != 2-i {
			t.Fatalf("premature acceptance: %+v", got)
		}
		h.accept(req, id)
		if status := nextCodexEvent(t, h.done); status != PromptSent {
			t.Fatal(status)
		}
		last = h.finish(id, "answer "+id)
		got := h.d.promptAnswer(h.s, id, "")
		if !got.Prompt.Taken || len(got.Turns) != 1 || got.Turns[0].Key != ticket || got.Turns[0].Answer != "answer "+id {
			t.Fatalf("wrong answer: %+v", got)
		}
	}
	h.noStart()
	if h.d.queue.count("pane") != 0 || len(h.wire) != 0 || len(h.done) != 0 {
		t.Fatal("unexpected delivery after the second answer")
	}
	if err := matchCodexStarts(shutdownStarts(t, h), codexStart{0, 3, body, ids[0]}, codexStart{0, 4, body, ids[1]}); err != nil {
		t.Fatal(err)
	}
}

func (h *codexQueueTest) restore() *codexQueueTest {
	h.t.Helper()
	m := newsManifest(h.t, h.d, h.s)
	next := newCodexQueuePane(h.t, m.Sessions[0].ID)
	next.d.queue.restore(m.Daemon.Queue)
	next.d.restoreWindowRecords(m.Daemon)
	next.s.adoptState(m.Sessions[0].State, m.Sessions[0])
	next.d.resumeQueues()
	return next
}

func TestCodexQueueRestore(t *testing.T) {
	for _, step := range []string{"staged", "submitted", "accepted", "recorded"} {
		t.Run(step, func(t *testing.T) {
			h := newCodexQueueTest(t)
			accepted := make(chan struct{})
			release := make(chan struct{})
			resume := sync.OnceFunc(func() { close(release) })
			if step == "accepted" {
				h.beforeActivity = func(a agentproto.Activity) {
					if a.Turn != nil && a.Turn.QueueDraft == "" && a.Event == agentproto.ActivityPrompt {
						close(accepted)
						<-release
					}
				}
			}
			h.connect()
			defer resume()
			first, second := h.enqueue("first"), h.enqueue("second")
			if step == "staged" {
				stage := nextCodexEvent(t, h.wire)
				h.d.queue.shut(0)
				h.feed(stage)
				a := nextCodexEvent(t, h.records)
				if a.Turn.QueueDraft != "queue" || nextCodexEvent(t, h.done) != PromptStalled {
					t.Fatal("staged draft was submitted during shutdown")
				}
			} else {
				req, _ := h.start(first, "first")
				if step == "accepted" {
					h.accept(req, "original")
					nextCodexEvent(t, accepted)
				}
				if step == "recorded" {
					h.accept(req, "original")
					if status := nextCodexEvent(t, h.done); status != PromptSent {
						t.Fatal(status)
					}
				}
			}
			want := 2
			if step == "recorded" {
				want = 1
			}
			for _, path := range []string{"log", "handoff"} {
				q := restoredQueue(t, &h.d.queue, path)
				pq := q.panes["pane"]
				if pq == nil || len(pq.entries) != want || pq.entries[want-1].id != second {
					t.Fatalf("%s lost an entry", path)
				}
				if want == 2 {
					head := pq.entries[0]
					if head.id != first || head.state == queueWaiting || path == "log" && head.asks != asksTyped {
						t.Fatalf("%s may resend %s: %s", path, head.id, head.state)
					}
				}
			}
			next := h.restore()
			h.d.queue.shut(0)
			if step == "staged" {
				report(t, next.s, "pane", AgentStateWorking)
				report(t, next.s, "pane", AgentStateDone)
				next.d.deliverQueued("pane")
				if next.d.queue.count("pane") != 2 || len(h.wire)+len(next.wire) != 0 {
					t.Fatal("unconfirmed stage released the successor")
				}
				h.noStart()
				return
			}
			if step == "submitted" {
				h.accept(3, "original")
			}
			resume()
			if step != "recorded" {
				if status := nextCodexEvent(t, h.done); status != PromptSent {
					t.Fatal(status)
				}
			}
			end := h.finish("original", "original answer")
			if step != "recorded" {
				next.d.noteProtocolTurn("pane", &agentproto.TurnRecord{Key: "earlier", Conversation: "local", Question: "first", Stop: agentproto.StopFinished, Answer: "old"}, 73)
				next.d.noteQueueEvent(next.s.Name(), SessionEvent{Type: EventAgentState, Window: "pane", State: "working"})
				if next.d.promptAnswer(next.s, first, "").Prompt.Taken || next.d.queue.count("pane") != 2 {
					t.Fatal("the previous turn confirmed a restored entry")
				}
			}
			next.d.noteProtocolTurn("pane", end.Turn, 73)
			next.d.noteProtocolTurn("pane", end.Turn, 73)
			eventually(t, "exact receipt", time.Second, func() bool { return next.d.queue.count("pane") == 1 })
			got := next.d.promptAnswer(next.s, first, "")
			if !got.Prompt.Taken || len(got.Turns) != 1 || got.Turns[0].Answer != "original answer" || len(next.wire) != 0 {
				t.Fatalf("wrong answer after restore: %+v", got)
			}
			h.noStart()
		})
	}
}

func TestCodexQueueReceiptSource(t *testing.T) {
	for _, fault := range []string{"premature", "process", "thread", "pane", "truncated"} {
		t.Run(fault, func(t *testing.T) {
			h := newCodexQueueTest(t)
			h.connect()
			id := h.enqueue("one")
			stage := nextCodexEvent(t, h.wire)
			p, _ := h.d.queue.sent.get(id)
			bad := &agentproto.TurnRecord{Key: p.Position.Ticket, Conversation: "local", Question: "one", Stop: agentproto.StopFinished, Answer: "wrong"}
			window, pid := "pane", 73
			switch fault {
			case "premature":
				h.d.noteProtocolTurn(window, bad, pid)
			case "process":
				pid++
			case "thread":
				bad.Conversation = "wrong"
			case "pane":
				window = "other"
				h.d.markProtocolPane(window, agentproto.ProtocolCodex)
			case "truncated":
				bad.Key += " "
			}
			h.feed(stage)
			h.feed(nextCodexEvent(t, h.wire))
			req := h.request("turn/start", "one")
			if fault != "premature" {
				h.d.noteProtocolTurn(window, bad, pid)
			}
			if got := h.d.promptAnswer(h.s, id, ""); got.Prompt.Taken || len(got.Turns) > 0 {
				t.Errorf("accepted a mismatched receipt before reply: %+v", got)
			}
			h.accept(req, "actual")
			if status := nextCodexEvent(t, h.done); status != PromptSent {
				t.Fatal(status)
			}
			h.finish("actual", "right")
			if got := h.d.promptAnswer(h.s, id, ""); !got.Prompt.Taken || len(got.Turns) != 1 || got.Turns[0].Answer != "right" {
				t.Fatalf("receipt displaced the real answer: %+v", got)
			}
			h.noStart()
		})
	}
}

func TestCodexQueueHumanDraft(t *testing.T) {
	for _, point := range []string{"stage", "submit"} {
		t.Run(point, func(t *testing.T) {
			h := newCodexQueueTest(t)
			h.connect()
			id := h.enqueue("queued\n  other")
			frame := nextCodexEvent(t, h.wire)
			if point == "submit" {
				h.feed(frame)
				frame = nextCodexEvent(t, h.wire)
			}
			const human = "human\n  distinct 界"
			h.feed(bracketedPasteStart + human + bracketedPasteEnd)
			h.screen.until(t, "> human⏎  distinct 界")
			h.feed(frame)
			h.screen.until(t, "> human⏎  distinct 界")
			h.feed("\r")
			req := h.request("turn/start", human)
			h.accept(req, "human")
			h.finish("human", "unrelated")
			if got := nextCodexEvent(t, h.done); got != PromptStalled {
				t.Fatal(got)
			}
			if got := h.d.promptAnswer(h.s, id, ""); got.Prompt.Taken || len(got.Turns) != 0 || h.d.queue.count("pane") != 1 {
				t.Fatalf("draft changed the queue: %+v", got)
			}
			h.noStart()
		})
	}
}

func TestCodexQueueReplacement(t *testing.T) {
	for _, path := range []string{"handoff", "snapshot", "append"} {
		for _, phase := range []string{"staged", "submitted", "accepted"} {
			for _, pid := range []int{73, 74} {
				t.Run(fmt.Sprintf("%s/%s/pid%d", path, phase, pid), func(t *testing.T) {
					runCodexReplacement(t, path, phase, pid)
				})
			}
		}
	}
}

func runCodexReplacement(t *testing.T, path, phase string, pid int) {
	h := newCodexQueueTest(t)
	log := filepath.Join(t.TempDir(), "messages.log")
	if path == "append" {
		h.d.log.open(log, 0, h.d.messageRows)
		t.Cleanup(func() {
			h.d.log.freeze(time.Now().Add(5 * time.Second))
			if h.d.log.f != nil {
				_ = h.d.log.f.Close()
			}
		})
		if !h.d.log.syncedBy(time.Now().Add(5 * time.Second)) {
			t.Fatal("initial log")
		}
	}
	accepted, release := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	h.beforeActivity = func(a agentproto.Activity) {
		if a.Event == agentproto.ActivityPrompt && a.Turn != nil && a.Turn.QueueDraft == "" {
			close(accepted)
			<-release
		}
	}
	h.connect()
	defer resume()
	const body = "one\n  界"
	id := h.enqueue(body)
	staged := phase == "staged"
	var req int
	if staged {
		stage := nextCodexEvent(t, h.wire)
		h.d.queue.shut(0)
		h.feed(stage)
		if a := nextCodexEvent(t, h.records); a.Turn.QueueDraft != "queue" || nextCodexEvent(t, h.done) != PromptStalled {
			t.Fatal("missing staged draft")
		}
	} else {
		req, _ = h.start(id, body)
		if phase == "accepted" {
			h.accept(req, "one")
			nextCodexEvent(t, accepted)
		}
		h.d.queue.shut(0)
	}
	old, _ := h.d.queue.sent.get(id)
	var next *codexQueueTest
	if path == "handoff" {
		next = h.restore()
	} else {
		saved := newSavedMessages()
		if path == "snapshot" {
			for _, row := range h.d.queue.savedRows(false) {
				saved.apply(decodeLogRow(encodeLogRow(nil, row)))
			}
		} else {
			if !h.d.log.syncedBy(time.Now().Add(5 * time.Second)) {
				t.Fatal("phase log")
			}
			if _, bad, err := readMessageLog(log, saved.apply); bad || err != nil {
				t.Fatal(bad, err)
			}
		}
		next = newCodexQueuePane(t, h.s.ID)
		next.d.takeSaved(saved, map[string]string{h.s.ID: next.s.Name()})
		next.d.wakeMessages(next.s, true)
	}
	rp := next.p.pty.(*remotePane)
	rp.mu.Lock()
	rp.fg.pid, rp.fg.shellPID = pid, pid
	rp.mu.Unlock()
	next.pid = pid
	next.connect()
	next.d.deliverQueued("pane")
	cur, ok := next.d.queue.sent.get(id)
	if !ok || cur.Position != old.Position || cur.Position.Staged != staged || cur.Position.Ticket == "" || cur.Position.PID != 73 || cur.Position.Thread != "local" || !cur.Stalled || cur.Took {
		t.Fatalf("wrong recovery: %+v, want %+v", cur, old)
	}
	next.feed(string(agentproto.QueueSubmit(cur.Position.Ticket, false)) + "probe")
	next.screen.until(t, "> probe")
	next.d.queue.shut(time.Second)
	if next.d.queue.count("pane") != 1 || len(next.wire) != 0 || next.p.typedSeq.Load() != 0 || len(next.states) != 0 {
		t.Fatal("replacement replayed the body")
	}
	next.noStart()
	q := &next.d.queue
	q.mu.Lock()
	head := q.panes["pane"].entries[0]
	held := head.unwatch
	exact := head.id == id && head.text == body && head.state == queueStalled && head.delivery != nil && head.delivery.pos == cur.Position
	q.mu.Unlock()
	if !exact {
		t.Fatalf("lost queue identity for %s", id)
	}
	t.Logf("id=%s staged=%t ticket=%s pid=%d body=%q", id, staged, cur.Position.Ticket, pid, body)
	wrong := &agentproto.TurnRecord{Key: cur.Position.Ticket, Conversation: "local", Question: "one", Stop: agentproto.StopFinished, Answer: "wrong"}
	next.d.noteProtocolTurn("pane", wrong, 74)
	next.d.noteProtocolTurn("pane", wrong, 74)
	if staged {
		next.d.noteProtocolTurn("pane", wrong, 73)
	}
	if got := next.d.promptAnswer(next.s, id, ""); got.Prompt.Taken || len(got.Turns) > 0 || q.count("pane") != 1 {
		t.Fatalf("wrong receipt took %s", id)
	}
	if phase == "submitted" {
		h.accept(req, "one")
		nextCodexEvent(t, accepted)
	}
	resume()
	var want []codexStart
	if !staged {
		if status := nextCodexEvent(t, h.done); status != PromptSent {
			t.Fatalf("original delivery: %s", status)
		}
		end := h.finish("one", "original")
		next.d.noteProtocolTurn("pane", end.Turn, 73)
		nextCodexEvent(t, held)
		next.d.noteProtocolTurn("pane", end.Turn, 73)
		next.d.noteProtocolTurn("pane", wrong, 74)
		got := next.d.promptAnswer(next.s, id, "")
		if !got.Prompt.Taken || len(got.Turns) != 1 || got.Turns[0].Answer != "original" || q.count("pane") != 0 {
			t.Fatalf("wrong restored answer for %s: %+v", id, got)
		}
		want = append(want, codexStart{0, 3, body, "one"})
	}
	h.noStart()
	if err := matchCodexStarts(shutdownStarts(t, h, next), want...); err != nil {
		t.Fatal(err)
	}
	if len(h.wire) != 0 || len(next.wire) != 0 || next.p.typedSeq.Load() != 0 {
		t.Fatal("unexpected delivery through shutdown")
	}
}

func TestCodexQueueCancelWritten(t *testing.T) {
	h := newCodexQueueTest(t)
	h.connect()
	id := h.queueShell("one")
	commit := h.pendingSubmit(id)
	h.refuseCancel(id)
	if status := nextCodexEvent(t, h.done); status != PromptStalled {
		t.Fatal(status)
	}
	watch := h.heldReceipt(id)
	h.refuseCancel(id)
	h.cancelAll([]string{id}, nil)
	h.feed(commit)
	h.flushChecks(id)
	h.finishPending(id, "one", watch)
}

func TestCodexQueueOlderAdapter(t *testing.T) {
	for _, args := range [][]string{
		{"tuios", "agent-proto", "--protocol", "codex", "--", "codex"},
		{"tuios", "agent-proto", "--protocol", "codex", "--", "codex", "--queue-tickets"},
		{"tuios", "agent-proto", "--protocol=codex", "--", "codex"},
		{"tuios", "agent-proto", "--cwd", "/tmp", "--protocol", "codex", "--", "codex"},
	} {
		h := newCodexQueueTest(t)
		rp := h.p.pty.(*remotePane)
		rp.mu.Lock()
		rp.fg.argv = args
		rp.mu.Unlock()
		if err := h.Report(t.Context(), "idle", "", "", ""); err != nil {
			t.Fatal(err)
		}
		t.Logf("legacy adapter argv=%q", args)
		id := h.enqueue("private")
		if got := nextCodexEvent(t, h.wire); got != bracketedPasteStart+"private"+bracketedPasteEnd {
			t.Fatalf("wrong paste: %q", got)
		}
		if got := nextCodexEvent(t, h.wire); got != "\r" {
			t.Fatalf("wrong Enter: %q", got)
		}
		p, ok := h.d.queue.sent.get(id)
		if !ok || !p.Position.legacy() || p.Took {
			t.Fatal("wrong path", p)
		}
		if status := nextCodexEvent(t, h.done); status != PromptStalled || len(h.wire) != 0 {
			t.Fatal(status)
		}
	}
}

func TestCodexQueueCompletionInsideStage(t *testing.T) {
	h := newCodexQueueTest(t)
	h.connect()
	h.feed("earlier\r")
	h.states.until(t, "working")
	h.accept(h.request("turn/start", "earlier"), "prior")
	if err := h.Report(t.Context(), "idle", "", "", ""); err != nil {
		t.Fatal(err)
	}
	const body = "queued\n  café 界"
	id := h.enqueue(body)
	stage := nextCodexEvent(t, h.wire)
	if !strings.HasPrefix(stage, "\x1b[>200~queue/") || !strings.HasSuffix(stage, "\n"+body+bracketedPasteEnd) {
		t.Fatalf("wrong stage %q", stage)
	}
	split := strings.Index(stage, "界") + 1
	h.feed(stage[:split])
	h.finish("prior", "old")
	h.feed(stage[split:])
	a := nextCodexEvent(t, h.records)
	p, _ := h.d.queue.sent.get(id)
	if a.Turn == nil || a.Turn.QueueDraft != "queue" || a.Turn.Key != p.Position.Ticket || !p.Position.Staged {
		t.Fatalf("staging failed after the earlier turn: %+v", a)
	}
	if status := nextCodexEvent(t, h.done); status != PromptStalled || len(h.wire) != 0 || h.d.queue.count("pane") != 1 {
		t.Fatalf("unexpected submission: %s", status)
	}
	if got := h.d.promptAnswer(h.s, id, ""); got.Prompt.Taken || len(got.Turns) > 0 {
		t.Fatal(got)
	}
	h.noStart()
}

func TestCodexQueueExpiredCommit(t *testing.T) {
	h := newCodexQueueTest(t)
	h.d.promptStallOverride = 0
	h.connect()
	id := h.queueShell("delayed")
	commit := h.pendingSubmit(id)
	select {
	case status := <-h.done:
		if status != PromptStalled {
			t.Fatal(status)
		}
	case <-time.After(2 * promptStallDefault):
		t.Fatal("queue did not stall")
	}
	h.refuseCancel(id)
	h.cancelAll([]string{id}, nil)
	h.feed(commit)
	h.flushChecks(id)
	h.feed("probe")
	h.screen.until(t, "> probe")
	if len(h.states) != 0 || h.d.queue.count("pane") != 1 {
		t.Fatal("the expired submit started a turn or left the queue")
	}
	h.noStart()
	if err := matchCodexStarts(shutdownStarts(t, h)); err != nil {
		t.Fatal(err)
	}
}
