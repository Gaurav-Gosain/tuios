package trpserver

import (
	"bytes"
	"encoding/json"
	"net"
	"testing"

	"tuios.dev/trp/msg"
)

// TestHoldsConnectionAndRequestZeroDoubleJSON checks that a request is one
// line of valid JSON, also for params on several lines and a verb name with
// control characters.
func TestHoldsConnectionAndRequestZeroDoubleJSON(t *testing.T) {
	if holdsConnection(&msg.Verb{Name: "list-agents", Params: []byte(`{"all":true}`)}) {
		t.Fatal("list-agents should not hold connection")
	}
	if !holdsConnection(&msg.Verb{Name: "stream-pane", Params: []byte(`{"window":"w1"}`)}) {
		t.Fatal("stream-pane should hold connection")
	}
	if !holdsConnection(&msg.Verb{Name: "tml-open", Params: []byte(`{"events":true}`)}) {
		t.Fatal("tml-open with events=true should hold connection")
	}
	if holdsConnection(&msg.Verb{Name: "tml-open", Params: []byte(`{"events":false}`)}) {
		t.Fatal("tml-open with events=false should not hold connection")
	}

	c1, c2 := net.Pipe()
	defer func() { _ = c1.Close(); _ = c2.Close() }()
	d := &daemonConn{conn: c1}
	go func() {
		_ = d.request("list-agents", []byte(`{"all":true,"all_sessions":true}`))
		_ = c1.Close()
	}()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(c2)
	var req struct {
		ID     int             `json:"id"`
		Verb   string          `json:"verb"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &req); err != nil {
		t.Fatalf("bad JSON %q: %v", buf.String(), err)
	}
	if req.ID != 1 || req.Verb != "list-agents" || string(req.Params) != `{"all":true,"all_sessions":true}` {
		t.Fatalf("unexpected request: %+v (%s)", req, string(req.Params))
	}

	c3, c4 := net.Pipe()
	defer func() { _ = c3.Close(); _ = c4.Close() }()
	d2 := &daemonConn{conn: c3}
	go func() {
		_ = d2.request("bad\x01verb", []byte("{\n  \"all\": true\n}"))
		_ = c3.Close()
	}()
	var buf2 bytes.Buffer
	_, _ = buf2.ReadFrom(c4)
	rawLine := buf2.Bytes()
	if bytes.Count(rawLine, []byte{'\n'}) != 1 || rawLine[len(rawLine)-1] != '\n' {
		t.Fatalf("request must be a single NDJSON line, got %q", string(rawLine))
	}
	var req2 struct {
		ID     int             `json:"id"`
		Verb   string          `json:"verb"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(rawLine), &req2); err != nil {
		t.Fatalf("bad JSON for multiline/control case %q: %v", string(rawLine), err)
	}
	if req2.Verb != "bad\x01verb" || string(req2.Params) != `{"all":true}` {
		t.Fatalf("unexpected multiline/control request: %+v (%s)", req2, string(req2.Params))
	}
}
