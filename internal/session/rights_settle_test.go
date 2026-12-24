package session

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

var rightsChanges = regexp.MustCompile(`(policy|linkPolicies|linkTableNames)\.Store\(|\bgrants\.(set|add|remove)\(|\btable\.(set|add|remove)\(|\.(StartedBy|OpenedBy|LinkLead|Grants|GrantsBy|Under|From)\b[^=\n:!]* = |paneCreators\.(Store|Delete)`)

var changesNoRights = map[string]string{
	"Session.renameStartedBy":     "the pane stays, its session has a new name",
	"carryDaemonOwned":            "it puts back what the daemon had",
	"Session.saveStandings":       "it is the end of the settle",
	"Daemon.settleLocked":         "it is the settle",
	"Session.saveGrants":          "setGrantsLocked calls it, and settles",
	"Session.setAgentParent":      "only tests use it",
	"Daemon.bearPane":             "it works out the rights itself, and startWindow settles",
	"Session.createPTY":           "bearPane and bearAgain work out what it adds, and both settle",
	"Session.AddDaemonWindowWith": "startWindow settles after it",
	"paneOpener.mark":             "startWindow settles after it",
	"Session.adoptPTY":            "loadStores settles after each pane is adopted",
	"Daemon.restoreWindowRecords": "loadStores settles after it",
	"Daemon.setLimits":            "proposeLimits calls it, and keepLimits goes on with proposeLimits",
	"paneGrantTable.setPolicy":    "NewDaemon calls it, and no pane runs yet",
	"SessionState.dropAccess":     "it changes what is read from the disk, and settleRestored follows",
	"paneLimits.saved":            "it writes the limits, not a pane",
	"Daemon.viewToken":            "it is the token of a device, not a pane",
	"Daemon.verbPrompt":           "From is the sender of a prompt",
	"Daemon.sendAgentMessage":     "From is the sender of a message",
	"Daemon.prepareHandoff":       "From is the version before the upgrade",
}

func sourceOf(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	head := regexp.MustCompile(`(?m)^func (?:\(\w+ \*?(\w+)\) )?(\w+)`)
	out := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for part := range strings.SplitSeq(string(data), "\n}\n") {
			m := head.FindStringSubmatchIndex(part)
			if m == nil {
				continue
			}
			name := part[m[4]:m[5]]
			if m[2] >= 0 {
				name = part[m[2]:m[3]] + "." + name
			}
			out[name] += part[m[0]:]
		}
	}
	return out
}

// TestEveryChangeOfRightsSettles walks the code. A function that changes a
// policy, the grants of a pane or its parents settles after that, or
// changesNoRights says why not.
func TestEveryChangeOfRightsSettles(t *testing.T) {
	code, found := sourceOf(t), 0
	for name, src := range code {
		at := rightsChanges.FindAllStringIndex(src, -1)
		if at == nil {
			continue
		}
		found++
		last := at[len(at)-1]
		if changesNoRights[name] == "" && !strings.Contains(src[last[1]:], "d.settle") {
			t.Errorf("%s changes rights with %q, and no settle follows", name, src[last[0]:last[1]])
		}
	}
	for name := range changesNoRights {
		if !rightsChanges.MatchString(code[name]) {
			t.Errorf("%s changes no rights any more", name)
		}
	}
	if found < 15 {
		t.Errorf("the walk finds only %d functions that change rights", found)
	}
}

func setGrantsAsPerson(t *testing.T, d *Daemon, window string, grants ...string) {
	t.Helper()
	was := d.approvalPeer.Load()
	person(d)
	if _, verr := callHandler(d, "set-pane-grants", map[string]any{"session": d.sessionOfWindow(window), "window": window, "grants": grants}); verr != nil {
		t.Fatal(verr)
	}
	d.approvalPeer.Store(was)
}

func closePane(t *testing.T, d *Daemon, window string) {
	t.Helper()
	was := d.approvalPeer.Load()
	person(d)
	if _, verr := callHandler(d, "close-window", map[string]any{"session": d.sessionOfWindow(window), "window": window}); verr != nil {
		t.Fatal(verr)
	}
	d.approvalPeer.Store(was)
	eventually(t, "tuios settles the closed pane", 10*time.Second*testDeadlineScale, func() bool {
		d.birthMu.Lock()
		defer d.birthMu.Unlock()
		n := d.standings[window]
		return n == nil || !n.closed.IsZero()
	})
}

