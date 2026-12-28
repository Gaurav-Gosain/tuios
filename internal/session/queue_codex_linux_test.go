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

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

type codexFrames chan string

func (c codexFrames) Read([]byte) (int, error) { return 0, io.EOF }
func (c codexFrames) Close() error             { return nil }
func (c codexFrames) Write(b []byte) (int, error) {
	c <- string(b)
	return len(b), nil
}

func nextCodexEvent[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case event := <-ch:
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("missing Codex event")
		var zero T
		return zero
	}
}

func (c codexFrames) until(t *testing.T, want string) {
	t.Helper()
	for {
		if strings.Contains(ansi.Strip(nextCodexEvent(t, c)), want) {
			return
		}
	}
}

type codexQueueTest struct {
	pid                            int
	t                              *testing.T
	d                              *Daemon
	s                              *Session
	p                              *PTY
	keys                           *io.PipeWriter
	server                         *json.Encoder
	wire, screen, requests, states codexFrames
	records                        chan agentproto.Activity
	done                           chan string
	beforeActivity                 func(agentproto.Activity)
	closePane, shutdown            func()
	trace                          []string
	accepted                       map[int]string
}

func (h *codexQueueTest) Report(_ context.Context, state, _, _, _ string) error {
	st, _ := ParseAgentState(state)
	_, _, err := h.s.ApplyAgentReport("pane", AgentReport{State: st, Harness: "codex"})
	h.states <- state
	return err
}

func (h *codexQueueTest) Hold(context.Context, string, []string) (string, string, error) {
	return "", "", fmt.Errorf("unexpected permission request")
}

func (h *codexQueueTest) ReportActivity(_ context.Context, a agentproto.Activity) error {
	if h.beforeActivity != nil {
		h.beforeActivity(a)
	}
	h.d.recordAgentActivity(h.s, "pane", &AgentActivityReport{Event: a.Event, Text: a.Text, Turn: a.Turn, reporterPID: h.pid}, AgentStateWorking)
	h.records <- a
	return nil
}

func newCodexQueueTest(t *testing.T) *codexQueueTest {
	t.Helper()
	return newCodexQueuePane(t, "")
}

func newCodexQueuePane(t *testing.T, id string) *codexQueueTest {
	t.Helper()
	d := NewDaemon(&DaemonConfig{AgentDetectInterval: -1})
	s, err := d.manager.CreateSession("isolated", &SessionConfig{restoreID: id}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	wire := make(codexFrames, 16)
	rp := &remotePane{stream: wire, br: bufio.NewReader(wire), fgRunning: true, fg: foregroundInfo{pid: 73, shellPID: 73, argv: []string{"tuios", "agent-proto", "--protocol", "codex", "--queue-tickets", "--", "codex"}}}
	p := &PTY{ID: "test", windowID: "pane", pty: rp, ctx: d.ctx, terminal: vt.NewEmulator(80, 24)}
	p.home.Store(s)
	paintPane(t, p, "\x1b[?2004h> \x1b[2mtype a prompt\x1b[0m")
	s.ptysMu.Lock()
	s.ptys[p.ID] = p
	s.ptysMu.Unlock()
	s.stateMu.Lock()
	s.state.Windows = []WindowState{{ID: "pane", PTYID: p.ID, AgentHarness: "codex", AgentSessionID: "local"}}
	s.stateMu.Unlock()
	d.markProtocolPane("pane", agentproto.ProtocolCodex)
	d.queue.rest = time.Nanosecond
	d.promptStallOverride = time.Second
	h := &codexQueueTest{pid: 73, t: t, d: d, s: s, p: p, wire: wire, screen: make(codexFrames, 256), requests: make(codexFrames, 32), states: make(codexFrames, 32), records: make(chan agentproto.Activity, 32), done: make(chan string, 16)}
	h.closePane = sync.OnceFunc(func() {
		d.cancel()
		_ = rp.Close()
		s.ptysMu.Lock()
		delete(s.ptys, p.ID)
		s.ptysMu.Unlock()
		d.manager.Shutdown()
		_ = p.terminal.Close()
	})
	t.Cleanup(h.closePane)
	return h
}

func (h *codexQueueTest) connect() {
	h.connectWith(h.currentAdapter)
}

type codexAdapter func(io.Reader, io.Reader, io.Writer) (func(context.Context) int, <-chan struct{})

func (h *codexQueueTest) currentAdapter(in, replies io.Reader, out io.Writer) (func(context.Context) int, <-chan struct{}) {
	a := &agentproto.Session{In: in, Out: h.screen, Events: agentproto.NewEvents(), Reporter: h}
	a.Agent = agentproto.NewCodex(replies, out, "test", a.Emit)
	return a.Run, a.Agent.Done()
}

func (h *codexQueueTest) readRPC(in *io.PipeReader, drained chan<- error) {
	defer in.Close()
	dec := json.NewDecoder(in)
	for {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			drained <- err
			return
		}
		h.trace = append(h.trace, string(raw))
		select {
		case h.requests <- string(raw):
		default:
			h.t.Errorf("unexpected RPC backlog at message %d", len(h.trace))
		}
	}
}

