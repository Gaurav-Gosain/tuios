package session

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

var (
	rightsChanges = regexp.MustCompile(`(policy|linkPolicies|linkTableNames)\.Store\($|\bgrants\.(set|add|remove)\($|\btable\.(set|add|remove)\($|paneCreators\.(Store|Delete)\($`)
	rightsFields  = regexp.MustCompile(`\.(StartedBy|OpenedBy|LinkLead|Grants|GrantsBy|Under|From)$`)
)

var changesNoRights = map[string]string{
	"Session.renameStartedBy":     "the pane stays, its session has a new name",
	"carryDaemonOwned":            "it puts back what the daemon had",
	"Session.saveStandings":       "it is the end of the settle",
	"Daemon.settleOnce":           "it is the settle",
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
	"SessionState.keepOldGrants":  "it changes what is read from the disk or the old daemon, and both settle after it",
	"SessionState.dropAccess":     "it changes what is read from the disk, and settleRestored follows",
	"paneLimits.saved":            "it writes the limits, not a pane",
	"Daemon.viewToken":            "it is the token of a device, not a pane",
	"Daemon.verbPrompt":           "From is the sender of a prompt",
	"Daemon.sendAgentMessage":     "From is the sender of a message",
	"Daemon.prepareHandoff":       "From is the version before the upgrade",
	"Daemon.typeFirstPrompt":      "From is the sender of a prompt in the crew map",
	"Daemon.crewSnapshot":         "From is the sender of a message in the crew map",
	"agentBus.crewMail":           "From is the sender of a message in the crew map",
	"crewTasks":                   "From is the sender of a card in the crew map",
}

func sourceOf(t *testing.T) map[string]*ast.FuncDecl {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*ast.FuncDecl{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			name := fn.Name.Name
			if fn.Recv != nil {
				recv := fn.Recv.List[0].Type
				if star, ok := recv.(*ast.StarExpr); ok {
					recv = star.X
				}
				if id, ok := recv.(*ast.Ident); ok {
					name = id.Name + "." + name
				}
			}
			out[name] = fn
		}
	}
	return out
}

type rightsPath struct{ open, ends bool }

type rightsWalk struct {
	changes, settles func(ast.Node) bool
	deferred         bool
	late             []ast.Node
}

func (w *rightsWalk) node(n ast.Node, open bool) bool {
	if n == nil || reflect.ValueOf(n).IsNil() {
		return open
	}
	last := map[bool]token.Pos{}
	ast.Inspect(n, func(x ast.Node) bool {
		if x != nil {
			if w.settles(x) {
				last[true] = max(last[true], x.End())
			} else if w.changes(x) {
				last[false] = max(last[false], x.End())
			}
		}
		return true
	})
	switch {
	case last[true] > last[false]:
		return false
	case last[false] > 0:
		return true
	}
	return open
}

func (w *rightsWalk) list(stmts []ast.Stmt, open bool) rightsPath {
	for _, s := range stmts {
		p := w.stmt(s, open)
		if p.ends {
			return p
		}
		open = p.open
	}
	return rightsPath{open: open}
}

func (w *rightsWalk) leave(n ast.Node, open bool) rightsPath {
	if open && !w.deferred {
		w.late = append(w.late, n)
	}
	return rightsPath{ends: true}
}

func joinPaths(ps ...rightsPath) rightsPath {
	out := rightsPath{ends: true}
	for _, p := range ps {
		if !p.ends {
			out.ends, out.open = false, out.open || p.open
		}
	}
	return out
}

func (w *rightsWalk) clauses(body *ast.BlockStmt, open bool) rightsPath {
	ps, all := []rightsPath{}, false
	for _, c := range body.List {
		switch c := c.(type) {
		case *ast.CaseClause:
			all = all || c.List == nil
			ps = append(ps, w.list(c.Body, open))
		case *ast.CommClause:
			all = true
			ps = append(ps, w.list(c.Body, w.node(c.Comm, open)))
		}
	}
	if !all {
		ps = append(ps, rightsPath{open: open})
	}
	return joinPaths(ps...)
}

