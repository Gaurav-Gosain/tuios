package session

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

func reloadFile(t *testing.T, d *Daemon, toml string) {
	t.Helper()
	cfg, err := config.ParseUserConfig([]byte(toml))
	if err != nil {
		t.Fatal(err)
	}
	d.onConfigReload(cfg, nil)
}

func inboxTellsOfAWait(t *testing.T, d *Daemon) bool {
	t.Helper()
	return slices.ContainsFunc(openItems(t, d.attention), func(it AttentionItem) bool { return it.Name == configWaitsNotice })
}

// TestTheFileOnlyProposesTheLimits: a change of config.toml is compared by what
// a pane gets in the end. What gives more in any point waits for the person and
// the Inbox says so. What gives less applies at once.
func TestTheFileOnlyProposesTheLimits(t *testing.T) {
	const strict = "[agents.permissions]\nmode = \"strict\"\n"
	for _, c := range []struct {
		name, was, now string
		waits          bool
		want           func(was, now paneLimits) paneLimits
	}{
		{"the same", "", "", false, nil},
		{"strict with admin gives agents of agents more", "", strict + "grants = [\"admin\"]\n", true, func(was, now paneLimits) paneLimits {
			return paneLimits{paneRules{true, GrantAdmin, agentChildGrants, was.unplaced}, was.depth, was.worktree}
		}},
		{"strict with read", "", strict + "grants = [\"read\"]\n", false, nil},
		{"mode open", "", "[agents.permissions]\nmode = \"open\"\n", true, func(was, _ paneLimits) paneLimits { return was }},
		{"open to strict with admin", "[agents.permissions]\nmode = \"open\"\ngrants = [\"admin\"]\n", strict + "grants = [\"admin\"]\n", false, nil},
		{"more for a caller without a pane", "", "[agents.permissions]\ngrants = [\"admin\"]\n", true, func(was, _ paneLimits) paneLimits { return was }},
		{"less for a caller without a pane", "", "[agents.permissions]\ngrants = [\"read\"]\n", false, nil},
		{"strict to default", strict + "grants = [\"read\"]\n", "", true, func(was, _ paneLimits) paneLimits { return was }},
		{"no max_depth", "[agents]\nmax_depth = 3\n", "[agents]\nmax_depth = 0\n", true, func(was, _ paneLimits) paneLimits { return was }},
		{"a deeper max_depth", "[agents]\nmax_depth = 3\n", "[agents]\nmax_depth = 4\n", true, func(was, _ paneLimits) paneLimits { return was }},
		{"a lower max_depth", "[agents]\nmax_depth = 3\n", "[agents]\nmax_depth = 2\n", false, nil},
		{"another place for worktrees", "", "[worktree]\npath = \"/elsewhere/{{ branch | slug }}\"\n", true, func(was, _ paneLimits) paneLimits { return was }},
		{"the default place for worktrees", "[worktree]\npath = \"/elsewhere/{{ branch | slug }}\"\n", "", false, nil},
		{"more and less in one change", "[agents]\nmax_depth = 3\n", "[agents]\nmax_depth = 9\n[agents.permissions]\nmode = \"strict\"\ngrants = [\"read\"]\n", true, func(was, now paneLimits) paneLimits {
			return paneLimits{now.paneRules, was.depth, was.worktree}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, _, _, _, _ := scopeFixture(t)
			parse := func(toml string) paneLimits {
				cfg, err := config.ParseUserConfig([]byte(toml))
				if err != nil {
					t.Fatal(err)
				}
				return configLimits(cfg)
			}
			was, now := parse(c.was), parse(c.now)
			d.proposeLimits(was, true)
			reloadFile(t, d, c.now)
			want := now
			if c.want != nil {
				want = c.want(was, now)
			}
			if got := d.limitsInForce(); got != want || d.configWaiting() != c.waits || inboxTellsOfAWait(t, d) != c.waits {
				t.Errorf("in force %+v, want %+v. It waits %v and the Inbox tells %v, want %v", got, want, d.configWaiting(), inboxTellsOfAWait(t, d), c.waits)
			}
			before := d.configSnapshot()
			d.proposeLimits(now, true)
			if told := describeConfigChanges(before, d.configSnapshot()); (len(told) > 0) != c.waits {
				t.Errorf("the person applied the change and reads %q", told)
			}
			if got := d.limitsInForce(); got != now || d.configWaiting() {
				t.Errorf("the person applied %+v, and %+v is in force", now, got)
			}
		})
	}
}

