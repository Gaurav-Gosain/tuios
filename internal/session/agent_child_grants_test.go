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
	linked := func(agent bool) Grants {
		t.Helper()
		cs := &connState{viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: agent, done: make(chan struct{})}
		out, verr := d.verbStartAgent(cs, []byte(`{"session":"a","agent":"sleep 600","no_wait":true}`))
		if verr != nil {
			t.Fatal(verr.Message)
		}
		held, _ := d.manager.grants.effective(out.(map[string]any)["window_id"].(string))
		return held
	}
	for agent, want := range map[bool]Grants{true: agentChildGrants, false: GrantAdmin} {
		if held := linked(agent); held != want {
			t.Errorf("ASSERTION: started over a link by an agent %v, it holds %v, want %v", agent, held, want)
		}
	}
	setStrict(d, "read")
	if held := linked(true); held != GrantRead {
		t.Errorf("ASSERTION: the strict list of the person does not win: %v", held)
	}
}

// TestModeOpenWaitsForThePerson: a process in a pane can write config.toml, so
// a mode that gives new agents more waits for tuios config apply.
func TestModeOpenWaitsForThePerson(t *testing.T) {
	d, _, _, _, _ := scopeFixture(t)
	reload := func(mode string, byPerson bool) {
		d.proposeLimits(paneLimits{paneRules: rulesOf(config.PermissionsConfig{Mode: mode}.Resolve())}, byPerson)
	}
	reload("open", false)
	if !d.manager.grants.limitsAgentChildren() || !d.limitsWaiting.Load() {
		t.Error("ASSERTION: a change of the file gave the agents of agents more at once")
	}
	reload("open", true)
	reload("open", false)
	if d.manager.grants.limitsAgentChildren() || d.limitsWaiting.Load() {
		t.Error("ASSERTION: the mode that the person applied does not hold")
	}
	reload("", false)
	if !d.manager.grants.limitsAgentChildren() || d.limitsWaiting.Load() {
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
	d.manager.GetSession("b").saveGrants(worker, &limits, "", false)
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
	got := d.agents.unreadFor(sidOf(d, "a"), lead)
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
		if msg, _ := e["message"].(string); !strings.Contains(msg, "needs the mail grant") || !strings.Contains(detail, "when pane "+shortWindowID(lead)+" started it") ||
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

// TestAWorkerOpensAPaneThatIsHeldLikeItself: a limited agent opens a pane in
// its own session for a build. The pane holds what the agent holds and no more,
// also through a second pane, a restart and an upgrade.
func TestAWorkerOpensAPaneThatIsHeldLikeItself(t *testing.T) {
	d, sp, lead, _, worker := scopeFixture(t)
	agentCaller(t, d, "b", worker)
	d.agentMaxDepth.Store(3)
	limits := agentChildGrants
	sess := d.manager.GetSession("b")
	ref := PaneRef{Session: "a", Window: lead}
	sess.setAgentParent(worker, &agentParent{ref: ref, link: AgentLink{Root: ref, Depth: 1}, chainDepth: 1})
	d.manager.grants.set(worker, &limits)
	sess.saveGrants(worker, &limits, "", false)
	d.access.mu.Lock()
	d.access.records = append(d.access.records, &accessRecord{ID: "extra", State: AccessAllowed, Kind: AccessPane, Access: "files", Scope: AccessAlways, Window: worker})
	d.setExtraLocked(worker)
	d.access.mu.Unlock()
	if g, _ := d.manager.grants.effective(worker); !g.Has(GrantFiles) {
		t.Fatal("the worker does not hold the access that the person gave, so this proves less")
	}
	open := func(from string, params map[string]any) map[string]any {
		t.Helper()
		d.setApprovalPeer(func(*connState) (bool, string) { return true, from })
		params["focus"] = false
		return callP(dialVerb(t, sp), t, "new-window", params)
	}
	last := worker
	for depth := 1; depth <= 2; depth++ {
		id, _ := result(t, open(last, map[string]any{"command": []string{"sleep", "60"}}))["window_id"].(string)
		w, ok := findWindowState(sess.GetState(), id)
		if !ok || w.StartedBy == nil || w.StartedBy.Window != last || w.ChainDepth != depth+1 {
			t.Fatalf("ASSERTION: the new pane is not in the session of its opener, or not counted: %+v", w)
		}
		if held, explicit := d.manager.grants.effective(id); held != limits || !explicit || d.manager.grants.leadOf(id) != 0 {
			t.Errorf("ASSERTION: the new pane holds %v", held)
		}
		last = id
	}
	wantForbidden(t, "an agent past agents.max_depth", open(last, map[string]any{"command": []string{"claude"}}))
	result(t, open(last, map[string]any{"command": []string{"sleep", "60"}}))
	for what, p := range map[string]map[string]any{
		"another session":          {"session": "a"},
		"more grants":              {"grants": []string{"admin"}},
		"access given on request":  {"grants": []string{"files"}},
		"another machine":          {"host": "box"},
		"a web window":             {"kind": "web", "uri": "https://example.com"},
		"a folder that is not its": {"cwd": "/"},
	} {
		wantForbidden(t, what, open(worker, p))
	}
	wantForbidden(t, "a split", callP(dialVerb(t, sp), t, "split-window", map[string]any{"direction": "vertical"}))
	person := GrantRead | GrantWrite | GrantFan
	d.manager.grants.set(worker, &person)
	wantForbidden(t, "a pane that the person limited", open(worker, map[string]any{}))
	d.manager.grants.set(worker, &limits)
	setStrict(d, "read", "write", "fan")
	wantForbidden(t, "a pane under the strict list", open(worker, map[string]any{}))
	d.manager.SetPanePermissions(config.PermissionsConfig{}.Resolve())
	d.manager.grants.set(lead, &limits)
	wantForbidden(t, "a pane that no agent started", open(lead, map[string]any{}))

	saved := sess.ResurrectionState()
	saved.Name = "again"
	back, err := d.restoreSession(saved)
	if err != nil {
		t.Fatal(err)
	}
	w, ok := findWindowState(back.GetState(), last)
	if held, _ := d.manager.grants.effective(last); !ok || held != limits || w.StartedBy == nil || w.ChainDepth != 3 || !slices.Equal(w.Grants, limits.Names()) {
		t.Errorf("ASSERTION: after a restart the pane holds %v: %+v", held, w)
	}
}

// TestEveryRefusalNamesTheSourceOfTheGrants: the refusals that a verb makes by
// itself say the same as the common check.
func TestEveryRefusalNamesTheSourceOfTheGrants(t *testing.T) {
	d, sp, lead, _, worker := scopeFixture(t)
	ref := PaneRef{Session: "a", Window: lead}
	d.manager.GetSession("b").setAgentParent(worker, &agentParent{ref: ref, link: AgentLink{Root: ref, Depth: 1}})
	limits := agentChildGrants
	d.manager.grants.set(worker, &limits)
	d.manager.GetSession("b").saveGrants(worker, &limits, "", false)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, worker })
	c := dialVerb(t, sp)
	for verb, p := range map[string]map[string]any{
		"set-pane-grants": {"session": "b", "grants": []string{"admin"}},
		"start-agent":     {"agent": "sleep 60", "cwd": "/", "no_wait": true},
		"list-sessions":   {},
	} {
		resp := callP(c, t, verb, p)
		wantForbidden(t, verb, resp)
		if !strings.Contains(jsonParams(resp), "read,write,fan,task, which it got when pane "+shortWindowID(lead)+" started it.") {
			t.Errorf("ASSERTION: %s: the refusal names another source: %v", verb, resp)
		}
	}
}

