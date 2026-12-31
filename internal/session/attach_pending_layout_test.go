package session

import "testing"

func TestAttachCannotReplayPreviousLayout(t *testing.T) {
	c := new(TUIClient)
	c.noteAttached(&AttachedPayload{SessionID: "first", Generation: 1})
	c.pendingStateSync = &StateSyncPayload{State: &SessionState{SnapshotSeq: 17}}
	c.pendingSessionResize = &SessionResizePayload{Width: 48, Height: 12, Generation: 2}
	c.noteAttached(&AttachedPayload{SessionID: "second", Generation: 1})
	c.OnStateSync(func(s *SessionState, _, _ string) { t.Errorf("previous snapshot %d", s.SnapshotSeq) })
	c.OnSessionResize(func(w, h, n int, r LayoutReserve) { t.Errorf("previous size %dx%d", w, h) })
	c.OnSessionResize(nil)
	c.pendingSessionResize = &SessionResizePayload{Width: 110, Height: 30, Generation: 2}
	got := 0
	c.OnSessionResize(func(w, h, n int, r LayoutReserve) { got = w })
	if got != 110 {
		t.Fatalf("new session lost its own resize: %d", got)
	}
}
