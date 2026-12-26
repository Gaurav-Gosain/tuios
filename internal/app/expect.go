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
	case "expect.harness":
		if e.Message == "tuios cannot confirm the agent in front" {
			return "tuios cannot confirm that " + who + " is in front."
		}
		if e.Message == "the pane shows a shell prompt" {
			return "The pane of " + who + " shows a shell prompt."
		}
		return "The agent in the pane of " + who + " changed."
	case "expect.agent_session_id":
		return who + " has another conversation now."
	case "expect.no_question":
		return who + " asks a question now."
	case "expect.at_rest":
		switch e.Message {
		case "the agent works now":
			return who + " is busy now."
		case "the agent asks a question now":
			return who + " asks a question now."
		case "the agent reported an error":
			return who + " reported an error."
		case "the agent reached a limit":
			return who + " reached a limit."
		case "the state of the agent is unknown":
			return "The state of " + who + " is unknown."
		default:
			return "tuios cannot confirm that " + who + " is at rest."
		}
	}
	return ""
}