func (w *rightsWalk) stmt(s ast.Stmt, open bool) rightsPath {
	switch s := s.(type) {
	case *ast.ReturnStmt:
		return w.leave(s, w.node(s, open))
	case *ast.BranchStmt:
		return rightsPath{open: open}
	case *ast.BlockStmt:
		return w.list(s.List, open)
	case *ast.LabeledStmt:
		return w.stmt(s.Stmt, open)
	case *ast.DeferStmt:
		w.deferred = w.deferred || !w.node(s.Call, true)
		return rightsPath{open: open}
	case *ast.IfStmt:
		if s.Init != nil {
			open = w.stmt(s.Init, open).open
		}
		after := w.node(s.Cond, open)
		body, other := after, after
		if refused(s.Cond) {
			body = open
		} else if after && !open {
			other = open
		}
		no := rightsPath{open: other}
		if s.Else != nil {
			no = w.stmt(s.Else, other)
		}
		return joinPaths(w.list(s.Body.List, body), no)
	case *ast.ForStmt:
		if s.Init != nil {
			open = w.stmt(s.Init, open).open
		}
		open = w.node(s.Cond, open)
		p := w.list(s.Body.List, open)
		if s.Cond == nil {
			return p
		}
		return joinPaths(p, rightsPath{open: open})
	case *ast.RangeStmt:
		open = w.node(s.X, open)
		return joinPaths(w.list(s.Body.List, open), rightsPath{open: open})
	case *ast.SwitchStmt:
		if s.Init != nil {
			open = w.stmt(s.Init, open).open
		}
		return w.clauses(s.Body, w.node(s.Tag, open))
	case *ast.TypeSwitchStmt:
		return w.clauses(s.Body, open)
	case *ast.SelectStmt:
		return w.clauses(s.Body, open)
	}
	return rightsPath{open: w.node(s, open)}
}

func refused(cond ast.Expr) bool {
	switch c := cond.(type) {
	case *ast.UnaryExpr:
		return c.Op == token.NOT
	case *ast.BinaryExpr:
		return c.Op == token.LOR && refused(c.X) && refused(c.Y) || c.Op == token.LOR && refused(c.Y)
	}
	return false
}

func unsettled(fn *ast.FuncDecl) (changes bool, late []ast.Node) {
	w := &rightsWalk{
		changes: func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				return rightsChanges.MatchString(types.ExprString(n.Fun) + "(")
			case *ast.AssignStmt:
				return n.Tok == token.ASSIGN && slices.ContainsFunc(n.Lhs, func(e ast.Expr) bool { return rightsFields.MatchString(types.ExprString(e)) })
			}
			return false
		},
		settles: func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			return ok && strings.HasPrefix(types.ExprString(c.Fun), "d.settle")
		},
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		changes = changes || n != nil && w.changes(n)
		return true
	})
	if p := w.list(fn.Body.List, false); !p.ends {
		w.leave(fn.Body, p.open)
	}
	return changes, w.late
}

// TestEveryChangeOfRightsSettles walks the code. After a function changes a
// policy, the grants of a pane or its parents, every path out of it settles, or
// changesNoRights says why not.
func TestEveryChangeOfRightsSettles(t *testing.T) {
	code, found := sourceOf(t), 0
	for name, fn := range code {
		changes, late := unsettled(fn)
		if changes {
			found++
		}
		if why := changesNoRights[name]; why == "" && len(late) > 0 {
			t.Errorf("%s changes rights, and %d paths out of it do not settle", name, len(late))
		} else if why != "" && !changes {
			t.Errorf("%s changes no rights any more", name)
		}
	}
	for name := range changesNoRights {
		if code[name] == nil {
			t.Errorf("there is no %s any more", name)
		}
	}
	if found < 15 {
		t.Errorf("the walk finds only %d functions that change rights", found)
	}
}

