package session

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func allWindows(d *Daemon) map[string]WindowState {
	out := make(map[string]WindowState)
	for _, s := range d.manager.AllSessions() {
		for _, w := range s.GetState().Windows {
			out[w.ID] = w
		}
	}
	return out
}

func openVerbs(repo, pane, tag string) map[string]map[string]any {
	in := func(more map[string]any) map[string]any {
		more["session"] = "a"
		return more
	}
	sleep := []string{"sleep", "600"}
	return map[string]map[string]any{
		"new-window":   in(map[string]any{"command": sleep}),
		"split-window": in(map[string]any{"command": sleep, "window": pane, "side": "right"}),
		"popup":        in(map[string]any{"command": sleep, "scratch": true, "scratch_name": tag}),
		"start-agent":  in(map[string]any{"agent": "sleep 600", "no_wait": true}),
		"tml-open":     in(map[string]any{"doc": "<col><text>x</text></col>", "target": "pane"}),
		"rail-pane":    in(map[string]any{"command": sleep, "key": tag, "width": 20, "height": 10}),
		"run-command":  in(map[string]any{"command": "NewWindow", "args": append([]string{"n"}, sleep...)}),
		"new-session":  {"name": tag, "command": sleep},
		"new-worktree": {"repo": repo, "branch": tag + "-tree", "command": sleep},
		"fan":          {"repo": repo, "name": tag + "-fan", "count": 1, "agent": "sleep 600", "prompt": "x"},
	}
}

// TestEveryNewPaneSaysWhoOpenedIt: each verb that opens a pane writes the pane
// that asked for it, and one more than its depth. A caller that is no pane
// leaves no record.
func TestEveryNewPaneSaysWhoOpenedIt(t *testing.T) {
	repo := testutil.GitRepo(t)
	d, _, a1, _, _ := scopeFixture(t)
	_ = d.manager.GetSession("a").mutateState(func(st *SessionState) error { st.AutoTiling = true; return nil })
	pane := ""
	d.setApprovalPeer(func(*connState) (bool, string) { return pane != "", pane })
	token := func(cs *connState) {
		cs.tokenBound.Store(&tokenAuthority{label: "phone", grants: GrantAdmin})
	}
	for _, c := range []struct {
		name, pane string
		set        func(*connState)
	}{
		{name: "person"},
		{name: "pane", pane: a1},
		{name: "token", set: token},
		{name: "link", set: func(cs *connState) { cs.viaLink = true }},
		{name: "inside", set: func(cs *connState) { cs.peerPID = 0 }},
	} {
		for verb, params := range openVerbs(repo, a1, c.name) {
			pane = c.pane
			cs := &connState{clientID: c.name, done: make(chan struct{}), peerPID: os.Getpid()}
			if c.set != nil {
				c.set(cs)
			}
			before := allWindows(d)
			_, verr := verbRegistry()[verb].handler(d, cs, []byte(jsonParams(params)))
			made := 0
			for id, w := range allWindows(d) {
				if _, old := before[id]; old {
					continue
				}
				made++
				byPane := w.StartedBy != nil && w.StartedBy.Window == a1 && w.ChainDepth == 1
				if byPane != (c.pane != "") || c.pane == "" && w.StartedBy != nil {
					t.Errorf("%s from the %s: started by %+v at depth %d", verb, c.name, w.StartedBy, w.ChainDepth)
				}
			}
			if made == 0 {
				t.Errorf("%s from the %s opened no pane: %v", verb, c.name, verr)
			}
			if verb == "rail-pane" {
				_, _ = d.verbRailPane(cs, []byte(`{"session":"a","off":true}`))
			}
		}
	}
}

// TestEveryPaneStartsInOnePlace: a pane made past startWindow has no record
// of who opened it.
func TestEveryPaneStartsInOnePlace(t *testing.T) {
	calls := regexp.MustCompile(`\.(AddDaemonWindow(With)?|CreatePTY)\(`)
	allowed := []string{"pane_opener.go", "session_ops.go", "daemon_handlers.go"}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(calls.FindAll(data, -1)); n > 0 && !slices.Contains(allowed, f) && !strings.HasSuffix(f, "_test.go") {
			t.Errorf("%s makes a pane %d times. Use startWindow", f, n)
		}
	}
}

