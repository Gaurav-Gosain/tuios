package session

import (
	"strconv"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

func TestAgentWorkspace(t *testing.T) {

	st := &SessionState{CurrentWorkspace: 1, AutoTiling: true, LayoutMode: ArrangeModeBSP, NumWorkspaces: 3,
		Windows: []WindowState{{ID: "a", Workspace: 1}, {ID: "b", Workspace: 2}}}
	for _, tc := range []struct{ width, height, want int }{
		{92, 12, 1}, {84, 12, 3}, {42, 24, 1}, {41, 24, 3}, {42, 23, 3},
	} {
		box := layout.Rect{W: tc.width, H: tc.height}
		if got := agentWorkspace(st, box, 1, "new"); got != tc.want {
			t.Errorf("%dx%d: got workspace %d, want %d", box.W, box.H, got, tc.want)
		}
	}
	st.Windows[0].IsFloating = true
	if got := agentWorkspace(st, layout.Rect{W: 80, H: 20}, 2, "new"); got != 3 {
		t.Errorf("placement started outside the caller's workspace: %d", got)
	}
	st.Windows[1].Workspace = 3
	if got := agentWorkspace(st, layout.Rect{W: 80, H: 20}, 3, "new"); got != 1 {
		t.Errorf("did not wrap to the floating pane: %d", got)
	}
}

func TestAgentWorkspaceThirteenStarts(t *testing.T) {
	st := &SessionState{CurrentWorkspace: 1, AutoTiling: true, LayoutMode: ArrangeModeBSP}
	box := layout.Rect{W: 168, H: 36}
	for i := range 13 {
		id := strconv.Itoa(i + 1)
		ws := agentWorkspace(st, box, 1, id)
		if !agentFits(st, box, ws, id) {
			t.Fatalf("agent %d does not fit in workspace %d", i+1, ws)
		}
		st.Windows = append(st.Windows, WindowState{Workspace: ws, ID: id, Unplaced: true})
	}
	if st.Windows[12].Workspace == 1 {
		t.Fatal("all 13 agents are in the first workspace")
	}
}

func TestAgentWorkspaceKeepsView(t *testing.T) {
	d, sp := startTestDaemon(t)
	s := makeSessionWithWindow(t, d, "room")
	s.Resize(80, 20)
	if err := s.mutateState(func(st *SessionState) error {
		st.AutoTiling, st.LayoutMode = true, ArrangeModeBSP
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	focus := s.GetState().FocusedWindowID
	c := dialVerb(t, sp)
	for _, tc := range []struct{ request, want int }{{0, 2}, {1, 1}} {
		result(t, callP(c, t, "start-agent", map[string]any{"session": "room", "agent": "sleep 30", "ready_timeout": 300, "focus": tc.request == 0, "workspace": tc.request}))
		st := s.GetState()
		if w := st.Windows[len(st.Windows)-1]; w.Workspace != tc.want || st.CurrentWorkspace != 1 || st.FocusedWindowID != focus {
			t.Fatalf("requested %d, got %d, view %d/%s, expected %d, view 1/%s", tc.request, w.Workspace, st.CurrentWorkspace, st.FocusedWindowID, tc.want, focus)
		}
	}
}
