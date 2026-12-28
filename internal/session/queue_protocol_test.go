package session

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"tuios.dev/vt"
)

type queueWire struct {
	*io.PipeWriter
	mu     sync.Mutex
	frames []string
	lost   bool
}

func (w *queueWire) Read([]byte) (int, error) { return 0, io.EOF }

func (w *queueWire) Write(data []byte) (int, error) {
	w.mu.Lock()
	w.frames = append(w.frames, string(data))
	drop := !w.lost && strings.Contains(string(data), "submit/")
	if drop {
		w.lost = true
	}
	w.mu.Unlock()
	if drop {
		return len(data), nil
	}
	for i, b := range data {
		if _, err := w.PipeWriter.Write([]byte{b}); err != nil {
			return i, err
		}
	}
	return len(data), nil
}

type queueReporter struct {
	d      *Daemon
	s      *Session
	events chan string
}

func (r *queueReporter) Report(_ context.Context, state, _, _, _ string) error {
	st := map[string]AgentState{"idle": AgentStateIdle, "working": AgentStateWorking, "done": AgentStateDone}[state]
	r.s.stateMu.Lock()
	w := &r.s.state.Windows[0]
	w.AgentState, w.AgentStateAt = st, time.Now().UnixNano()
	r.s.stateMu.Unlock()
	r.events <- state
	return nil
}

func (r *queueReporter) Hold(context.Context, string, []string) (string, string, error) {
	return "", "", fmt.Errorf("unexpected question")
}

func (r *queueReporter) ReportActivity(_ context.Context, a agentproto.Activity) error {
	report := &AgentActivityReport{Event: a.Event, Turn: a.Turn, Text: a.Text, reporterPID: 42}
	draft := a.Turn != nil && a.Turn.QueueDraft != ""
	if draft {
		r.events <- a.Turn.QueueDraft
	}
	r.d.recordAgentActivity(r.s, "window", report, AgentStateWorking)
	if !draft {
		r.events <- a.Event
	}
	return nil
}

func (r *queueReporter) await(t *testing.T, want string) {
	t.Helper()
	select {
	case got := <-r.events:
		if got != want {
			t.Fatalf("event %s, want %s", got, want)
		}
	case <-time.After(6 * time.Second):
		t.Fatalf("missing %s", want)
	}
}