func birthFixture(t *testing.T) (d *Daemon, sp, worker, repo string) {
	t.Helper()
	repo = testutil.GitRepo(t)
	d, sp, worker, _, _ = scopeFixture(t)
	sess := d.manager.GetSession("a")
	sess.SetStartDir(repo)
	sess.startDirs.Delete(worker)
	sess.noteStartDir(worker, repo)
	_ = sess.mutateState(func(st *SessionState) error {
		st.AutoTiling = true
		for i := range st.Windows {
			st.Windows[i].Cwd = repo
			if st.Windows[i].ID == worker {
				st.Windows[i].ChainDepth = 1
			}
		}
		return nil
	})
	d.setApprovalPeer(func(*connState) (bool, string) { return true, worker })
	return d, sp, worker, repo
}

func callHandler(d *Daemon, verb string, params map[string]any) (any, *verbError) {
	cs := &connState{clientID: verb, done: make(chan struct{}), peerPID: os.Getpid()}
	return verbRegistry()[verb].handler(d, cs, []byte(jsonParams(params)))
}

// TestAPaneGetsWhatItsOpenerHoldsAtItsBirth: the opener loses its grants after
// the call was let in and before the process starts. The child of every verb
// gets what is left, or it does not start.
func TestAPaneGetsWhatItsOpenerHoldsAtItsBirth(t *testing.T) {
	d, _, worker, repo := birthFixture(t)
	coming := func() (n int) {
		d.paneCreators.Range(func(any, any) bool { n++; return true })
		return n
	}
	left, started := GrantRead, 0
	for verb, params := range openVerbs(repo, worker, "late") {
		d.manager.grants.set(worker, nil)
		before, n := allWindows(d), coming()
		d.birthMu.Lock()
		ended := make(chan *verbError, 1)
		go func() {
			_, verr := callHandler(d, verb, params)
			ended <- verr
		}()
		eventually(t, verb+" comes to the start of its pane", 20*time.Second*testDeadlineScale, func() bool { return coming() > n })
		d.manager.grants.set(worker, &left)
		d.birthMu.Unlock()
		verr := <-ended
		made := 0
		for id, w := range allWindows(d) {
			if _, old := before[id]; old {
				continue
			}
			made++
			if g, _ := d.manager.grants.effective(id); !left.Covers(g) || !slices.Equal(w.Grants, grantNamesPtr(&g)) {
				t.Errorf("%s: the child holds %s and saves %v, and its opener holds read", verb, g, w.Grants)
			}
			if w.StartedBy == nil || w.StartedBy.Window != worker || w.ChainDepth != 2 {
				t.Errorf("%s: started by %+v at depth %d", verb, w.StartedBy, w.ChainDepth)
			}
		}
		started += min(made, 1)
		if made == 0 && (verr == nil || !strings.Contains(verr.Message, "outside the folder")) {
			t.Errorf("%s made no pane: %v", verb, verr)
		}
		if verb == "rail-pane" {
			_, _ = callHandler(d, verb, map[string]any{"session": "a", "off": true})
		}
	}
	if started < 8 {
		t.Errorf("only %d verbs made a pane", started)
	}

	d.manager.grants.set(worker, nil)
	before, n, far := len(allWindows(d)), coming(), t.TempDir()
	d.birthMu.Lock()
	ended := make(chan *verbError, 1)
	go func() {
		_, verr := callHandler(d, "new-window", map[string]any{"session": "a", "cwd": far, "command": []string{"sleep", "600"}})
		ended <- verr
	}()
	eventually(t, "the pane in another folder comes to its start", 20*time.Second*testDeadlineScale, func() bool { return coming() > n })
	d.manager.grants.set(worker, &left)
	d.birthMu.Unlock()
	if verr := <-ended; verr == nil || !strings.Contains(verr.Message, "outside the folder") || len(allWindows(d)) != before {
		t.Errorf("a pane whose opener lost admin started in another folder: %v", verr)
	}
}

