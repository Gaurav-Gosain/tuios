package session

import "testing"

func TestRexPopupBounds(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height string
		sw, sh        int
		want          [4]float64
	}{
		{"the default size, centred", "", "", 100, 50, [4]float64{0.1, 0.2, 0.8, 0.6}},
		{"cells against the session", "40", "10", 80, 40, [4]float64{0.25, 0.375, 0.5, 0.25}},
		{"wider than the session is cut down", "200", "100%", 80, 40, [4]float64{0, 0, 1, 1}},
		{"no session size reads cells as hundredths", "50", "30%", 0, 0, [4]float64{0.25, 0.35, 0.5, 0.3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := popupBounds(&WindowState{PopupWidth: tc.width, PopupHeight: tc.height}, tc.sw, tc.sh)
			for i := range got {
				if d := got[i] - tc.want[i]; d > 1e-9 || d < -1e-9 {
					t.Fatalf("popupBounds = %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestPickPopupHost(t *testing.T) {
	a, b := &Session{}, &Session{}
	shown := map[string]rexPaneKey{
		"block:a1": {a, "w1"},
		"block:a2": {a, "w2"},
		"block:b1": {b, "w9"},
	}
	hosts := []string{"block:a2", "block:a1"}
	none := func(string) bool { return false }
	if got := pickPopupHost(hosts, shown, "w2", none); got != "block:a2" {
		t.Errorf("the block of the focused pane: got %q, want block:a2", got)
	}
	if got := pickPopupHost(hosts, shown, "gone", func(s string) bool { return s == "block:a2" }); got != "block:a2" {
		t.Errorf("the block Rex has focused: got %q, want block:a2", got)
	}
	if got := pickPopupHost(hosts, shown, "", none); got != "block:a1" {
		t.Errorf("any block of the session: got %q, want block:a1", got)
	}
	if got := pickPopupHost(nil, shown, "w9", none); got != "" {
		t.Errorf("no block shows the session: got %q, want none", got)
	}
}

func TestFocusedBeforeSkipsThePopup(t *testing.T) {
	popup := WindowState{ID: "pop", Workspace: 2}
	st := &SessionState{FocusedWindowID: "pop", FocusHistory: map[int][]string{2: {"pop", "w2", "w1"}, 1: {"w7"}}}
	if got := focusedBefore(st, &popup); got != "w2" {
		t.Errorf("focusedBefore = %q, want w2, the pane focused before the popup", got)
	}
	st = &SessionState{FocusedWindowID: "w3"}
	if got := focusedBefore(st, &popup); got != "w3" {
		t.Errorf("focusedBefore with no history = %q, want w3", got)
	}
}

// TestHasPopupViewerFollowsTheRexBridge: with no client attached, a popup has
// a screen only while the Rex bridge is linked to a server with
// session.new_layer and a Rex block shows a pane of the session.
//
// Negative control: make rexDrawsPopups return false. The last two checks
// then fail.
func TestHasPopupViewerFollowsTheRexBridge(t *testing.T) {
	d, sess := newTestDaemonSession(t)
	other, err := d.manager.CreateSession("other", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if d.hasPopupViewer(sess) {
		t.Fatal("no client and no bridge, and the session has a popup viewer")
	}
	sess.addViewer("viewer", "w1", ViewerReport{RexBlock: "block:one"})
	if d.hasPopupViewer(sess) {
		t.Fatal("a Rex block shows the session, and with no bridge it has a popup viewer")
	}
	b := &rexBridge{}
	d.rex.cur.Store(b)
	if d.hasPopupViewer(sess) {
		t.Fatal("the bridge has no server with session.new_layer, and the session has a popup viewer")
	}
	b.layers.Store(true)
	if !d.hasPopupViewer(sess) {
		t.Fatal("the bridge can open layers and a Rex block shows the session, and it has no popup viewer")
	}
	if d.hasPopupViewer(other) {
		t.Fatal("no Rex block shows the other session, and it has a popup viewer")
	}
}
