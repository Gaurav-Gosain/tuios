package session

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

// TestRenameSessionChangesTheNameEverywhere is issue #266 at the daemon: the
// UI renamed a session and `tuios ls` kept the old name, because the rename
// only set a display label. rename-session changes the one name the session
// has, so list-sessions, the verbs, the state and the state file all agree.
func TestRenameSessionChangesTheNameEverywhere(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "test")
	if err := sess.SetDisplayName("Old label"); err != nil {
		t.Fatal(err)
	}
	if err := SaveSessionForResurrection(sess.ResurrectionState()); err != nil {
		t.Fatal(err)
	}
	c := dialVerb(t, sp)

	res := result(t, c.call(t, `{"id":1,"verb":"rename-session","params":{"session":"test","name":"work"}}`))
	if res["session"] != "work" || res["old_name"] != "test" {
		t.Fatalf("rename-session returned %v", res)
	}

	var names []string
	for _, info := range d.manager.ListSessions() {
		names = append(names, info.Name)
	}
	if !slices.Equal(names, []string{"work"}) {
		t.Errorf("list-sessions names %v, want [work]", names)
	}
	if sess.Name() != "work" || sess.GetState().Name != "work" {
		t.Errorf("session name %q, state name %q, want work for both", sess.Name(), sess.GetState().Name)
	}
	if got := sess.GetState().DisplayName; got != "" {
		t.Errorf("display label %q survived the rename, so the UI would still show it", got)
	}
	if d.manager.GetSession("work") != sess {
		t.Error("the new name does not find the session")
	}

	if _, err := os.Stat(testStatePath("test")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old state file is still there: %v", err)
	}
	loaded, err := LoadResurrectionState("work")
	if err != nil {
		t.Fatalf("no state file under the new name: %v", err)
	}
	if loaded.Name != "work" {
		t.Errorf("the saved state is named %q, want work", loaded.Name)
	}

	info := result(t, c.call(t, `{"id":2,"verb":"session-info","params":{"session":"test"}}`))
	if info["session_name"] != "work" {
		t.Errorf("session-info by the old name answered for %v, want work", info["session_name"])
	}
}

// TestRenameSessionRefusesBadNames covers the names a rename must not take: a
// name another session has, an empty one, and one that cannot be a file name.
func TestRenameSessionRefusesBadNames(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "alpha")
	makeSessionWithWindow(t, d, "bravo")
	c := dialVerb(t, sp)

	for _, name := range []string{"bravo", "", "   ", "a/b", "..", "tab\there"} {
		resp := c.call(t, `{"id":1,"verb":"rename-session","params":{"session":"alpha","name":"`+jsonEscape(name)+`"}}`)
		if code := errCode(t, resp); code != ErrVerbInvalidParams {
			t.Errorf("rename to %q: code %q, want %s", name, code, ErrVerbInvalidParams)
		}
	}
	if d.manager.GetSession("alpha") == nil || d.manager.GetSession("bravo") == nil {
		t.Error("a refused rename still moved a session")
	}
	resp := c.call(t, `{"id":2,"verb":"rename-session","params":{"session":"nope","name":"x"}}`)
	if code := errCode(t, resp); code != ErrVerbSessionNotFound {
		t.Errorf("rename of a missing session: code %q, want %s", code, ErrVerbSessionNotFound)
	}
}

// TestRenamedNameYieldsToANewSession: an old name is only an alias. A new
// session may take it, and then the name means the new session.
func TestRenamedNameYieldsToANewSession(t *testing.T) {
	d, _ := startTestDaemon(t)
	first := makeSessionWithWindow(t, d, "test")
	if _, err := d.manager.RenameSession("test", "work"); err != nil {
		t.Fatal(err)
	}
	if got, renamed := d.manager.ResolveSession("test"); got != first || !renamed {
		t.Fatalf("the old name resolved to %v (renamed=%v), want the renamed session", got, renamed)
	}
	second := makeSessionWithWindow(t, d, "test")
	if got, renamed := d.manager.ResolveSession("test"); got != second || renamed {
		t.Errorf("after a new session took the name, it resolved to %v (renamed=%v)", got, renamed)
	}
}

// TestClientPushKeepsTheDaemonsName: a client that built its push before the
// rename still carries the old name, and taking it would undo the rename.
func TestClientPushKeepsTheDaemonsName(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "test")
	stale := sess.GetState()
	if _, err := d.manager.RenameSession("test", "work"); err != nil {
		t.Fatal(err)
	}
	sess.UpdateState(stale)
	if got := sess.GetState().Name; got != "work" {
		t.Errorf("a stale push set the state name back to %q", got)
	}
}

// TestPersistDropsASnapshotUnderTheOldName: a periodic save that took its
// snapshot before the rename must not write it after, or the next daemon
// start would restore the old name as a second session.
func TestPersistDropsASnapshotUnderTheOldName(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "test")
	snap := sess.ResurrectionState()
	if _, err := d.manager.RenameSession("test", "work"); err != nil {
		t.Fatal(err)
	}
	if err := sess.persist(snap); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(testStatePath("test")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a snapshot taken before the rename brought the old state file back: %v", err)
	}
}

