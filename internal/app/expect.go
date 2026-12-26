package app

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (m *OS) paneHarness(sessionID, windowID string) string {
	if sessionID == "" || sessionID == m.sidebarCurrentSessionID() {
		for _, w := range m.Windows {
			if w != nil && w.ID == windowID {
				return w.AgentHarness
			}
		}
	}
	if m.DaemonClient == nil || m.AttachedHost != "" {
		return ""
	}
	for _, w := range m.DaemonClient.SessionWindows(sessionID) {
		if w.ID == windowID {
			return w.AgentHarness
		}
	}
	return ""
}

func sawAgent(harness string) map[string]any {
	if harness == "" {
		return map[string]any{}
	}
	return map[string]any{"harness": harness}
}

func callExpecting(call inboxVerbCall, verb string, params, expect map[string]any, timeout time.Duration) (json.RawMessage, error) {
	if len(expect) == 0 {
		return call(verb, params, timeout)
	}
	params["expect"] = expect
	raw, err := call(verb, params, timeout)
	if e, ok := errors.AsType[*session.VerbCallError](err); ok && e.Code == session.ErrVerbInvalidParams && strings.Contains(e.Message, "has no parameter expect") {
		delete(params, "expect")
		return call(verb, params, timeout)
	}
	return raw, err
}

func paneChanged(who string, err error) string {
	e, ok := errors.AsType[*session.VerbCallError](err)
	if !ok || e.Code != session.ErrVerbConditionFailed || e.Hint == nil {
		return ""
	}
	switch e.Hint.Param {
	case "expect.harness", "expect.agent_session_id":
		return "The agent in the pane of " + who + " changed."
	case "expect.no_question":
		return who + " asks a question now."
	case "expect.at_rest":
		return who + " is busy now."
	}
	return ""
}
