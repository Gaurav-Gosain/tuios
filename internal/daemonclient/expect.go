package daemonclient

import (
	"errors"
	"maps"
	"strings"
)

// Expect is what the caller saw of a pane. The daemon compares it with the pane
// at the moment of the act, and on a difference it does nothing and gives
// condition_failed. A field with no value compares nothing.
type Expect struct {
	Harness string `json:"harness,omitempty"`
	// AgentSessionID is the conversation. It compares only when both sides know
	// it.
	AgentSessionID string `json:"agent_session_id,omitempty"`
	// AtRest holds while no turn, no question and no program runs.
	AtRest     bool `json:"at_rest,omitempty"`
	NoQuestion bool `json:"no_question,omitempty"`
}

// The conditions that ExpectFailed names.
const (
	ExpectHarness      = "harness"
	ExpectConversation = "agent_session_id"
	ExpectAtRest       = "at_rest"
	ExpectNoQuestion   = "no_question"
)

const expectParam = "expect"

// Agent is the part of x that names the agent.
func (x Expect) Agent() Expect {
	return Expect{Harness: x.Harness, AgentSessionID: x.AgentSessionID}
}

// Other reports whether now is surely another agent than x.
func (x Expect) Other(now Expect) bool {
	return x.Harness != "" && now.Harness != "" && x.Harness != now.Harness ||
		x.AgentSessionID != "" && now.AgentSessionID != "" && x.AgentSessionID != now.AgentSessionID
}

// On adds x to the parameters of a verb.
func (x Expect) On(params map[string]any) map[string]any {
	out := maps.Clone(params)
	out[expectParam] = x
	return out
}

// ExpectFailed names the condition of Expect that a daemon refused a verb for,
// or is empty.
func ExpectFailed(err error) string {
	ce, ok := errors.AsType[*VerbCallError](err)
	if !ok || ce.Code != ErrVerbConditionFailed || ce.Hint == nil {
		return ""
	}
	name, ok := strings.CutPrefix(ce.Hint.Param, expectParam+".")
	if !ok {
		return ""
	}
	return name
}

// forDaemon leaves expect out for a daemon that is older than it, because that
// one refuses the whole verb for a parameter that it does not know. It leaves
// out one without a condition too.
func forDaemon(d *DaemonHandshake, params any) any {
	p, ok := params.(map[string]any)
	if !ok {
		return params
	}
	x, ok := p[expectParam].(Expect)
	if !ok || x != (Expect{}) && d != nil && d.Expect {
		return params
	}
	p = maps.Clone(p)
	delete(p, expectParam)
	return p
}