func protocolQueueFixture(t *testing.T) (*Daemon, *Session, *PTY, *queueWire, *io.PipeReader) {
	t.Helper()
	d := NewDaemon(&DaemonConfig{AgentDetectInterval: -1})
	s, err := d.manager.CreateSession("synthetic", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	in, keys := io.Pipe()
	wire := &queueWire{PipeWriter: keys}
	rp := &remotePane{stream: wire, br: bufio.NewReader(wire), fgRunning: true, fg: foregroundInfo{pid: 42, shellPID: 42, argv: []string{"tuios", "agent-proto", "--protocol", "codex", "--queue-tickets", "--", "codex"}}}
	p := &PTY{ID: "pty", windowID: "window", pty: rp, ctx: d.ctx, terminal: vt.NewEmulator(80, 24)}
	p.home.Store(s)
	paintPane(t, p, "\x1b[?2004h> \x1b[2mtype a prompt\x1b[0m")
	s.ptysMu.Lock()
	s.ptys[p.ID] = p
	s.ptysMu.Unlock()
	s.stateMu.Lock()
	s.state.Windows = []WindowState{{ID: "window", PTYID: p.ID, AgentState: AgentStateIdle, AgentSessionID: "thread", AgentHarness: "codex"}}
	s.stateMu.Unlock()
	d.markProtocolPane("window", agentproto.ProtocolCodex)
	d.queue.rest = time.Nanosecond
	t.Cleanup(func() {
		d.cancel()
		_ = in.Close()
		_ = rp.Close()
		s.ptysMu.Lock()
		delete(s.ptys, p.ID)
		s.ptysMu.Unlock()
		d.manager.Shutdown()
		_ = p.terminal.Close()
	})
	return d, s, p, wire, in
}

func TestQueueProtocolEndToEnd(t *testing.T) {
	runQueueProtocol(t, false)
}

func TestQueueProtocolIdentical(t *testing.T) {
	runQueueProtocol(t, true)
}

func runQueueProtocol(t *testing.T, identical bool) {
	d, s, _, wire, in := protocolQueueFixture(t)
	r := &queueReporter{d, s, make(chan string, 32)}
	input, toAdapter := io.Pipe()
	fromAdapter, output := io.Pipe()
	defer input.Close()
	defer fromAdapter.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	adapter := &agentproto.Session{In: in, Out: io.Discard, Reporter: r, Events: agentproto.NewEvents()}
	adapter.Agent = agentproto.NewCodex(input, output, "1.2.3", adapter.Emit)
	stopped := make(chan int, 1)
	go func() { stopped <- adapter.Run(ctx) }()
	dec, enc := json.NewDecoder(fromAdapter), json.NewEncoder(toAdapter)
	next := func(want string) map[string]any {
		t.Helper()
		var m map[string]any
		if err := dec.Decode(&m); err != nil || m["method"] != want {
			t.Fatalf("want %s, got %v (%v)", want, m["method"], err)
		}
		return m
	}
	send := func(v any) {
		t.Helper()
		if err := enc.Encode(v); err != nil {
			t.Fatal(err)
		}
	}
	reply := func(req map[string]any, result any) { send(map[string]any{"id": req["id"], "result": result}) }
	reply(next("initialize"), map[string]any{"userAgent": "codex/0.99"})
	next("initialized")
	reply(next("thread/start"), map[string]any{"thread": map[string]any{"id": "thread"}})
	r.await(t, "idle")
	bodies := []string{"same\n    café 界", "same\n  café 界"}
	if identical {
		bodies[1] = bodies[0]
	}
	ids := []string{}
	done := make(chan string, 4)
	for _, body := range bodies {
		w := s.GetState().Windows[0]
		q, err := d.queuePrompt(s, &w, &queueEntry{text: body, by: queueByHuman, origin: queueOrigin{kind: queueByHuman}, done: func(status string) { done <- status }})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, q.ID)
	}
	for i, body := range bodies {
		if i > 0 {
			go d.deliverQueued("window")
		}
		r.await(t, "queue")
		if i == 0 {
			r.await(t, "check")
		}
		r.await(t, "working")
		start := next("turn/start")
		parts := start["params"].(map[string]any)["input"].([]any)
		if len(parts) != 1 || parts[0].(map[string]any)["text"] != body {
			t.Fatal("wrong body")
		}
		p, _ := d.queue.sent.get(ids[i])
		if p.Took || p.Position.Ticket == "" || d.queue.count("window") != 2-i {
			t.Fatal("premature acceptance")
		}
		if identical && i == 1 {
			old, _ := d.queue.sent.get(ids[0])
			if old.Position.Ticket == p.Position.Ticket {
				t.Fatal("reused ticket")
			}
			d.noteProtocolTurn("window", &agentproto.TurnRecord{Key: old.Position.Ticket, Conversation: "thread", Question: "same", Stop: agentproto.StopFinished, Answer: "answer-0"}, 42)
			d.queue.mu.Lock()
			head := d.queue.panes["window"].entries[0]
			d.queue.mu.Unlock()
			if head.id != ids[1] || d.promptAnswer(s, ids[1], "").Prompt.Taken {
				t.Fatal("prior receipt took the second prompt")
			}
			select {
			case <-head.delivery.accepted:
				t.Fatal("accepted a replay")
			default:
			}
		}
		turn := fmt.Sprintf("turn-%d", i)
		reply(start, map[string]any{"turn": map[string]any{"id": turn, "status": "inProgress"}})
		r.await(t, agentproto.ActivityPrompt)
		if status := <-done; status != PromptSent {
			t.Fatal(status)
		}
		answer := fmt.Sprintf("answer-%d", i)
		send(map[string]any{"method": "item/completed", "params": map[string]any{"threadId": "thread", "turnId": turn, "item": map[string]any{"type": "agentMessage", "id": "final", "text": answer}}})
		send(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "thread", "turn": map[string]any{"id": turn, "status": "completed"}}})
		r.await(t, "done")
		r.await(t, agentproto.ActivityTurnEnd)
		got := d.promptAnswer(s, ids[i], "")
		if !got.Prompt.Taken || len(got.Turns) != 1 || got.Turns[0].Answer != answer || got.Turns[0].Key != p.Position.Ticket {
			t.Fatalf("wrong answer %+v", got)
		}
	}
	cancel()
	<-stopped
	wire.mu.Lock()
	defer wire.mu.Unlock()
	all := strings.Join(wire.frames, "")
	if strings.Count(all, "queue/") != 2 || strings.Count(all, "submit/") != 3 || strings.Count(all, "check/") != 1 || strings.Count(all, "same") != 2 || d.queue.count("window") != 0 {
		t.Fatalf("unexpected delivery %q", all)
	}
}

