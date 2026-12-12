package navigator

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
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

func (f *fakeDaemon) methods() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, x := range f.sent {
		out = append(out, x.method)
	}
	return out
}

func pane(id, title, dir string) proto.Pane {
	return proto.Pane{ID: id, Title: title, Process: title, Shell: "zsh", Dir: dir, Status: proto.Idle}
}

func state() *proto.State {
	web := proto.Session{ID: "web", Name: "web", Workspace: 1, Focus: "w1",
		Panes:      []proto.Pane{pane("w1", "claude", "/src/web"), pane("w2", "go test", "/src/web")},
		Others:     []proto.Pane{{ID: "w3", Title: "logs", Process: "logs", Workspace: 2, Dir: "/var/log"}},
		Minimized:  []proto.Pane{pane("w4", "htop", "/")},
		Workspaces: []proto.Workspace{{N: 1, Panes: 2}, {N: 2, Panes: 1}}}
	web.Panes[0].Status = proto.Waiting
	web.Pane = web.Panes[0]
	api := proto.Session{ID: "api", Name: "api", Workspace: 1, Focus: "a1", Panes: []proto.Pane{pane("a1", "nvim", "/src/api")}}
	api.Pane = api.Panes[0]
	return &proto.State{Viewed: "web", Sessions: []proto.Session{web, api}}
}

func setup(t *testing.T, o Options) (*ui.Tester, *store.Store, *fakeDaemon, *Navigator) {
	t.Helper()
	d := &fakeDaemon{}
	st := store.New(d)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	st.Apply(state())
	n := New(st, o)
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		n.View()
	}, 1200, 800, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	return tt, st, d, n
}

// TestTreeListsEveryPane checks the headings and the panes of every
// workspace, minimized ones too.
func TestTreeListsEveryPane(t *testing.T) {
	tt, _, _, n := setup(t, Options{})
	n.Open("")
	tt.Frame()
	for _, x := range []string{"web", "api", "claude", "go test", "logs", "htop", "nvim", locales.NavPaneCount(4)} {
		if !tt.HasText(x) {
			t.Errorf("no %q in %q", x, tt.Texts())
		}
	}
	if got := n.chosen.Peek(); got != "web/w1" {
		t.Errorf("chose %q, want the focused pane", got)
	}
}

// TestQueryFilters checks that typing keeps the panes that match and drops
// the headings.
func TestQueryFilters(t *testing.T) {
	tt, _, _, n := setup(t, Options{})
	n.Open("")
	tt.Frame()
	tt.Type("nvim")
	tt.Frame()
	if !tt.HasText("nvim") || tt.HasText("claude") || tt.HasText(locales.NavPaneCount(4)) {
		t.Errorf("filter shows %q", tt.Texts())
	}
	if got := n.chosen.Peek(); got != "api/a1" {
		t.Errorf("chose %q, want the only match", got)
	}
	tt.Type("zzz")
	tt.Frame()
	if !tt.HasText(locales.NavNoPanes()) {
		t.Errorf("no empty text in %q", tt.Texts())
	}
}

// TestKeysMoveAndEnterJumps checks the arrow keys, that they skip the
// headings, and that Enter jumps to the pane.
func TestKeysMoveAndEnterJumps(t *testing.T) {
	tt, st, d, n := setup(t, Options{})
	n.Open("")
	tt.Frame()
	var seen []string
	for range 5 {
		tt.Key(0, ui.KeyDown)
		seen = append(seen, n.chosen.Peek())
	}
	if want := []string{"web/w2", "web/w4", "web/w3", "api/a1", "web/w1"}; !slices.Equal(seen, want) {
		t.Errorf("down went %v, want %v", seen, want)
	}
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if n.open.Peek() {
		t.Error("the navigator stays open after Enter")
	}
	if st.Selected.Peek() != "api" || !slices.Contains(d.methods(), "focus") {
		t.Errorf("selected %q, sent %v", st.Selected.Peek(), d.methods())
	}
}

// TestJumpToOtherWorkspaceAndMinimized checks that a pane of another
// workspace shows its workspace, and that a minimized pane comes back.
func TestJumpToOtherWorkspaceAndMinimized(t *testing.T) {
	tt, _, d, n := setup(t, Options{})
	n.Open("web")
	tt.Frame()
	if tt.HasText("nvim") {
		t.Errorf("a pane of another session in a session scope: %q", tt.Texts())
	}
	n.jump(Row{Session: "web", Pane: "w3", Space: 2, Key: "web/w3"})
	if !slices.Contains(d.methods(), "workspace") {
		t.Errorf("no workspace sent: %v", d.methods())
	}
	n.Open("web")
	tt.Frame()
	n.jump(Row{Session: "web", Pane: "w4", Space: 1, Min: true, Key: "web/w4"})
	if !slices.Contains(d.methods(), "arrange") {
		t.Errorf("no restore sent: %v", d.methods())
	}
}

// TestTabChangesTheLayout checks Tab and the cards.
func TestTabChangesTheLayout(t *testing.T) {
	var previews []string
	tt, _, _, n := setup(t, Options{Preview: func(session, pane string) { previews = append(previews, pane) }})
	n.Open("")
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if n.layout.Peek() != config.NavigatorLayoutCards {
		t.Fatalf("layout %q after two tabs", n.layout.Peek())
	}
	if len(previews) < 5 {
		t.Errorf("previews for %v", previews)
	}
	if err := tt.Click("nvim"); err != nil {
		t.Fatal(err)
	}
	if n.open.Peek() {
		t.Error("a card click does not jump")
	}
}

// TestManyPanesCardsCap checks the cap of the cards and the text under
// them.
func TestManyPanesCardsCap(t *testing.T) {
	d := &fakeDaemon{}
	st := store.New(d)
	ps := make([]proto.Pane, 30)
	for i := range ps {
		ps[i] = pane(fmt.Sprintf("p%d", i), fmt.Sprintf("job %d", i), "/")
	}
	st.Apply(&proto.State{Viewed: "s", Sessions: []proto.Session{{ID: "s", Name: "s", Workspace: 1, Panes: ps, Pane: ps[0]}}})
	n := New(st, Options{Layout: func() string { return config.NavigatorLayoutCards }})
	tt := ui.NewTesterWith(func() { theme.Apply(); n.View() }, 1200, 800, ui.TesterOptions{})
	t.Cleanup(tt.Close)
	n.Open("")
	tt.Frame()
	if !tt.HasText(locales.NavMoreCards(30 - CardsMax)) {
		t.Errorf("no more text in %q", tt.Texts())
	}
}