// TestRenamedSessionTargetReadsTheMessage pins the attach refusal's wording to
// its parser.
func TestRenamedSessionTargetReadsTheMessage(t *testing.T) {
	got, ok := RenamedSessionTarget(errors.New(RenamedSessionMessage("test", "work")))
	if !ok || got != "work" {
		t.Errorf("RenamedSessionTarget = %q, %v, want work, true", got, ok)
	}
	if _, ok := RenamedSessionTarget(errors.New("session 'test' not found")); ok {
		t.Error("a plain not-found read as a rename")
	}
}

func jsonEscape(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		switch r {
		case '\t':
			out = append(out, '\\', 't')
		case '"', '\\':
			out = append(out, '\\', r)
		default:
			out = append(out, r)
		}
	}
	return string(out)
}

// TestGrantedPaneReachesItsSessionByTheOldName: a pane held to its grants
// sends TUIOS_SESSION, which keeps the old name after a rename. The grant
// check compared that name with the pane's live one and refused its own
// session.
func TestGrantedPaneReachesItsSessionByTheOldName(t *testing.T) {
	d, sp, a1, a2, _ := scopeFixture(t)
	setStrict(d)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	if _, err := d.manager.RenameSession("a", "renamed"); err != nil {
		t.Fatal(err)
	}
	c := dialVerb(t, sp)
	result(t, callP(c, t, "set-agent-state", map[string]any{"session": "a", "state": "working"}))
	result(t, callP(c, t, "list-windows", map[string]any{"session": "a"}))
	result(t, callP(c, t, "send-agent-message", map[string]any{"session": "a", "to": a2, "text": "hi"}))
	if st := d.manager.GetSession("renamed").GetState(); st.Windows[0].AgentState != AgentStateWorking {
		t.Errorf("the pane's report by the old name did not land: %v", st.Windows[0].AgentState)
	}
	wantForbidden(t, "list-windows of b", callP(c, t, "list-windows", map[string]any{"session": "b"}))
}

// TestRestrictedConnectionFollowsARename: tuios mcp restricts its connection
// to its own session. The restriction held the session's name, so after a
// rename every event and every call of that session was out of reach.
func TestRestrictedConnectionFollowsARename(t *testing.T) {
	d, sp, a1, _, _ := scopeFixture(t)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	c := dialVerb(t, sp)
	restrict(t, c, map[string]any{"read_only": true})
	result(t, callP(c, t, "subscribe", map[string]any{"types": []string{EventAgentState}}))

	if _, err := d.manager.RenameSession("a", "renamed"); err != nil {
		t.Fatal(err)
	}
	plain := dialVerb(t, sp)
	setAgentState(t, plain, "renamed", a1, "working", "", "")
	if ev := readEvent(t, c); ev["session"] != "renamed" || ev["window"] != a1 {
		t.Fatalf("event after the rename = %v, want the renamed session's", ev)
	}

	calls := dialVerb(t, sp)
	res := restrict(t, calls, map[string]any{"scope": "own"})
	if res["session"] != "renamed" {
		t.Fatalf("restrict after the rename names session %v, want renamed", res["session"])
	}
	if _, err := d.manager.RenameSession("renamed", "again"); err != nil {
		t.Fatal(err)
	}
	listed := result(t, callP(calls, t, "list-agents", nil))
	if listed["session"] != "again" {
		t.Errorf("list-agents on a restricted connection after a rename listed %v, want again", listed["session"])
	}
}

// TestSubscriberFollowsARename: a stream on one session keeps getting its
// events under the new name, and does not get the old name's close.
func TestSubscriberFollowsARename(t *testing.T) {
	d, sp, a1, _, _ := scopeFixture(t)
	c := dialVerb(t, sp)
	result(t, callP(c, t, "subscribe", map[string]any{"session": "a"}))
	if _, err := d.manager.RenameSession("a", "renamed"); err != nil {
		t.Fatal(err)
	}
	plain := dialVerb(t, sp)
	setAgentState(t, plain, "renamed", a1, "working", "", "")
	for {
		ev := readEvent(t, c)
		if ev["type"] == EventSessionClosed {
			t.Fatalf("the stream got %v, which reads as the end of its session", ev)
		}
		if ev["type"] == EventAgentState {
			if ev["session"] != "renamed" {
				t.Errorf("agent state event = %v, want session renamed", ev)
			}
			return
		}
	}
}