func (h *codexQueueTest) connectWith(adapter codexAdapter) {
	t := h.t
	in, keys := io.Pipe()
	replies, server := io.Pipe()
	rpc, out := io.Pipe()
	drained := make(chan error, 1)
	go h.readRPC(rpc, drained)
	h.keys, h.server = keys, json.NewEncoder(server)
	h.accepted = make(map[int]string)
	run, done := adapter(in, replies, out)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan int, 1)
	go func() { stopped <- run(ctx) }()
	h.shutdown = sync.OnceFunc(func() {
		h.d.queue.shut(time.Second)
		_ = keys.Close()
		nextCodexEvent(t, stopped)
		cancel()
		_ = server.Close()
		nextCodexEvent(t, done)
		h.closePane()
		_ = out.Close()
		if err := nextCodexEvent(t, drained); err != io.EOF {
			t.Errorf("incomplete Codex request stream: %v", err)
		}
	})
	t.Cleanup(h.shutdown)
	h.reply(h.request("initialize", ""), map[string]any{"userAgent": "fake"})
	h.request("initialized", "")
	h.reply(h.request("thread/start", ""), map[string]any{"thread": map[string]string{"id": "local"}})
	h.states.until(t, "idle")
	h.screen.until(t, "Type a prompt")
	h.screen.until(t, "> type a prompt")
}

func (h *codexQueueTest) request(method, body string) int {
	h.t.Helper()
	raw := nextCodexEvent(h.t, h.requests)
	var msg struct {
		Method string
		ID     int
		Params struct {
			ThreadID string
			Input    []struct{ Type, Text string }
		}
	}
	if err := json.Unmarshal([]byte(raw), &msg); err != nil || msg.Method != method {
		h.t.Fatalf("want %s, got %s (%v)", method, raw, err)
	}
	if method == "turn/start" {
		in := msg.Params.Input
		if msg.Params.ThreadID != "local" || len(in) != 1 || in[0].Type != "text" || in[0].Text != body {
			h.t.Fatalf("wrong turn for %q: %s", body, raw)
		}
		h.t.Logf("fake received %s", strings.TrimSpace(raw))
	}
	return msg.ID
}

func (h *codexQueueTest) send(m any) {
	h.t.Helper()
	if err := h.server.Encode(m); err != nil {
		h.t.Fatal(err)
	}
}

func (h *codexQueueTest) reply(id int, result any) {
	h.send(map[string]any{"id": id, "result": result})
}

func (h *codexQueueTest) accept(id int, turn string) {
	if _, ok := h.accepted[id]; ok || turn == "" {
		h.t.Fatalf("invalid acceptance for request %d: %q", id, turn)
	}
	h.t.Logf("fake accepted request %d as %s", id, turn)
	h.reply(id, map[string]any{"turn": map[string]string{"id": turn, "status": "inProgress"}})
	h.accepted[id] = turn
}

func (h *codexQueueTest) finish(turn, answer string) agentproto.Activity {
	h.send(map[string]any{"method": "item/completed", "params": map[string]any{"threadId": "local", "turnId": turn, "item": map[string]string{"type": "agentMessage", "id": "final", "text": answer}}})
	h.send(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "local", "turn": map[string]string{"id": turn, "status": "completed"}}})
	h.states.until(h.t, "done")
	for {
		a := nextCodexEvent(h.t, h.records)
		if a.Event == agentproto.ActivityTurnEnd {
			return a
		}
	}
}

func (h *codexQueueTest) feed(input string) {
	h.t.Helper()
	if _, err := io.WriteString(h.keys, input); err != nil {
		h.t.Fatal(err)
	}
}

func (h *codexQueueTest) enqueue(text string) string {
	h.t.Helper()
	w := h.s.GetState().Windows[0]
	r, err := h.d.queuePrompt(h.s, &w, &queueEntry{text: text, by: queueByHuman, origin: queueOrigin{kind: queueByHuman}, done: func(status string) { h.done <- status }})
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Logf("queued %s body=%q", r.ID, text)
	return r.ID
}

func (h *codexQueueTest) noStart() {
	h.t.Helper()
	select {
	case m := <-h.requests:
		h.t.Fatalf("unexpected request %s", m)
	default:
	}
}

