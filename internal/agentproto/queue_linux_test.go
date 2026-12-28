package agentproto

import (
	"bytes"
	"context"
	"errors"
	"io"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestQueueInputInterruptedHuman(t *testing.T) {
	ticket, stage := QueueInput("1\nprivate")
	for _, tc := range []struct{ name, before, after string }{
		{"escape", "\x1b", "[Ahuman\r"},
		{"csi", "\x1b[1", "Ahuman\r"},
		{"ss3", "\x1bO", "Ahuman\r"},
		{"rune", "\xe7", "\x95\x8c\r"},
		{"paste", pasteStart + "human ", "input" + pasteEnd + "\r"},
		{"terminator", pasteStart + "human\x1b[20", "1~\r"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var human keyParser
			want := human.feed([]byte(tc.before + tc.after))
			for op, frame := range map[string][]byte{"stage": stage, "check": QueueSubmit(ticket, true), "submit": QueueSubmit(ticket, false)} {
				parser := keyParser{codex: true}
				got := parser.feed([]byte(tc.before))
				for _, b := range frame {
					got = append(got, parser.feed([]byte{b})...)
				}
				got = append(got, parser.feed([]byte(tc.after))...)
				if !slices.Equal(got, want) {
					t.Fatalf("%s changed human input. Got %v, want %v", op, got, want)
				}
			}
		})
	}
}

type serializedQueueWriter struct {
	bytes.Buffer
	first           sync.Once
	locked, release chan struct{}
}

func (w *serializedQueueWriter) Write(b []byte) (int, error) {
	w.first.Do(func() { close(w.locked); <-w.release })
	return w.Buffer.Write(b)
}

func TestQueueCancelSerialized(t *testing.T) {
	input, server := io.Pipe()
	defer server.Close()
	writer := &serializedQueueWriter{locked: make(chan struct{}), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(writer.release) })
	defer release()
	c := NewCodex(input, writer, "1", func(Event) {})
	c.thread = "local"
	sent := make(chan error, 1)
	go func() { sent <- c.conn.Notify("barrier", nil) }()
	<-writer.locked
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	accepted := false
	done := make(chan error, 1)
	go func() {
		c.preparePrompt()
		_, err := c.prompt(ctx, "blocked", func() { accepted = true })
		done <- err
	}()
	end := time.Now().Add(3 * time.Second)
	for c.output.queued.Load() == nil {
		if time.Now().After(end) {
			t.Fatal("no queued call")
		}
		runtime.Gosched()
	}
	cancel()
	release()
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) || accepted || bytes.Contains(writer.Bytes(), []byte("turn/start")) {
		t.Fatalf("cancelled call wrote %q, err=%v, accepted=%t", writer.String(), err, accepted)
	}
}

func TestQueueInputDuringReport(t *testing.T) {
	for _, tc := range []string{"requires_action", "interrupt", "permission"} {
		t.Run(tc, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			in, server := io.Pipe()
			defer server.Close()
			var wrote bytes.Buffer
			c := NewCodex(in, &wrote, "1", func(Event) {})
			c.thread = "local"
			r := &queueCancelReporter{fakeReporter: newFakeReporter()}
			s := &Session{Agent: c, Events: NewEvents(), ready: true, conversation: "local", Reporter: r, Out: io.Discard, r: newRenderer(), Now: time.Now}
			turns := make(chan turnResult, 1)
			r.stop = func() {
				switch tc {
				case "interrupt":
					s.onKey(ctx, key{kind: keyCtrlC}, turns)
				case "permission":
					s.Emit(&Permission{})
				default:
					s.Emit(AgentState{State: tc})
				}
			}
			var p keyParser
			ticket, stage := QueueInput("one")
			for _, k := range p.feed(append(stage, QueueSubmit(ticket, false)...)) {
				s.onKey(ctx, k, turns)
			}
			c.mu.Lock()
			interrupted := c.cancelPending
			c.mu.Unlock()
			if s.work == workTurn {
				cancel()
				<-turns
				if tc != "interrupt" || !interrupted {
					t.Fatalf("launch lost %s during working report", tc)
				}
			}
			if tc == "permission" && len(s.perms) != 1 || tc == "requires_action" && !s.waiting {
				t.Fatalf("lost pending %s", tc)
			}
		})
	}
}

func TestQueueCancelBeforePrompt(t *testing.T) {
	c, p, _ := startCodex(t)
	c.preparePrompt()
	c.Cancel()
	done := make(chan error, 1)
	go func() {
		_, err := c.prompt(t.Context(), "one", func() {})
		done <- err
	}()
	start := p.expect("turn/start")
	p.respond(start, map[string]any{"turn": map[string]string{"id": "one"}})
	interrupt := p.expect("turn/interrupt")
	params := interrupt["params"].(map[string]any)
	if params["turnId"] != "one" || params["threadId"] != "th-1" {
		t.Fatal(params)
	}
	p.respond(interrupt, map[string]any{})
	notify(p, "turn/completed", map[string]any{"threadId": "th-1", "turn": map[string]string{"id": "one", "status": "interrupted"}})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := c.conn.Notify("barrier", nil); err != nil {
		t.Fatal(err)
	}
	p.expect("barrier")
}
