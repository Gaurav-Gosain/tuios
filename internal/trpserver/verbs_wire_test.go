package trpserver

import (
	"bytes"
	"encoding/json"
	"net"
	"testing"

	"tuios.dev/trp/msg"
)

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
}
