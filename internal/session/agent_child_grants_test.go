package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func agentCaller(t *testing.T, d *Daemon, sess, window string) {
	t.Helper()
	if _, _, err := d.manager.GetSession(sess).ApplyAgentReport(window, AgentReport{State: AgentStateIdle, Source: AgentSourceReport, Harness: "claude-code"}); err != nil {
		t.Fatal(err)
	}
}

// TestAnAgentThatAnAgentStartsHoldsLess: with no rule of the person, an agent
// that another agent starts holds read, write, fan and task. Grants in the
// call, a mode in the config and the panes of the person are as before.
func TestAnAgentThatAnAgentStartsHoldsLess(t *testing.T) {
	d, sp, a1, a2, _ := scopeFixture(t)
	agentCaller(t, d, "a", a1)
	caller := a1
	d.setApprovalPeer(func(*connState) (bool, string) { return true, caller })
	c := dialVerb(t, sp)
	start := func(verb string, params map[string]any) Grants {
		t.Helper()
		params["session"] = "a"
		res := result(t, callP(c, t, verb, params))
		id, _ := res["window_id"].(string)
		if w, ok := d.windowOf(id); !ok {
			t.Fatalf("%s made no window: %v", verb, res)
		} else if saved := savedGrants(w.Grants); saved != nil {
			if held, _ := d.manager.grants.effective(id); held != *saved {
				t.Errorf("the window holds %v and its record says %v", held, *saved)
			}
		}
		held, _ := d.manager.grants.effective(id)
		return held
	}
	agent := func(more ...string) map[string]any {
		p := map[string]any{"agent": "sleep 60", "no_wait": true}
		if more != nil {
			p["grants"] = more
		}
		return p
	}
	if held := start("start-agent", agent()); held != agentChildGrants {
		t.Errorf("ASSERTION: an agent started by an agent holds %v", held)
	}
	if held := start("start-agent", agent("admin")); held != GrantAdmin {
		t.Errorf("ASSERTION: grants in the call do not win: %v", held)
	}
	if held := start("new-window", map[string]any{"focus": false}); held != GrantAdmin {
		t.Errorf("ASSERTION: a window that is no agent start holds %v", held)
	}
	d.manager.SetPanePermissions(config.PermissionsConfig{Mode: "open"}.Resolve())
	if held := start("start-agent", agent()); held != GrantAdmin {
		t.Errorf("ASSERTION: mode open in the config does not win: %v", held)
	}
	d.manager.SetPanePermissions(config.PermissionsConfig{}.Resolve())
	caller, c = a2, dialVerb(t, sp)
	if held := start("start-agent", agent()); held != GrantAdmin {
		t.Errorf("ASSERTION: an agent that the person starts from a shell pane holds %v", held)
	}
	d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
	c = dialVerb(t, sp)
	if held := start("start-agent", agent()); held != GrantAdmin {
		t.Errorf("ASSERTION: an agent that the person starts outside tuios holds %v", held)
	}
	for agent, want := range map[bool]Grants{true: agentChildGrants, false: GrantAdmin} {
		g, verr := d.agentLaunchGrants(&connState{viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: agent}, nil)
		if verr != nil || grantsOrDefault(d, g) != want {
			t.Errorf("ASSERTION: started over a link by an agent %v, it holds %v, want %v", agent, g, want)
		}
	}
	setStrict(d, "read")
	if g, verr := d.agentLaunchGrants(&connState{viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: true}, nil); verr != nil || g != nil {
		t.Errorf("ASSERTION: the strict list of the person does not win: %v", g)
	}
}

// TestModeOpenWaitsForThePerson: a process in a pane can write config.toml, so
// a mode that gives new agents more waits for tuios config apply.
func TestModeOpenWaitsForThePerson(t *testing.T) {
	d, _, _, _, _ := scopeFixture(t)
	d.reloadPanePermissions(config.PermissionsConfig{Mode: "open"}.Resolve())
	if !d.manager.grants.limitsAgentChildren() || !d.manager.grants.restartNeeded.Load() {
		t.Error("ASSERTION: a change of the file gave the agents of agents more at once")
	}
	d.manager.SetPanePermissions(config.PermissionsConfig{Mode: "open"}.Resolve())
	d.reloadPanePermissions(config.PermissionsConfig{Mode: "open"}.Resolve())
	if d.manager.grants.limitsAgentChildren() || d.manager.grants.restartNeeded.Load() {
		t.Error("ASSERTION: the mode that the person applied does not hold")
	}
	d.reloadPanePermissions(config.PermissionsConfig{}.Resolve())
	if !d.manager.grants.limitsAgentChildren() {
		t.Error("ASSERTION: a change that gives less waits")
	}
}

