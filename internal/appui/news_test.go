package appui

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type slowList struct{ on func(verb string) any }

func (d slowList) Open(context.Context, dc.OpenOptions) (net.Conn, error) {
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		for r := bufio.NewReader(server); ; {
			line, err := r.ReadBytes('\n')
			if err != nil {
				return
			}
			var req struct {
				ID   json.RawMessage `json:"id"`
				Verb string          `json:"verb"`
			}
			_ = json.Unmarshal(line, &req)
			out, _ := json.Marshal(map[string]any{"id": req.ID, "result": d.on(req.Verb)})
			if _, err := server.Write(append(out, '\n')); err != nil {
				return
			}
		}
	}()
	return client, nil
}
func (slowList) Status() dc.TransportStatus { return dc.TransportStatus{State: dc.TransportUp} }
func (slowList) Caps() dc.Caps              { return dc.CapHuman }
func (slowList) Close() error               { return nil }

// TestNewsDuringAReadStays: a question that comes while the app reads its lists
// is not in the list that the daemon wrote before it. The app keeps it, and does
// not bring back one that closed meanwhile.
func TestNewsDuringAReadStays(t *testing.T) {
	old, late := dc.AttentionItem{ID: "1", Summary: "old"}, dc.AttentionItem{ID: "2", Summary: "late"}
	for _, after := range []string{"list-attention", "list-sessions"} {
		var m *MobileModel
		news := true
		m = NewMobileModel(dc.NewRemote(slowList{on: func(verb string) any {
			if verb == after && news {
				news = false
				m.Apply(dc.Event{Type: dc.EventAttention, Action: dc.AttentionOpened, Attention: &late})
				m.Apply(dc.Event{Type: dc.EventAttention, Action: dc.AttentionClosed, Attention: &old})
			}
			switch verb {
			case "hello":
				return map[string]any{"protocol": 1, "version": "test", "instance": "one"}
			case "list-attention":
				return map[string]any{"items": []dc.AttentionItem{old}}
			}
			return map[string]any{}
		}}, "test"), nil)
		if err := m.Refresh(); err != nil {
			t.Fatal(err)
		}
		if news {
			t.Fatalf("the app does not call %s", after)
		}
		if got := m.State().Items; len(got) != 1 || got[0].ID != "2" {
			t.Fatalf("after news with %s the items are %+v", after, got)
		}
		if err := m.Refresh(); err != nil {
			t.Fatal(err)
		}
		if got := m.State().Items; len(got) != 1 || got[0].ID != "1" {
			t.Fatalf("the next read keeps old news: %+v", got)
		}
	}
}
