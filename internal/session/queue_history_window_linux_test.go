package session

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
	"tuios.dev/vt"
)

type historyReporter struct{ *codexQueueTest }

func (r historyReporter) Report(_ context.Context, state, _, _, _ string) error {
	st, _ := ParseAgentState(state)
	_, _, err := r.s.ApplyAgentReport(r.p.windowID, AgentReport{State: st, Harness: "codex"})
	r.states <- state
	return err
}

func (r historyReporter) ReportActivity(_ context.Context, a agentproto.Activity) error {
	r.d.recordAgentActivity(r.s, r.p.windowID, &AgentActivityReport{Event: a.Event, Text: a.Text, Turn: a.Turn, reporterPID: r.pid}, AgentStateWorking)
	r.records <- a
	return nil
}

func historyPane(primary *codexQueueTest, index int) *codexQueueTest {
	t, d, s := primary.t, primary.d, primary.s
	pid := primary.pid + index
	window := fmt.Sprintf("side-%02d", index)
	wire := make(codexFrames, 16)
	rp := &remotePane{stream: wire, br: bufio.NewReader(wire), fgRunning: true, fg: foregroundInfo{pid: pid, shellPID: pid, argv: []string{"tuios", "agent-proto", "--protocol", "codex", "--queue-tickets", "--", "codex"}}}
	p := &PTY{ID: "test-" + window, windowID: window, pty: rp, ctx: d.ctx, terminal: vt.NewEmulator(80, 24)}
	p.home.Store(s)
	paintPane(t, p, "\x1b[?2004h> \x1b[2mtype a prompt\x1b[0m")
	s.ptysMu.Lock()
	s.ptys[p.ID] = p
	s.ptysMu.Unlock()
	closePane := sync.OnceFunc(func() {
		s.ptysMu.Lock()
		delete(s.ptys, p.ID)
		s.ptysMu.Unlock()
		_ = rp.Close()
		_ = p.terminal.Close()
	})
	t.Cleanup(closePane)
	if err := s.mutateState(func(st *SessionState) error {
		st.Windows = append(st.Windows, WindowState{ID: window, PTYID: p.ID, AgentHarness: "codex", AgentSessionID: "local"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d.markProtocolPane(window, agentproto.ProtocolCodex)
	h := &codexQueueTest{t: t, d: d, s: s, p: p, pid: pid, wire: wire, screen: make(codexFrames, 256), requests: make(codexFrames, 32), states: make(codexFrames, 32), records: make(chan agentproto.Activity, 32), closePane: closePane}
	h.connectWith(func(in, replies io.Reader, out io.Writer) (func(context.Context) int, <-chan struct{}) {
		a := &agentproto.Session{In: in, Out: h.screen, Events: agentproto.NewEvents(), Reporter: historyReporter{h}}
		a.Agent = agentproto.NewCodex(replies, out, "test", a.Emit)
		return a.Run, a.Agent.Done()
	})
	go func() {
		for {
			select {
			case <-t.Context().Done():
				return
			case <-h.screen:
			}
		}
	}()
	return h
}

type historyCall struct {
	id, window, ticket, body string
	req                      int
}

func historyStart(h *codexQueueTest, body string) historyCall {
	h.t.Helper()
	window := h.p.windowID
	res, err := h.d.verbQueuePrompt(nil, mustJSON(map[string]string{"session": h.s.Name(), "window": window, "text": body}))
	if err != nil {
		h.t.Fatal(err)
	}
	id := res.(map[string]any)["id"].(string)
	req, ticket := h.start(id, body)
	return historyCall{id, window, ticket, body, req}
}

func historyAnswer(h *codexQueueTest, c historyCall) {
	h.t.Helper()
	synctest.Sleep(h.d.queue.restFor())
	h.accept(c.req, c.id)
	historyFinish(h, c)
}

func historyFinish(h *codexQueueTest, c historyCall) {
	h.t.Helper()
	end := h.finish(c.id, "answer "+c.id)
	if end.Turn == nil || end.Turn.Key != c.ticket || end.Turn.Answer != "answer "+c.id {
		h.t.Fatalf("wrong completion for %+v: %+v", c, end)
	}
	turns, _ := h.d.protoTurns.read(c.window)
	last := turns[len(turns)-1]
	if last.Key != c.ticket || last.reporterPID != h.pid || last.Question != c.body || last.Answer != "answer "+c.id || last.End != transcriptview.EndAnswered {
		h.t.Fatalf("wrong pane answer: %+v", last)
	}
}

func historyStall(h *codexQueueTest, c historyCall) <-chan struct{} {
	h.t.Helper()
	q := &h.d.queue
	var stop <-chan struct{}
	eventually(h.t, "scheduler stalls submitted head", 5*time.Second, func() bool {
		q.mu.Lock()
		defer q.mu.Unlock()
		pane := q.panes[c.window]
		if pane == nil || pane.delivering || len(pane.entries) != 1 {
			return false
		}
		e := pane.entries[0]
		if e.id != c.id || e.state != queueStalled || e.delivery == nil || e.delivery.pos.Staged || e.delivery.pos.Ticket != c.ticket || e.submitted == 0 {
			return false
		}
		stop = e.unwatch
		return stop != nil
	})
	for len(h.wire) > 0 {
		frame := <-h.wire
		if frame != string(agentproto.QueueSubmit(c.ticket, true)) {
			h.t.Fatalf("unexpected replay for %s: %q", c.id, frame)
		}
		h.feed(frame)
	}
	p, ok := q.sent.get(c.id)
	if !ok || !p.Pinned || !p.Stalled || p.Took {
		h.t.Fatalf("missing pending metadata: %+v", p)
	}
	h.t.Logf("stalled window=%s id=%s ticket=%s pid=%d pinned=%t submitted=true", c.window, c.id, c.ticket, h.pid, p.Pinned)
	return stop
}

func historyLookup(h *codexQueueTest, c historyCall) string {
	h.t.Helper()
	result, err := h.d.verbReadAgent(nil, mustJSON(map[string]string{"session": h.s.Name(), "answer_to": c.id}))
	if err != nil {
		if err.Code != ErrVerbInvalidParams || result != nil {
			h.t.Fatal(err)
		}
		return ErrVerbInvalidParams
	}
	r := result.(*ReadAgentResult)
	if r.Prompt.ID != c.id || r.Window != c.window {
		h.t.Fatalf("wrong ID or pane: %+v", r)
	}
	if r.Prompt.Status == PromptAnswerAnswered && (len(r.Turns) != 1 || r.Turns[0].Key != c.ticket || r.Turns[0].Answer != "answer "+c.id || !r.Prompt.Taken) {
		h.t.Fatalf("wrong answer for %s: %+v", c.id, r)
	}
	return r.Prompt.Status
}

func historyWindow(h *codexQueueTest, phase string, calls []historyCall, heads int) bool {
	h.t.Helper()
	var got, want, missing, extra []string
	statuses := make(map[string]string)
	boundary := max(0, len(calls)-256)
	for i, c := range calls {
		status := historyLookup(h, c)
		if _, dup := statuses[c.id]; dup {
			h.t.Fatal("repeated prompt ID")
		}
		statuses[c.id] = status
		known := status != ErrVerbInvalidParams
		if known {
			got = append(got, c.id)
		}
		if i >= boundary {
			want = append(want, c.id)
			if !known {
				missing = append(missing, c.id)
			}
		} else if known {
			extra = append(extra, c.id)
		}
	}
	var stored []string
	pins := 0
	for _, p := range h.d.queue.sent.snapshot() {
		stored = append(stored, p.ID)
		if p.Pinned {
			pins++
		}
	}
	if !slices.Equal(stored, got) {
		h.t.Fatal("public lookup and stored history differ")
	}
	first, old, last := calls[heads].id, calls[0].id, calls[len(calls)-1].id
	if statuses[last] != PromptAnswerAnswered {
		h.t.Fatalf("lost newest answer for %s", last)
	}
	h.t.Logf("phase=%s total=%d tracked=%d pinned=%d oldest=%s:%s first_later=%s:%s newest=%s:%s missing=%v extra=%v", phase, len(calls), len(got), pins, old, statuses[old], first, statuses[first], last, statuses[last], missing, extra)
	return slices.Equal(got, want)
}

func historyHandoff(h *codexQueueTest) {
	h.t.Helper()
	h.d.queue.shut(time.Second)
	m := newsManifest(h.t, h.d, h.s)
	h.t.Logf("manifest version=%d sent=%d", m.Header.Version, len(m.Daemon.Queue.Sent))
	h.successor(func(next *codexQueueTest) {
		next.d.unmarkProtocolPane("pane")
		next.d.queue.restore(m.Daemon.Queue)
		next.d.restoreWindowRecords(m.Daemon)
		next.s.adoptState(m.Sessions[0].State, m.Sessions[0])
	})
	h.d.resumeQueues()
}

func runHistoryCase(t *testing.T, name string, test func(*testing.T)) {
	t.Helper()
	t.Run(name, func(t *testing.T) { synctest.Test(t, test) })
}

func TestQueueHistoryWindow(t *testing.T) {
	for _, tc := range []struct {
		name          string
		heads         int
		late, handoff bool
	}{
		{"control", 1, false, false},
		{"single", 1, true, false},
		{"handoff", 1, true, true},
		{"many", 8, true, false},
	} {
		runHistoryCase(t, tc.name, func(t *testing.T) {
			h := newCodexQueueTest(t)
			h.connect()
			panes := []*codexQueueTest{h}
			for i := 1; i < tc.heads; i++ {
				panes = append(panes, historyPane(h, i))
			}
			later := historyPane(h, tc.heads)
			var calls []historyCall
			var stops []<-chan struct{}
			for i, p := range panes {
				c := historyStart(p, fmt.Sprintf("head-%02d", i))
				calls = append(calls, c)
				if !tc.late {
					historyAnswer(p, c)
					eventually(t, "head retired", time.Second, func() bool { return p.d.queue.count(c.window) == 0 })
				}
			}
			if tc.late {
				for i, p := range panes {
					stops = append(stops, historyStall(p, calls[i]))
				}
			}
			var bad []string
			check := func(phase string) {
				if !historyWindow(h, phase, calls, tc.heads) {
					bad = append(bad, phase)
				}
			}
			for i := 1; i <= 256; i++ {
				c := historyStart(later, fmt.Sprintf("later-%03d", i))
				calls = append(calls, c)
				historyAnswer(later, c)
				if len(calls) == 256 || len(calls) == 257 || i == 256 {
					eventually(t, "later head retired", time.Second, func() bool { return later.d.queue.count(c.window) == 0 })
					check(fmt.Sprintf("later-%03d", i))
				}
			}
			if tc.handoff {
				historyHandoff(h)
				stops[0] = historyStall(h, calls[0])
				check("restored-pending")
			}
			if tc.late {
				for i, p := range panes {
					c := calls[i]
					p.accept(c.req, c.id)
					nextCodexEvent(t, stops[i])
					if meta, ok := p.d.queue.sent.get(c.id); ok && (!meta.Took || meta.Pinned || meta.Stalled) {
						t.Fatalf("bad release: %+v", meta)
					}
					if p.d.queue.count(c.window) != 0 {
						t.Fatal("pending head did not retire")
					}
				}
				check("unpin")
				for i, p := range panes {
					historyFinish(p, calls[i])
					p.requireSingleHistoryTurn(calls[i])
					t.Logf("closed window=%s id=%s ticket=%s exact_answer=%q", calls[i].window, calls[i].id, calls[i].ticket, "answer "+calls[i].id)
				}
				check("completed")
				if tc.handoff {
					historyHandoff(h)
					h.requireSingleHistoryTurn(calls[0])
					check("restored-completed")
				}
			}
			var refill []historyCall
			for i := range tc.heads {
				c := historyStart(h, fmt.Sprintf("recovery-%02d", i))
				calls = append(calls, c)
				refill = append(refill, c)
				historyAnswer(h, c)
			}
			eventually(t, "refill retired", time.Second, func() bool { return h.d.queue.count("pane") == 0 })
			check("refilled")
			var want []codexStart
			for i, c := range calls[:tc.heads] {
				want = append(want, codexStart{i, 3, c.body, c.id})
				if i == 0 {
					for j, r := range refill {
						want = append(want, codexStart{0, 4 + j, r.body, r.id})
					}
				}
			}
			for j, c := range calls[tc.heads : tc.heads+256] {
				want = append(want, codexStart{tc.heads, 3 + j, c.body, c.id})
			}
			servers := append(panes, later)
			for _, p := range servers[1:] {
				p.shutdown()
			}
			if err := matchCodexStarts(shutdownStarts(t, servers...), want...); err != nil {
				t.Fatal(err)
			}
			for _, p := range servers {
				if len(p.wire) != 0 {
					t.Fatal("unexpected replay")
				}
			}
			t.Logf("heads=%d later=256 exact_starts=%d exact_answers=%d replay=0 deviations=%v", tc.heads, len(want), len(want), bad)
			if len(bad) > 0 {
				t.Errorf("the last 256 public IDs differ at %v", bad)
			}
		})
	}
}

func (h *codexQueueTest) requireSingleHistoryTurn(c historyCall) {
	h.t.Helper()
	turns, _ := h.d.protoTurns.read(c.window)
	if len(turns) != 1 || turns[0].Key != c.ticket || turns[0].Answer != "answer "+c.id || turns[0].End != transcriptview.EndAnswered {
		h.t.Fatalf("wrong completed head: %+v", turns)
	}
}
