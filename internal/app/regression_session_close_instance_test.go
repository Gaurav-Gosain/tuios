package app

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestSessionCloseUsesIDFromTheQuestion(t *testing.T) {
	m := sessionCloseOS(t)
	list := func(id string) {
		m.DaemonClient.UpdateSessionCache([]session.SessionInfo{
			{Name: m.SessionName, ID: "current"},
			{Name: "jobs", ID: id},
		})
	}
	changed := errors.New("Another session has this name.")
	m.SetInboxVerbCaller(func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "kill-session" || params["session"] != "jobs" || params["if_session_id"] != "first" {
			return nil, errors.New("The request does not identify the original session.")
		}
		return nil, changed
	}, nil)
	list("first")
	m.OpenSessionCloseFor("jobs")
	if m.closeSessionID != "first" {
		t.Fatal("The dialog did not save the original session ID.")
	}
	list("second")
	m.SessionCloseActivate(SessionCloseRowClose)
	select {
	case msg := <-m.sessionKillChan():
		if !errors.Is(msg.Err, changed) {
			t.Fatalf("got %v, want a refusal for the original session", msg.Err)
		}
	case <-time.After(time.Second):
		t.Fatal("The close request did not finish.")
	}
	if m.closeSessionID != "" {
		t.Fatal("The dialog kept a session ID after it closed.")
	}
}