func TestCodexQueueBusySplit(t *testing.T) {
	h := newCodexQueueTest(t)
	h.connect()
	h.feed("earlier\r")
	h.states.until(t, "working")
	h.screen.until(t, "working, Ctrl+C")
	h.screen.until(t, "working, Ctrl+C")
	h.accept(h.request("turn/start", "earlier"), "prior")
	if err := h.Report(t.Context(), "idle", "", "", ""); err != nil {
		t.Fatal(err)
	}
	const body = "same\n  café 界"
	id := h.enqueue(body)
	stage := nextCodexEvent(t, h.wire)
	h.feed(stage[:len(stage)-1])
	h.feed(stage[len(stage)-1:])
	if stage == bracketedPasteStart+body+bracketedPasteEnd {
		h.screen.until(t, "> same↵  café 界")
		if enter := nextCodexEvent(t, h.wire); enter != "\r" {
			t.Fatalf("expected Enter, got %q", enter)
		} else {
			h.feed(enter)
		}
		h.screen.until(t, "a turn is running")
		h.screen.until(t, "> same↵  café 界")
		t.Log("the busy editor kept the draft after Enter")
	} else {
		h.screen.until(t, "working, Ctrl+C")
	}
	before := completionSeqOf(t, h.s, "pane")
	report(t, h.s, "pane", AgentStateWorking)
	h.finish("prior", "earlier answer")
	after := completionSeqOf(t, h.s, "pane")
	if after != before+1 {
		t.Fatalf("completion sequence %d -> %d", before, after)
	}
	status := nextCodexEvent(t, h.done)
	h.noStart()
	got := h.d.promptAnswer(h.s, id, "")
	t.Logf("prior completion %d -> %d, delivery=%s, taken=%t, new starts=0", before, after, status, got.Prompt.Taken)
	if status != PromptStalled || got.Prompt.Taken || h.d.queue.count("pane") != 1 {
		t.Fatal("previous turn confirmed the queued prompt")
	}
	h.d.noteQueueEvent(h.s.Name(), SessionEvent{Type: EventAgentState, Window: "pane", State: "working"})
	h.feed("\x15" + bracketedPasteStart + body + bracketedPasteEnd + "\r")
	h.accept(h.request("turn/start", body), "manual")
	h.finish("manual", "human answer")
	got = h.d.promptAnswer(h.s, id, "")
	if got.Prompt.Taken || len(got.Turns) > 0 || h.d.queue.count("pane") != 1 || len(h.wire) != 0 {
		t.Fatalf("manual input took the stalled entry: %+v", got)
	}
}

func TestCodexQueueOrdinary(t *testing.T) {
	h := newCodexQueueTest(t)
	h.connect()
	const body = "normal\n  café 界"
	id := h.enqueue(body)
	h.feed(nextCodexEvent(t, h.wire))
	h.feed(nextCodexEvent(t, h.wire))
	h.accept(h.request("turn/start", body), "normal")
	if status := nextCodexEvent(t, h.done); status != PromptSent {
		t.Fatal(status)
	}
	h.finish("normal", "queued answer")
	got := h.d.promptAnswer(h.s, id, "")
	if !got.Prompt.Taken || len(got.Turns) != 1 || got.Turns[0].Answer != "queued answer" {
		t.Fatalf("wrong answer: %+v", got)
	}
	h.noStart()
}

func TestCodexQueuePriorSignal(t *testing.T) {
	for _, signal := range []string{"completion", "working"} {
		t.Run(signal, func(t *testing.T) {
			h := newCodexQueueTest(t)
			h.connect()
			h.feed("earlier\r")
			h.states.until(t, "working")
			h.screen.until(t, "working, Ctrl+C")
			h.screen.until(t, "working, Ctrl+C")
			h.accept(h.request("turn/start", "earlier"), "before")
			if err := h.Report(t.Context(), "idle", "", "", ""); err != nil {
				t.Fatal(err)
			}
			const body = "same\n  café 界"
			id := h.enqueue(body)
			stage := nextCodexEvent(t, h.wire)
			h.feed(stage[:len(stage)-1])
			h.feed(stage[len(stage)-1:])
			if stage == bracketedPasteStart+body+bracketedPasteEnd {
				h.screen.until(t, "> same↵  café 界")
				if enter := nextCodexEvent(t, h.wire); enter != "\r" {
					t.Fatal(enter)
				} else {
					h.feed(enter)
				}
				h.screen.until(t, "a turn is running")
				h.screen.until(t, "> same↵  café 界")
			} else {
				if !strings.HasPrefix(stage, "\x1b[>200~queue/") || !strings.HasSuffix(stage, "\n"+body+bracketedPasteEnd) {
					t.Fatalf("bad stage %q", stage)
				}
				h.screen.until(t, "working, Ctrl+C")
			}
			if signal == "working" {
				report(t, h.s, "pane", AgentStateWorking)
			} else {
				h.finish("before", "old")
			}
			status := nextCodexEvent(t, h.done)
			h.noStart()
			got := h.d.promptAnswer(h.s, id, "")
			t.Logf("only %s, delivery=%s, taken=%t, new starts=0", signal, status, got.Prompt.Taken)
			if status != PromptStalled || got.Prompt.Taken || h.d.queue.count("pane") != 1 || len(h.wire) != 0 {
				t.Fatal("unrelated report confirmed delivery")
			}
			if signal == "working" {
				h.finish("before", "old")
			}
		})
	}
}