func opens(t *testing.T, d *Daemon, by, in string) string {
	t.Helper()
	d.setApprovalPeer(as(by, "person"))
	if d.manager.GetSession(in) == nil {
		if _, err := d.manager.CreateSession(in, &SessionConfig{}, 80, 24); err != nil {
			t.Fatal(err)
		}
	}
	out, verr := callHandler(d, "new-window", map[string]any{"session": in, "command": []string{"sleep", "600"}})
	if verr != nil {
		t.Fatal(verr)
	}
	return out.(map[string]any)["window_id"].(string)
}

func forgetStandings(d *Daemon) {
	d.birthMu.Lock()
	defer d.birthMu.Unlock()
	d.standings = nil
}

func restored(t *testing.T, d *Daemon, session string, between func()) {
	t.Helper()
	saved := d.manager.GetSession(session).ResurrectionState()
	if err := d.manager.DeleteSession(session); err != nil {
		t.Fatal(err)
	}
	forgetStandings(d)
	between()
	if _, err := d.restoreSession(saved); err != nil {
		t.Fatal(err)
	}
}

func wantHeld(t *testing.T, d *Daemon, when, id string, want Grants) {
	t.Helper()
	held, _ := d.manager.grants.effective(id)
	w, ok := d.windowOf(id)
	saved := savedGrants(w.Grants)
	if !ok || held != want || saved != nil && *saved != want {
		t.Errorf("%s: the pane holds %s and saves %v, want %s", when, held, w.Grants, want)
	}
}

// TestAClosedPaneStillHoldsItsChildrenDown: the pane in the middle closes. The
// person takes grants from the pane above it, now and after a restart. The
// child below loses them too.
func TestAClosedPaneStillHoldsItsChildrenDown(t *testing.T) {
	d, top, _, _, _ := rightsFixture(t)
	d.manager.grants.set(top, nil)
	middle := opens(t, d, top, "a")
	child := opens(t, d, middle, "kids")
	setGrantsAsPerson(t, d, middle, "read", "write", "mail")
	wantHeld(t, d, "the opener lost grants", child, GrantRead|GrantWrite|GrantMail)
	d.settle()
	closePane(t, d, middle)
	wantHeld(t, d, "the opener closed", child, GrantRead|GrantWrite|GrantMail)
	setGrantsAsPerson(t, d, top, "read", "write")
	wantHeld(t, d, "the pane above lost grants", child, GrantRead|GrantWrite)
	restored(t, d, "kids", func() {})
	setGrantsAsPerson(t, d, top, "read")
	wantHeld(t, d, "the pane above lost grants after a restart", child, GrantRead)
	setGrantsAsPerson(t, d, top, "admin")
	wantHeld(t, d, "the pane above got grants back", child, GrantRead)
	setGrantsAsPerson(t, d, child, "read", "write")
	setGrantsAsPerson(t, d, top, "read")
	wantHeld(t, d, "the person set the child to less than the pane above holds", child, GrantRead)
	setGrantsAsPerson(t, d, child, "read", "write")
	setGrantsAsPerson(t, d, top, "none")
	wantHeld(t, d, "the person gave the child more than the pane above holds", child, GrantRead|GrantWrite)
}

// TestAPaneThatDoesNotComeBackCountsAsClosed: a rail pane opened a
// pane, and a restart brings back only that one. It still follows the pane
// above the rail pane.
func TestAPaneThatDoesNotComeBackCountsAsClosed(t *testing.T) {
	d, top, _, repo, fanned := rightsFixture(t)
	d.manager.grants.set(top, nil)
	opens(t, d, top, "kids")
	params := birthVerbs(repo, top, "rail", fanned)["rail-pane"].params
	params["session"] = "kids"
	d.setApprovalPeer(as(top, "person"))
	var verr *verbError
	made := bornIn(d, func() {
		_, verr = callHandler(d, "rail-pane", params)
	})
	if verr != nil || len(made) != 1 {
		t.Fatalf("%d rail panes: %v", len(made), verr)
	}
	for rail := range made {
		setGrantsAsPerson(t, d, rail, "read", "write", "mail")
		child := opens(t, d, rail, "kids")
		restored(t, d, "kids", func() {})
		if _, ok := d.windowOf(rail); ok {
			t.Fatal("the rail pane came back, so this proves less")
		}
		wantHeld(t, d, "after the restart", child, GrantRead|GrantWrite|GrantMail)
		setGrantsAsPerson(t, d, top, "read")
		wantHeld(t, d, "the pane above the rail pane lost grants", child, GrantRead)
	}
}

