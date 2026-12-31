package session

import "testing"

func TestMoveTilesHiddenWorkspaceWithClient(t *testing.T) {
	d, sp := startTestDaemon(t)
	s, _, id := twoWindowSession(t, d, "room")
	attachTUI(t, sp, "room")
	if err := s.mutateState(func(st *SessionState) error {
		st.AutoTiling, st.LayoutMode = true, ArrangeModeBSP
		st.CurrentWorkspace = 1
		for i := range st.Windows {
			w := &st.Windows[i]
			w.Workspace, w.Width, w.Height = 1, 40, 11
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	w, _ := findWindowState(s.GetState(), id)
	p := s.GetPTY(w.PTYID)
	if err := p.Resize(38, 9); err != nil {
		t.Fatal(err)
	}
	result(t, callP(dialVerb(t, sp), t, "move-window", map[string]any{"session": "room", "window": id, "workspace": 2}))
	st := s.GetState()
	w, _ = findWindowState(st, id)
	box := s.layoutBox()
	if st.CurrentWorkspace != 1 || w.Workspace != 2 || w.X != box.X || w.Y != box.Y || w.Width != box.W || w.Height != box.H {
		t.Errorf("workspace %d, moved to %d at %d,%d %dx%d, want workspace 1 and pane on 2 at %+v", st.CurrentWorkspace, w.Workspace, w.X, w.Y, w.Width, w.Height, box)
	}
	if cols, rows := p.Size(); cols != box.W-2 || rows != box.H-2 {
		t.Errorf("PTY is %dx%d, want %dx%d", cols, rows, box.W-2, box.H-2)
	}
}

func TestMoveUsesHiddenMasterLayout(t *testing.T) {
	d, sp := startTestDaemon(t)
	s, first, second := twoWindowSession(t, d, "room")
	attachTUI(t, sp, "room")
	if err := s.mutateState(func(st *SessionState) error {
		st.AutoTiling, st.LayoutMode = true, ArrangeModeBSP
		st.CurrentWorkspace = 1
		st.WorkspaceLayoutModes = map[int]string{2: ArrangeModeMaster}
		st.WorkspaceMasterRatio = map[int]float64{2: 0.7}
		st.PaneGeometry = &PaneGeometryState{SharedBorders: true}
		st.Windows[0].Workspace, st.Windows[1].Workspace = 2, 1
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	result(t, callP(dialVerb(t, sp), t, "move-window", map[string]any{"session": "room", "window": second, "workspace": 2}))
	st := s.GetState()
	a, _ := findWindowState(st, first)
	b, _ := findWindowState(st, second)
	if a.Width <= b.Width || a.X+a.Width+1 != b.X || b.X+b.Width != s.layoutBox().W {
		t.Errorf("master at %d width %d, stack at %d width %d", a.X, a.Width, b.X, b.Width)
	}
	for _, w := range []WindowState{a, b} {
		if cols, rows := s.GetPTY(w.PTYID).Size(); cols != w.Width || rows != w.Height {
			t.Errorf("shared border: %dx%d PTY for a %dx%d pane", cols, rows, w.Width, w.Height)
		}
	}
}

func TestStalePushKeepsHiddenTileSize(t *testing.T) {
	current := &SessionState{
		CurrentWorkspace: 1, AutoTiling: true, DaemonLayout: 10,
		Windows: []WindowState{
			{ID: "shown", Workspace: 1, Width: 60, Height: 38},
			{ID: "moved", Workspace: 2, Width: 120, Height: 38},
			{ID: "float", Workspace: 2, Width: 32, Height: 12, IsFloating: true},
		},
	}
	for _, base := range []int{9, 10} {
		push := &SessionState{
			CurrentWorkspace: 1, BaseVersion: base,
			Windows: []WindowState{
				{ID: "shown", Workspace: 1, Width: 120, Height: 38},
				{ID: "moved", Workspace: 2, X: 60, Y: 1, Width: 60, Height: 37},
				{ID: "float", Workspace: 2, Width: 42, Height: 15, IsFloating: true},
			},
		}
		want := push.Windows[1]
		if base < current.DaemonLayout {
			want = current.Windows[1]
		}
		reconcileStale(push, current, nil)
		got := push.Windows[1]
		if got.X != want.X || got.Y != want.Y || got.Width != want.Width || got.Height != want.Height {
			t.Errorf("base %d: moved pane at %d,%d size %dx%d", base, got.X, got.Y, got.Width, got.Height)
		}
		if push.Windows[0].Width != 120 || push.Windows[2].Width != 42 {
			t.Fatal("lost the client sizes for the visible or floating pane")
		}
	}
}
