package tuie2e

import (
	"slices"
	"testing"
)

// TestNewWorkspaceTakesTheConfiguredMasterPosition puts the masters of
// workspace 2 on top and closes every pane there. The session closes the gap,
// so the closed workspace moves to the last number, and each later close of a
// lower workspace moves it one number down. It kept its master layout, so
// after enough closes a new workspace landed on it and put the masters on top
// whatever the configured position was. Here workspace 2 is opened and closed
// until the old number reaches 2 again, then three panes open there and take
// the configured master on the left.
func TestNewWorkspaceTakesTheConfiguredMasterPosition(t *testing.T) {
	base := t.TempDir()
	const sess = "mgw"
	term := masterSession(t, base, sess, "", 1)
	home := waitForSettledGeometryIn(t, base, sess, 1)[0].ID
	cli := func(args ...string) {
		t.Helper()
		if out, err := tuiosCLI(t, base, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	others := func(rects []winRect) []winRect {
		return slices.DeleteFunc(slices.Clone(rects), func(r winRect) bool { return r.ID == home })
	}
	open := func(n int) []string {
		t.Helper()
		cli("run-command", "-s", sess, "SwitchWorkspace", "2")
		for i := 2; i <= n+1; i++ {
			cli("run-command", "-s", sess, "NewWindow")
			waitForSettledGeometryIn(t, base, sess, i)
		}
		var ids []string
		for _, r := range others(waitForSettledGeometryIn(t, base, sess, n+1)) {
			ids = append(ids, r.ID)
		}
		return ids
	}
	closeAll := func(ids []string) {
		t.Helper()
		for _, id := range ids {
			cli("close-window", "-s", sess, id)
		}
		waitForSettledGeometryIn(t, base, sess, 1)
	}

	ids := open(3)
	cli("set-layout", "-s", sess, "--master-position", "top")
	waitForShape(t, base, sess, 4, "workspace 2 with the masters on top", func(rects []winRect) error {
		return masterShape("top", 1)(others(rects))
	})
	closeAll(ids)
	for range 7 {
		closeAll(open(1))
	}

	open(3)
	rects := waitForShape(t, base, sess, 4, "three new panes on workspace 2", func(rects []winRect) error {
		return masterShape("left", 1)(others(rects))
	})
	saveArtifact(t, term, artifactDir(t), "new-workspace-left")
	t.Logf("workspace 2:\n%s%s", describeRects(rects), term.Snapshot())
}
