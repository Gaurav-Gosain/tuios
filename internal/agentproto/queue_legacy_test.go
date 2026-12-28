package agentproto

import (
	"io"
	"testing"
	"time"
)

func TestQueueLegacyInput(t *testing.T) {
	c, p, _ := startCodex(t)
	s := &Session{Agent: c, ready: true, conversation: "th-1", Out: io.Discard, r: newRenderer(), Now: time.Now}
	turns := make(chan turnResult, 1)
	var parser keyParser
	input := func(b []byte) {
		for _, part := range b {
			for _, k := range parser.feed([]byte{part}) {
				s.onKey(t.Context(), k, turns)
			}
		}
	}
	input(TurnInput("queue/local", "1\nprivate"))
	if len(s.buf) != 0 || s.work != workNone {
		t.Fatal("a stage frame reached the editor")
	}
	input([]byte(pasteStart + "ordinary\n  界" + pasteEnd + "\r"))
	start := p.expect("turn/start")
	parts := start["params"].(map[string]any)["input"].([]any)
	if len(parts) != 1 || parts[0].(map[string]any)["text"] != "ordinary\n  界" {
		t.Fatalf("normal input changed: %v", start)
	}
	t.Logf("legacy input received %v", start)
	p.respond(start, map[string]any{"turn": map[string]string{"id": "ordinary"}})
	notify(p, "turn/completed", map[string]any{"threadId": "th-1", "turn": map[string]string{"id": "ordinary", "status": "completed"}})
	s.endTurn(<-turns)
	if err := c.conn.Notify("barrier", nil); err != nil {
		t.Fatal(err)
	}
	p.expect("barrier")
}