// TestNoVerbOpensAPaneBeyondALimit: a pane without admin gets no pane deeper
// than agents.max_depth and none outside its folder, whatever verb it uses.
func TestNoVerbOpensAPaneBeyondALimit(t *testing.T) {
	d, _, worker, repo := birthFixture(t)
	limits := agentChildGrants
	d.manager.grants.set(worker, &limits)
	refused := func(what, verb string, params map[string]any, want string) {
		t.Helper()
		before := len(allWindows(d))
		_, verr := callHandler(d, verb, params)
		if verr == nil || !strings.Contains(verr.Message, want) || len(allWindows(d)) != before {
			t.Errorf("%s %s: %v, %d new panes", verb, what, verr, len(allWindows(d))-before)
		}
	}
	d.agentMaxDepth.Store(1)
	for verb, params := range openVerbs(repo, worker, "deep") {
		refused("past max_depth", verb, params, "")
	}
	d.agentMaxDepth.Store(0)
	far := testutil.GitRepo(t)
	for verb, params := range openVerbs(far, worker, "far") {
		switch verb {
		case "fan", "new-worktree":
		case "new-window", "split-window", "popup", "start-agent", "new-session":
			params["cwd"] = far
		default:
			continue
		}
		refused("outside the folder", verb, params, "outside the folder")
	}
	refused("in a repository outside the folder", "start-agent", map[string]any{"session": "a", "agent": "sleep 600", "no_wait": true, "repo": far}, "outside the folder")
	if out, verr := callHandler(d, "fan", openVerbs(repo, worker, "near")["fan"]); verr != nil {
		t.Errorf("fan in the own folder: %v, %v", out, verr)
	}
}

// TestAPaneThatCallsAtOnceIsKnown: the process of a new pane calls tuios
// before the window is in the session. The call waits for the window, so the
// pane has its depth, its grants and its folder.
func TestAPaneThatCallsAtOnceIsKnown(t *testing.T) {
	d, sp, worker, _ := birthFixture(t)
	limits := agentChildGrants
	d.manager.grants.set(worker, &limits)
	start := func(limit int32) (child string, res map[string]any) {
		answered := make(chan map[string]any, 1)
		d.agentMaxDepth.Store(limit)
		d.setApprovalPeer(func(*connState) (bool, string) { return true, worker })
		windowSpawnedHook = func(p *PTY) {
			windowSpawnedHook = nil
			child = p.windowID
			d.setApprovalPeer(func(*connState) (bool, string) { return true, child })
			go func() {
				answered <- callVerb(t, dialVerb(t, sp), "start-agent", map[string]any{"session": "a", "agent": "sleep 600", "no_wait": true})
			}()
			time.Sleep(100 * time.Millisecond)
		}
		t.Cleanup(func() { windowSpawnedHook = nil })
		if _, verr := callHandler(d, "new-window", map[string]any{"session": "a", "command": []string{"sleep", "600"}}); verr != nil {
			t.Fatal(verr)
		}
		return child, <-answered
	}
	if _, res := start(2); !strings.Contains(jsonParams(res), "at depth 3, and agents.max_depth is 2") {
		t.Errorf("a pane at the limit started an agent: %v", res)
	}
	child, res := start(0)
	agent, _ := result(t, res)["window_id"].(string)
	w, _ := d.windowOf(agent)
	if held, _ := d.manager.grants.effective(agent); held != agentChildGrants || w.ChainDepth != 3 || w.StartedBy == nil || w.StartedBy.Window != child {
		t.Errorf("the agent holds %s at depth %d, started by %+v", held, w.ChainDepth, w.StartedBy)
	}
}

// TestAConnectionWaitsForAPaneThatStarts: tuios finds the pane of a caller by
// its process, so a new connection waits until the process is known.
func TestAConnectionWaitsForAPaneThatStarts(t *testing.T) {
	d, sp, _, _ := birthFixture(t)
	for socket, call := range map[string]func(){
		"tuios": func() { callVerb(t, dialVerb(t, sp), "list-sessions", nil) },
		"herdr": func() { herdrDial(t, sp, "session.snapshot", nil) },
	} {
		d.births.begin("new", "")
		answered := make(chan struct{})
		go func() { defer close(answered); call() }()
		select {
		case <-answered:
			t.Errorf("the %s socket answered while the pane starts", socket)
		case <-time.After(300 * time.Millisecond):
		}
		d.births.end("new")
		<-answered
	}
}
