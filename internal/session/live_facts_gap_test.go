package session

import (
	"fmt"
	"testing"
	"time"
)

// TestLiveFactsPushesKeepTheGap: a pane that flips its OSC 1 name in a loop
// pushes the session's state at most once per liveFactsPushGap, and the clients
// still get the last name.
func TestLiveFactsPushesKeepTheGap(t *testing.T) {
	sess := newTestSessionWithWindow(t)
	win := sess.GetState().Windows[0]
	p := sess.GetPTY(win.PTYID)
	if p == nil {
		t.Fatal("the window has no PTY")
	}
	delivered := recordStateSink(sess)
	start := time.Now()
	flips := 0
	for time.Since(start) < 5*liveFactsPushGap {
		tailShownWrite(p, fmt.Sprintf("\x1b]1;name%d\a", flips))
		flips++
		time.Sleep(time.Millisecond)
	}
	last := fmt.Sprintf("name%d", flips-1)
	eventually(t, "the client receives the last name", 2*time.Second, func() bool {
		got := delivered()
		return len(got) != 0 && got[len(got)-1].IconNames[win.ID] == last
	})
	pushes := len(delivered())
	limit := int(time.Since(start)/liveFactsPushGap) + 3
	t.Logf("%d flips, %d pushes, limit %d", flips, pushes, limit)
	if pushes > limit {
		t.Fatalf("%d OSC 1 flips pushed the state %d times, more than %d", flips, pushes, limit)
	}
}
