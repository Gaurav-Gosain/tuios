package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type navCall struct {
	verb   string
	params map[string]any
}

func navTestOS(t *testing.T) *OS {
	t.Helper()
	m, _ := sectionsTestOS(t, 120, 30)
	m.navigator = navigatorState{open: true, expanded: map[string]bool{"\x00two": true}}
	m.navigator.sessions = []navSession{
		{
			Name: "one", Title: "one", Current: true, WorkspaceNames: map[int]string{2: "WorkspaceA"},
			Panes: []navPane{
				{ID: "d", Name: "dee", Workspace: 1},
				{ID: "a", Name: "ay", Workspace: 2},
				{ID: "b", Name: "bee", Workspace: 2},
				{ID: "c", Name: "cee", Workspace: 2, Stays: ""},
			},
		},
		{
			Name: "two", Title: "two", WorkspaceNames: map[int]string{}, Shown: 1,
			Panes: []navPane{{ID: "x", Name: "ex", Workspace: 1}, {ID: "y", Name: "why", Workspace: 2}},
		},
	}
	return m
}

func navCursorOn(t *testing.T, m *OS, kind navRowKind, session, workspace int) {
	t.Helper()
	for i, r := range m.navigatorRows() {
		if r.Kind == kind && r.Session == session && (kind == navRowSession || r.Workspace == workspace) {
			m.navigator.list.Cursor = i
			return
		}
	}
	t.Fatalf("no row of kind %d in session %d workspace %d", kind, session, workspace)
}

// TestNavigatorWorkspaceToSessionAppends: dropping a workspace on another
// session's header lands it in the first free workspace of that session with
// all its panes and its name. Before, the move went to the session's shown
// workspace, so the panes merged into a workspace that already held others.
func TestNavigatorWorkspaceToSessionAppends(t *testing.T) {
	m := navTestOS(t)
	navCursorOn(t, m, navRowWorkspace, 0, 2)
	m.NavigatorMark()
	navCursorOn(t, m, navRowSession, 1, 0)

	plan, ok := m.navigatorPlan()
	if !ok || plan.Blocked != "" {
		t.Fatalf("plan = %+v, ok %v", plan, ok)
	}
	mv := plan.Move
	if mv.Workspace != 3 {
		t.Errorf("landing workspace = %d, want the first free one, 3", mv.Workspace)
	}
	if got := strings.Join(mv.Windows, ""); got != "abc" {
		t.Errorf("windows = %q, want every pane of the workspace in order, abc", got)
	}
	if !strings.Contains(plan.Text, "a new workspace") || !strings.Contains(plan.Text, "3/9 ws") {
		t.Errorf("preview %q does not say it is a new workspace with the room left", plan.Text)
	}

	var calls []navCall
	res, err := navVerbMover{call: func(verb string, params map[string]any) (json.RawMessage, error) {
		calls = append(calls, navCall{verb, params})
		return json.RawMessage(fmt.Sprintf(`{"window_id":%q}`, params["window"])), nil
	}}.Move(mv)
	if err != nil || len(res.Moved) != 3 {
		t.Fatalf("move = %v, %v", res, err)
	}
	var moves, names []navCall
	for _, c := range calls {
		switch c.verb {
		case "move-window":
			moves = append(moves, c)
		case "set-workspace-name":
			names = append(names, c)
		}
	}
	for i, c := range moves {
		if c.params["to_session"] != "two" || c.params["workspace"] != 3 {
			t.Errorf("move %d = %v, want to_session two on workspace 3", i, c.params)
		}
	}
	if len(names) != 1 || names[0].params["session"] != "two" || names[0].params["workspace"] != 3 || names[0].params["name"] != "WorkspaceA" {
		t.Errorf("names = %v, want WorkspaceA set on workspace 3 of two and no clear on one: the daemon closes up an emptied workspace and drops its name", names)
	}
	if calls[len(calls)-1].verb != "set-workspace-name" {
		t.Errorf("the name was set before every pane had moved")
	}
}