// TestTheWalkSeesEveryPath: the walk of TestEveryChangeOfRightsSettles finds a
// path that does not settle, and passes a function that settles on all.
func TestTheWalkSeesEveryPath(t *testing.T) {
	for body, bad := range map[string]bool{
		"d.linkPolicies.Store(p); d.settleLocked()":                                                         false,
		"d.linkPolicies.Store(p); if a { d.settleLocked() }":                                                true,
		"d.linkPolicies.Store(p); if a { d.settleLocked() } else { d.settle() }":                            false,
		"d.linkPolicies.Store(p); if a { return }; d.settleLocked()":                                        true,
		"if a { d.linkPolicies.Store(p) }; d.settleLocked()":                                                false,
		"defer d.settle(); d.linkPolicies.Store(p); if a { return }":                                        false,
		"d.settleLocked(); d.linkPolicies.Store(p)":                                                         true,
		"if !d.manager.grants.set(w, g) { return }; d.settleLocked()":                                       false,
		"if d.manager.grants.set(w, g) { return }; d.settleLocked()":                                        true,
		"switch a { case 1: w.Grants = g; return; default: d.settle() }":                                    true,
		"for _, w := range ws { w.OpenedBy = by }; d.settle()":                                              false,
		"for _, w := range ws { w.OpenedBy = by; d.settle() }":                                              false,
		"w.StartedBy, w.LinkLead = nil, l; select { case <-c: d.settle(); case <-e: }":                      true,
		"_ = s.mutateState(func(st *S) error { st.Windows[i].Under = u; return nil }); d.settle()":          false,
		"_ = s.mutateState(func(st *S) error { st.Windows[i].Under = u; return nil }); if a { d.settle() }": true,
	} {
		parsed, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\nfunc f() {\n"+body+"\n}\n", 0)
		if err != nil {
			t.Fatal(err)
		}
		if changes, late := unsettled(parsed.Decls[0].(*ast.FuncDecl)); !changes || (len(late) > 0) != bad {
			t.Errorf("%s: %d paths do not settle, and one must: %v", body, len(late), bad)
		}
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

func processEnds(t *testing.T, d *Daemon, window string) {
	t.Helper()
	eventually(t, "the process of the pane ends", 10*time.Second*testDeadlineScale, func() bool {
		_, runs := d.manager.grants.lookup(window)
		return !runs
	})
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
	d.settle()
	d.closedFile.wait()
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
	setGrantsAsPerson(t, d, top, "write")
	wantHeld(t, d, "the pane above lost grants after a restart", child, GrantWrite)
	setGrantsAsPerson(t, d, child, "write")
	restored(t, d, "kids", func() {})
	setGrantsAsPerson(t, d, top, "none")
	wantHeld(t, d, "the person set the child to what the pane above holds", child, 0)
	setGrantsAsPerson(t, d, top, "admin")
	wantHeld(t, d, "the pane above got grants back", child, 0)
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
// the person gave more loses what the link lost, once, and the person can give
// it again.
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
	wantHeld(t, d, "the person gave more before the link got less", id, GrantRead|GrantWrite)
	setGrantsAsPerson(t, d, id, "read", "write", "fan")
	wantHeld(t, d, "the person gave it again", id, GrantRead|GrantWrite|GrantFan)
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

// TestARestoreIsNotReadHalfWay: a settle runs all the time while a session
// comes back. The child still loses what the pane above loses after that.
func TestARestoreIsNotReadHalfWay(t *testing.T) {
	d, top, _, _, _ := rightsFixture(t)
	d.manager.grants.set(top, nil)
	middle := opens(t, d, top, "a")
	child := opens(t, d, middle, "kids")
	closePane(t, d, middle)
	d.settle()
	was, _ := d.windowOf(child)
	if len(was.Under.value().Panes) == 0 {
		t.Fatal("the child has no pane above that closed, so this proves less")
	}
	d.manager.GetSession("kids").restoring.Store(true)
	d.settle()
	if n := d.standings[child]; n == nil || n.closed.IsZero() {
		t.Error("a settle read a session that is not restored completely")
	}
	d.manager.GetSession("kids").restoring.Store(false)
	d.settle()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				d.settle()
			}
		}
	})
	for i := range 5 {
		restored(t, d, "kids", func() {})
		if w, _ := d.windowOf(child); !reflect.DeepEqual(w.Under, was.Under) || !slices.Equal(w.Grants, was.Grants) {
			t.Errorf("restore %d: under %+v and grants %v, want %+v and %v", i, w.Under, w.Grants, was.Under, was.Grants)
		}
	}
	close(stop)
	wg.Wait()
	setGrantsAsPerson(t, d, top, "read")
	wantHeld(t, d, "the pane above lost grants after the restores", child, GrantRead)
}

