package session

import "testing"

// TestAPushThatDidNotSwitchTilingKeepsThePeersSwitch pins the daemon half of
// SessionState.TilingUnmoved. Client a turns tiling on. Client b pushes for a
// reason of its own before a's switch reached it, so its push still says
// tiling is off. The session keeps a's switch and answers b. In e2e/tui,
// TestTwoClientsAgreeOnTilingAndFloat lost a's switch this way about one run
// in ten under load: b refused a's broadcast as older than its own push, and
// both clients ended with tiling off.
func TestAPushThatDidNotSwitchTilingKeepsThePeersSwitch(t *testing.T) {
	sess := newTestSession(t)
	state := func(origin string, tiling bool, mode string) *SessionState {
		return &SessionState{
			Windows: []WindowState{
				{ID: "w-alpha", Workspace: 1},
				{ID: "w-bravo", Workspace: 1},
			},
			CurrentWorkspace: 1,
			FocusedWindowID:  "w-alpha",
			AutoTiling:       tiling,
			LayoutMode:       mode,
			PushOrigin:       origin,
		}
	}
	tilingOf := func() (bool, string) {
		st := sess.GetState()
		return st.AutoTiling, st.LayoutMode
	}

	sess.UpdateState(state("b", false, "bsp"))
	sess.UpdateState(state("a", true, "bsp"))

	stale := state("b", false, "bsp")
	stale.TilingUnmoved = true
	if sess.UpdateState(stale) {
		t.Error("a push whose stale tiling mode was replaced was accepted as sent, so its client is not told")
	}
	if on, mode := tilingOf(); !on || mode != "bsp" {
		t.Errorf("after b's push that did not switch tiling, the session has tiling %v in %q, want a's switch: on in bsp", on, mode)
	}

	// The positive half: b switching tiling itself is taken as sent.
	if !sess.UpdateState(state("b", false, "bsp")) {
		t.Error("a push that switched tiling was not accepted")
	}
	if on, _ := tilingOf(); on {
		t.Error("after b turned tiling off, the session still has it on")
	}
}