// TestALimitForAgentsReachesTheOnesThatRun: the person goes back from mode
// open. An agent that an agent started on the default holds what a new one
// gets. A shell stays on the default.
func TestALimitForAgentsReachesTheOnesThatRun(t *testing.T) {
	d, worker, _, _, _ := rightsFixture(t)
	mode := func(name string) {
		l := d.limitsInForce()
		l.paneRules = rulesOf(config.PermissionsConfig{Mode: name}.Resolve())
		d.proposeLimits(l, true)
	}
	mode("open")
	d.manager.grants.set(worker, nil)
	agentCaller(t, d, "a", worker)
	d.setApprovalPeer(as(worker, "person"))
	out, verr := callHandler(d, "start-agent", map[string]any{"session": "a", "agent": "sleep 600", "no_wait": true})
	if verr != nil {
		t.Fatal(verr)
	}
	id, shell := out.(map[string]any)["window_id"].(string), opens(t, d, worker, "a")
	wantHeld(t, d, "in mode open", id, GrantAdmin)
	mode("")
	wantHeld(t, d, "the agent after mode open", id, agentChildGrants)
	wantHeld(t, d, "the shell after mode open", shell, GrantAdmin)
}

// TestAWiderDefaultLiftsNoChildAboveItsOpener: the person gave a pane more or
// less than the default, and then makes the default wider. What each verb
// opened from that pane stays below it, also when the pane closed and the
// person had put the child back on the default.
func TestAWiderDefaultLiftsNoChildAboveItsOpener(t *testing.T) {
	d, worker, _, repo, fanned := rightsFixture(t)
	d.conversations.add(Conversation{Harness: "claude-code", ID: "conv-wide", Cwd: repo, EndedAt: 1})
	strict := func(g Grants) paneLimits {
		return paneLimits{paneRules{strict: true, pane: g, child: g, unplaced: g}, 0, ""}
	}
	narrow, wide := strict(GrantRead), strict(GrantAdmin|GrantRespond)
	d.proposeLimits(narrow, true)
	d.settle()
	setGrantsAsPerson(t, d, worker, "admin")
	d.setApprovalPeer(func(cs *connState) (bool, string) { return !cs.viaLink, worker })
	made := map[string]string{}
	for verb, b := range birthVerbs(repo, worker, "wide", fanned) {
		var verr *verbError
		for id := range bornIn(d, func() { _, verr = callHandler(d, verb, b.params) }) {
			made[id] = verb
		}
		if verr != nil {
			t.Errorf("%s: %v", verb, verr)
		}
	}
	d.proposeLimits(wide, true)
	for id, verb := range made {
		if held, _ := d.manager.grants.effective(id); !GrantAdmin.Covers(held) {
			t.Errorf("%s: the child holds %s, and its opener admin", verb, held)
		}
	}
	d.proposeLimits(narrow, true)
	plain := opens(t, d, fannedWindow(d, fanned), "plain")
	other := opens(t, d, plain, "plain")
	wantHeld(t, d, "on the default", other, GrantRead)
	person(d)
	if _, verr := callHandler(d, "set-pane-grants", map[string]any{"session": "plain", "window": other, "reset": true}); verr != nil {
		t.Fatal(verr)
	}
	if _, own := d.manager.grants.base(other); own {
		t.Error("the pane is not on the default, so this proves less")
	}
	closePane(t, d, plain)
	forgetStandings(d)
	d.proposeLimits(wide, true)
	wantHeld(t, d, "the default got wider after the opener closed", other, GrantRead)
	wantHeld(t, d, "a pane of the person on the default", fannedWindow(d, fanned), GrantAdmin|GrantRespond)
}

func fannedWindow(d *Daemon, session string) string {
	return d.manager.GetSession(session).GetState().Windows[0].ID
}

