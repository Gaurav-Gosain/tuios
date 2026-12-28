package phone

import (
	"errors"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// An action on a pane is for what the person saw there. Between the look and the
// action an agent can start, ask, or leave the pane to another one. So each verb
// that writes to a pane, stops it or closes it carries a dc.Expect, which the
// machine compares as it acts, and on a difference the app says so or asks
// again. TestEachActionHasItsCondition holds the list of these verbs.

// agentAt is the agent of the pane at r on m, as dc.Expect names it.
func agentAt(m *Machine, r Route) dc.Expect {
	if m == nil {
		return dc.Expect{}
	}
	for _, ag := range m.State.Agents {
		if ag.Host == "" && ag.Window == r.Window && (r.Session == "" || ag.Session == r.Session) {
			return dc.Expect{Harness: ag.Harness, AgentSessionID: ag.AgentSessionID}
		}
	}
	return dc.Expect{}
}

// sawAgent is the agent that the person sees in the pane at r.
func (a *App) sawAgent(r Route) dc.Expect { return agentAt(a.machineOf(r.Machine), r) }

func agentGone(name string) string { return name + " is no longer in this terminal." }

// errOther says that the pane has another agent than the one that the person
// wrote to.
type errOther string

func (e errOther) Error() string { return agentGone(string(e)) }

// isOther reports whether err says that another agent, or none, is in the pane.
func isOther(err error) bool {
	if _, ok := errors.AsType[errOther](err); ok {
		return true
	}
	why := dc.ExpectFailed(err)
	return why == dc.ExpectHarness || why == dc.ExpectConversation
}

// isAsked reports whether the machine did nothing because the agent asks.
func isAsked(err error) bool {
	return dc.VerbErrCode(err) == "agent_blocked" || dc.ExpectFailed(err) == dc.ExpectNoQuestion
}
