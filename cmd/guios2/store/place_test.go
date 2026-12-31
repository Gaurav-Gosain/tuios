package store

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type recorder struct{ focus string }

func (r *recorder) Go(method string, args any, _ func(error)) {
	if method == "focus" {
		r.focus = args.(proto.FocusParams).Pane
	}
}

func TestReturnToPane(t *testing.T) {
	path := t.TempDir() + "/selection"
	cmd := &recorder{}
	state := &proto.State{Sessions: []proto.Session{{ID: "a"}, {ID: "b", Workspace: 3, Panes: []proto.Pane{{ID: "x"}, {ID: "y"}}, Focus: "y"}}}
	first := New(cmd)
	first.Remember(path)
	first.ApplyHost("lab", state)
	first.Select("b")
	state.Sessions[1] = proto.Session{ID: "b", Workspace: 1, Focus: "z", Panes: []proto.Pane{{ID: "z"}}, Workspaces: []proto.Workspace{{N: 1, PaneIDs: []string{"z"}}, {N: 3, PaneIDs: []string{"x", "y"}}}}
	next := New(cmd)
	next.Remember(path)
	next.SetHostCommander("lab", cmd)
	next.Apply(&proto.State{Sessions: []proto.Session{{ID: "local"}}})
	if next.Selected.Peek() != "" || next.WaitingHost.Peek() != "lab" {
		t.Fatal("opened a local shell")
	}
	next.ApplyHost("lab", state)
	if next.Selected.Peek() != "" || cmd.focus != "y" {
		t.Fatal("showed the wrong workspace before focus arrived", next.Selected.Peek(), cmd.focus)
	}
	state.Sessions[1] = proto.Session{ID: "b", Workspace: 3, Focus: "y", Panes: []proto.Pane{{ID: "x"}, {ID: "y"}}}
	next.ApplyHost("lab", state)
	if next.Selected.Peek() != "b" || next.Restoring.Peek() {
		t.Fatal(next.Selected.Peek(), cmd.focus)
	}
}

func TestNearestRemainingPane(t *testing.T) {
	p := place{Workspace: 4, Tile: 2, Pane: "gone"}
	s := proto.Session{Workspaces: []proto.Workspace{{N: 1, PaneIDs: []string{"a"}}, {N: 5, PaneIDs: []string{"b", "c"}}}}
	if p.nearest(s) != "c" {
		t.Fatal(p.nearest(s))
	}
}

func TestNameSource(t *testing.T) {
	st := New(nil)
	st.Apply(&proto.State{Sessions: []proto.Session{{ID: "s", Focus: "b", Panes: []proto.Pane{{ID: "a", Dir: "/tmp/one"}, {ID: "b", Dir: "/tmp/two"}}}}})
	st.SetNameSource(proto.NameFolder)
	if st.Session("s").Caption() != "one" {
		t.Fatal(st.Session("s").Caption())
	}
	st.SetNameSource(proto.NameFocused)
	if st.Session("s").Caption() != "two" {
		t.Fatal(st.Session("s").Caption())
	}
}

func TestMissingSelection(t *testing.T) {
	for _, scenario := range []string{"machine", "session", "manual", "offline"} {
		t.Run(scenario, func(t *testing.T) {
			path := t.TempDir() + "/selection"
			first := New(&recorder{})
			first.Remember(path)
			first.ApplyHost("lab", &proto.State{Sessions: []proto.Session{{ID: "a"}, {ID: "b"}, {ID: "c"}}})
			first.Select("b")
			next := New(&recorder{})
			next.Remember(path)
			next.Apply(&proto.State{Sessions: []proto.Session{{ID: "local"}}})
			want := "local"
			switch scenario {
			case "machine":
				next.CheckHosts(map[string]bool{})
			case "manual":
				next.StopWaiting()
				next.ApplyHost("lab", &proto.State{Sessions: []proto.Session{{ID: "b"}}})
			case "session":
				next.ApplyHost("lab", &proto.State{Sessions: []proto.Session{{ID: "a"}, {ID: "c"}}})
				want = "c"
			case "offline":
				next.StopWaiting()
				next.ApplyHost("lab", &proto.State{Sessions: []proto.Session{{ID: "b"}}})
				next.RemoveHost("lab")
				next.Apply(&proto.State{})
				want = ""
			}
			if next.Selected.Peek() != want || next.WaitingHost.Peek() != "" || next.Restoring.Peek() {
				t.Fatal("unexpected selection", next.Selected.Peek(), next.WaitingHost.Peek())
			}
		})
	}
}