// TestNavigatorWorkspaceToFullSessionIsRefused: a session with all its
// workspaces in use takes no new workspace, and the preview says so before
// any verb is called.
func TestNavigatorWorkspaceToFullSessionIsRefused(t *testing.T) {
	m := navTestOS(t)
	m.navigator.sessions[1].Panes = nil
	for ws := 1; ws <= 9; ws++ {
		m.navigator.sessions[1].Panes = append(m.navigator.sessions[1].Panes, navPane{ID: fmt.Sprintf("p%d", ws), Workspace: ws})
	}
	navCursorOn(t, m, navRowWorkspace, 0, 2)
	m.NavigatorMark()
	navCursorOn(t, m, navRowSession, 1, 0)

	plan, _ := m.navigatorPlan()
	if !strings.Contains(plan.Blocked, "full (9/9 ws)") {
		t.Fatalf("blocked = %q, want the session is full", plan.Blocked)
	}
	if cmd := m.NavigatorMoveMarked(); cmd != nil {
		t.Errorf("a move into a full session started")
	}
}

// TestNavigatorWorkspaceMoveIsAllOrNothing: when a pane fails to move, the
// panes that moved before it are put back, so a workspace never ends up split
// between two sessions.
func TestNavigatorWorkspaceMoveIsAllOrNothing(t *testing.T) {
	mv := navMove{FromSession: "one", ToSession: "two", Windows: []string{"a", "b", "c"}, Workspace: 3, Return: 2}
	var calls []navCall
	res, err := navVerbMover{call: func(verb string, params map[string]any) (json.RawMessage, error) {
		calls = append(calls, navCall{verb, params})
		if params["window"] == "c" && params["to_session"] == "two" {
			return nil, errors.New("the pane runs on another machine")
		}
		return json.RawMessage(fmt.Sprintf(`{"window_id":%q}`, params["window"])), nil
	}}.Move(mv)
	if err == nil || len(res.Moved) != 0 {
		t.Fatalf("move = %v, %v, want an error and nothing left moved", res, err)
	}
	back := 0
	for _, c := range calls {
		if c.params["to_session"] == "one" && c.params["workspace"] == 2 {
			back++
		}
	}
	if back != 2 {
		t.Errorf("%d panes put back, want 2: %v", back, calls)
	}
}

// TestNavigatorWorkspaceToWorkspaceSaysMerge: a workspace dropped on a
// workspace of another session joins it, and the preview says merge, not new.
func TestNavigatorWorkspaceToWorkspaceSaysMerge(t *testing.T) {
	m := navTestOS(t)
	navCursorOn(t, m, navRowWorkspace, 0, 2)
	m.NavigatorMark()
	navCursorOn(t, m, navRowWorkspace, 1, 1)
	plan, _ := m.navigatorPlan()
	if plan.Blocked != "" || plan.Move.Workspace != 1 || !strings.Contains(plan.Text, "merges into the existing") {
		t.Errorf("plan = %+v", plan)
	}
}

// TestNavigatorUndoRestoresAClosedUpWorkspace: the daemon closes up a
// workspace that a move emptied, so the workspace after it takes its number.
// The undo must not put the panes into that number, where they would merge
// with the workspace that moved up, and must give the name back to the right
// workspace.
func TestNavigatorUndoRestoresAClosedUpWorkspace(t *testing.T) {
	m := navTestOS(t)
	navCursorOn(t, m, navRowWorkspace, 0, 2)
	m.NavigatorMark()
	navCursorOn(t, m, navRowSession, 1, 0)
	plan, _ := m.navigatorPlan()
	u, ok := plan.inverse(navMoveResult{Moved: []string{"a", "b", "c"}}, nil)
	if !ok || len(u.Moves) != 1 || u.Moves[0].Restore == nil {
		t.Fatalf("undo = %+v, %v, want a restore move", u, ok)
	}
	if r := u.Moves[0].Restore; r.Workspace != 2 || r.Name != "WorkspaceA" {
		t.Errorf("restore = %+v, want workspace 2 named WorkspaceA", r)
	}

	var calls []navCall
	fake := func(verb string, params map[string]any) (json.RawMessage, error) {
		calls = append(calls, navCall{verb, params})
		switch verb {
		case "list-windows":
			return json.RawMessage(`{"windows":[{"workspace":1},{"workspace":2}]}`), nil
		case "session-info":
			return json.RawMessage(`{"num_workspaces":9}`), nil
		}
		return json.RawMessage(fmt.Sprintf(`{"window_id":%q}`, params["window"])), nil
	}
	if _, err := (navVerbMover{call: fake}).Move(u.Moves[0]); err != nil {
		t.Fatal(err)
	}
	var order []int
	var named map[string]any
	for _, c := range calls {
		switch c.verb {
		case "move-window":
			if c.params["workspace"] != 3 || c.params["to_session"] != "one" {
				t.Errorf("move = %v, want the panes on the free workspace 3 of one", c.params)
			}
		case "set-workspace-order":
			order, _ = c.params["order"].([]int)
		case "set-workspace-name":
			named = c.params
		}
	}
	if fmt.Sprint(order) != "[1 3 2]" {
		t.Errorf("order = %v, want [1 3 2], the restored workspace in the place it had", order)
	}
	if named["workspace"] != 2 || named["name"] != "WorkspaceA" {
		t.Errorf("name = %v, want WorkspaceA on workspace 2", named)
	}
}

