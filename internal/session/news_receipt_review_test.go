package session

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
)

func TestNewsResetDuringFirstSave(t *testing.T) {
	for _, tc := range []struct {
		name          string
		refresh, lose bool
	}{
		{"stable receipt", false, false},
		{"stable lost reply", false, true},
		{"refresh before call", true, false},
		{"refresh before call and lose reply", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, far, _ := startHubAndGatedFar(t)
			waitForHostUp(t, d, "build")
			leads, lead, _ := twoWindowSession(t, far.daemon, "leads")
			s, _, id := twoWindowSession(t, d, "workers")
			if err := s.mutateState(func(st *SessionState) error {
				i, err := findWindowStateIndex(st.Windows, id)
				if err != nil {
					return err
				}
				st.Windows[i].LinkLead = &LinkLead{Machine: "build", Session: leads.Name(), Window: lead}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			o := d.outbox
			if !o.pause() {
				t.Fatal("cannot pause the outbox")
			}
			inbox := func() string {
				var text strings.Builder
				for _, m := range far.daemon.agents.unreadFor(leads.ID, lead) {
					text.WriteString(m.Text)
				}
				return text.String()
			}
			newsState(t, s, id, AgentStateWorking, "")
			newsState(t, s, id, AgentStateLimitReached, "resets 11am")
			d.flushAgentEnds()
			entries := newsOrderEntries(o)
			if len(entries) != 1 {
				t.Fatalf("got %d batches, want one", len(entries))
			}
			e := entries[0]
			if tc.refresh {
				newsState(t, s, id, AgentStateLimitReached, "resets 9am")
				if !strings.Contains(newsPreview(d, e), "9am") {
					t.Fatal("the first selection did not see 9am")
				}
				o.file.wait()
				o.file.mu.Lock()
				first := true
				o.file.write = func(path string, data []byte) error {
					if first {
						first = false
						_, applied, err := s.ApplyAgentReport(id, AgentReport{Harness: "claude-code", State: AgentStateLimitReached, Message: "resets 11am"})
						if err != nil {
							return err
						}
						if !applied {
							return errors.New("cannot refresh the reset during save")
						}
					}
					return atomicfile.WritePrivate(path, data, true)
				}
				o.file.mu.Unlock()
			}
			lost := errors.New("lost reply")
			if tc.lose {
				o.mu.Lock()
				o.failCall = func(raw json.RawMessage) error {
					if _, err := d.federation.Call(d.ctx, e.Host, "send-agent-message", raw); err != nil {
						return err
					}
					return lost
				}
				o.mu.Unlock()
			}
			_, err := o.sendNow(e)
			if errors.Is(err, errNewsWaiting) {
				_, err = o.sendNow(e)
			}
			o.mu.Lock()
			o.failCall = nil
			o.mu.Unlock()
			if tc.lose && !errors.Is(err, lost) || !tc.lose && err != nil {
				t.Fatalf("first send: %v", err)
			}
			if got := inbox(); strings.Count(got, "11am") != 1 || strings.Contains(got, "9am") {
				t.Fatalf("want only 11am before retry, got %q", got)
			}
			next := "11am"
			wantNine := 0
			if tc.lose {
				if tc.refresh {
					next = "9am"
					wantNine = 1
					newsState(t, s, id, AgentStateLimitReached, "resets 9am")
				}
				if _, err := o.sendNow(e); err != nil {
					t.Fatal(err)
				}
			}
			o.remove(e.ID, nil)
			newsState(t, s, id, AgentStateWorking, "")
			newsState(t, s, id, AgentStateLimitReached, "resets "+next)
			d.flushAgentEnds()
			for _, queued := range newsOrderEntries(o) {
				if _, err := o.sendNow(queued); err != nil {
					t.Fatal(err)
				}
				o.remove(queued.ID, nil)
			}
			if got := inbox(); strings.Count(got, "11am") != 1 || strings.Count(got, "9am") != wantNine {
				t.Fatalf("want one 11am warning and %d for 9am, got %q", wantNine, got)
			}
		})
	}
}
