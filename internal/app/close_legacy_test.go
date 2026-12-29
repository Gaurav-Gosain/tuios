package app

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestCloseSessionOnOlderMachines(t *testing.T) {
	old := &session.VerbCallError{Code: session.ErrVerbInvalidParams, Message: "verb kill-session has no parameter if_session_id"}
	for _, tc := range []struct {
		name, list string
		first      error
		calls      int
		closed     bool
	}{
		{"same", `{"sessions":[{"name":"jobs","id":"one"}]}`, old, 3, true},
		{"replacement", `{"sessions":[{"name":"archive","id":"one"},{"name":"jobs","id":"two"}]}`, old, 2, false},
		{"no ID", `{"sessions":[{"name":"jobs"}]}`, old, 2, false},
		{"bad listing", `{`, old, 2, false},
		{"refused", "", &session.VerbCallError{Code: session.ErrVerbConditionFailed, Message: "session changed"}, 1, false},
		{"other field", "", &session.VerbCallError{Code: session.ErrVerbInvalidParams, Message: "verb kill-session has no parameter another"}, 1, false},
		{"unknown outcome", "", errors.New("timeout"), 1, false},
		{"current", "", nil, 1, true},
	} {
		for _, linked := range []bool{true, false} {
			where := "attached"
			if linked {
				where = "linked"
			}
			t.Run(where+"/"+tc.name, func(t *testing.T) {
				m := sessionCloseOS(t)
				m.DaemonClient.UpdateSessionCache([]session.SessionInfo{{Name: "jobs", ID: "one"}})
				calls := 0
				m.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
					calls++
					switch calls {
					case 1:
						if verb != "kill-session" || p["session"] != "jobs" || p["if_session_id"] != "one" {
							t.Errorf("first request: %s %v", verb, p)
						}
						return nil, tc.first
					case 2:
						if verb != "list-sessions" {
							t.Errorf("expected a fresh list, got %s", verb)
						}
						return json.RawMessage(tc.list), nil
					case 3:
						if verb != "kill-session" || len(p) != 1 || p["session"] != "jobs" {
							t.Errorf("retry: %s %v", verb, p)
						}
						return nil, nil
					}
					t.Error("extra request")
					return nil, errors.New("extra request")
				}, nil)
				var err error
				if linked {
					plan := m.navigatorClosePlan(navRow{Kind: navRowSession}, &navSession{Name: "jobs", Host: "build", SessionID: "one"})
					err = plan.run()().(navigatorClosedMsg).Err
				} else {
					m.OpenSessionCloseFor("jobs")
					m.SessionCloseActivate(SessionCloseRowClose)
					select {
					case result := <-m.sessionKillChan():
						err = result.Err
					case <-time.After(time.Second):
						t.Fatal("the close did not return")
					}
				}
				if calls != tc.calls || (err == nil) != tc.closed {
					t.Fatalf("got %d requests and error %v", calls, err)
				}
			})
		}
	}
}