func TestQueueProtocolGuard(t *testing.T) {
	for _, kind := range []string{"same human input", "typed", "owner", "pty", "conversation", "question", "screen", "busy", "new state", "disabled", "cancel", "upgrade", "reconnect", "wrong receipt", "wrong pid", "pending ack"} {
		t.Run(kind, func(t *testing.T) {
			d, s, p, wire, in := protocolQueueFixture(t)
			d.promptStallOverride = 180 * time.Millisecond
			e := &queueEntry{id: "prompt", origin: queueOrigin{kind: queueByHuman}, text: "one", state: queueDelivering}
			q := &d.queue
			pq := &paneQueue{sid: s.ID, entries: []*queueEntry{e}, delivering: true}
			q.panes = map[string]*paneQueue{"window": pq}
			q.sent.add(sentPrompt{ID: e.id, Window: "window", Session: s.ID})
			w := s.GetState().Windows[0]
			done := make(chan string, 1)
			go func() {
				status, _, _, _ := d.typeQueued(s, &w, e)
				done <- status
			}()
			rd := bufio.NewReader(in)
			read := func() {
				t.Helper()
				for range 2 {
					if _, err := rd.ReadString('~'); err != nil {
						t.Fatal(err)
					}
				}
			}
			read()
			sent, _ := q.sent.get(e.id)
			ticket := sent.Position.Ticket
			if ticket == "" {
				t.Fatal("no ticket")
			}
			pid := 42
			switch kind {
			case "same human input":
				p.noteHumanKeyAt([]byte("one"), false)
			case "typed":
				p.typedSeq.Add(1)
			case "owner":
				p.pty.(*remotePane).mu.Lock()
				p.pty.(*remotePane).fg.pid = 52
				p.pty.(*remotePane).mu.Unlock()
			case "pty", "conversation", "question", "busy", "new state":
				s.stateMu.Lock()
				now := &s.state.Windows[0]
				switch kind {
				case "pty":
					now.PTYID = "other"
				case "conversation":
					now.AgentSessionID = "other"
				case "question":
					now.AgentState = AgentStateNeedsInput
				case "busy":
					now.AgentState = AgentStateWorking
				case "new state":
					now.AgentStateAt++
				}
				s.stateMu.Unlock()
			case "screen":
				paintPane(t, p, "answer> press a number")
			case "disabled":
				q.mu.Lock()
				e.disabled = true
				q.mu.Unlock()
			case "cancel":
				q.mu.Lock()
				pq.entries = nil
				q.mu.Unlock()
			case "upgrade":
				q.shut(time.Second)
			case "reconnect":
				d.unmarkProtocolPane("window")
			case "wrong receipt":
				ticket += "x"
			case "wrong pid":
				pid++
			}
			q.protocolReceipt("window", &agentproto.TurnRecord{Key: ticket, Conversation: "thread", QueueDraft: "queue"}, pid)
			if kind == "pending ack" {
				read()
				h := q.handoffState()
				var restored agentQueues
				restored.restore(h)
				re := restored.panes["window"].entries[0]
				if re.delivery == nil || re.state != queueStalled || re.delivery.pos.Ticket != ticket {
					t.Fatal("upgrade lost pending prompt")
				}
				restored.protocolReceipt("window", &agentproto.TurnRecord{Key: ticket, Conversation: "thread"}, pid)
				select {
				case <-re.delivery.accepted:
				default:
					t.Fatal("lost late receipt")
				}
			}
			if got := <-done; got != PromptStalled {
				t.Fatalf("got %s", got)
			}
			wire.mu.Lock()
			defer wire.mu.Unlock()
			want := 1
			if kind == "pending ack" {
				want = 3
			}
			if len(wire.frames) != want {
				t.Fatalf("unexpected frames %q", wire.frames)
			}
		})
	}
}

func TestQueueProtocolLateReceipt(t *testing.T) {
	d, s, _, _, _ := protocolQueueFixture(t)
	pos := promptPosition{Protocol: true, Ticket: "qs.late", Thread: "thread", PID: 42}
	a := newProtocolDelivery(pos)
	e := &queueEntry{id: "one", delivery: a, state: queueStalled, submitted: 1, unwatch: make(chan struct{})}
	q := &d.queue
	q.panes = map[string]*paneQueue{"window": {sid: s.ID, entries: []*queueEntry{e}}}
	q.total.Store(1)
	q.sent.add(sentPrompt{ID: e.id, Window: "window", Session: s.ID, Stalled: true, Position: pos})
	d.noteQueueEvent(s.Name(), SessionEvent{Type: EventAgentState, Window: "window", State: AgentStateWorking.Name()})
	d.noteProtocolTurn("window", &agentproto.TurnRecord{Key: "human", Conversation: "thread"}, 42)
	if q.count("window") != 1 {
		t.Fatal("ordinary work took this prompt")
	}
	d.noteProtocolTurn("window", &agentproto.TurnRecord{Key: pos.Ticket, Conversation: "thread", Question: "one"}, 42)
	d.watchStalledQueue(s, "window", e, e.unwatch, nil, "")
	got, _ := q.sent.get(e.id)
	if !got.Took || got.Stalled || q.count("window") != 0 {
		t.Fatal("late acknowledgment lost")
	}
}

type queueShortWriter struct{ paneIO }

func (queueShortWriter) Write(b []byte) (int, error) { return len(b) - 1, nil }

func TestQueueProtocolShortWrite(t *testing.T) {
	p := &PTY{pty: queueShortWriter{}}
	_, body := agentproto.QueueInput("one")
	n, err := writeQueueFrame(p, body, nil)
	if n != len(body)-1 || err != io.ErrShortWrite {
		t.Fatalf("short frame returned %d, %v", n, err)
	}
}

func TestQueueProtocolRetainsID(t *testing.T) {
	var sent sentPrompts
	sent.add(sentPrompt{ID: "pending", Pinned: true})
	for i := range sentPromptsKept + 1 {
		sent.add(sentPrompt{ID: fmt.Sprint(i)})
	}
	if _, ok := sent.get("pending"); !ok {
		t.Fatal("unconfirmed prompt evicted")
	}
}
