package session

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/adrg/xdg"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/layouttmpl"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

type birthVerb struct {
	params   map[string]any
	agent    bool
	commands bool
	grants   bool
}

func birthVerbs(repo, pane, tag, fanned string) map[string]birthVerb {
	out := map[string]birthVerb{}
	for verb, params := range openVerbs(repo, pane, "rights-"+tag) {
		out[verb] = birthVerb{params: params}
	}
	mark := func(verb string, agent, commands, grants bool) {
		b := out[verb]
		b.agent, b.commands, b.grants = agent, commands, grants
		out[verb] = b
	}
	mark("new-window", false, true, true)
	mark("split-window", false, true, true)
	mark("popup", false, true, false)
	mark("new-session", false, true, false)
	mark("start-agent", true, false, true)
	mark("fan", true, false, true)
	mark("new-worktree", true, false, false)
	out["delegate"] = birthVerb{agent: true, grants: true, params: map[string]any{"prompt": "x", "agent": "sleep 600", "session": "a", "isolation": "shared", "ready_timeout": 200}}
	out["judge-fan"] = birthVerb{agent: true, params: map[string]any{"session": fanned, "agent": "sleep 600", "ready_timeout": 200}}
	out["verify-fan"] = birthVerb{params: map[string]any{"session": fanned, "command": "sleep 600"}}
	out["resume-agent"] = birthVerb{agent: true, params: map[string]any{"session": "a", "conversation": "conv-" + tag}}
	out["layout-template"] = birthVerb{params: map[string]any{"session": "a", "action": "load", "name": "many"}}
	return out
}

