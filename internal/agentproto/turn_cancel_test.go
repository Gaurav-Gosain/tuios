package agentproto

import (
	"context"
	"testing"
)

func TestInterruptBeforeTurnID(t *testing.T) {
	c, p, _ := startCodex(t)
	done := make(chan TurnResult, 1)
	go func() { res, _ := c.Prompt(context.Background(), "x"); done <- res }()
	start := p.expect("turn/start")
	c.Cancel()
	p.send(map[string]any{"id": start["id"], "result": map[string]any{"turn": map[string]any{"id": "pending"}}})
	m := p.expect("turn/interrupt")
	if params := m["params"].(map[string]any); params["turnId"] != "pending" || params["threadId"] != "th-1" {
		t.Fatal(params)
	}
	p.send(map[string]any{"id": m["id"], "result": map[string]any{}})
	notify(p, "turn/completed", map[string]any{"turn": map[string]any{"id": "pending", "status": "interrupted"}})
	if res := <-done; res.Stop != StopCancelled {
		t.Fatalf("stop = %v", res)
	}
}