// TestANarrowerLinkCutsWhatCameOverIt: the person takes rights from a machine.
// What each verb started over that link loses them at once, for an agent there
// and for the person there. More for the machine gives nothing back.
func TestANarrowerLinkCutsWhatCameOverIt(t *testing.T) {
	d, worker, _, repo, fanned := rightsFixture(t)
	worked := map[string]bool{"delegate": true}
	allow := func(words ...string) {
		d.SetLinkPolicies(map[string]config.HostConfig{"hub": {Allow: words, Pair: "one"}})
	}
	all := []string{config.LinkAllowList, config.LinkAllowOpen, config.LinkAllowWrite, config.LinkAllowMail, config.LinkAllowFiles}
	for who, cs := range map[string]*connState{
		"agent":  {clientID: "far", viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: true},
		"shell":  {clientID: "far", viaLink: true, linkPeer: "hub", linkPane: "shell"},
		"person": {clientID: "far", viaLink: true, linkPeer: "hub", linkHuman: true, linkPinned: true, linkPair: "one"},
	} {
		cs.done = make(chan struct{})
		d.conversations.add(Conversation{Harness: "claude-code", ID: "conv-link-" + who, Cwd: repo, EndedAt: 1})
		for verb, b := range birthVerbs(repo, worker, "link-"+who, fanned) {
			allow(all...)
			cut := false
			var verr *verbError
			made := bornIn(d, func() { _, verr = verbRegistry()[verb].handler(d, cs, []byte(jsonParams(b.params))) })
			if len(made) == 0 {
				t.Logf("%s by the %s makes no pane: %v", verb, who, verr)
				continue
			}
			worked[verb] = true
			want := map[string]Grants{}
			for id := range made {
				held, _ := d.manager.grants.effective(id)
				want[id] = bothGrant(held, GrantRead|GrantFan)
				cut = cut || !want[id].Covers(held)
			}
			allow(config.LinkAllowList, config.LinkAllowOpen)
			for id := range made {
				wantHeld(t, d, verb+" by the "+who+", less for the link", id, want[id])
			}
			allow(all...)
			for id := range made {
				wantHeld(t, d, verb+" by the "+who+", more for the link", id, want[id])
			}
			if !cut && verb != "verify-fan" && verb != "judge-fan" {
				t.Errorf("%s by the %s: nothing was cut, so this proves less", verb, who)
			}
			if verb == "rail-pane" {
				_, _ = callHandler(d, verb, map[string]any{"session": "a", "off": true})
			}
		}
	}
	for verb := range birthVerbs(repo, worker, "", fanned) {
		if !worked[verb] {
			t.Errorf("%s made no pane over a link, so this proves less", verb)
		}
	}
}

func startsOver(t *testing.T, d *Daemon, cs *connState, session string) string {
	t.Helper()
	cs.done = make(chan struct{})
	out, verr := verbRegistry()["start-agent"].handler(d, cs, []byte(jsonParams(map[string]any{"session": session, "agent": "sleep 600", "no_wait": true})))
	if verr != nil {
		t.Fatal(verr)
	}
	return out.(map[string]any)["window_id"].(string)
}

// TestALinkCountsAfterARestart: the link got less while the session did not
// run, or while the pane started, or its machine was paired again. A pane that
// the person gave more is cut once, and the person can give it again.
func TestALinkCountsAfterARestart(t *testing.T) {
	d, _, _, _, _ := rightsFixture(t)
	policy := func(pair string, words ...string) {
		d.SetLinkPolicies(map[string]config.HostConfig{"hub": {Allow: words, Pair: pair}})
	}
	list, open, write := config.LinkAllowList, config.LinkAllowOpen, config.LinkAllowWrite
	agent := func() *connState {
		return &connState{clientID: "far", viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: true, linkPinned: true, linkPair: "one"}
	}
	policy("one", list, open, write)
	id := startsOver(t, d, agent(), "far")
	wantHeld(t, d, "at its birth", id, agentChildGrants)
	child := opens(t, d, id, "far")
	restored(t, d, "far", func() { policy("one", list, open) })
	wantHeld(t, d, "the link got less while the session did not run", id, GrantRead|GrantFan)
	wantHeld(t, d, "its child", child, GrantRead|GrantFan)

	setGrantsAsPerson(t, d, id, "read", "write", "fan")
	policy("one", list, open)
	wantHeld(t, d, "the person gave more, and the link is the same", id, GrantRead|GrantWrite|GrantFan)
	restored(t, d, "far", func() { policy("one", list) })
	wantHeld(t, d, "the person gave more before the link got less", id, GrantRead)
	setGrantsAsPerson(t, d, id, "read", "write")
	wantHeld(t, d, "the person gave it again", id, GrantRead|GrantWrite)
	closePane(t, d, id)

	policy("one", list, open, write)
	id = startsOver(t, d, agent(), "far")
	policy("two", list, open, write)
	wantHeld(t, d, "the machine was paired again", id, 0)

	policy("one", list, open, write)
	t.Cleanup(func() { windowSpawnedHook = nil })
	windowSpawnedHook = func(*PTY) { windowSpawnedHook = nil; policy("one", list, open) }
	wantHeld(t, d, "the link got less during the birth", startsOver(t, d, agent(), "far"), GrantRead|GrantFan)
}