// TestAnOldReadIsNotSaved: the rights of a pane and of a card change after a
// settle read them. The settle does not write over the change.
func TestAnOldReadIsNotSaved(t *testing.T) {
	d, worker, _, _, _ := rightsFixture(t)
	sess := d.manager.GetSession("a")
	_ = sess.mutateState(func(st *SessionState) error {
		st.Tasks = append(st.Tasks, TaskState{ID: "t9", Title: "x", From: &TaskFrom{Window: worker, Grants: []string{"read", "write"}}})
		return nil
	})
	read := map[string]*standing{}
	d.readStandings(sess, read)
	pane, card := read[worker], read[cardStanding(sess, "t9")]
	want := &HeldUnder{Panes: []string{"late"}}
	_ = sess.mutateState(func(st *SessionState) error {
		for i := range st.Windows {
			if st.Windows[i].ID == worker {
				st.Windows[i].Under = want
			}
		}
		st.Tasks[len(st.Tasks)-1].From = &TaskFrom{Window: worker, Grants: []string{"read"}}
		return nil
	})
	for _, n := range []*standing{pane, card} {
		n.cut = true
		if !sess.saveStandings([]*standing{n}) {
			t.Error("the save does not say that the rights changed")
		}
	}
	w, _ := d.windowOf(worker)
	tasks := sess.GetState().Tasks
	if from := tasks[len(tasks)-1].From; !reflect.DeepEqual(w.Under, want) || !slices.Equal(from.Grants, []string{"read"}) {
		t.Errorf("the save wrote over a change: under %+v, card %+v", w.Under, from)
	}
}