// TestARefusalSaysWhereEachGrantCameFrom: the text names who gave the pane
// what it holds, and what the person allowed on request apart from that.
func TestARefusalSaysWhereEachGrantCameFrom(t *testing.T) {
	d, sp, lead, _, worker := scopeFixture(t)
	sess := d.manager.GetSession("b")
	limits := agentChildGrants
	d.setApprovalPeer(func(*connState) (bool, string) { return true, worker })
	says := func(what, want, not string) {
		t.Helper()
		resp := jsonParams(callP(dialVerb(t, sp), t, "list-sessions", nil))
		if !strings.Contains(resp, "Pane "+shortWindowID(worker)+" holds "+want) || not != "" && strings.Contains(resp, not) {
			t.Errorf("%s: %s", what, resp)
		}
	}
	mark := func(f func(*WindowState)) {
		_ = sess.mutateState(func(st *SessionState) error {
			for i := range st.Windows {
				if st.Windows[i].ID == worker {
					f(&st.Windows[i])
				}
			}
			return nil
		})
	}
	set := func(by string) {
		d.birthMu.Lock()
		given := d.setGrantsLocked(sess, worker, &limits, by)
		d.birthMu.Unlock()
		if !given {
			t.Fatal("not set")
		}
	}
	held := limits.String()
	set("")
	says("a start with grants", held+", the grants it got at its start.", "on request")
	mark(func(w *WindowState) { w.StartedBy = &PaneRef{Session: "a", Window: lead} })
	says("a pane that a pane opened", held+", which it got when pane "+shortWindowID(lead)+" started it.", "")
	d.manager.grants.setExtra(worker, []paneExtra{{grants: GrantFiles}})
	says("access on request", held+", which it got when pane "+shortWindowID(lead)+" started it. The person also allowed files on request, for this pane only.", "")
	resp := jsonParams(callP(dialVerb(t, sp), t, "new-window", map[string]any{"grants": []string{"files"}}))
	if !strings.Contains(resp, "this one holds "+held+". The person also allowed files on request") {
		t.Errorf("a child with access on request: %s", resp)
	}
	d.manager.grants.setExtra(worker, nil)
	set(grantsByPerson)
	says("the same grants, set by the person", held+", which the person set.", "started it")
	set(lead)
	says("set by a pane", held+", which pane "+shortWindowID(lead)+" set.", "")
	set("token:phone")
	says("set by a device", held+", which the device "+QuotedAgentName("phone", 40)+" set.", "")
	set(grantsByOpener)
	says("less since its opener has less", held+", because pane "+shortWindowID(lead)+", which started it, got less.", "")
	mark(func(w *WindowState) {
		w.GrantsBy, w.StartedBy, w.LinkLead = "", nil, &LinkLead{Machine: "box", Window: "c0ffee00-lead"}
	})
	says("a lead on another machine", held+", which it got when an agent on box started it.", "")
	d.manager.SetPanePermissions(config.ResolvedPermissions{Strict: true, Grants: []string{"read"}})
	d.manager.grants.set(worker, nil)
	d.manager.grants.setExtra(worker, []paneExtra{{grants: GrantFiles}})
	says("the strict default", "read, the default of [agents.permissions]. The person also allowed files on request", "read,files")
}