// TestAWideStrictListGivesAWorkerNoMore: a pane writes strict with admin into
// config.toml. The next agent that an agent starts holds what it held before.
func TestAWideStrictListGivesAWorkerNoMore(t *testing.T) {
	d, _, lead, _, _ := scopeFixture(t)
	agentCaller(t, d, "a", lead)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, lead })
	reloadFile(t, d, "[agents.permissions]\nmode = \"strict\"\ngrants = [\"admin\"]\n")
	out, verr := callHandler(d, "start-agent", map[string]any{"session": "b", "agent": "sleep 600", "no_wait": true})
	if verr != nil {
		t.Fatal(verr)
	}
	if held, _ := d.manager.grants.effective(out.(map[string]any)["window_id"].(string)); held != agentChildGrants {
		t.Errorf("the worker holds %s", held)
	}
}

// TestSavedLimitsReadBackTheSame: the record in the live upgrade gives the next
// image the limits as they were, also where a part of a change waits.
func TestSavedLimitsReadBackTheSame(t *testing.T) {
	for _, l := range []paneLimits{
		{paneRules{false, GrantAdmin, agentChildGrants, GrantRead}, 3, "/w/{{ branch }}"},
		{paneRules{true, GrantAdmin, agentChildGrants, GrantRead}, 0, ""},
		{paneRules{true, GrantRead, 0, 0}, 1, ""},
		{paneRules{true, 0, 0, 0}, 0, ""},
		{rulesOf(config.PermissionsConfig{Mode: "open"}.Resolve()), 0, ""},
	} {
		if got := l.saved().limits(); got != l {
			t.Errorf("%+v reads back as %+v", l, got)
		}
	}
}

// TestAnUpgradeReadsNoFileForTheLimits: a pane can write config.toml and the
// file of the limits that were applied. A live upgrade reads neither for what
// is in force.
func TestAnUpgradeReadsNoFileForTheLimits(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))
	open := config.PermissionsConfig{Mode: "open"}.Resolve()
	for name, tamper := range map[string]func() error{
		"deleted": func() error { return os.Remove(appliedGrantsPath()) },
		"written": func() error {
			return os.WriteFile(appliedGrantsPath(), []byte(`{"strict":false,"grants":["admin"],"agent_grants":["admin"],"unplaced_grants":["admin"],"max_depth":0}`), 0o600)
		},
	} {
		before := NewDaemon(&DaemonConfig{Version: "test", Permissions: config.PermissionsConfig{}.Resolve(), AgentMaxDepth: 2})
		before.recordLimits()
		if err := tamper(); err != nil {
			t.Fatal(err)
		}
		d := NewDaemon(&DaemonConfig{Version: "test", Permissions: open})
		d.loadStores(&handoffDaemon{Limits: before.limitsInForce().saved()})
		if got, want := d.limitsInForce(), before.limitsInForce(); got != want || !d.configWaiting() || !inboxTellsOfAWait(t, d) {
			t.Errorf("%s: %+v is in force after the upgrade, before it %+v. It waits: %v", name, got, want, d.configWaiting())
		}
		d.waitSaves()
	}
}

func bornGrants(t *testing.T, d *Daemon, verb string, out any, verr *verbError) (Grants, WindowState) {
	t.Helper()
	if verr != nil {
		t.Fatalf("%s: %v", verb, verr)
	}
	id, _ := out.(map[string]any)["window_id"].(string)
	held, _ := d.manager.grants.effective(id)
	w, ok := d.windowOf(id)
	if !ok {
		t.Fatalf("%s: no window %q", verb, id)
	}
	return held, *w
}

