package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestStartWaitsForTheListOfAgents presses ctrl+enter on the capture sheet
// before the list of installed agents came. The sheet used to say that no
// agent is installed, and the card never started. Now the list starts the
// card, unless it is empty or another key came in between. The card is filed
// as the person's only when the person pressed ctrl+enter.
func TestStartWaitsForTheListOfAgents(t *testing.T) {
	ctrlEnter := tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl}
	for _, tc := range []struct {
		name          string
		agents        []spawnAgent
		err           error
		remote, typed bool
		filed         bool
		nonce, notice string
	}{
		{name: "an agent comes", agents: []spawnAgent{{id: "claude-code", cmd: "claude"}}, filed: true, nonce: "person"},
		{name: "the key was not the person's", agents: []spawnAgent{{id: "claude-code", cmd: "claude"}}, remote: true, filed: true},
		{name: "another key came first", agents: []spawnAgent{{id: "claude-code", cmd: "claude"}}, typed: true},
		{name: "no agent is installed", notice: "No agent is installed on this machine to start."},
		{name: "the list ends with an error", err: errors.New("no answer in time"), notice: "The agents on this machine could not be read: no answer in time"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &OS{Settings: config.Global, SessionName: "home"}
			m.Inbox.nonce = func() string { return "person" }
			var nonce any
			calls := 0
			m.Inbox.call = func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
				if verb == "add-task" {
					calls++
					nonce = params["human_nonce"]
				}
				return nil, errors.New("stop here")
			}
			s := &taskCapture{ed: composer.New(composer.Options{MaxRows: tcTaskRows}), gen: 1, session: "home"}
			s.ed.SetText("First task")
			m.taskCapture = s

			m.ProcessingRemoteKeys = tc.remote
			if cmd := m.TaskCaptureKey(ctrlEnter); cmd != nil {
				t.Fatal("the card was filed before the list of agents came")
			}
			m.ProcessingRemoteKeys = false
			if !strings.HasPrefix(s.notice, "tuios looks for the agents on this machine.") {
				t.Fatalf("the sheet says %q while it waits", s.notice)
			}
			if tc.typed {
				m.TaskCaptureKey(tea.KeyPressMsg{Code: 'x', Text: "x"})
			}
			cmd := m.applyTCAgents(tcAgentsMsg{gen: 1, agents: tc.agents, err: tc.err})
			if cmd != nil {
				cmd()
			}
			if (calls == 1) != tc.filed || m.TaskCaptureOpen() == tc.filed {
				t.Fatalf("add-task was called %d times and the sheet is open: %v, want filed: %v", calls, m.TaskCaptureOpen(), tc.filed)
			}
			if tc.filed && nonce != tc.nonce {
				t.Errorf("the card was filed with the nonce %q, want %q", nonce, tc.nonce)
			}
			if s.notice != tc.notice {
				t.Errorf("the sheet says %q, want %q", s.notice, tc.notice)
			}
		})
	}
}
