package workspaces

import (
	"slices"
	"sync"
	"testing"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type sent struct {
	method string
	params any
}

type fakeDaemon struct {
	mu   sync.Mutex
	sent []sent
}

func (f *fakeDaemon) Go(method string, params any, fn func(error)) {
	f.mu.Lock()
	f.sent = append(f.sent, sent{method, params})
	f.mu.Unlock()
	if fn != nil {
		fn(nil)
	}
}

func (f *fakeDaemon) last(method string) (any, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, x := range slices.Backward(f.sent) {
		if x.method == method {
			return x.params, true
		}
	}
	return nil, false
}

type move struct {
	session, pane string
	n             int
}

func setup(t *testing.T, ws ...proto.Workspace) (*ui.Tester, *store.Store, *fakeDaemon, *[]move) {
	t.Helper()
	d := &fakeDaemon{}
	st := store.New(d)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	p := proto.Pane{ID: "a", Title: "claude", Status: proto.Idle}
	st.Apply(&proto.State{Viewed: "s0", Sessions: []proto.Session{{ID: "s0", Name: "web", Workspace: 1, Workspaces: ws,
		Panes: []proto.Pane{p}, Pane: p, Focus: "a"}}})
	var moves []move
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		ui.Row().Style(s.Padding(10)).Children(func() {
			Control(st, Options{MovePane: func(session, pane string, n int) { moves = append(moves, move{session, pane, n}) }})
		})
	}, 600, 80, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	t.Cleanup(func() {
		if w := tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("writes in owned scopes: %v", w)
		}
		if e := tt.StaticEffects(); len(e) > 0 {
			t.Errorf("effects that follow nothing: %v", e)
		}
	})
	return tt, st, d, &moves
}

func two() []proto.Workspace {
	return []proto.Workspace{{N: 1, Panes: 1}, {N: 2, Panes: 2, Name: "logs", Minimized: 1}}
}

// TestShowsNamesAndMinimizedPanes checks that a pill shows the name, else
// the number, and the count of minimized panes.
func TestShowsNamesAndMinimizedPanes(t *testing.T) {
	tt, _, _, _ := setup(t, two()...)
	for _, x := range []string{"1", "logs", "−1"} {
		if !tt.HasExactText(x) {
			t.Errorf("no %q in %q", x, tt.Texts())
		}
	}
}

// TestClickShowsTheWorkspace checks that a pill click sends the workspace.
func TestClickShowsTheWorkspace(t *testing.T) {
	tt, _, d, _ := setup(t, two()...)
	if err := tt.Click("logs"); err != nil {
		t.Fatal(err)
	}
	p, ok := d.last("workspace")
	if !ok || p.(proto.WorkspaceParams).Workspace != 2 {
		t.Fatalf("sent %v", p)
	}
}

// TestNewShowsTheFirstFreeWorkspace checks that the new button skips taken
// workspaces.
func TestNewShowsTheFirstFreeWorkspace(t *testing.T) {
	tt, _, d, _ := setup(t, proto.Workspace{N: 1, Panes: 1}, proto.Workspace{N: 2, Panes: 1}, proto.Workspace{N: 4, Panes: 1})
	if err := tt.Click("New workspace"); err != nil {
		t.Fatal(err)
	}
	p, ok := d.last("workspace")
	if !ok || p.(proto.WorkspaceParams).Workspace != 3 {
		t.Fatalf("sent %v", p)
	}
}

// TestRenameFromTheMenu checks that the rename item opens an input and
// that enter sends the name.
func TestRenameFromTheMenu(t *testing.T) {
	tt, st, d, _ := setup(t, two()...)
	if err := tt.RightClick("1"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Rename"); err != nil {
		t.Fatal(err)
	}
	tt.Type("api")
	tt.Key(0, ui.KeyEnter)
	p, ok := d.last("workspace.rename")
	if !ok || p.(proto.NameWorkspaceParams) != (proto.NameWorkspaceParams{Session: "s0", Workspace: 1, Name: "api"}) {
		t.Fatalf("sent %v", p)
	}
	if !tt.HasExactText("api") || Name(st.Session("s0").Workspaces.Peek()[0]) != "api" {
		t.Errorf("no new name in %q", tt.Texts())
	}
}

// TestMovePaneFromTheMenu checks that the menu of another workspace moves
// the focused pane there.
func TestMovePaneFromTheMenu(t *testing.T) {
	tt, _, _, moves := setup(t, two()...)
	if err := tt.RightClick("logs"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Move pane to workspace"); err != nil {
		t.Fatal(err)
	}
	if want := []move{{"s0", "a", 2}}; !slices.Equal(*moves, want) {
		t.Fatalf("moves %v, want %v", *moves, want)
	}
}

// TestStatusChangeRepaintsOnlyTheDot checks that a status change makes
// only the dot.
func TestStatusChangeRepaintsOnlyTheDot(t *testing.T) {
	tt, st, _, _ := setup(t, two()...)
	sess := st.Session("s0")
	before := tt.Stats()
	ws := two()
	ws[1].Status = proto.Waiting
	sess.Workspaces.Set(ws)
	tt.Advance(0)
	if d := tt.Stats().Made - before.Made; d > 1 {
		t.Errorf("made %d nodes for a status change", d)
	}
	ws = slices.Clone(ws)
	ws[1].Status = proto.Failed
	before = tt.Stats()
	sess.Workspaces.Set(ws)
	tt.Advance(0)
	if d := tt.Stats().Made - before.Made; d != 0 {
		t.Errorf("made %d nodes for a colour change", d)
	}
}

func TestFree(t *testing.T) {
	cases := []struct {
		ws    []proto.Workspace
		shown int
		want  int
	}{
		{nil, 1, 2},
		{[]proto.Workspace{{N: 1, Panes: 1}, {N: 2}}, 1, 2},
		{[]proto.Workspace{{N: 1, Panes: 1}, {N: 2, Panes: 1}}, 1, 3},
	}
	for _, c := range cases {
		if got := Free(c.ws, c.shown); got != c.want {
			t.Errorf("Free(%v, %d) = %d, want %d", c.ws, c.shown, got, c.want)
		}
	}
	var all []proto.Workspace
	for n := 1; n <= Max; n++ {
		all = append(all, proto.Workspace{N: n, Panes: 1})
	}
	if got := Free(all, 1); got != 0 {
		t.Errorf("Free(all) = %d", got)
	}
}