// TestAWorktreeWithAnAgentIsAnAgentStart: new-worktree with a command gives the
// child of an agent what start-agent gives it, here and over a link.
func TestAWorktreeWithAnAgentIsAnAgentStart(t *testing.T) {
	d, _, lead, repo := birthFixture(t)
	d.manager.grants.set(lead, nil)
	agentCaller(t, d, "a", lead)
	params := func(branch string) map[string]any {
		return map[string]any{"repo": repo, "branch": branch, "command": []string{"sleep", "600"}}
	}
	out, verr := callHandler(d, "new-worktree", params("near"))
	if held, w := bornGrants(t, d, "new-worktree", out, verr); held != agentChildGrants || w.StartedBy == nil {
		t.Errorf("the child of an agent holds %s, started by %+v", held, w.StartedBy)
	}
	cs := &connState{clientID: "far", done: make(chan struct{}), viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: true}
	out, verr = verbRegistry()["new-worktree"].handler(d, cs, []byte(jsonParams(params("far"))))
	if held, w := bornGrants(t, d, "new-worktree over a link", out, verr); held != agentChildGrants || w.LinkLead == nil || w.ChainDepth != 1 {
		t.Errorf("the child of an agent on another machine holds %s at depth %d", held, w.ChainDepth)
	}
	d.agentMaxDepth.Store(1)
	if _, verr := callHandler(d, "new-worktree", params("deep")); verr == nil || !strings.Contains(verr.Message, "agents.max_depth") {
		t.Errorf("new-worktree started an agent past max_depth: %v", verr)
	}
}

// TestAResumedConversationIsAnAgentStart: an agent that resumes an ended
// conversation gives the new pane what start-agent gives it, here and over a
// link.
func TestAResumedConversationIsAnAgentStart(t *testing.T) {
	e := newEndedCrew(t)
	e.d.setApprovalPeer(func(cs *connState) (bool, string) { return !cs.viaLink, e.lead })
	for name, cs := range map[string]*connState{
		"an agent here":               {clientID: "near", done: make(chan struct{}), peerPID: os.Getpid()},
		"an agent on another machine": {clientID: "far", done: make(chan struct{}), viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: true},
	} {
		e.d.conversations.add(Conversation{Harness: "claude-code", ID: "conv-" + name[len(name)-4:], Cwd: e.dir, EndedAt: 1})
		before := allWindows(e.d)
		_, verr := verbRegistry()["resume-agent"].handler(e.d, cs, []byte(jsonParams(map[string]any{"session": "crew", "conversation": "conv-" + name[len(name)-4:]})))
		if verr != nil {
			t.Fatalf("%s: %v", name, verr)
		}
		made := maps.Clone(allWindows(e.d))
		maps.DeleteFunc(made, func(id string, _ WindowState) bool { _, old := before[id]; return old })
		if len(made) != 1 {
			t.Fatalf("%s: %d new panes", name, len(made))
		}
		for id := range made {
			if held, _ := e.d.manager.grants.effective(id); held != agentChildGrants {
				t.Errorf("%s: the resumed agent holds %s", name, held)
			}
		}
	}
}

