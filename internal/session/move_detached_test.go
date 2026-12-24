package session

import "testing"

func TestMoveDetachedResizesPane(t *testing.T) {
	d, _ := startTestDaemon(t)
	src, id, _ := twoWindowSession(t, d, "from")
	dst, err := d.manager.CreateSession("dest", &SessionConfig{}, 140, 45)
	if err != nil {
		t.Fatal(err)
	}
	if err = dst.mutateState(func(st *SessionState) error { st.AutoTiling = true; return nil }); err != nil {
		t.Fatal(err)
	}
	w := src.GetState().Windows[0]
	pty := src.GetPTY(w.PTYID)
	if err = pty.Resize(43, 8); err != nil {
		t.Fatal(err)
	}
	if _, err = d.moveWindowToSession(src, dst, id, 1, false); err != nil {
		t.Fatal(err)
	}
	box := dst.layoutBox()
	if cols, rows := pty.Size(); cols != box.W-2 || rows != box.H-2 {
		t.Fatalf("pane %dx%d in %+v", cols, rows, box)
	}
}