// TestHoldsMoveWithARename: open questions and approval holds are answered
// by session name. Left on the old name, an answer after a rename was lost.
func TestHoldsMoveWithARename(t *testing.T) {
	a := newAttentionStore(func(streamEvent) {}, func() uint64 { return 0 })
	h, err := a.openAsk(AttentionItem{Session: "a", Window: "w1", Summary: "ok?"}, false)
	if err != nil {
		t.Fatal(err)
	}
	a.holds = map[string]*approvalHold{"r1": {id: "r1", session: "a", window: "w1"}}
	a.renameSession("a", "renamed")
	if h.session != "renamed" || a.holds["r1"].session != "renamed" {
		t.Errorf("after the rename the ask is on %q and the approval on %q, want renamed", h.session, a.holds["r1"].session)
	}
	for _, it := range a.items {
		if it.Session != "renamed" {
			t.Errorf("Inbox item %s is still on %q", it.ID, it.Session)
		}
	}
}

// TestKillByOldNameNamesTheNewOne: a kill never follows an old name. It says
// what the session is called now, the way attach does.
func TestKillByOldNameNamesTheNewOne(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "test")
	if _, err := d.manager.RenameSession("test", "work"); err != nil {
		t.Fatal(err)
	}
	c := dialVerb(t, sp)
	resp := c.call(t, `{"id":1,"verb":"kill-session","params":{"session":"test"}}`)
	msg, _ := errorOf(t, resp)["message"].(string)
	if got, ok := RenamedSessionTarget(errors.New(msg)); !ok || got != "work" {
		t.Errorf("kill-session by the old name said %q, want the new name work", msg)
	}
	if d.manager.GetSession("work") == nil {
		t.Error("a kill by the old name killed the renamed session")
	}
}

// TestRenameRefusesASavedSessionsName: a saved session that is not running
// owns its state file, and a rename to its name would overwrite it.
func TestRenameRefusesASavedSessionsName(t *testing.T) {
	d, _ := startTestDaemon(t)
	makeSessionWithWindow(t, d, "test")
	if err := SaveSessionForResurrection(&SessionState{Name: "saved"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.manager.RenameSession("test", "saved"); err == nil {
		t.Fatal("a rename took the name of a saved session")
	}
	if loaded, err := LoadResurrectionState("saved"); err != nil || loaded.Name != "saved" {
		t.Errorf("the saved session's file changed: %v %v", loaded, err)
	}
}

// TestStaleDaemonErrorChecksAvailableVerbs: an older daemon answers unknown_verb
// for rename-session, and the person is told to restart it.
func TestStaleDaemonErrorChecksAvailableVerbs(t *testing.T) {
	err := StaleDaemonError("rename-session", &VerbCallError{Code: ErrVerbUnknownVerb, Message: "unknown verb"})
	if err == nil || !strings.Contains(err.Error(), "tuios list-verbs") || strings.Contains(err.Error(), "restart-server") {
		t.Errorf("StaleDaemonError = %v, want the list of available verbs", err)
	}
	if StaleDaemonError("no-such-verb", &VerbCallError{Code: ErrVerbUnknownVerb}) != nil {
		t.Error("a verb this tuios does not know either was blamed on the daemon")
	}
}

// TestFollowOwnPaneLeavesKillAndNewSession holds a security boundary: a pane's
// own call naming a session that is gone goes to the pane's session, but
// kill-session must never be turned into a kill of the caller's own session,
// and new-session must make the session it names. The guard case shows the
// same call is followed for an ordinary verb.
func TestFollowOwnPaneLeavesKillAndNewSession(t *testing.T) {
	d := NewDaemon(&DaemonConfig{})
	t.Cleanup(d.manager.Shutdown)
	sess := makeSessionWithWindow(t, d, "omega")
	win := sess.GetState().Windows[0].ID
	cs := &connState{}
	cs.paneBound.Store(&win)
	params := []byte(`{"session":"alpha","window":"` + win + `"}`)

	if got := string(d.followOwnPane(cs, "set-agent-state", params)); !strings.Contains(got, `"session":"omega"`) {
		t.Fatalf("guard: set-agent-state from the pane was not followed to omega: %s", got)
	}
	for _, verb := range []string{"kill-session", "new-session"} {
		if got := string(d.followOwnPane(cs, verb, params)); got != string(params) {
			t.Errorf("%s was rewritten to %s", verb, got)
		}
	}
}

func TestClosingPaneReleasesCardAfterBoardRename(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, pane, _ := twoWindowSession(t, d, "workers")
	makeSessionWithWindow(t, d, "board")
	added := mustWithin(t, sp, "add-task", map[string]any{"session": "board", "project": crossCardProject, "title": "build"})
	claim := mustWithin(t, sp, "claim-task", map[string]any{"session": "board", "id": added["id"], "window": pane})
	if holderWindow(claim) != pane {
		t.Fatal("The worker did not claim the card")
	}
	mustWithin(t, sp, "rename-session", map[string]any{"session": "board", "name": "renamed"})
	makeSessionWithWindow(t, d, "board")
	mustWithin(t, sp, "close-window", map[string]any{"session": "workers", "window": pane})
	row := mustWithin(t, sp, "get-task", map[string]any{"session": "renamed", "id": added["id"]})
	if row["holder"] != nil {
		t.Fatalf("The closed pane still holds the card. Got %v", row)
	}
}
