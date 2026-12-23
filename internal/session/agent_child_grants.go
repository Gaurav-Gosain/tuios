package session

import (
	"encoding/json"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const agentChildGrants = GrantRead | GrantWrite | GrantFan | GrantTask

const minLeadPrefix = 8

func (d *Daemon) agentLaunchGrants(cs *connState, requested []string) (*Grants, *verbError) {
	g, verr := d.launchGrants(cs, requested)
	if verr != nil || g != nil || requested != nil || !d.manager.grants.limitsAgentChildren() || !d.callerActsAsAgent(cs) {
		return g, verr
	}
	child := agentChildGrants
	return &child, nil
}

func (d *Daemon) isLimitedWorker(pa *paneAuth) bool {
	if !d.manager.grants.limitsAgentChildren() || !pa.explicit || pa.own() != agentChildGrants {
		return false
	}
	w, ok := d.windowOf(pa.provenPane())
	return ok && (w.StartedBy != nil || w.LinkLead != nil)
}

func ownWindowProblem(params json.RawMessage) string {
	var p struct {
		Kind string `json:"kind"`
	}
	if len(params) > 0 && jsonx.Unmarshal(params, &p) != nil {
		return "new-window has a kind that is no text"
	}
	if p.Kind != "" && p.Kind != "terminal" {
		return "a " + echoName(p.Kind) + " window needs the admin grant"
	}
	return ""
}

func (t *paneGrantTable) limitsAgentChildren() bool {
	if t == nil {
		return false
	}
	p := t.policy.Load()
	return p == nil || !p.strict && !p.open
}

func (d *Daemon) callerActsAsAgent(cs *connState) bool {
	if cs == nil {
		return false
	}
	if cs.viaLink {
		_, agent := cs.linkCaller()
		return agent
	}
	pa := d.paneAuthority(cs)
	if pa == nil || pa.plugin != "" || pa.via == viaToken {
		return false
	}
	if w, ok := d.windowOf(pa.window); ok && isAgentWindow(*w) || pa.window == unplacedWindow || peerPIDSupported && pa.via == "env" {
		return true
	}
	if d.approvalPeer.Load() != nil {
		return false
	}
	return d.callerIsAgent(cs)
}

func (d *Daemon) grantSource(pa *paneAuth) string {
	if !pa.explicit {
		return "the default of [agents.permissions]"
	}
	if w, ok := d.windowOf(pa.window); ok && pa.own() == agentChildGrants && (w.AgentLink != nil || w.LinkLead != nil) {
		return "which tuios gives to an agent that another agent started"
	}
	return "the grants it was given"
}

func (d *Daemon) holdMailToLead(pa *paneAuth, params json.RawMessage) (json.RawMessage, *verbError, bool) {
	own, ok := d.windowOf(pa.provenPane())
	if !ok || own.StartedBy == nil && own.LinkLead == nil {
		return nil, nil, false
	}
	m, verr := paramsObject(params)
	if verr != nil {
		return nil, verr, true
	}
	str := func(name string) string {
		var s string
		if raw, ok := m[name]; ok {
			_ = jsonx.Unmarshal(raw, &s)
		}
		return strings.TrimSpace(s)
	}
	to, session, host := str("to"), str("session"), str("host")
	if to == "" || str("select") != "" || str("from") != "" && str("from") != pa.window {
		return nil, nil, false
	}
	lead := ""
	switch {
	case host != "" && host != federation.LocalHostName:
		if l := own.LinkLead; l != nil && strings.EqualFold(host, l.Machine) && isLeadID(l.Window, to) {
			lead = l.Window
		}
	case own.StartedBy != nil:
		sess := d.sessionHoldingWindow(own.StartedBy.Window)
		if sess == nil {
			return nil, nil, false
		}
		if session == "" {
			if isLeadID(own.StartedBy.Window, to) {
				lead = own.StartedBy.Window
			}
		} else if named := d.findTargetSession(nil, session); named != nil && named.ID == sess.ID {
			windows := sess.GetState().Windows
			if i, err := findWindowStateIndex(windows, to); err == nil && windows[i].ID == own.StartedBy.Window {
				lead = own.StartedBy.Window
			}
		}
		session = sess.Name()
	}
	if lead == "" {
		return nil, nil, false
	}
	m["to"], m["session"], m["from"] = mustJSON(lead), mustJSON(session), mustJSON(pa.window)
	out, err := jsonx.Marshal(m)
	if err != nil {
		return nil, newVerbError(ErrVerbInternal, "could not encode params"), true
	}
	return out, nil, true
}

func isLeadID(lead, id string) bool {
	return id == lead || len(id) >= minLeadPrefix && strings.HasPrefix(lead, id)
}

func (d *Daemon) isLeadOf(lead, window string) bool {
	w, ok := d.windowOf(window)
	return ok && w.StartedBy != nil && w.StartedBy.Window == lead
}