// TestACardFollowsItsWriter: a card holds who wrote it. The writer, the pane
// above it or its link gets less, before and after the writer closed and after
// a restart. The agent of the card starts with what is left.
func TestACardFollowsItsWriter(t *testing.T) {
	d, top, _, _, _ := rightsFixture(t)
	d.manager.grants.set(top, nil)
	writer := opens(t, d, top, "writers")
	card := func(title string) *TaskState {
		t.Helper()
		for _, tk := range d.manager.GetSession("a").GetState().Tasks {
			if tk.Title == title {
				return &tk
			}
		}
		t.Fatalf("no card %q", title)
		return nil
	}
	holds := func(when, title string, want Grants) {
		t.Helper()
		tk := card(title)
		if tk.From == nil || tk.From.most() != want {
			t.Errorf("%s: the card holds %+v, want %s", when, tk.From, want)
			return
		}
		key := cardStanding(d.manager.GetSession("a"), tk.ID)
		if got := savedGrants(d.autoRights(tk.From, key)); got == nil && want != GrantAdmin || got != nil && !want.Covers(*got) {
			t.Errorf("%s: the card gives an agent on another machine %v, want %s", when, got, want)
		}
		cs := autoConn(nil, nil)
		cs.taskFrom, cs.taskCard = &TaskFrom{Window: tk.From.Window, Agent: true, Depth: 1, Grants: []string{"admin"}}, key
		held, _ := d.manager.grants.effective(startsOver(t, d, cs, "made"))
		if held != bothGrant(agentChildGrants, want) {
			t.Errorf("%s: the agent of the card holds %s, want %s", when, held, bothGrant(agentChildGrants, want))
		}
	}
	d.setApprovalPeer(as(writer, "person"))
	if _, verr := callHandler(d, "add-task", map[string]any{"session": "a", "title": "near"}); verr != nil {
		t.Fatal(verr)
	}
	far := &connState{clientID: "far", done: make(chan struct{}), viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: true}
	allow := func(words ...string) { d.SetLinkPolicies(map[string]config.HostConfig{"hub": {Allow: words}}) }
	allow(config.LinkAllowList, config.LinkAllowOpen, config.LinkAllowWrite)
	if _, verr := verbRegistry()["add-task"].handler(d, far, []byte(jsonParams(map[string]any{"session": "a", "title": "far"}))); verr != nil {
		t.Fatal(verr)
	}
	holds("at first", "near", GrantAdmin)
	holds("at first", "far", agentChildGrants)
	allow(config.LinkAllowList, config.LinkAllowOpen)
	holds("the link got less", "far", GrantRead|GrantFan)
	setGrantsAsPerson(t, d, writer, "read", "write", "fan")
	holds("the writer got less", "near", GrantRead|GrantWrite|GrantFan)
	closePane(t, d, writer)
	holds("the writer closed", "near", GrantRead|GrantWrite|GrantFan)
	setGrantsAsPerson(t, d, top, "read", "write")
	holds("the pane above the closed writer got less", "near", GrantRead|GrantWrite)

	saved := d.manager.GetSession("a").ResurrectionState()
	forgetStandings(d)
	allow(config.LinkAllowList)
	if len(saved.Tasks) != 2 {
		t.Fatalf("%d cards are saved", len(saved.Tasks))
	}
	holds("the link got less after a restart", "far", GrantRead)
	setGrantsAsPerson(t, d, top, "read")
	holds("the pane above got less after a restart", "near", GrantRead)
	allow(config.LinkAllowList, config.LinkAllowOpen, config.LinkAllowWrite)
	setGrantsAsPerson(t, d, top, "admin")
	holds("the link got more", "far", GrantRead)
	holds("the pane above got more", "near", GrantRead)
}
