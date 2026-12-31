//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"net"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestTellAgentPrintsOneLine(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Setenv("TUIOS_SERVER", "")
	t.Setenv("TUIOS_PANE_ID", "sender")
	from := make(chan any, 3)
	sock, err := session.GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for _, proof := range []string{"conversation", "state", ""} {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			in, out := json.NewDecoder(conn), json.NewEncoder(conn)
			for {
				var req struct {
					ID     json.RawMessage
					Verb   string
					Params map[string]any
				}
				if in.Decode(&req) != nil {
					break
				}
				var result any
				switch req.Verb {
				case "hello":
					result = map[string]any{"type": "hello", "protocol": 1, "min_protocol": 1, "daemon_version": version, "pid": 4242, "instance": "test"}
				case "queue-prompt":
					from <- req.Params["from"]
					result = map[string]any{"id": "q-1"}
				case "read-agent":
					result = map[string]any{}
					if req.Params["answer_to"] != nil {
						if proof == "" {
							_ = conn.Close()
							break
						}
						result = map[string]any{"name": "agent", "prompt": map[string]any{"id": "q-1", "proof": proof, "status": "working"}}
					}
				}
				if out.Encode(map[string]any{"id": req.ID, "result": result}) != nil {
					break
				}
			}
			_ = conn.Close()
		}
	}()
	for _, want := range []string{"took the text", "could not confirm", "queued"} {
		var out bytes.Buffer
		err := runTellAgent(&out, "work", "agent", "", "test", 100, false)
		select {
		case sender := <-from:
			if sender != "sender" {
				t.Errorf("no address for stall mail: %v", sender)
			}
		default:
			t.Fatalf("no queue request: %v", err)
		}
		if (err == nil) != (want == "took the text") || strings.Count(out.String(), "\n") != 1 || !strings.Contains(out.String(), want) || !strings.Contains(out.String(), "q-1") {
			t.Errorf("want %s, got %q, %v", want, out.String(), err)
		}
	}
}
