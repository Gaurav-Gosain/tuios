package session

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type portRowsFed struct {
	paneFederation
	rows string
}

func (f portRowsFed) Call(context.Context, string, string, any) (json.RawMessage, error) {
	return json.RawMessage(`{"ports":[` + f.rows + `]}`), nil
}

// TestFarPanePortsTakesALimitedList: another machine says which ports a pane
// has open. The daemon takes a limited number of them.
func TestFarPanePortsTakesALimitedList(t *testing.T) {
	var rows []string
	for p := range 5000 {
		rows = append(rows, fmt.Sprintf(`{"port":%d,"addr":"0.0.0.0","comm":"x"}`, p+1))
	}
	hits, err := farPanePorts(t.Context(), &remotePane{fed: portRowsFed{rows: strings.Join(rows, ",")}})
	if err != nil || len(hits) != portWatchMaxFar {
		t.Fatalf("farPanePorts gave %d ports, %v, want %d", len(hits), err, portWatchMaxFar)
	}
}

// TestPortNamesStayPlain: the name of the program that opened a port can come
// from another machine, and a program picks its own name. Control characters
// in it reach neither the clients nor the log.
func TestPortNamesStayPlain(t *testing.T) {
	row, err := json.Marshal(map[string]any{"port": 80, "addr": "0.0.0.0\x1b[2J", "comm": "web\x1b]0;x\x07" + strings.Repeat("x", 500)})
	if err != nil {
		t.Fatal(err)
	}
	hits, err := farPanePorts(t.Context(), &remotePane{fed: portRowsFed{rows: string(row)}})
	if err != nil || len(hits) != 1 {
		t.Fatalf("farPanePorts gave %v, %v", hits, err)
	}
	if h := hits[0]; strings.ContainsAny(h.comm+h.addr, "\x1b\x07") || len(h.comm) > 64 || !strings.HasPrefix(h.comm, "web") {
		t.Errorf("farPanePorts gave the name %q on %q", h.comm, h.addr)
	}

	(&Daemon{}).broadcastPortSeen(PortSeenPayload{Port: 80, Open: true, Window: "log-check", Comm: "web\x1b[2J", Addr: "0.0.0.0"})
	found := false
	for _, e := range logBuffer.GetAll() {
		if strings.Contains(e.Message, "log-check") {
			found = true
			if strings.Contains(e.Message, "\x1b") {
				t.Errorf("the log line is %q", e.Message)
			}
		}
	}
	if !found {
		t.Error("the port is not in the log")
	}
}
