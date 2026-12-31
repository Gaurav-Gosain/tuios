package session

import (
	"maps"
	"os"
	"os/exec"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestAPaneSeesOnlyDispatchBoardsInItsReach(t *testing.T) {
	t.Chdir(t.TempDir())
	d, sp, a1, _, _ := scopeFixture(t)
	project, verr := projectParam("project", "https://github.com/acme/api.git")
	if verr != nil {
		t.Fatal(verr)
	}
	d.dispatch.mu.Lock()
	d.dispatch.f.Boards = map[string]*dispatchBoard{
		dispatchBoardKey("a", ""): {Mode: DispatchPull, Verify: "verify-a"},
		dispatchBoardKey("b", ""): {Mode: DispatchPull, Verify: "verify-b"},
		project:                   {Mode: DispatchPull, Verify: "verify-project"},
	}
	d.dispatch.mu.Unlock()
	setStrict(d, "read")
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	c := dialVerb(t, sp)

	res := result(t, callP(c, t, "get-task-dispatch", map[string]any{}))
	boards, _ := res["boards"].([]any)
	if len(boards) != 1 {
		t.Fatalf("boards = %v, want only session a", boards)
	}
	if row, _ := boards[0].(map[string]any); row["session"] != "a" {
		t.Fatalf("boards = %v, want only session a", boards)
	}
	wantForbidden(t, "get-task-dispatch for a project no pane in reach uses", callP(c, t, "get-task-dispatch", map[string]any{"project": "https://github.com/acme/api.git"}))
	wantForbidden(t, "get-task-dispatch for another session", callP(c, t, "get-task-dispatch", map[string]any{"session": "b"}))
}

// TestAFolderOriginDoesNotOpenAProjectsVerifyLine: a pane can set the origin
// of its own folder to any URL, so the origin alone must not show the verify
// command and the preset of that project's board.
func TestAFolderOriginDoesNotOpenAProjectsVerifyLine(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	const url = "https://github.com/acme/api.git"
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", url}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	d, sp, a1, _, _ := scopeFixture(t)
	project, verr := projectParam("project", url)
	if verr != nil {
		t.Fatal(verr)
	}
	d.dispatch.mu.Lock()
	d.dispatch.f.Boards = map[string]*dispatchBoard{
		dispatchBoardKey("a", ""): {Mode: DispatchPull, Verify: "verify-a"},
		dispatchBoardKey("b", ""): {Mode: DispatchPull, Verify: "verify-b"},
		project:                   {Mode: DispatchAuto, Verify: "verify-project", Preset: &DispatchPreset{Agent: "claude"}},
	}
	d.dispatch.mu.Unlock()
	setStrict(d, "read", "task")
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	c := dialVerb(t, sp)
	for _, call := range []struct {
		verb   string
		params map[string]any
		board  bool
	}{
		{"get-task-dispatch", map[string]any{"project": url}, true},
		{"get-task-dispatch", map[string]any{"window": a1}, true},
		{"set-task-dispatch", map[string]any{"action": "pause", "project": url}, true},
		{"set-task-dispatch", map[string]any{"action": "pause", "project": "https://github.com/acme/other.git"}, false},
	} {
		res := result(t, callP(c, t, call.verb, call.params))
		boards, _ := res["boards"].([]any)
		if len(boards) != 2 {
			t.Fatalf("%s %v: boards = %v, want session a and the project", call.verb, call.params, boards)
		}
		rows := boards
		if row, ok := res["board"].(map[string]any); ok != call.board {
			t.Errorf("ASSERTION: %s %v: board = %v", call.verb, call.params, res["board"])
		} else if ok {
			rows = append(rows, row)
		}
		for _, r := range rows {
			row := r.(map[string]any)
			if row["session"] == "a" {
				if row["verify"] != "verify-a" {
					t.Errorf("%s %v: the own session's board lost its verify command: %v", call.verb, call.params, row)
				}
				continue
			}
			if row["mode"] != DispatchAuto || row["verify"] != nil || row["preset"] != nil {
				t.Errorf("ASSERTION: %s %v shows %v to a pane that only claims the project", call.verb, call.params, row)
			}
		}
	}
}

// TestAConnectionHeldToItsSessionSeesOnlyItsBoards: tuios mcp holds its
// connection to its own session, also while panes have every grant. Such a
// connection read the boards and the artifacts of every session.
func TestAConnectionHeldToItsSessionSeesOnlyItsBoards(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	const url = "https://github.com/acme/api.git"
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", url}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	d, sp, a1, a2, b1 := scopeFixture(t)
	project, _ := projectParam("project", url)
	other, _ := projectParam("project", "https://github.com/acme/other.git")
	d.dispatch.mu.Lock()
	d.dispatch.f.Boards = map[string]*dispatchBoard{
		dispatchBoardKey("a", ""): {Mode: DispatchPull, Verify: "verify-a"},
		dispatchBoardKey("b", ""): {Mode: DispatchPull, Verify: "verify-b"},
		project:                   {Mode: DispatchPull, Verify: "verify-project"},
		other:                     {Mode: DispatchPull, Verify: "verify-other"},
	}
	d.dispatch.mu.Unlock()
	d.recordTMLOpened(&tmlSurface{id: "tml-in-a", caller: a2, title: "a doc"}, "")
	d.recordTMLOpened(&tmlSurface{id: "tml-in-b", caller: b1, title: "b doc"}, "")

	c := dialVerb(t, sp)
	restrict(t, c, map[string]any{"scope": "own", "pane_id": a1, "pane_token": d.manager.PaneToken(a1)})
	for verb, params := range map[string]map[string]any{"get-task-dispatch": {}, "set-task-dispatch": {"action": "pause"}} {
		res := result(t, callP(c, t, verb, params))
		boards, _ := res["boards"].([]any)
		if len(boards) != 2 {
			t.Errorf("ASSERTION: %s shows %v, want the boards of session a and its project", verb, boards)
		}
		for _, b := range boards {
			row := b.(map[string]any)
			if row["session"] == "a" && row["verify"] != "verify-a" || row["session"] != "a" && (row["project"] != project || row["verify"] != nil) {
				t.Errorf("ASSERTION: %s shows %v to a connection held to session a", verb, row)
			}
		}
	}
	wantForbidden(t, "get-task-dispatch of another project", callP(c, t, "get-task-dispatch", map[string]any{"project": other}))
	wantForbidden(t, "set-task-dispatch verify of a project", callP(c, t, "set-task-dispatch", map[string]any{"action": "verify", "project": url, "verify": "true"}))
	wantForbidden(t, "set-task-dispatch resume of every board", callP(c, t, "set-task-dispatch", map[string]any{"action": "resume"}))
	result(t, callP(c, t, "set-task-dispatch", map[string]any{"action": "mode", "mode": DispatchManual}))

	if list, _ := result(t, callP(c, t, "artifact-list", map[string]any{"window": a2}))["artifacts"].([]any); len(list) != 1 {
		t.Errorf("artifact-list of a pane of its session = %v, want one", list)
	}
	wantForbidden(t, "artifact-list of a pane of another session", callP(c, t, "artifact-list", map[string]any{"window": b1}))

	free := result(t, callP(dialVerb(t, sp), t, "get-task-dispatch", map[string]any{}))
	if boards, _ := free["boards"].([]any); len(boards) < 3 {
		t.Errorf("a connection with no limit sees %v, want every board", boards)
	}
}

// TestAConnectionHeldToAPaneActsAsThatPane: a client outside every pane proves
// a pane with its token and is held to its session. It may do what that pane may
// do and no more, so it cannot set the command that the machine runs to verify a
// card, on the board of its own session either.
func TestAConnectionHeldToAPaneActsAsThatPane(t *testing.T) {
	t.Chdir(t.TempDir())
	d, sp, a1, _, _ := scopeFixture(t)
	board := dispatchBoardKey("a", "")
	d.dispatch.mu.Lock()
	d.dispatch.f.Boards = map[string]*dispatchBoard{board: {Mode: DispatchPull, Verify: "verify-a"}}
	d.dispatch.mu.Unlock()
	held := func() *verbConn {
		c := dialVerb(t, sp)
		restrict(t, c, map[string]any{"scope": "own", "pane_id": a1, "pane_token": d.manager.PaneToken(a1)})
		return c
	}
	c := held()
	wantForbidden(t, "ASSERTION: set-task-dispatch verify", callP(c, t, "set-task-dispatch", map[string]any{"action": "verify", "verify": "touch ran"}))
	setStrict(d, "read", "write", "task")
	c = held()
	for _, params := range []map[string]any{
		{"action": "verify", "verify": "touch ran"},
		{"action": "mode", "mode": DispatchAuto, "agent": "claude"},
		{"action": "preset", "agent": "claude"},
	} {
		wantForbidden(t, "ASSERTION: set-task-dispatch "+params["action"].(string), callP(c, t, "set-task-dispatch", params))
	}
	result(t, callP(c, t, "set-task-dispatch", map[string]any{"action": "pause"}))
	d.dispatch.mu.Lock()
	b := *d.dispatch.f.Boards[board]
	d.dispatch.mu.Unlock()
	if b.Verify != "verify-a" || b.Mode != DispatchPull || b.Preset != nil {
		t.Errorf("ASSERTION: the board is %+v now, want no change", b)
	}
}

// TestAConnectionThatProvedAPaneIsNotThePerson: a client outside every pane that
// proves a pane with its token counts as that pane, whatever the scope it asks
// for and whichever verb takes the token.
func TestAConnectionThatProvedAPaneIsNotThePerson(t *testing.T) {
	t.Chdir(t.TempDir())
	d, sp, a1, a2, b1 := scopeFixture(t)
	proof := map[string]any{"pane_id": a1, "pane_token": d.manager.PaneToken(a1)}
	with := func(more map[string]any) map[string]any {
		p := maps.Clone(proof)
		maps.Copy(p, more)
		return p
	}
	if _, person := dialPlaced(t, d, sp); d.connFromPane(person) {
		t.Fatal("setup: the test counts as a pane before it proves one")
	}
	for name, prove := range map[string]func(c *verbConn){
		"scope all":   func(c *verbConn) { restrict(t, c, with(map[string]any{"scope": "all"})) },
		"scope own":   func(c *verbConn) { restrict(t, c, with(map[string]any{"scope": "own"})) },
		"pane-grants": func(c *verbConn) { result(t, callP(c, t, "pane-grants", proof)) },
	} {
		setStrict(d, "read", "write", "mail", "task")
		c, cs := dialPlaced(t, d, sp)
		prove(c)
		if d.mayActAsHuman(cs) || d.callerIsPerson(cs, "", "") {
			t.Errorf("ASSERTION: %s: the connection counts as the person", name)
		}
		if fromPane, window := d.peerPane(cs).pane(); !fromPane || window != a1 {
			t.Errorf("ASSERTION: %s: the connection is in pane %q, want %q", name, window, a1)
		}
		for verb, params := range map[string]map[string]any{
			"set-task-dispatch":  {"session": "a", "action": "verify", "verify": "touch ran"},
			"send-agent-message": {"session": "a", "to": a2, "from": AgentInboxHuman, "text": "yes"},
			"set-pane-grants":    {"session": "a", "window": a1, "grants": []string{"admin"}},
			"set-lead-answers":   {"session": "a", "window": a1, "allow": []string{"trust"}},
			"trusted-repos":      {"action": "list"},
			"list-access":        {},
			"trp-token-create":   {"label": "x", "grants": []string{"admin"}, "expires": "1h"},
			"apply-config":       {},
			"capture-pane":       {"session": "b", "window": b1},
		} {
			wantForbidden(t, "ASSERTION: "+name+": "+verb, callP(c, t, verb, params))
		}
		d.manager.SetPanePermissions(config.ResolvedPermissions{})
		c = dialVerb(t, sp)
		prove(c)
		wantForbidden(t, "ASSERTION: "+name+", open mode: set-task-dispatch", callP(c, t, "set-task-dispatch", map[string]any{"session": "a", "action": "verify", "verify": "touch ran"}))
		wantForbidden(t, "ASSERTION: "+name+", open mode: send-agent-message", callP(c, t, "send-agent-message", map[string]any{"session": "a", "to": a2, "from": AgentInboxHuman, "text": "yes"}))
	}
}

func dialPlaced(t *testing.T, d *Daemon, sp string) (*verbConn, *connState) {
	t.Helper()
	held := func() map[string]*connState {
		d.clientsMu.RLock()
		defer d.clientsMu.RUnlock()
		return maps.Clone(d.clients)
	}
	before := held()
	c := dialVerb(t, sp)
	c.call(t, `{"id":1,"verb":"hello","params":{"protocol":1}}`)
	for id, cs := range held() {
		if before[id] == nil {
			return c, cs
		}
	}
	t.Fatal("setup: the daemon holds no new connection")
	return nil, nil
}

// TestAMovedPaneKeepsEachArtifactInItsOwnSession: what a pane showed after a
// move belongs to the session it moved to, also when the pane is gone.
func TestAMovedPaneKeepsEachArtifactInItsOwnSession(t *testing.T) {
	d, sp, a1, a2, b1 := scopeFixture(t)
	d.recordTMLOpened(&tmlSurface{id: "tml-in-a", caller: a2, title: "a doc"}, "")
	d.artifacts.update(a2, "tml-in-a", func(r *artifactRec) { r.open = false })
	d.recordTMLOpened(&tmlSurface{id: "tml-in-both", caller: a2, title: "open at the move"}, "")
	person := dialVerb(t, sp)
	result(t, callP(person, t, "move-window", map[string]any{"session": "a", "window": a2, "to_session": "b"}))
	d.recordTMLOpened(&tmlSurface{id: "tml-in-b", caller: a2, title: "b doc"}, "")

	setStrict(d, "read")
	caller := a1
	d.setApprovalPeer(func(*connState) (bool, string) { return caller != "", caller })
	seen := func(window string) []string {
		caller = window
		c := dialVerb(t, sp)
		res := result(t, callP(c, t, "artifact-list", map[string]any{"window": a2}))
		list, _ := res["artifacts"].([]any)
		ids := make([]string, 0, len(list))
		for _, it := range list {
			ids = append(ids, it.(map[string]any)["id"].(string))
		}
		return ids
	}
	check := func(when string) {
		if got := seen(a1); !slices.Equal(got, []string{"tml-in-a"}) {
			t.Errorf("ASSERTION: %s, a pane in a sees %v, want only what a showed", when, got)
		}
		if got := seen(b1); !slices.Equal(got, []string{"tml-in-b"}) {
			t.Errorf("ASSERTION: %s, a pane in b sees %v, want only what b showed", when, got)
		}
	}
	check("after the move")
	caller = ""
	result(t, callP(person, t, "close-window", map[string]any{"session": "b", "window": a2}))
	check("after the pane closed")
}

func TestAClosedPaneKeepsItsArtifactsInItsSession(t *testing.T) {
	d, sp, a1, a2, b1 := scopeFixture(t)
	d.recordTMLOpened(&tmlSurface{id: "tml-in-a", caller: a2, title: "a doc"}, "")
	d.recordTMLOpened(&tmlSurface{id: "tml-in-b", caller: b1, title: "b doc"}, "")
	person := dialVerb(t, sp)
	result(t, callP(person, t, "close-window", map[string]any{"session": "a", "window": a2}))
	result(t, callP(person, t, "close-window", map[string]any{"session": "b", "window": b1}))

	setStrict(d, "read")
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	c := dialVerb(t, sp)
	res := result(t, callP(c, t, "artifact-list", map[string]any{"window": a2}))
	if list, _ := res["artifacts"].([]any); len(list) != 1 {
		t.Fatalf("artifact-list of a closed pane in the own session = %v, want its one artifact", res)
	}
	wantForbidden(t, "artifact-list of a closed pane in another session", callP(c, t, "artifact-list", map[string]any{"window": b1}))
	wantForbidden(t, "artifact-list of a pane nobody knows", callP(c, t, "artifact-list", map[string]any{"window": "no-such-pane"}))
}

func quietTimerOf(d *Daemon) *time.Timer {
	d.dispatch.mu.Lock()
	defer d.dispatch.mu.Unlock()
	return d.dispatch.quietTimer
}

func TestDispatchRestoresQuietTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		span := now.Add(-time.Hour).Format("15:04") + "-" + now.Add(2*time.Minute).Format("15:04")
		path := t.TempDir() + "/dispatch.json"
		if err := os.WriteFile(path, []byte("{\"quiet\":\""+span+"\"}"), 0600); err != nil {
			t.Fatal(err)
		}
		d := &Daemon{ctx: t.Context()}
		d.loadDispatch(path)
		if quietTimerOf(d) == nil {
			t.Fatal("the saved quiet hours have no timer")
		}
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if quietTimerOf(d) != nil {
			t.Fatal("quiet hours ended but the timer is still active")
		}
	})
}

func TestDispatchUsesNewQuietEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &Daemon{ctx: t.Context()}
		ds := &d.dispatch
		set := func(span string) {
			ds.mu.Lock()
			defer ds.mu.Unlock()
			d.setDispatchQuietLocked(span)
		}
		now := time.Now()
		from := now.Add(-time.Hour).Format("15:04") + "-"
		set(from + now.Add(4*time.Hour).Format("15:04"))
		first := quietTimerOf(d)
		set(from + now.Add(2*time.Minute).Format("15:04"))
		if first == nil || quietTimerOf(d) == nil || quietTimerOf(d) == first {
			t.Fatal("the timer did not change with the end time")
		}
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if quietTimerOf(d) != nil {
			t.Fatal("dispatch still waits for the old end time")
		}
		set(from + now.Add(time.Hour).Format("15:04"))
		set("")
		if quietTimerOf(d) != nil {
			t.Fatal("the timer is still active after quiet hours were disabled")
		}
	})
}