// TestALimitedAgentMailsItsLead: an agent with the grants of an agent child
// reaches its lead in another session by mail, as itself. It reaches nobody
// else there, and the refusal names the grant and the command that asks for it.
func TestALimitedAgentMailsItsLead(t *testing.T) {
	d, sp, lead, other, worker := scopeFixture(t)
	agentCaller(t, d, "a", lead)
	agentCaller(t, d, "b", worker)
	ref := PaneRef{Session: "a", Window: lead}
	d.manager.GetSession("b").setAgentParent(worker, &agentParent{ref: ref, link: AgentLink{Root: ref, Depth: 1}})
	limits := agentChildGrants
	d.manager.grants.set(worker, &limits)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, worker })
	c := dialVerb(t, sp)
	send := func(params map[string]any) map[string]any {
		t.Helper()
		params["text"] = "done"
		return callP(c, t, "send-agent-message", params)
	}
	for _, p := range []map[string]any{{"session": "a", "to": lead}, {"to": lead[:8]}, {"session": "a", "to": lead, "from": worker}} {
		result(t, send(p))
	}
	got := d.agents.unreadFor("a", lead)
	if len(got) != 3 || slices.ContainsFunc(got, func(m AgentMessage) bool { return m.From != worker || !m.FromProven }) {
		t.Errorf("ASSERTION: the lead got %+v", got)
	}
	for what, p := range map[string]map[string]any{
		"another pane there": {"session": "a", "to": other},
		"no pane there":      {"session": "a"},
		"another machine":    {"session": "a", "to": lead, "host": "box"},
		"another sender":     {"session": "a", "to": lead, "from": other},
	} {
		resp := send(p)
		wantForbidden(t, what, resp)
		e, _ := resp["error"].(map[string]any)
		hint, _ := e["hint"].(map[string]any)
		detail, _ := hint["detail"].(string)
		if msg, _ := e["message"].(string); !strings.Contains(msg, "needs the mail grant") || !strings.Contains(detail, "an agent that another agent started") ||
			!strings.Contains(detail, "tuios request-access mail") || !strings.Contains(detail, "tuios set-pane-grants -s b -w "+shortWindowID(worker)) {
			t.Errorf("ASSERTION: %s: the refusal does not say what is blocked and how the person allows it: %v", what, e)
		}
	}
	wantForbidden(t, "typing into the lead", callP(c, t, "send-text", map[string]any{"session": "a", "window": lead, "text": "x"}))
	sess := d.manager.GetSession("a")
	for window, may := range map[string]bool{lead: true, other: false} {
		target, _ := d.windowOf(window)
		if why := d.queueOriginRefusal(&queueEntry{mailWake: true, origin: queueOrigin{kind: "pane", window: worker}}, sess, target); (why == "") != may {
			t.Errorf("ASSERTION: the mail notice for %s: %q", shortWindowID(window), why)
		}
	}
	_ = d.manager.GetSession("b").mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, worker)
		if err == nil {
			st.Windows[i].StartedBy, st.Windows[i].LinkLead = nil, &LinkLead{Machine: "box", Window: "c0ffee00-lead"}
		}
		return err
	})
	pa := &paneAuth{window: worker, via: "pid", grants: limits}
	for to, ok := range map[string]bool{"c0ffee00": true, "c0ffee00-lead": true, "c0ff": false, "deadbeef": false} {
		if _, _, held := d.holdMailToLead(pa, []byte(jsonParams(map[string]any{"host": "box", "session": "x", "to": to, "text": "t"}))); held != ok {
			t.Errorf("ASSERTION: mail to %s on the machine of the lead: allowed %v", to, held)
		}
	}
}