// TestAClosedOpenerCountsForAChildThatSleeps: the opener got less and closed
// while the session of its child did not run. The child comes back later, after
// a restart of the daemon, and after a restart that read the saved sessions.
func TestAClosedOpenerCountsForAChildThatSleeps(t *testing.T) {
	for _, how := range []string{"later", "after a restart", "after a restart that read the saved sessions", "after a crash at the close"} {
		t.Run(how, func(t *testing.T) {
			d, top, _, _, _ := rightsFixture(t)
			d.manager.grants.set(top, nil)
			middle := opens(t, d, top, "a")
			child := opens(t, d, middle, "kids")
			saved := d.manager.GetSession("kids").ResurrectionState()
			if err := d.manager.DeleteSession("kids"); err != nil {
				t.Fatal(err)
			}
			if err := SaveSessionForResurrection(saved); err != nil {
				t.Fatal(err)
			}
			if how == "after a crash at the close" {
				d.readSleepingSessions()
			}
			setGrantsAsPerson(t, d, middle, "read")
			d.closedFile.wait()
			answered, _ := os.ReadFile(closedStandingsPath())
			closePane(t, d, middle)
			d.settle()
			d.closedFile.wait()
			if how == "after a crash at the close" {
				processEnds(t, d, middle)
				if err := os.WriteFile(closedStandingsPath(), answered, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if how == "later" {
				d.birthMu.Lock()
				for _, n := range d.standings {
					if !n.closed.IsZero() {
						n.closed = n.closed.Add(-2 * closedStands)
					}
				}
				d.birthMu.Unlock()
				d.settle()
			} else {
				forgetStandings(d)
				d.asleep, d.closedData = nil, nil
			}
			if how == "after a restart that read the saved sessions" {
				d.readSleepingSessions()
				d.settle()
			}
			if _, err := d.restoreSession(saved); err != nil {
				t.Fatal(err)
			}
			wantHeld(t, d, how, child, GrantRead)
		})
	}
}

// TestTheRightsOfAClosedPaneGoWithItsChildren: no saved session has a child of
// the closed pane, so the file keeps nothing for it. A child whose opener also
// sleeps counts with what the opener saved.
func TestTheRightsOfAClosedPaneGoWithItsChildren(t *testing.T) {
	for _, process := range []string{"ended", "still ends"} {
		t.Run("the process of the opener "+process, func(t *testing.T) { closedPaneGoes(t, process == "still ends") })
	}
}

func closedPaneGoes(t *testing.T, stillEnds bool) {
	t.Helper()
	d, top, _, _, _ := rightsFixture(t)
	d.manager.grants.set(top, nil)
	middle := opens(t, d, top, "mid")
	child := opens(t, d, middle, "kids")
	states := map[string]*SessionState{}
	for _, name := range []string{"kids", "mid"} {
		states[name] = d.manager.GetSession(name).ResurrectionState()
		if err := d.manager.DeleteSession(name); err != nil {
			t.Fatal(err)
		}
	}
	processEnds(t, d, middle)
	if stillEnds {
		d.manager.grants.add(middle, "old", "mid", bornRights{})
	}
	for i := range states["mid"].Windows {
		if w := &states["mid"].Windows[i]; w.ID == middle {
			w.Grants = []string{"read"}
		}
	}
	for _, s := range states {
		if err := SaveSessionForResurrection(s); err != nil {
			t.Fatal(err)
		}
	}
	again := func() {
		d.closedFile.wait()
		forgetStandings(d)
		d.asleep, d.closedData = nil, nil
		d.readSleepingSessions()
		d.settle()
	}
	again()
	if _, err := d.restoreSession(states["kids"]); err != nil {
		t.Fatal(err)
	}
	wantHeld(t, d, "the opener sleeps too", child, GrantRead)
	RemoveResurrectionState("kids")
	RemoveResurrectionState("mid")
	again()
	d.closedFile.wait()
	if data, err := os.ReadFile(closedStandingsPath()); err != nil || !strings.Contains(string(data), middle) {
		t.Errorf("the pane closed a moment ago and its child runs, and the file holds %s, %v", data, err)
	}
	d.birthMu.Lock()
	long := time.Now().Add(-2 * closedStands)
	for id, n := range d.standings {
		if !n.closed.IsZero() {
			n.closed, d.asleep[id] = long, long
		}
	}
	d.birthMu.Unlock()
	d.settle()
	d.closedFile.wait()
	if data, err := os.ReadFile(closedStandingsPath()); err != nil || string(data) != "{}" {
		t.Errorf("the file still holds %s, %v", data, err)
	}
}

// TestALimitIsOnTheDiskBeforeTheAnswer: the person takes grants from a pane.
// When the answer comes, the saved sessions of all panes below it hold the
// limit too. When one cannot be saved, the answer names it, and the next change
// saves it.
func TestALimitIsOnTheDiskBeforeTheAnswer(t *testing.T) {
	d, top, _, _, _ := rightsFixture(t)
	d.manager.grants.set(top, nil)
	middle := opens(t, d, top, "a")
	child := opens(t, d, middle, "kids")
	below := opens(t, d, child, "far")
	limit := func(grants ...string) string {
		t.Helper()
		person(d)
		out, verr := callHandler(d, "set-pane-grants", map[string]any{"session": "a", "window": middle, "grants": grants})
		if verr != nil {
			t.Fatal(verr)
		}
		warning, _ := out.(map[string]any)["warning"].(string)
		return warning
	}
	wantSaved := func(session, window string, want ...string) {
		t.Helper()
		st, err := LoadResurrectionState(session)
		locked := func() bool {
			if errors.Is(err, errSavedLocked) {
				return true
			}
			w, _ := findWindowState(st, window)
			return err == nil && slices.Equal(w.Grants, []string{grantNone})
		}
		for late := time.Now().Add(20 * time.Second * testDeadlineScale); locked() && time.Now().Before(late); st, err = LoadResurrectionState(session) {
			time.Sleep(10 * time.Millisecond)
		}
		if err != nil {
			t.Fatal(err)
		}
		if w, ok := findWindowState(st, window); !ok || !slices.Equal(w.Grants, want) {
			t.Errorf("the file of %s gives the pane %v, want %v", session, w.Grants, want)
		}
	}
	says := func(want string, grants ...string) {
		t.Helper()
		var got string
		for late := time.Now().Add(20 * time.Second * testDeadlineScale); ; {
			if got = limit(grants...); got == want || time.Now().After(late) {
				break
			}
		}
		if got != want {
			t.Errorf("the answer says %q, want %q", got, want)
		}
	}
	says("", "read", "write", "mail")
	wantSaved("a", middle, "read", "write", "mail")
	wantSaved("kids", child, "read", "write", "mail")
	wantSaved("far", below, "read", "write", "mail")

	kids := d.manager.GetSession("kids")
	kids.persistMu.Lock()
	says(takenAwayUnsafe+" Saved: session a, session far. Not saved: session kids.", "read", "write")
	kids.persistMu.Unlock()
	says("", "read")
	wantSaved("kids", child, "read")
	wantSaved("far", below, "read")
}

// TestACrashAfterTheCloseBringsNothingBack: the opener lost grants and closed.
// The daemon dies, and the saved session of the child is still the old one.
func TestACrashAfterTheCloseBringsNothingBack(t *testing.T) {
	d, top, _, _, _ := rightsFixture(t)
	d.manager.grants.set(top, nil)
	middle := opens(t, d, top, "a")
	child := opens(t, d, middle, "kids")
	old := d.manager.GetSession("kids").ResurrectionState()
	setGrantsAsPerson(t, d, middle, "read")
	closePane(t, d, middle)
	processEnds(t, d, middle)
	d.closedFile.wait()
	atTheCrash, err := os.ReadFile(closedStandingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if err := d.manager.DeleteSession("kids"); err != nil {
		t.Fatal(err)
	}
	processEnds(t, d, child)
	d.settle()
	d.closedFile.wait()
	if err := os.WriteFile(closedStandingsPath(), atTheCrash, 0o600); err != nil {
		t.Fatal(err)
	}
	forgetStandings(d)
	d.asleep, d.closedData = nil, nil
	if _, err := d.restoreSession(old); err != nil {
		t.Fatal(err)
	}
	wantHeld(t, d, "the saved session is old", child, GrantRead)
	if w, _ := d.windowOf(child); w.Under == nil || !slices.Contains(w.Under.Panes, top) {
		t.Errorf("the child does not know the pane above the closed one: %+v", w.Under)
	}
}

// TestTheSmallerOfTheSavedAndTheRunningGrantsCounts: a session comes back while
// the old process of its pane still ends. Each of the two can hold less.
func TestTheSmallerOfTheSavedAndTheRunningGrantsCounts(t *testing.T) {
	for _, c := range []struct {
		saved []string
		runs  *Grants
	}{{[]string{"read"}, nil}, {[]string{"read"}, new(GrantRead | GrantWrite)}, {[]string{"read", "write"}, new(GrantRead)}} {
		d, top, _, _, _ := rightsFixture(t)
		d.manager.grants.set(top, nil)
		child := opens(t, d, top, "kids")
		saved := d.manager.GetSession("kids").ResurrectionState()
		for i := range saved.Windows {
			if saved.Windows[i].ID == child {
				saved.Windows[i].Grants = c.saved
			}
		}
		if err := d.manager.DeleteSession("kids"); err != nil {
			t.Fatal(err)
		}
		processEnds(t, d, child)
		d.manager.grants.add(child, "old", "kids", bornRights{c.runs})
		if _, err := d.restoreSession(saved); err != nil {
			t.Fatal(err)
		}
		wantHeld(t, d, "the session is back", child, GrantRead)
	}
}

// TestALinkTakesOnlyWhatItLost: the person gave a pane rights that did not come
// from its link. A narrower link takes only what the link gave and lost, and
// the person reads which pane that was.
func TestALinkTakesOnlyWhatItLost(t *testing.T) {
	d, _, _, _, _ := rightsFixture(t)
	all := []string{config.LinkAllowList, config.LinkAllowOpen, config.LinkAllowMail, config.LinkAllowFiles}
	hub := func(words ...string) map[string]config.HostConfig {
		return map[string]config.HostConfig{"hub": {Allow: words}}
	}
	cs := &connState{clientID: "far", viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: true}
	d.SetLinkPolicies(hub(all...))
	id := startsOver(t, d, cs, "far")
	setGrantsAsPerson(t, d, id, "read", "write", "task", "mail", "files")
	kid := opens(t, d, id, "far")
	_ = d.takeLinkCuts()
	d.reloadLinkPolicies(hub(all[:3]...))
	wantHeld(t, d, "the link lost files", id, GrantRead|GrantWrite|GrantTask|GrantMail)
	wantHeld(t, d, "the child of that pane", kid, GrantRead|GrantWrite|GrantTask|GrantMail)
	line := d.takeLinkCuts()
	for _, want := range []string{"2 panes", shortWindowID(id) + " in far (files)", shortWindowID(kid) + " in far (files)"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q does not name %q", line, want)
		}
	}
	setGrantsAsPerson(t, d, id, "admin")
	d.reloadLinkPolicies(hub(all[:2]...))
	wantHeld(t, d, "the person gave admin, and the link lost mail", id, GrantRead|GrantWrite|GrantTask|GrantFan|GrantFiles)
}

// TestAConfigWithNoMachinesTakesRightsAtOnce: the last machine goes from
// config.toml. What the default does not give ends with the reload, and a link
// that had less than the default gets no more until tuios config apply.
func TestAConfigWithNoMachinesTakesRightsAtOnce(t *testing.T) {
	d := NewDaemon(&DaemonConfig{})
	d.SetLinkPolicies(map[string]config.HostConfig{
		"wide":   {Allow: config.LinkCapabilities},
		"narrow": {Allow: []string{config.LinkAllowList}, Pair: "PAIRING"},
	})
	if !d.reloadLinkPolicies(nil) {
		t.Error("the link that had less gets more, and nothing says that it waits")
	}
	wide := config.LinkPolicyFor(d.linkPoliciesInForce(), "wide")
	if wide.Allows(config.LinkAllowRespond) || !wide.Allows(config.LinkAllowList) {
		t.Errorf("a machine that is not in the file any more may %v", wide.Allow)
	}
	if narrow := config.LinkPolicyFor(d.linkPoliciesInForce(), "narrow"); !slices.Equal(narrow.Allow, []string{config.LinkAllowList}) {
		t.Errorf("a machine that had only list may %v", narrow.Allow)
	}
	if names := *d.linkTableNames.Load(); len(names) != 0 {
		t.Errorf("the daemon still knows the pairings %v", names)
	}
}
