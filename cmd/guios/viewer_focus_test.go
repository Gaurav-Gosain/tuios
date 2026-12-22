package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestViewerOwnsKeys(t *testing.T) {
	for _, kind := range []string{sideFiles, sideChanges} {
		a := &App{hosts: []*host{{}}, selected: "s", loaded: true}
		a.st.Sessions = []proto.Session{{ID: "s", Workspace: 2, Focus: "right", Panes: []proto.Pane{{ID: "left"}, {ID: "right"}}}}
		s := a.session("s")
		a.openView(s, kind, nil)
		a.focusViewer()
		if got := a.keyTarget(); got.pane != "" || a.targetRef(got) != a.paneRef("side-card") {
			t.Errorf("%s: keys go to %v", kind, got)
		}
		a.keepKey(heldKey{text: "echo hidden"})
		a.replayKeys(a.keyTarget())
		if len(a.early["right"]) != 0 {
			t.Errorf("%s: replay reached the covered pane", kind)
		}
		s.Workspace = 1
		if a.viewOf(s) != nil {
			t.Errorf("%s: viewer followed the session to workspace 1", kind)
		}
		s.Workspace = 2
		a.closeView(s)
		if got := a.keyTarget().pane; got != "right" {
			t.Errorf("%s: restored %q", kind, got)
		}
	}
}

func TestViewerTakesFocusFromTerminal(t *testing.T) {
	a := &App{hosts: []*host{{}}, selected: "s", loaded: true}
	a.st.Sessions = []proto.Session{{ID: "s", Workspace: 1, Focus: "p", Panes: []proto.Pane{{ID: "p"}}}}
	s := a.session("s")
	a.openView(s, sideFiles, &fileView{path: "test", rel: "test", look: &fileLook{}})
	a.focusViewer()
	tt := ui.NewTester(func(c *ui.Context) {
		a.keyOwnerView(c)
		ui.Box(c.Key("term")).Focusable().Bind(a.paneRef("p")).Focus()
		a.viewerCard(c, paletteFor(c), s, a.viewOf(s), 300)
	}, 560, 620)
	tt.Frame()
	if !a.side.focused {
		t.Error("viewer lost focus to the covered terminal")
	}
}

func TestViewerExposedPane(t *testing.T) {
	a := &App{hosts: []*host{{}}, selected: "s", loaded: true}
	a.st.Sessions = []proto.Session{{ID: "s", Workspace: 1, Focus: "right", Panes: []proto.Pane{{ID: "left"}, {ID: "right"}}}}
	s := a.session("s")
	a.side.rowW = 800
	a.cardBox = map[string]ui.Rect{"left": {W: 400}, "right": {X: 400, W: 400}}
	a.openView(s, sideFiles, nil)
	if !a.ownText("right", ui.InputEvent{Text: "echo"}) || !a.ownKey("right", ui.InputEvent{Key: ui.KeyEnter}) {
		t.Fatal("input reached the covered terminal")
	}
	a.setFocus(s, "left")
	if got := a.keyTarget().pane; got != "left" {
		t.Fatalf("visible pane did not take focus: %q", got)
	}
	a.side.rowW = 300
	if !a.keyTarget().viewer || !a.ownText("left", ui.InputEvent{Text: "echo"}) {
		t.Fatal("resizing left focus on a covered pane")
	}
}

func TestOpenBrowserLeavesAgents(t *testing.T) {
	a := &App{hosts: []*host{{}}, selected: "s", loaded: true}
	a.st.Sessions = []proto.Session{{ID: "s", Workspace: 1, Focus: "web", Panes: []proto.Pane{{ID: "web", URL: proto.BlankURL}}}}
	a.webs = map[string]*webEntry{"web": {}}
	a.ck.open = true
	a.openBrowser("")
	if a.ck.open || !a.webs["web"].focusAddress {
		t.Fatal("opening a browser must reveal its address field and move focus out of Agents")
	}
}

func TestNewTerminalLeavesAgents(t *testing.T) {
	for _, action := range []string{"pane.new", "pane.split.right", "pane.split.down", "gui_split_root_right", "gui_split_root_down", "session.new", "session.newHome"} {
		a := &App{hosts: []*host{{}}, selected: "s", loaded: true}
		a.st.Sessions = []proto.Session{{ID: "s", Workspace: 1, Focus: "p", Panes: []proto.Pane{{ID: "p", Cols: 100, Rows: 30}}}}
		a.ck.open = true
		a.run(action, nil)
		if a.ck.open {
			t.Errorf("%s left the terminal behind Agents", action)
		}
	}
}

func TestSplitLeavesPreview(t *testing.T) {
	a := &App{hosts: []*host{{}}, selected: "s", loaded: true}
	a.st.Sessions = []proto.Session{{ID: "s", Workspace: 1, Focus: "p", Panes: []proto.Pane{{ID: "p", Cols: 100, Rows: 30}}}}
	s := a.session("s")
	a.openView(s, sideFiles, &fileView{path: "notes"})
	a.focusViewer()
	a.run("pane.split.down", nil)
	if a.viewOf(s) != nil || a.keyTarget().viewer {
		t.Fatal("preview kept the keyboard")
	}
}
