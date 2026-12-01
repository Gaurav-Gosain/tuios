package tuie2e

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type moveListRow struct {
	ID        string `json:"window_id"`
	Name      string `json:"display_name"`
	Workspace int    `json:"workspace"`
	Minimized bool   `json:"minimized"`
}

func moveListRows(t *testing.T, base, sess string) []moveListRow {
	t.Helper()
	out, err := tuiosCLI(t, base, "list-windows", "--json", "-s", sess)
	if err != nil {
		t.Fatalf("list-windows %s: %v\n%s", sess, err, out)
	}
	var res struct {
		Windows []moveListRow `json:"windows"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("decode list-windows: %v\n%s", err, out)
	}
	return res.Windows
}

func workspaceNameOf(t *testing.T, base, sess string, ws string) string {
	t.Helper()
	out, err := tuiosCLI(t, base, "session-info", "--json", "-s", sess)
	if err != nil {
		t.Fatalf("session-info %s: %v\n%s", sess, err, out)
	}
	var info struct {
		Names map[string]string `json:"workspace_names"`
	}
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		t.Fatalf("decode session-info: %v\n%s", err, out)
	}
	return info.Names[ws]
}

// TestNavigatorMovesAWorkspaceToAnotherSession: marking a named workspace of
// home and pressing p on the header of work appends it to work as a new
// workspace, with its name, and every pane of it, the minimized one too,
// moves. work's own workspace 1 is not touched, and home keeps nothing of it.
// u puts it all back.
//
// How it could pass wrongly, written down first:
//   - A move into work's shown workspace puts the panes in workspace 1 next
//     to work's own pane. The check reads work's list-windows: the three
//     panes must be on workspace 2 and work's own panes alone on 1.
//   - A move of only the panes the tree drew leaves the minimized one in
//     home. The check reads home's list-windows for the three names and
//     wants none left.
//   - The name is read from session-info of work, and from home after the
//     undo, so a move that did not carry it fails.
//   - The preview is read before p is pressed, so a move that never showed
//     where it lands fails first.
//
// NEGATIVE CONTROLS (NEGATIVE_CONTROLS.md, "Move a workspace to another
// session in the navigator").
func TestNavigatorMovesAWorkspaceToAnotherSession(t *testing.T) {
	base, _ := navigatorSessions(t)
	for _, name := range []string{"build1", "build2", "build3"} {
		if o, err := tuiosCLI(t, base, "new-window", name, "-s", "home", "--workspace", "2", "--no-focus"); err != nil {
			t.Fatalf("new-window %s: %v\n%s", name, err, o)
		}
	}
	if o, err := tuiosCLI(t, base, "set-workspace-name", "-s", "home", "2", "Build"); err != nil {
		t.Fatalf("set-workspace-name: %v\n%s", err, o)
	}
	mini := windowIDByName(t, base, "home", "build2")
	if o, err := tuiosCLI(t, base, "call", "set-window", `{"session":"home","window":"`+mini+`","minimized":true}`); err != nil {
		t.Fatalf("minimize: %v\n%s", err, o)
	}

	term := navClient(t, base, nil)
	openNavigator(t, term, "home", "work")
	sendKeys(t, term, "j", "m")
	waitScreen(t, term, "the workspace was not marked", "marked")
	sendKeys(t, term, "j", "j", "j", "j")
	waitScreen(t, term, "the preview never said where it lands", "Move preview", "a new workspace 2 of work", "2/9 ws")
	sendKeys(t, term, "p")

	var inWork []moveListRow
	waitUntil(t, "the five panes never reached work", uiTimeout, func() (bool, string) {
		inWork = moveListRows(t, base, "work")
		return len(inWork) == 5, fmt.Sprint(len(inWork))
	})
	byWS := map[int][]string{}
	for _, w := range inWork {
		byWS[w.Workspace] = append(byWS[w.Workspace], w.Name)
	}
	if len(byWS[1]) != 2 || len(byWS[2]) != 3 {
		t.Fatalf("work holds %v, want its own two panes alone on workspace 1 and the three build panes on workspace 2\n%s", byWS, term.Snapshot())
	}
	for _, w := range moveListRows(t, base, "home") {
		if strings.HasPrefix(w.Name, "build") {
			t.Errorf("%s was left in home", w.Name)
		}
	}
	if got := workspaceNameOf(t, base, "work", "2"); got != "Build" {
		t.Errorf("work's workspace 2 is named %q, want Build", got)
	}
	waitScreen(t, term, "the navigator never said it moved", "Moved:")

	sendKeys(t, term, "u")
	waitUntil(t, "the undo never took the panes out of work", uiTimeout, func() (bool, string) {
		n := len(moveListRows(t, base, "work"))
		return n == 2, fmt.Sprint(n)
	})
	back := 0
	for _, w := range moveListRows(t, base, "home") {
		if strings.HasPrefix(w.Name, "build") && w.Workspace == 2 {
			back++
		}
	}
	if back != 3 {
		t.Errorf("undo put %d build panes back on workspace 2 of home, want 3", back)
	}
	if got := workspaceNameOf(t, base, "home", "2"); got != "Build" {
		t.Errorf("home's workspace 2 is named %q after the undo, want Build", got)
	}
}

// TestNavigatorUndoKeepsTheWorkspaceAfterIt: moving a workspace that has a
// named workspace after it closes the later one up into its number, and the
// undo gives the moved one its place and name back without merging into it.
//
// How it could pass wrongly, written down first:
//   - An undo that puts the panes on workspace 2 by number merges them with
//     the workspace that closed up into 2. The check wants alpha1 and beta1
//     on different workspaces, and their names on those.
//   - A move that clears the source's name by number wipes Beta after the
//     close-up. The check reads home's names after the move.
//
// NEGATIVE CONTROLS (NEGATIVE_CONTROLS.md, "Undo of a workspace that was
// closed up").
func TestNavigatorUndoKeepsTheWorkspaceAfterIt(t *testing.T) {
	base, _ := navigatorSessions(t)
	for _, c := range [][]string{
		{"new-window", "alpha1", "-s", "home", "--workspace", "2", "--no-focus"},
		{"new-window", "beta1", "-s", "home", "--workspace", "3", "--no-focus"},
		{"set-workspace-name", "-s", "home", "2", "Alpha"},
		{"set-workspace-name", "-s", "home", "3", "Beta"},
	} {
		if o, err := tuiosCLI(t, base, c...); err != nil {
			t.Fatalf("%v: %v\n%s", c, err, o)
		}
	}
	term := navClient(t, base, nil)
	openNavigator(t, term, "home", "work")
	sendKeys(t, term, "j", "m")
	waitScreen(t, term, "the workspace was not marked", "marked")
	sendKeys(t, term, "j", "j", "j", "j")
	waitScreen(t, term, "the preview never said where it lands", "Move preview", "a new workspace 2 of work")
	sendKeys(t, term, "p")

	wsOf := func(name string) int {
		for _, w := range moveListRows(t, base, "home") {
			if w.Name == name {
				return w.Workspace
			}
		}
		return 0
	}
	waitUntil(t, "beta1 never closed up into workspace 2 of home", uiTimeout, func() (bool, string) {
		return wsOf("beta1") == 2, fmt.Sprint(wsOf("beta1"))
	})
	if got := workspaceNameOf(t, base, "home", "2"); got != "Beta" {
		t.Errorf("home's workspace 2 is named %q after the move, want Beta", got)
	}

	sendKeys(t, term, "u")
	waitUntil(t, "alpha1 never came back to home", uiTimeout, func() (bool, string) {
		return wsOf("alpha1") != 0, fmt.Sprint(wsOf("alpha1"))
	})
	if a, b := wsOf("alpha1"), wsOf("beta1"); a != 2 || b != 3 {
		t.Errorf("alpha1 is on workspace %d and beta1 on %d, want 2 and 3 with no merge", a, b)
	}
	waitUntil(t, "the names never came back", uiTimeout, func() (bool, string) {
		a, b := workspaceNameOf(t, base, "home", "2"), workspaceNameOf(t, base, "home", "3")
		return a == "Alpha" && b == "Beta", a + "/" + b
	})
}
