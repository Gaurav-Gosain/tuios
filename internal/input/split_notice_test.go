package input

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

func checkSplitNotice(t *testing.T, o *app.OS, action, want string) {
	t.Helper()
	before := len(o.Windows)
	o.DismissNotifications()
	handled, _ := RunActionByName(action, o)
	if !handled || len(o.Windows) != before || len(o.Notifications) != 1 || lastNote(o) != want {
		t.Errorf("%s: got %d panes and %q, want %d panes and only %q", action, len(o.Windows), lastNote(o), before, want)
	}
}

func TestSplitNeedsAPaneAndTiling(t *testing.T) {
	empty := testOS()
	empty.AutoTiling = true
	floating := testOS(testPane(t, "editor", 0, 0, 70, 20, 1))
	for _, action := range []string{"split_vertical", "split_horizontal", "split_ssh_vertical", "split_ssh_horizontal", "smart_split"} {
		checkSplitNotice(t, empty, action, "Open a pane.")
		checkSplitNotice(t, floating, action, "Turn on tiling.")
	}
}

func TestSplitShowsWhyThePaneDidNotSplit(t *testing.T) {
	o := isoOS(t, 1)
	o.Width, o.Height = 36, 9
	buildTree(o, func(leaf func(int) *layout.TileNode) *layout.TileNode { return leaf(1) })
	if o.SplitRefusal(layout.PreselectionRight) == nil || o.SplitRefusal(layout.PreselectionDown) == nil {
		t.Fatal("the test pane must be too small in both directions")
	}
	for _, prefix := range []string{"split_", "split_ssh_"} {
		checkSplitNotice(t, o, prefix+"vertical", "Widen the pane.")
		checkSplitNotice(t, o, prefix+"horizontal", "Add more rows.")
	}

	o.DismissNotifications()
	o.ShowNotification("Build complete.", "info", o.Settings.NotificationDuration)
	RunActionByName("split_vertical", o)
	RunActionByName("split_vertical", o)
	RunActionByName("split_horizontal", o)
	if len(o.Notifications) != 2 || o.Notifications[0].Message != "Build complete." || lastNote(o) != "Add more rows." {
		t.Errorf("retry should replace only the split hint, got %v", o.Notifications)
	}
}
