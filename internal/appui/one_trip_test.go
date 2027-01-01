package appui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type batchDaemon struct{ slowList }

func (batchDaemon) Open(context.Context, dc.OpenOptions) (net.Conn, error) {
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		in := bufio.NewScanner(server)
		ask := func() (id json.RawMessage, verb string) {
			var req struct {
				ID   json.RawMessage `json:"id"`
				Verb string          `json:"verb"`
			}
			if in.Scan() {
				_ = json.Unmarshal(in.Bytes(), &req)
			}
			return req.ID, req.Verb
		}
		id, _ := ask()
		_, _ = fmt.Fprintf(server, "{\"id\":%s,\"result\":{\"protocol\":1,\"instance\":\"one\"}}\n", id)
		answers := map[string]string{
			"list-agents":    `{"agents":[{"window_id":"w"}]}`,
			"list-attention": `{"items":[{"id":"1"}]}`,
			"list-sessions":  `{"sessions":[{"name":"s"}]}`,
			"list-hosts":     `{"hosts":[{"name":"mac"}],"load":{"cores":8}}`,
		}
		var out []byte
		for range answers {
			id, verb := ask()
			out = fmt.Appendf(out, "{\"id\":%s,\"result\":%s}\n", id, answers[verb])
		}
		_, _ = server.Write(out)
	}()
	return client, nil
}

// TestListsComeInOneTrip: the daemon here answers only when it has all four
// questions, so a model that waits for one answer before the next question never
// gets its lists.
func TestListsComeInOneTrip(t *testing.T) {
	phone := NewMobileModel(dc.NewRemote(batchDaemon{}, "test"), func() {})
	desktop := NewModel(dc.NewRemote(batchDaemon{}, "test"), func() {})
	for name, m := range map[string]interface {
		Refresh() error
		State() State
	}{"phone": phone, "desktop": desktop} {
		t.Run(name, func(t *testing.T) {
			got := make(chan error, 1)
			go func() { got <- m.Refresh() }()
			select {
			case err := <-got:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the lists take more than one trip")
			}
			s := m.State()
			if len(s.Agents) != 1 || len(s.Items) != 1 || len(s.Sessions) != 1 || len(s.Hosts) != 1 || s.Local.Cores != 8 {
				t.Errorf("the lists are %+v", s)
			}
		})
	}
	if run := phone.State().Daemon; run != "one" {
		t.Errorf("the lists are of the run %q", run)
	}
}
