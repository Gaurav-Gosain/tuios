package tuie2e

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestWorkspaceTabFollowsPaneTitle (issue #2090): with {title} in
// appearance.dock_workspace_tab_format, a workspace tab shows the title of
// its active pane and follows it, as tmux's automatic-rename does.
//
// How this could pass wrongly, written down first:
//   - The title could reach only a pane the client streams. The pane that
//     sets its title sits on workspace 2 while the client shows 1, so the
//     title has to come from the daemon's listing, and a frame has to be
//     drawn for it with nothing else on screen moving.
//   - The tab could keep the first title it saw. The title changes twice,
//     and the old one must leave the tab.
//   - The pane's title bar shows the same words, so only the dock's own
//     cells are read (dockCellOK).
//   - An empty title could leave a dangling separator or an empty tab. The
//     title is cleared, and the tab must read its number alone.
//
// Then the format turns to "{index} {label}" with a save on disk, and the
// same panes check {label}: the workspace's name, else its pane's OSC 1 name,
// else its pane's title, else nothing so the number stands alone.
//   - The label could take the title over the OSC 1 name. The far pane has a
//     title when OSC 1 arrives, and the title must leave the tab. A newer
//     title after it must not come back.
//   - A pane's OSC 1 name could beat a name the person gave the pane, or a
//     pane name could beat the workspace's. The pane is renamed, then the
//     workspace, and each time the name before leaves the tab.
//   - The label could stop at the stored name. Clearing it must give the
//     pane's name back.
//   - Clearing a name could leave it behind. The pane's name, its OSC 1 name
//     and its title are cleared in turn, and the tab must step back to the
//     OSC 1 name, the title and then the number alone, with no dangling
//     separator.
//
// Negative controls: with workspaceTabTitle returning nothing, the first wait
// fails with no title on the tab. The {label} controls are listed with it.
// The runs are in NEGATIVE_CONTROLS.md.
func TestWorkspaceTabFollowsPaneTitle(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\ndock_workspace_tab_format = \"{index} {title}\"\n")
	term := startHome(t, base, wsIconSession)
	if out, err := tuiosCLI(t, base, "new-window", "--session", wsIconSession, "--workspace", "2", "--no-focus"); err != nil {
		t.Fatalf("new-window on 2: %v\n%s", err, out)
	}
	waitPanesOn(t, term, base, wsIconSession, 2, 1, "the pane on workspace 2")
	var home, far string
	for _, r := range iconRows(t, base) {
		switch r.Workspace {
		case 1:
			home = r.ID
		case 2:
			far = r.ID
		}
	}
	if home == "" || far == "" {
		t.Fatalf("panes home=%q far=%q, want one on each workspace: %+v", home, far, iconRows(t, base))
	}

	sendIconPane(t, base, far, `printf '\033]2;farone\007'`)
	waitIconRow(t, term, base, far, "list-windows carries the title", func(r iconRow) bool { return r.Title == "farone" })
	waitIconDock(t, term, "ASSERTION: workspace 2's tab shows its pane's title", func(s tuitest.Screen) bool { return dockCellOK(s, "2 farone") })
	if ws := currentWorkspace(t, base, wsIconSession); ws != 1 {
		t.Fatalf("the session shows workspace %d, want 1: the title must come from a pane not in view", ws)
	}

	sendIconPane(t, base, far, `printf '\033]2;fartwo\007'`)
	waitIconDock(t, term, "ASSERTION: workspace 2's tab follows the new title", func(s tuitest.Screen) bool {
		return dockCellOK(s, "2 fartwo") && !dockCellOK(s, "farone")
	})

	sendIconPane(t, base, home, `printf '\033]2;homeone\007'`)
	waitIconDock(t, term, "ASSERTION: workspace 1's tab shows the focused pane's title", func(s tuitest.Screen) bool { return dockCellOK(s, "1 homeone") })
	saveFrame(t, term, "workspace-tab-title")

	sendIconPane(t, base, far, `printf '\033]2;\007'`)
	waitIconDock(t, term, "ASSERTION: an empty title leaves the tab its number", func(s tuitest.Screen) bool {
		return !dockCellOK(s, "fartwo") && dockCellOK(s, "2")
	})
	saveFrame(t, term, "workspace-tab-title-cleared")

	// {label}: the same panes through the other placeholder.
	saveConfigLikeAnEditor(t, base, "[appearance]\ndock_workspace_tab_format = \"{index} {label}\"\n")

	// An unnamed workspace with no OSC 1 name: the label is the title, from a
	// pane out of view.
	sendIconPane(t, base, far, `printf '\033]2;farthree\007'`)
	waitIconDock(t, term, "ASSERTION: {label} on an unnamed workspace shows its pane's title", func(s tuitest.Screen) bool { return dockCellOK(s, "2 farthree") })
	waitIconDock(t, term, "ASSERTION: {label} on the workspace in view shows the focused pane's title", func(s tuitest.Screen) bool { return dockCellOK(s, "1 homeone") })

	// The OSC 1 name beats the title.
	sendIconPane(t, base, far, `printf '\033]1;farlabel\007'`)
	waitIconDock(t, term, "ASSERTION: {label} shows the OSC 1 name over the title", func(s tuitest.Screen) bool {
		return dockCellOK(s, "2 farlabel") && !dockCellOK(s, "farthree")
	})
	saveFrame(t, term, "workspace-tab-label-osc1")
	sendIconPane(t, base, far, `printf '\033]2;farfour\007'`)
	waitIconRow(t, term, base, far, "list-windows carries the newer title", func(r iconRow) bool { return r.Title == "farfour" && r.IconName == "farlabel" })
	stayTrue(t, "a newer title leaves the OSC 1 name on the tab", time.Second, func() (bool, string) {
		s := term.Screen()
		return dockCellOK(s, "2 farlabel") && !dockCellOK(s, "farfour"), term.Snapshot()
	})

	// A name given to the pane beats its OSC 1 name.
	if out, err := tuiosCLI(t, base, "set-window", "-s", wsIconSession, "-w", far, "--name", "farpane"); err != nil {
		t.Fatalf("name the far pane: %v\n%s", err, out)
	}
	waitIconDock(t, term, "ASSERTION: {label} shows the pane's given name over its OSC 1 name", func(s tuitest.Screen) bool {
		return dockCellOK(s, "2 farpane") && !dockCellOK(s, "farlabel")
	})

	// The workspace's name beats them all, and clearing it gives the pane's
	// name back.
	if out, err := tuiosCLI(t, base, "set-workspace-name", "-s", wsIconSession, "2", "api"); err != nil {
		t.Fatalf("name workspace 2: %v\n%s", err, out)
	}
	waitIconDock(t, term, "ASSERTION: {label} shows the workspace's name over the pane's", func(s tuitest.Screen) bool {
		return dockCellOK(s, "2 api") && !dockCellOK(s, "farpane")
	})
	saveFrame(t, term, "workspace-tab-label-named")
	if out, err := tuiosCLI(t, base, "set-workspace-name", "-s", wsIconSession, "2"); err != nil {
		t.Fatalf("clear workspace 2's name: %v\n%s", err, out)
	}
	waitIconDock(t, term, "ASSERTION: clearing the workspace's name gives {label} the pane's name back", func(s tuitest.Screen) bool {
		return dockCellOK(s, "2 farpane") && !dockCellOK(s, "2 api")
	})

	// With the pane's name cleared the OSC 1 name is back, with that cleared
	// the title, and with no title the number stands alone.
	if out, err := tuiosCLI(t, base, "set-window", "-s", wsIconSession, "-w", far, "--name", ""); err != nil {
		t.Fatalf("clear the far pane's name: %v\n%s", err, out)
	}
	waitIconDock(t, term, "ASSERTION: clearing the pane's name gives {label} the OSC 1 name back", func(s tuitest.Screen) bool {
		return dockCellOK(s, "2 farlabel") && !dockCellOK(s, "farpane")
	})
	sendIconPane(t, base, far, `printf '\033]1;\007'`)
	waitIconDock(t, term, "ASSERTION: clearing the OSC 1 name gives {label} the title back", func(s tuitest.Screen) bool {
		return dockCellOK(s, "2 farfour") && !dockCellOK(s, "farlabel")
	})
	sendIconPane(t, base, far, `printf '\033]2;\007'`)
	waitIconDock(t, term, "ASSERTION: an empty {label} leaves the tab its number", func(s tuitest.Screen) bool {
		return !dockCellOK(s, "farfour") && dockCellOK(s, "2") && dockCellOK(s, "1 homeone")
	})
	saveFrame(t, term, "workspace-tab-label-cleared")
}
