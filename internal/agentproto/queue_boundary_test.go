package agentproto

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestQueueBoundaryBusyEnter(t *testing.T) {
	for _, during := range []bool{false, true} {
		h := ready(t)
		runningTurn(t, h)
		<-h.handled
		body := "same\n  café 界"
		frame := pasteStart + body + pasteEnd + "\r"
		if during {
			h.type_(t, frame[:len(frame)-1])
		} else {
			h.type_(t, frame)
		}
		<-h.handled
		if string(h.s.buf) != body || len(h.agent.prompts) != 0 || strings.Contains(h.screen.text(), "a turn is running") == during {
			t.Fatalf("during=%v, draft %q, output %q", during, h.s.buf, h.screen.text())
		}
		h.agent.ends <- TurnResult{Stop: StopFinished}
		if r := h.reporter.next(t); r.state != "done" {
			t.Fatal(r)
		}
		h.type_(t, "\r")
		<-h.handled
		if got := <-h.agent.prompts; got != body {
			t.Fatal(got)
		}
	}
}

func TestQueueBoundaryCommit(t *testing.T) {
	c, p, _ := startCodex(t)
	s := &Session{Agent: c, Reporter: newFakeReporter(), Out: &screen{}, r: newRenderer(), ready: true, conversation: "th-1"}
	turns := make(chan turnResult, 2)
	var parser keyParser
	send := func(b []byte) {
		for _, v := range b {
			for _, k := range parser.feed([]byte{v}) {
				s.onKey(context.Background(), k, turns)
			}
		}
	}
	body := "same\n  café 界" + strings.Repeat("界", 8000)
	nonce := "0123456789abcdefghijklmnop"
	sum := sha256.Sum256([]byte(nonce + "\n" + body))
	token := "qs." + base64.RawURLEncoding.EncodeToString(sum[:])
	send(TurnInput("queue/"+nonce, body))
	if len(s.buf) != 0 || s.work != workNone {
		t.Fatal("stage changed editor or started a turn")
	}
	send(TurnInput("submit/"+token, ""))
	if s.work != workTurn {
		t.Fatal("the complete private draft and submission did not start a turn")
	}
	start := p.expect("turn/start")
	input := start["params"].(map[string]any)["input"].([]any)
	if len(input) != 1 || input[0].(map[string]any)["text"] != body {
		t.Fatal("wrong turn input")
	}
	p.respond(start, map[string]any{"turn": map[string]any{"id": "one", "status": "inProgress"}})
	notify(p, "turn/completed", map[string]any{"threadId": "th-1", "turn": map[string]any{"id": "one", "status": "completed"}})
}