// TestALinkedRepositoryCountsWhereItIs: a folder of a pane without admin holds
// a ".git" or a ".jj" that leads to a repository of another folder. No verb
// makes a worktree or starts an agent from it.
func TestALinkedRepositoryCountsWhereItIs(t *testing.T) {
	d, _, worker, repo := birthFixture(t)
	far, trap := testutil.GitRepo(t), filepath.Join(repo, "trap")
	jjTrap, jjStore := filepath.Join(repo, "jjtrap"), filepath.Join(repo, "jjstore")
	farJJ := filepath.Join(far, ".jj")
	for _, dir := range []string{trap, jjTrap, filepath.Join(farJJ, "repo", "store"), filepath.Join(farJJ, "working_copy"), filepath.Join(jjStore, ".jj", "repo", "store")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, jj := range []string{farJJ, filepath.Join(jjStore, ".jj")} {
		if err := os.WriteFile(filepath.Join(jj, "repo", "store", "git_target"), []byte(filepath.Join(far, ".git")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{filepath.Join(trap, ".git"): filepath.Join(far, ".git"), filepath.Join(jjTrap, ".jj"): farJJ} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	agentCaller(t, d, "a", worker)
	limits := agentChildGrants
	d.manager.grants.set(worker, &limits)
	for _, dir := range []string{trap, jjTrap, jjStore} {
		for verb, params := range map[string]map[string]any{
			"fan":          {"repo": dir, "name": "out", "count": 1, "agent": "sleep 600", "prompt": "x"},
			"start-agent":  {"session": "a", "agent": "sleep 600", "no_wait": true, "repo": dir},
			"new-worktree": {"repo": dir, "branch": "out", "command": []string{"sleep", "600"}},
			"delegate":     {"prompt": "x", "agent": "sleep 600", "cwd": dir, "isolation": "worktree"},
		} {
			before := len(allWindows(d))
			_, verr := callHandler(d, verb, params)
			if verr == nil || verr.Code != ErrVerbForbidden || !strings.Contains(verr.Message, "outside the folder") && verb != "new-worktree" || len(allWindows(d)) != before {
				t.Errorf("%s in %s: %v, %d new panes", verb, filepath.Base(dir), verr, len(allWindows(d))-before)
			}
		}
	}
	if out, verr := callHandler(d, "fan", map[string]any{"repo": repo, "name": "in", "count": 1, "agent": "sleep 600", "prompt": "x"}); verr != nil {
		t.Errorf("fan in the own repository: %v, %v", out, verr)
	}
}

// TestARepositoryReplacedDuringTheCallStartsNoPane: a pane without admin puts
// another repository in the place of its own after tuios looked and before git
// runs. No pane starts, and the worktree that git made is gone. A worktree of
// the other repository is refused also when the own one is back in its place.
func TestARepositoryReplacedDuringTheCallStartsNoPane(t *testing.T) {
	d, _, worker, repo := birthFixture(t)
	limits := agentChildGrants
	d.manager.grants.set(worker, &limits)
	far, git, kept := testutil.GitRepo(t), filepath.Join(repo, ".git"), filepath.Join(repo, "kept")
	cs := &connState{clientID: "swap", done: make(chan struct{}), peerPID: os.Getpid()}
	at, verr := d.boundRepo(cs, "fan", repo)
	if verr != nil {
		t.Fatal(verr)
	}
	if err := errors.Join(os.Rename(git, kept), os.Symlink(filepath.Join(far, ".git"), git)); err != nil {
		t.Fatal(err)
	}
	windows, sessions := len(allWindows(d)), len(d.manager.AllSessions())
	_, verr = d.createWorktreeSession(cs, at, "swap", "", "", "fan", []string{"sleep", "600"}, nil, nil, setupSpec{}, nil, nil)
	if verr == nil || verr.Code != ErrVerbForbidden || !strings.Contains(verr.Message, "was replaced") {
		t.Errorf("another repository in its place: %v", verr)
	}
	path, _ := worktreePathFor("", repo, "swap")
	if _, err := os.Lstat(path); err == nil || worktree.BranchExists(far, "swap") || len(allWindows(d)) != windows || len(d.manager.AllSessions()) != sessions {
		t.Errorf("a worktree, a branch, a pane or a session is left: %v", err)
	}

	if err := errors.Join(os.Remove(git), os.Rename(kept, git)); err != nil {
		t.Fatal(err)
	}
	for from, refused := range map[string]bool{repo: false, far: true} {
		made := filepath.Join(t.TempDir(), "made")
		if _, err := worktree.Add(from, made, "made", ""); err != nil {
			t.Fatal(err)
		}
		if verr := d.stillBound(cs, "fan", at, made); (verr != nil) != refused {
			t.Errorf("a worktree of the other repository %v: %v", refused, verr)
		}
	}
	if _, verr := callHandler(d, "fan", map[string]any{"repo": repo, "name": "in", "count": 2, "agent": "sleep 600", "prompt": "x"}); verr != nil {
		t.Errorf("a fan in the own repository: %v", verr)
	}
}

// TestTheHerdrSocketHoldsTheSameLimits: tab.create from a pane without admin
// gives a tab what new-window gives, and stops at the folder of the pane.
func TestTheHerdrSocketHoldsTheSameLimits(t *testing.T) {
	d, sp, worker, repo := birthFixture(t)
	limits := agentChildGrants
	d.manager.grants.set(worker, &limits)
	agentCaller(t, d, "a", worker)
	lead := PaneRef{Session: "a", Window: d.manager.GetSession("a").GetState().Windows[1].ID}
	d.manager.GetSession("a").setAgentParent(worker, &agentParent{ref: lead, link: AgentLink{Root: lead, Depth: 1}, chainDepth: 1})
	open := func(cwd string) map[string]any {
		return herdrDial(t, sp, "tab.create", map[string]any{"workspace_id": herdrWorkspaceID(d.manager.GetSession("a").ID), "cwd": cwd})
	}
	d.agentMaxDepth.Store(1)
	before := allWindows(d)
	if got := open(repo); got["error"] != nil {
		t.Errorf("a tab at max_depth: %v", got)
	}
	for id, w := range allWindows(d) {
		if _, old := before[id]; !old && (w.ChainDepth != 2 || !limits.Covers(*savedGrants(w.Grants))) {
			t.Errorf("the tab holds %v at depth %d", w.Grants, w.ChainDepth)
		}
	}
	d.agentMaxDepth.Store(0)
	if got := open("/"); !strings.Contains(jsonParams(got), "outside the folder") {
		t.Errorf("a tab outside the folder: %v", got)
	}
	if got := open(repo); got["error"] != nil {
		t.Errorf("a tab in the folder: %v", got)
	}
}

// TestAPlaceForWorktreesFromTheFileWaits: a pane writes [worktree] path into
// config.toml. A fan makes its worktree where it did before.
func TestAPlaceForWorktreesFromTheFileWaits(t *testing.T) {
	d, _, worker, repo := birthFixture(t)
	limits := agentChildGrants
	d.manager.grants.set(worker, &limits)
	far := t.TempDir()
	reloadFile(t, d, "[worktree]\npath = \""+filepath.Join(far, "{{ branch | slug }}")+"\"\n")
	if _, verr := callHandler(d, "fan", map[string]any{"repo": repo, "name": "in", "count": 1, "agent": "sleep 600", "prompt": "x"}); verr != nil {
		t.Fatal(verr)
	}
	if made, _ := os.ReadDir(far); len(made) != 0 || !d.configWaiting() {
		t.Errorf("the fan made %d worktrees in the new place, and the change waits: %v", len(made), d.configWaiting())
	}
}

// TestASlowBirthHoldsUpNoPerson: a pane takes long to start. A caller outside
// every pane is served, and later callers do not wait for that pane again. A
// caller in a pane that tuios does not know yet gets no answer.
func TestASlowBirthHoldsUpNoPerson(t *testing.T) {
	d, sp, _, _ := birthFixture(t)
	d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
	d.births.begin("slow", "")
	defer d.births.end("slow")
	result(t, callP(dialVerb(t, sp), t, "list-sessions", nil))
	start := time.Now()
	for range 5 {
		result(t, callP(dialVerb(t, sp), t, "list-sessions", nil))
	}
	if took := time.Since(start); took > birthWait/2 {
		t.Errorf("five more calls took %s", took)
	}
	if _, err := os.Stat("/proc/self/environ"); err != nil {
		t.Skip("no procfs: the caller is read from the process table")
	}
	t.Setenv(envvars.Socket, sp)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, "" })
	bin := fakeAgentBin(t)
	call := func(path string) error {
		cmd := exec.Command(filepath.Join(bin, "claude"))
		cmd.Env = append(os.Environ(), "TUIOS_TEST_CALL_SOCKET="+path, `TUIOS_TEST_CALL_LINES={"id":"1","verb":"list-sessions","method":"session.snapshot"}`)
		return cmd.Run()
	}
	for _, path := range []string{sp, HerdrSocketPath(sp)} {
		if call(path) == nil {
			t.Errorf("%s: a pane that is not known got an answer", filepath.Base(path))
		}
	}
	d.births.end("slow")
	d.births.begin("half", "")
	d.setApprovalPeer(func(*connState) (bool, string) { return true, "half" })
	if call(sp) == nil {
		t.Error("a pane that is not in its session yet got an answer")
	}
	d.births.end("half")
	d.setApprovalPeer(func(*connState) (bool, string) { return true, "" })
	if err := call(sp); err != nil {
		t.Errorf("no pane starts, and a caller gets no answer: %v", err)
	}
}

// TestLessForAPaneIsLessForItsChildren: a pane loses grants. The panes that it
// started, and the ones that they started, hold no more than it does. What the
// person gave a pane stays.
func TestLessForAPaneIsLessForItsChildren(t *testing.T) {
	d, _, worker, _ := birthFixture(t)
	open := func(from string) string {
		t.Helper()
		d.setApprovalPeer(func(*connState) (bool, string) { return true, from })
		out, verr := callHandler(d, "new-window", map[string]any{"session": "a", "command": []string{"sleep", "600"}})
		if verr != nil {
			t.Fatal(verr)
		}
		return out.(map[string]any)["window_id"].(string)
	}
	set := func(window string, grants ...string) {
		t.Helper()
		d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
		if _, verr := callHandler(d, "set-pane-grants", map[string]any{"session": "a", "window": window, "grants": grants}); verr != nil {
			t.Fatal(verr)
		}
	}
	child := open(worker)
	grandchild, given := open(child), open(child)
	below := open(given)
	set(given, "read", "write")
	set(worker, "read")
	windows := allWindows(d)
	for name, c := range map[string]struct {
		id   string
		want Grants
	}{"child": {child, GrantRead}, "grandchild": {grandchild, GrantRead}, "set by the person": {given, GrantRead | GrantWrite}, "below that": {below, GrantRead | GrantWrite}} {
		held, _ := d.manager.grants.effective(c.id)
		if held != c.want || !slices.Equal(windows[c.id].Grants, c.want.Names()) {
			t.Errorf("%s holds %s and saves %v, want %s", name, held, windows[c.id].Grants, c.want)
		}
	}

	d.manager.grants.set(worker, nil)
	late := open(worker)
	reloadFile(t, d, "[agents.permissions]\nmode = \"strict\"\ngrants = [\"read\"]\n")
	if held, _ := d.manager.grants.effective(late); held != GrantRead {
		t.Errorf("after a change of the file to read, a child holds %s", held)
	}
}

// TestAChildBornInTheMomentOfTheChangeHoldsNoMore: grants are taken from a pane
// while it starts others. Whatever comes first, no child holds more after both.
func TestAChildBornInTheMomentOfTheChangeHoldsNoMore(t *testing.T) {
	d, _, worker, _ := birthFixture(t)
	t.Cleanup(func() { windowSpawnedHook = nil })
	take := func() {
		cs := &connState{clientID: "person", done: make(chan struct{})}
		if _, verr := verbRegistry()["set-pane-grants"].handler(d, cs, []byte(jsonParams(map[string]any{"session": "a", "window": worker, "grants": []string{"none"}}))); verr != nil {
			t.Error(verr)
		}
	}
	d.setApprovalPeer(func(cs *connState) (bool, string) { return cs.clientID != "person", worker })
	open := func() (string, *verbError) {
		out, verr := callHandler(d, "new-window", map[string]any{"session": "a", "command": []string{"sleep", "600"}})
		if verr != nil {
			return "", verr
		}
		return out.(map[string]any)["window_id"].(string), nil
	}
	none := func(when, id string) {
		t.Helper()
		if held, _ := d.manager.grants.effective(id); held != 0 || !slices.Equal(allWindows(d)[id].Grants, grantNamesPtr(new(Grants))) {
			t.Errorf("%s: the child holds %s and saves %v", when, held, allWindows(d)[id].Grants)
		}
	}
	windowSpawnedHook = func(*PTY) { windowSpawnedHook = nil; take() }
	id, verr := open()
	if verr != nil {
		t.Fatal(verr)
	}
	none("between the birth and the record", id)
	for range 10 {
		d.manager.grants.set(worker, nil)
		taken := make(chan struct{})
		go func() { defer close(taken); take() }()
		id, verr := open()
		<-taken
		if verr == nil {
			none("in a race", id)
		}
	}
}