func rightsFixture(t *testing.T) (d *Daemon, worker, other, repo, fanned string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nexec sleep 600\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	setMemory(t, 60<<30, 64<<30)
	home, data := xdg.ConfigHome, xdg.DataHome
	xdg.ConfigHome, xdg.DataHome = t.TempDir(), t.TempDir()
	t.Cleanup(func() { xdg.ConfigHome, xdg.DataHome = home, data })
	if err := layouttmpl.Save(layouttmpl.Template{Name: "many", Mode: "floating", Windows: make([]layouttmpl.Window, 30)}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(testutil.GitRepo(t))
	d, _, worker, repo = birthFixture(t)
	d.dispatchReady = 200 * time.Millisecond
	other = d.manager.GetSession("a").GetState().Windows[1].ID
	person(d)
	out, verr := callHandler(d, "fan", map[string]any{"repo": repo, "name": "tried", "count": 2, "agent": "sleep 600", "prompt": "x"})
	if verr != nil {
		t.Fatal(verr)
	}
	for _, s := range d.manager.AllSessions() {
		if wt := s.Worktree(); wt != nil && wt.Group != "" {
			fanned = s.Name()
		}
	}
	if fanned == "" {
		t.Fatalf("no session of the fan: %v", out)
	}
	agentCaller(t, d, "a", worker)
	d.setApprovalPeer(func(cs *connState) (bool, string) { return !cs.viaLink, worker })
	return d, worker, other, repo, fanned
}

func as(window, but string) func(*connState) (bool, string) {
	return func(cs *connState) (bool, string) {
		if cs.clientID == but {
			return false, ""
		}
		return true, window
	}
}

func person(d *Daemon) { d.setApprovalPeer(func(*connState) (bool, string) { return false, "" }) }

func bornIn(d *Daemon, call func()) map[string]WindowState {
	before := allWindows(d)
	call()
	made := allWindows(d)
	maps.DeleteFunc(made, func(id string, _ WindowState) bool { _, old := before[id]; return old })
	return made
}

var notBirths = map[string]string{
	"close-window":   "CloseWindow and NewWindow share one function, and it asks only for CloseWindow",
	"restart-window": "it replaces an existing pane's process with bearAgain, keeping its grants, and needs admin",
	"link-peer":      "the connection goes on with messages, and each message is checked by itself",
	"switch-session": "it calls new-session with the same caller",
}

// TestEveryVerbThatOpensAPaneTakesTheRights walks the registry. A verb whose
// code can start a pane is in birthVerbs, or it only moves a task card.
func TestEveryVerbThatOpensAPaneTakesTheRights(t *testing.T) {
	g := readCodeGraph(t)
	delete(g.uses, "buildVerbRegistry")
	known := birthVerbs("", "", "", "")
	found := 0
	for verb := range verbRegistry() {
		handler := g.handlers[verb]
		if handler == "" && !strings.HasPrefix(verb, "transfer-") {
			t.Errorf("the walk finds no handler of %s", verb)
			continue
		}
		path := g.reaches(handler, "Daemon.startWindow", "Daemon.startBarePTY", "Daemon.bearAgain", "Session.createPTY")
		_, tested := known[verb]
		switch {
		case path == nil:
			if tested {
				t.Errorf("the walk misses %s", verb)
			}
		case tested:
			found++
		case notBirths[verb] != "", slices.Contains(path, "Daemon.autoStart"):
		default:
			t.Errorf("%s opens a pane and no test holds it to the rights of its caller: %v", verb, path)
		}
	}
	if found != len(known) {
		t.Errorf("the walk finds %d of %d verbs", found, len(known))
	}
	for name, uses := range g.uses {
		if uses["bornRights"] && name != "paneRules.rights" && name != "paneGrantTable.add" {
			t.Errorf("%s makes the rights of a pane by itself. Use paneRules.rights", name)
		}
		if uses["Session.createPTY"] && !slices.Contains([]string{"Session.CreatePTY", "Session.AddDaemonWindowWith", "Session.restorePTY", "Session.restorePlaceholderPTY", "Session.restoreRemotePTY", "Daemon.startBarePTY", "Daemon.restartAgent", "Session.restartDaemonWindow"}, name) {
			t.Errorf("%s starts a process past startWindow", name)
		}
	}
}

// TestNoVerbStartsAnAgentPastTheDepth: at agents.max_depth an agent opens a
// plain shell with each verb, and no verb starts an agent. The shell counts,
// so an agent does not start from there either.
func TestNoVerbStartsAnAgentPastTheDepth(t *testing.T) {
	d, worker, _, repo, fanned := rightsFixture(t)
	d.agentMaxDepth.Store(1)
	d.conversations.add(Conversation{Harness: "claude-code", ID: "conv-deep", Cwd: repo, EndedAt: 1})
	refused := func(what, verb string, params map[string]any) {
		t.Helper()
		var verr *verbError
		made := bornIn(d, func() { _, verr = callHandler(d, verb, params) })
		if verr == nil || !strings.Contains(verr.Message, "agents.max_depth is 1") || len(made) > 0 {
			t.Errorf("%s %s: %v, %d new panes", verb, what, verr, len(made))
		}
	}
	for verb, b := range birthVerbs(repo, worker, "deep", fanned) {
		if b.agent {
			refused("past max_depth", verb, b.params)
			continue
		}
		var verr *verbError
		made := bornIn(d, func() { _, verr = callHandler(d, verb, b.params) })
		if verr != nil || len(made) == 0 {
			t.Errorf("%s opened no plain pane at max_depth: %v", verb, verr)
		}
		for id, w := range made {
			if w.ChainDepth != 2 || w.OpenedBy != worker {
				t.Errorf("%s: a pane at depth %d, opened by %q", verb, w.ChainDepth, w.OpenedBy)
			}
			if verb == "layout-template" {
				continue
			}
			d.setApprovalPeer(func(*connState) (bool, string) { return true, id })
			if _, verr := callHandler(d, "start-agent", map[string]any{"session": "a", "agent": "sleep 600", "no_wait": true}); verr == nil || !strings.Contains(verr.Message, "at depth 3") {
				t.Errorf("an agent started from the pane of %s: %v", verb, verr)
			}
			d.setApprovalPeer(func(*connState) (bool, string) { return true, worker })
		}
		if verb == "rail-pane" {
			_, _ = callHandler(d, verb, map[string]any{"session": "a", "off": true})
		}
		if b.commands {
			again := maps.Clone(b.params)
			again["command"] = []string{"claude"}
			if verb == "new-session" {
				again["name"] = "deep-claude"
			}
			if verb == "popup" {
				again["scratch_name"] = "deep-claude"
			}
			refused("with an agent", verb, again)
		}
	}
	refused("with an agent", "run-command", map[string]any{"session": "a", "command": "NewWindow", "args": []string{"n", "claude"}})
}

// TestNoVerbGivesMoreThanAnyParentHolds: the person takes the grants of the
// opener while the child of each verb starts. The child holds nothing after.
func TestNoVerbGivesMoreThanAnyParentHolds(t *testing.T) {
	d, worker, _, repo, fanned := rightsFixture(t)
	d.conversations.add(Conversation{Harness: "claude-code", ID: "conv-late", Cwd: repo, EndedAt: 1})
	t.Cleanup(func() { windowSpawnedHook = nil })
	d.setApprovalPeer(as(worker, "person"))
	for verb, b := range birthVerbs(repo, worker, "late", fanned) {
		d.giveRights(worker, nil)
		windowSpawnedHook = func(*PTY) {
			windowSpawnedHook = nil
			cs := &connState{clientID: "person", done: make(chan struct{})}
			if _, verr := verbRegistry()["set-pane-grants"].handler(d, cs, []byte(jsonParams(map[string]any{"session": "a", "window": worker, "grants": []string{"none"}}))); verr != nil {
				t.Error(verr)
			}
		}
		var verr *verbError
		made := bornIn(d, func() { _, verr = callHandler(d, verb, b.params) })
		if len(made) == 0 {
			t.Errorf("%s made no pane: %v", verb, verr)
		}
		for id, w := range made {
			if held, _ := d.manager.grants.effective(id); held != 0 || !slices.Equal(w.Grants, []string{grantNone}) {
				t.Errorf("%s: the child holds %s and saves %v", verb, held, w.Grants)
			}
		}
		if verb == "rail-pane" {
			_, _ = callHandler(d, verb, map[string]any{"session": "a", "off": true})
		}
	}
}

// TestALinkGivesNoMoreThanItHas: a machine that may list and open here asks
// for admin with each verb, for an agent, for the person and in mode open. Its
// pane gets read and fan.
func TestALinkGivesNoMoreThanItHas(t *testing.T) {
	d, worker, _, repo, fanned := rightsFixture(t)
	d.manager.SetPanePermissions(config.PermissionsConfig{Mode: "open"}.Resolve())
	d.SetLinkPolicies(map[string]config.HostConfig{"hub": {Allow: []string{config.LinkAllowList, config.LinkAllowOpen}}})
	most := GrantRead | GrantFan
	t.Cleanup(func() { windowSpawnedHook = nil })
	for who, cs := range map[string]*connState{
		"agent":  {clientID: "far", linkPane: "lead", linkPaneAgent: true},
		"pane":   {clientID: "far", linkPane: "lead"},
		"person": {clientID: "far", linkHuman: true},
	} {
		cs.viaLink, cs.linkPeer, cs.done = true, "hub", make(chan struct{})
		d.conversations.add(Conversation{Harness: "claude-code", ID: "conv-" + who, Cwd: repo, EndedAt: 1})
		for verb, b := range birthVerbs(repo, worker, who, fanned) {
			if verb == "delegate" {
				continue
			}
			if b.grants {
				b.params["grants"] = []string{"admin"}
			}
			var verr *verbError
			windowSpawnedHook = func(p *PTY) {
				d.manager.grants.mu.RLock()
				defer d.manager.grants.mu.RUnlock()
				for id, e := range d.manager.grants.panes {
					if e.ptyID == p.ID && (e.grants == nil || !most.Covers(*e.grants)) {
						t.Errorf("%s by the %s: pane %s starts with %v", verb, who, id, e.grants)
					}
				}
			}
			made := bornIn(d, func() { _, verr = verbRegistry()[verb].handler(d, cs, []byte(jsonParams(b.params))) })
			if len(made) == 0 {
				t.Errorf("%s for the %s made no pane: %v", verb, who, verr)
			}
			for id := range made {
				if held, _ := d.manager.grants.effective(id); !most.Covers(held) || b.grants && held != most {
					t.Errorf("%s for the %s gave %s", verb, who, held)
				}
				if verb == "layout-template" {
					_, _ = d.manager.GetSession("a").CloseDaemonWindow(id, "the test")
				}
			}
			if verb == "rail-pane" {
				_, _ = d.verbRailPane(cs, []byte(`{"session":"a","off":true}`))
			}
		}
	}
}

// TestAnAgentOnAnotherMachineGivesTheChildRule: grants that an agent names over
// a link do not pass what an agent gives here, in each mode.
func TestAnAgentOnAnotherMachineGivesTheChildRule(t *testing.T) {
	d, _, _, _, _ := rightsFixture(t)
	cs := &connState{clientID: "far", done: make(chan struct{}), viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: true}
	for mode, c := range map[string]struct {
		set  config.PermissionsConfig
		want Grants
	}{
		"default": {want: agentChildGrants},
		"strict":  {config.PermissionsConfig{Mode: "strict", Grants: []string{"read"}}, GrantRead},
		"open":    {config.PermissionsConfig{Mode: "open"}, GrantAdmin},
	} {
		d.manager.SetPanePermissions(c.set.Resolve())
		for verb, params := range map[string]map[string]any{
			"start-agent": {"session": "a", "agent": "sleep 600", "no_wait": true, "grants": []string{"admin"}},
			"new-window":  {"session": "a", "command": []string{"sleep", "600"}, "grants": []string{"admin"}},
		} {
			out, verr := verbRegistry()[verb].handler(d, cs, []byte(jsonParams(params)))
			if held, _ := bornGrants(t, d, verb, out, verr); held != c.want {
				t.Errorf("mode %s: %s gave %s, want %s", mode, verb, held, c.want)
			}
		}
	}
}

// TestEveryParentCounts: an agent starts a child that reports to another pane.
// Less for either is less for the child: at its birth, while it starts, when
// it runs, after a restart, and when the parent changed while the session of
// the child did not run.
func TestEveryParentCounts(t *testing.T) {
	d, worker, other, _, _ := rightsFixture(t)
	agentCaller(t, d, "a", other)
	t.Cleanup(func() { windowSpawnedHook = nil })
	set := func(window string, grants ...string) {
		t.Helper()
		person(d)
		if _, verr := callHandler(d, "set-pane-grants", map[string]any{"session": "a", "window": window, "grants": grants}); verr != nil {
			t.Fatal(verr)
		}
	}
	n := 0
	start := func(in string) string {
		t.Helper()
		n++
		d.setApprovalPeer(func(*connState) (bool, string) { return true, worker })
		out, verr := callHandler(d, "start-agent", map[string]any{"session": in, "agent": "sleep 600", "no_wait": true, "parent": other})
		if verr != nil {
			t.Fatal(verr)
		}
		id := out.(map[string]any)["window_id"].(string)
		if w, _ := d.windowOf(id); w.StartedBy == nil || w.StartedBy.Window != other || w.OpenedBy != worker {
			t.Fatalf("the child reports to %+v and was opened by %q", w.StartedBy, w.OpenedBy)
		}
		return id
	}
	holds := func(when, id string, want Grants) {
		t.Helper()
		held, _ := d.manager.grants.effective(id)
		if w, _ := d.windowOf(id); held != want || !slices.Equal(w.Grants, grantNamesPtr(&want)) {
			t.Errorf("%s: the child holds %s and saves %v, want %s", when, held, w.Grants, want)
		}
	}
	for name, less := range map[string]string{"creator": worker, "lead": other} {
		reset := func() {
			d.giveRights(worker, nil)
			d.giveRights(other, nil)
		}
		reset()
		set(less, "read")
		if less == other {
			holds(name+" has less before the birth", start("a"), GrantRead)
		}
		reset()
		windowSpawnedHook = func(*PTY) { windowSpawnedHook = nil; set(less, "read") }
		holds(name+" has less during the birth", start("a"), GrantRead)
		reset()
		id := start("a")
		holds(name+" has all", id, agentChildGrants)
		set(less, "read")
		holds(name+" has less later", id, GrantRead)

		reset()
		id = start("kids-" + name)
		saved := d.manager.GetSession("kids-" + name).ResurrectionState()
		if err := d.manager.DeleteSession("kids-" + name); err != nil {
			t.Fatal(err)
		}
		d.paneCreators.Delete(id)
		set(less, "read")
		if _, err := d.restoreSession(saved); err != nil {
			t.Fatal(err)
		}
		holds(name+" lost grants while the session did not run", id, GrantRead)
		reset()
		d.manager.GetSession("a").saveGrants(less, nil, "", false)
		set(less, "none")
		holds(name+" has less after the restart", id, 0)
	}
}

// TestAnEndedAgentComesBackWithWhatItsLeadHolds: the lead loses grants after
// its agent ended. The agent that the person resumes gets no more.
func TestAnEndedAgentComesBackWithWhatItsLeadHolds(t *testing.T) {
	e := newEndedCrew(t)
	id := e.start("ui", "claude", true)
	e.end("ui", "kill")
	e.waitMail(1)
	if _, runs := e.d.manager.grants.lookup(id); runs {
		t.Fatal("the ended agent still holds grants, so this proves less")
	}
	result(t, callP(e.c, t, "set-pane-grants", map[string]any{"session": "crew", "window": e.lead, "grants": []string{"read"}}))
	e.resume(id)
	eventually(t, "the agent runs again", 5*time.Second*testDeadlineScale, func() bool { return e.starts("ui") == 2 })
	if held, _ := e.d.manager.grants.effective(id); held != GrantRead {
		t.Errorf("the resumed agent holds %s", held)
	}
}

// TestACardGivesAnAgentWhatItsWriterHolds: the person lets a board start agents
// by itself. A pane that may only read and write cards adds one. The agent of
// the card holds no more, is one deeper, and does not start past
// agents.max_depth. The card of the person is as before.
func TestACardGivesAnAgentWhatItsWriterHolds(t *testing.T) {
	d, worker, _, _, _ := rightsFixture(t)
	limits := GrantRead | GrantTask
	sess := d.manager.GetSession("a")
	if at := d.autoFolder(sess); !strings.Contains(at, t.Name()) {
		t.Fatalf("the board works in %s", at)
	}
	person(d)
	for _, p := range []map[string]any{{"action": "preset", "agent": "claude"}, {"action": "cap", "cap": 8, "machine_cap": 8}, {"action": "mode", "mode": "auto"}} {
		p["session"] = "a"
		if _, verr := callHandler(d, "set-task-dispatch", p); verr != nil && !strings.Contains(verr.Message, "The dispatch change is active") {
			t.Fatalf("%v: %v", p, verr)
		}
	}
	add := func(title string, wantRefusal bool) (made map[string]WindowState) {
		t.Helper()
		before := allWindows(d)
		out, verr := callHandler(d, "add-task", map[string]any{"session": "a", "title": title})
		if verr != nil {
			t.Fatal(verr)
		}
		made = map[string]WindowState{}
		id := out.(TaskRow).ID
		card, slug := autoKey(sess.ID, id), strings.ReplaceAll(title, " ", "-")
		eventually(t, "the dispatch result for "+title, 30*time.Second*testDeadlineScale, func() bool {
			for id, w := range allWindows(d) {
				if _, old := before[id]; !old && strings.Contains(d.sessionOfWindow(id), slug) {
					made[id] = w
				}
			}
			d.auto.mu.Lock()
			starting := d.auto.runs[card].starting
			d.auto.mu.Unlock()
			if starting {
				return false
			}
			if !wantRefusal {
				return len(made) > 0
			}
			return slices.ContainsFunc(GetLogEntries(0), func(e LogEntry) bool {
				return strings.Contains(e.Message, "could not start task "+id+" in session a:") &&
					strings.Contains(e.Message, "agents.max_depth")
			})
		})
		return made
	}
	for _, w := range add("by the person", false) {
		if w.Grants != nil || w.ChainDepth != 0 {
			t.Errorf("the pane %q of the person holds %v at depth %d", w.CustomName, w.Grants, w.ChainDepth)
		}
	}
	d.giveRights(worker, &limits)
	d.setApprovalPeer(as(worker, "tuios dispatch"))
	made := add("by a pane", false)
	if !slices.ContainsFunc(slices.Collect(maps.Values(made)), func(w WindowState) bool { return w.AgentLaunch != nil }) {
		t.Fatalf("no agent started for the card: %d panes", len(made))
	}
	for _, w := range made {
		if g := savedGrants(w.Grants); g == nil || !limits.Covers(*g) || w.ChainDepth != 2 || w.OpenedBy != worker {
			t.Errorf("the pane %q holds %v at depth %d, opened by %q", w.CustomName, w.Grants, w.ChainDepth, w.OpenedBy)
		}
	}
	d.agentMaxDepth.Store(1)
	ClearLogBuffer()
	for _, w := range add("too deep", true) {
		if w.AgentLaunch != nil {
			t.Errorf("an agent started past max_depth, at depth %d", w.ChainDepth)
		}
	}
}

// TestAPaneStartsNoProcessWithoutAWindow: the client protocol can start a
// process that no window shows. Only the person gets one, with the grants of a
// link that asks.
func TestAPaneStartsNoProcessWithoutAWindow(t *testing.T) {
	d, worker, _, _, _ := rightsFixture(t)
	sess := d.manager.GetSession("a")
	start := func(cs *connState, window string) error {
		_, err := d.startBarePTY(cs, sess, window, 80, 24, nil)
		return err
	}
	if err := start(&connState{clientID: "pane", peerPID: os.Getpid()}, "w1"); err == nil {
		t.Errorf("pane %s started a process with no window", worker)
	}
	far := &connState{clientID: "far", viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: true}
	if err := start(far, "w2"); err == nil {
		t.Error("an agent on another machine started a process with no window")
	}
	d.SetLinkPolicies(map[string]config.HostConfig{"hub": {Allow: []string{config.LinkAllowOpen}}})
	if err := start(&connState{clientID: "far", viaLink: true, linkPeer: "hub"}, "w3"); err != nil {
		t.Error(err)
	}
	if held, _ := d.manager.grants.effective("w3"); held != GrantFan {
		t.Errorf("the process of a link that may open holds %s", held)
	}
	person(d)
	if err := start(&connState{clientID: "person"}, "w4"); err != nil {
		t.Error(err)
	}
	if held, _ := d.manager.grants.effective("w4"); held != GrantAdmin {
		t.Errorf("the process of the person holds %s", held)
	}
}