// TestNavigatorUndoOfAPaneBesideItsNeighbour: a pane that left a workspace
// with others goes back beside the neighbour it had, not onto a new slot.
func TestNavigatorUndoOfAPaneBesideItsNeighbour(t *testing.T) {
	m := navTestOS(t)
	m.navigator.mark = &navMark{Session: m.navigator.sessions[0].key(), Kind: navRowPane, Pane: "b"}
	navCursorOn(t, m, navRowSession, 1, 0)
	plan, _ := m.navigatorPlan()
	u, ok := plan.inverse(navMoveResult{Moved: []string{"b"}}, nil)
	if !ok || u.Moves[0].Restore != nil || u.Moves[0].Beside != "a" || u.Moves[0].Workspace != 2 {
		t.Errorf("undo = %+v, want back on workspace 2 beside a", u)
	}
}

// TestNavigatorMarkFollowsItsPane: the mark of a workspace is its first pane,
// so a renumbering of the workspaces does not move the mark to another one.
func TestNavigatorMarkFollowsItsPane(t *testing.T) {
	m := navTestOS(t)
	navCursorOn(t, m, navRowWorkspace, 0, 2)
	m.NavigatorMark()
	for i := range m.navigator.sessions[0].Panes {
		p := &m.navigator.sessions[0].Panes[i]
		if p.Workspace == 2 {
			p.Workspace = 3
		}
	}
	s := &m.navigator.sessions[0]
	if ws, ok := m.navigator.mark.workspaceIn(s); !ok || ws != 3 {
		t.Errorf("the mark is on workspace %d (%v), want 3 where its panes went", ws, ok)
	}
}

// TestNavigatorReorderGoesBeforeWhenMovingUp: a workspace dropped on an
// earlier one lands before it, so the first place can be reached.
func TestNavigatorReorderGoesBeforeWhenMovingUp(t *testing.T) {
	if got := fmt.Sprint(navReorderOrder([]int{1, 2, 3}, 3, 1)); got != "[3 1 2]" {
		t.Errorf("order = %s, want [3 1 2]", got)
	}
	if got := fmt.Sprint(navReorderOrder([]int{1, 2, 3}, 1, 2)); got != "[2 1 3]" {
		t.Errorf("order = %s, want [2 1 3]", got)
	}
}

// TestNavigatorMoveSaysWhenNotBeside: a pane that moved but could not be put
// beside its target says so.
func TestNavigatorMoveSaysWhenNotBeside(t *testing.T) {
	res, err := navVerbMover{call: func(verb string, params map[string]any) (json.RawMessage, error) {
		if params["beside"] != nil {
			return nil, errors.New("no such pane")
		}
		return json.RawMessage(`{"window_id":"a"}`), nil
	}}.Move(navMove{FromSession: "one", ToSession: "two", Windows: []string{"a"}, Workspace: 1, Beside: "x", Side: "right"})
	if err != nil || !strings.Contains(res.Note, "not beside") {
		t.Errorf("res = %+v, err %v, want a note that it is not beside", res, err)
	}
}

// TestNavigatorPutBackReportsWhatStayed: a put back that fails for one pane
// returns that pane as still moved.
func TestNavigatorPutBackReportsWhatStayed(t *testing.T) {
	left, err := navVerbMover{call: func(verb string, params map[string]any) (json.RawMessage, error) {
		if params["window"] == "b" {
			return nil, errors.New("busy")
		}
		return nil, nil
	}}.putBack(navMove{FromSession: "one", ToSession: "two"}, []string{"a", "b"})
	if err == nil || fmt.Sprint(left) != "[b]" {
		t.Errorf("left = %v, err %v, want only b", left, err)
	}
}
