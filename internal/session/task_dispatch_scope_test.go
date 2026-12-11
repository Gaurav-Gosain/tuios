package session

import (
	"testing"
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
