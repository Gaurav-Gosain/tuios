package agentproto

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestSteerActiveTurn(t *testing.T) {
	c, p, _ := startCodex(t)
	done := make(chan TurnResult, 1)
	go func() { res, _ := c.Prompt(context.Background(), "x"); done <- res }()
	ts := p.expect("turn/start")
	p.send(map[string]any{"id": ts["id"], "result": map[string]any{"turn": map[string]any{"id": "busy"}}})
	for deadline := time.Now().Add(2 * time.Second); ; {
		c.mu.Lock()
		ready := c.turn == "busy"
		c.mu.Unlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("turn did not start")
		}
		time.Sleep(time.Millisecond)
	}
	var parser keyParser
	var keys []key
	for _, b := range TurnInput("active", "change now") {
		keys = append(keys, parser.feed([]byte{b})...)
	}
	if len(keys) != 1 || keys[0].text != "active\nchange now" {
		t.Fatalf("the message became ordinary keys: %v", keys)
	}
	var out bytes.Buffer
	s := Session{turn: TurnRecord{Key: "active"}, Agent: c, work: workTurn, Out: &out, r: newRenderer(), buf: []rune("draft")}
	s.onKey(context.Background(), keys[0], nil)
	if string(s.buf) != "draft" {
		t.Fatal("the message changed a draft")
	}
	s.buf = nil
	sent := make(chan bool, 1)
	go func() { sent <- s.onKey(context.Background(), keys[0], nil) }()
	m := p.expect("turn/steer")
	if params, _ := json.Marshal(m["params"]); string(params) != `{"expectedTurnId":"busy","input":[{"text":"change now","text_elements":[],"type":"text"}],"threadId":"th-1"}` {
		t.Errorf("steer params = %s", params)
	}
	p.send(map[string]any{"id": m["id"], "result": map[string]any{"turnId": "busy"}})
	if <-sent || !bytes.Contains(out.Bytes(), []byte("change now")) || len(s.buf) > 0 {
		t.Fatalf("pane = %q", out.String())
	}
	notify(p, "turn/completed", map[string]any{"turn": map[string]any{"id": "busy", "status": "completed"}})
	<-done
}

func TestTurnRequestCannotAnswerAQuestion(t *testing.T) {
	a := newFakeAgent()
	var out bytes.Buffer
	s := Session{turn: TurnRecord{Key: "active"}, Agent: a, work: workTurn, Out: &out, r: newRenderer(), perms: []*Permission{{}}}
	for _, text := range []string{"", "1"} {
		var parser keyParser
		keys := parser.feed(TurnInput("active", text))
		if len(keys) != 1 {
			t.Fatal(keys)
		}
		s.onKey(context.Background(), keys[0], nil)
		if len(a.cancels) > 0 || len(s.perms) != 1 || len(s.buf) > 0 {
			t.Fatal("the request changed a question")
		}
	}
	s.perms = nil
	var late keyParser
	s.onKey(context.Background(), late.feed(TurnInput("previous", ""))[0], nil)
	if len(a.cancels) > 0 {
		t.Fatal("a late stop reached a later turn")
	}
	var parser keyParser
	s.onKey(context.Background(), parser.feed(TurnInput("active", ""))[0], nil)
	if len(a.cancels) != 1 {
		t.Fatal("the running turn received no stop")
	}
}
