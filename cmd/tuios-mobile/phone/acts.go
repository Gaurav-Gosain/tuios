package phone

import (
	"errors"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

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

func (a *App) sawAgent(r Route) dc.Expect { return agentAt(a.machineOf(r.Machine), r) }

func agentGone(name string) string { return name + " is no longer in this terminal." }

type errOther string

func (e errOther) Error() string { return agentGone(string(e)) }

func isOther(err error) bool {
	if _, ok := errors.AsType[errOther](err); ok {
		return true
	}
	why := dc.ExpectFailed(err)
	return why == dc.ExpectHarness || why == dc.ExpectConversation
}

func isAsked(err error) bool {
	return dc.VerbErrCode(err) == "agent_blocked" || dc.ExpectFailed(err) == dc.ExpectNoQuestion
}
