package app

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestNavigatorCloseKeepsLinkedSessionIdentity(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	go func() {
		in, out := json.NewDecoder(server), json.NewEncoder(server)
		for {
			var req struct {
				ID   json.RawMessage
				Verb string
			}
			if in.Decode(&req) != nil {
				return
			}
			reply := map[string]any{}
			if req.Verb == "session-info" {
				reply["session_id"] = "original"
			}
			if out.Encode(map[string]any{"id": req.ID, "result": reply}) != nil {
				return
			}
		}
	}()
	s, ok, _ := navLoadSession(context.Background(), daemonclient.New(client, nil), "build", "jobs")
	if !ok {
		t.Fatal("The navigator did not read the linked session.")
	}
	m := openNavOS(t)
	m.DaemonClient = &session.TUIClient{}
	m.navigator.layout = config.NavigatorLayoutTree
	m.navigator.sessions = []navSession{s}
	m.NavigatorSelect(0)
	calls := 0
	m.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		calls++
		if verb != "kill-session" || p["session"] != "jobs" || p["if_session_id"] != "original" {
			t.Errorf("got %s with %v, want a close for the original session", verb, p)
		}
		return nil, &session.VerbCallError{Code: session.ErrVerbConditionFailed, Message: "Another session has this name."}
	}, nil)
	m.NavigatorCloseSelected()
	if !m.ShowSessionClose || m.closeElsewhere == nil {
		t.Fatal("The close dialog did not open.")
	}
	m.navigator.sessions[0] = navSession{Host: "build", Name: "jobs"}
	cmd := m.SessionCloseActivate(SessionCloseRowClose)
	if cmd == nil {
		t.Fatal("The close command is missing.")
	}
	msg, ok := cmd().(navigatorClosedMsg)
	if !ok || msg.Err == nil || calls != 1 {
		t.Fatalf("got %+v after %d calls, want one refusal", msg, calls)
	}
	if cmd := m.NavigatorCloseSelected(); cmd != nil || m.ShowSessionClose {
		t.Fatal("The navigator offered to close a session without an ID.")
	}
}
