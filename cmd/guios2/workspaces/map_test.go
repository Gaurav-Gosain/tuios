package workspaces

import (
	"testing"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestMapCellsFollowsLayoutTree(t *testing.T) {
	w := proto.Workspace{
		N:       1,
		Name:    "Build",
		Panes:   3,
		PaneIDs: []string{"a", "b", "c"},
		Focus:   "a",
		PaneStatus: map[string]proto.Status{
			"a": proto.Idle,
			"b": proto.Working,
			"c": proto.Waiting,
		},
		Layout: &proto.Layout{
			Row:   true,
			Ratio: 0.55,
			A:     &proto.Layout{Pane: "a"},
			B:     &proto.Layout{Row: false, Ratio: 0.5, A: &proto.Layout{Pane: "b"}, B: &proto.Layout{Pane: "c"}},
		},
	}
	cells := MapCells(w, MapWidth, MapHeight)
	if len(cells) != 3 {
		t.Fatalf("got %d cells, want 3", len(cells))
	}
	if !cells[0].Focused || cells[1].Status != proto.Working || cells[2].Status != proto.Waiting {
		t.Fatalf("unexpected cell states: %+v", cells)
	}
	if !(cells[0].Rect.X < cells[1].Rect.X && cells[1].Rect.Y < cells[2].Rect.Y) {
		t.Fatalf("cells do not match split geometry: %+v", cells)
	}
}

func TestSidebarSectionShowsWorkspaceMapsAndSwitches(t *testing.T) {
	d := &fakeDaemon{}
	st := store.New(d)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	p1 := proto.Pane{ID: "p1", Title: "Shell", Status: proto.Idle}
	p2 := proto.Pane{ID: "p2", Title: "Server", Status: proto.Idle}
	ws := []proto.Workspace{
		{
			N: 1, Name: "Build", Panes: 2, PaneIDs: []string{"p1", "p2"}, Focus: "p1",
			Layout: &proto.Layout{Row: true, Ratio: 0.5, A: &proto.Layout{Pane: "p1"}, B: &proto.Layout{Pane: "p2"}},
		},
		{N: 2, Name: "Preview", Panes: 1, PaneIDs: []string{"p3"}},
	}
	st.Apply(&proto.State{
		Viewed: "s0",
		Sessions: []proto.Session{{
			ID: "s0", Name: "Rillmap", Workspace: 1, Workspaces: ws,
			Panes: []proto.Pane{p1, p2}, Pane: p1, Focus: "p1",
			Layout: ws[0].Layout,
		}},
	})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Column().Style(s.Width(theme.SidebarWidth), s.Padding(8)).Children(func() {
			SidebarSection(st, Options{})
		})
	}, 320, 400, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	for _, want := range []string{"Workspaces", "Build", "2 panes", "Preview", "1 pane"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Workspace Preview"); err != nil {
		t.Fatal(err)
	}
	p, ok := d.last("workspace")
	if !ok || p.(proto.WorkspaceParams).Workspace != 2 {
		t.Fatalf("sent %v, want workspace 2", p)
	}
}
