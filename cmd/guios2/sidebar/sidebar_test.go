package sidebar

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

func pane(id, title string) proto.Pane {
	return proto.Pane{ID: id, Title: title, Process: title, Shell: "zsh", Dir: "/src/" + id, Status: proto.Idle}
}

func state(n int) *proto.State {
	st := &proto.State{}
	for i := range n {
		id := fmt.Sprintf("s%d", i)
		ss := proto.Session{ID: id, Name: fmt.Sprintf("session %d", i), Project: "devbox", Workspace: 1}
		if i == 0 {
			ss.Panes = []proto.Pane{pane("a", "auth refresh"), pane("b", "go test"), pane("c", "tail logs")}
			ss.Layout = &proto.Layout{Row: true, Ratio: 0.5, A: &proto.Layout{Pane: "a"},
				B: &proto.Layout{Ratio: 0.5, A: &proto.Layout{Pane: "b"}, B: &proto.Layout{Pane: "c"}}}
			ss.Focus = "a"
		} else {
			ss.Panes = []proto.Pane{pane(id+"p", "shell "+id)}
			ss.Focus = id + "p"
		}
		ss.Pane = ss.Panes[0]
		st.Sessions = append(st.Sessions, ss)
	}
	st.Viewed = "s0"
	return st
}

func setup(t *testing.T, n int) (*ui.Tester, *store.Store, *fakeDaemon, *Sidebar) {
	t.Helper()
	d := &fakeDaemon{}
	st := store.New(d)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	st.Apply(state(n))
	sb := New(st, Options{Machine: "devbox"})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		ui.Column().Style(s.Width(theme.SidebarWidth), s.Height(s.Fill), s.Padding(52, 8, 8, 8)).Children(func() {
			sb.View(st)
		})
	}, 600, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	t.Cleanup(func() {
		if w := tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("writes in owned scopes: %v", w)
		}
		if e := tt.StaticEffects(); len(e) > 0 {
			t.Errorf("effects that follow nothing: %v", e)
		}
	})
	return tt, st, d, sb
}

func diff(a, b ui.Stats) ui.Stats {
	return ui.Stats{Frames: b.Frames - a.Frames, Made: b.Made - a.Made, Measured: b.Measured - a.Measured,
		Arranged: b.Arranged - a.Arranged, Shaped: b.Shaped - a.Shaped, Painted: b.Painted - a.Painted,
		Bindings: b.Bindings - a.Bindings, Restyled: b.Restyled - a.Restyled}
}

func TestShowsSessionsAndTheShownSessionsPanes(t *testing.T) {
	tt, st, _, _ := setup(t, 5)
	for _, x := range []string{"Search", "Files", "Sessions", "session 0", "session 4", "auth refresh", "go test", "tail logs", "devbox"} {
		if !tt.HasText(x) {
			t.Errorf("no %q in %q", x, tt.Texts())
		}
	}
	for _, empty := range []string{"Inbox", "Agents", "Review"} {
		if tt.HasText(empty) {
			t.Errorf("%q should stay hidden when empty: %q", empty, tt.Texts())
		}
	}
	if tt.HasText("shell s1") {
		t.Errorf("a session the stage does not show lists its panes")
	}
	st.Select("s1")
	tt.Frame()
	if !tt.HasText("shell s1") || tt.HasText("auth refresh") {
		t.Errorf("the pane rows did not follow the shown session: %q", tt.Texts())
	}
	a, _ := tt.Find("session 0")
	b, _ := tt.Find("session 1")
	if b.Y-a.Y < SessionRow {
		t.Errorf("rows overlap: %v %v", a, b)
	}
}

func rowsMade(t *testing.T, tt *ui.Tester, st *store.Store, n int) int {
	t.Helper()
	s2 := state(n)
	extra := proto.Session{ID: "new", Name: "new session", Project: "devbox", Workspace: 1, Panes: []proto.Pane{pane("np", "shell new")}}
	extra.Pane = extra.Panes[0]
	s2.Sessions = slices.Insert(s2.Sessions, 1, extra)
	before := tt.Stats()
	st.Apply(s2)
	tt.Frame()
	made := diff(before, tt.Stats()).Made
	st.Apply(state(n))
	tt.Frame()
	if made == 0 {
		t.Fatal("a new session made no nodes")
	}
	return made
}

func TestFiftySessionsScrollWithoutRebuildingRows(t *testing.T) {
	tt, st, _, _ := setup(t, 50)
	per := rowsMade(t, tt, st, 50)
	if tt.HasText("session 49") {
		t.Fatal("the list made every row: it is not virtual")
	}
	at, _ := tt.Find("session 5")
	before := tt.Stats()
	tt.Scroll(ui.Point{X: 100, Y: at.Y}, 0, SessionRow)
	tt.Frame()
	d := diff(before, tt.Stats())
	t.Logf("one row of scroll: %+v (a row makes %d)", d, per)
	if d.Made > 2*per {
		t.Errorf("a scroll of one row made %d nodes, more than two rows (%d): rows in view were made again", d.Made, 2*per)
	}
	before = tt.Stats()
	for range 10 {
		tt.Scroll(ui.Point{X: 100, Y: at.Y}, 0, SessionRow)
	}
	tt.Frame()
	d = diff(before, tt.Stats())
	t.Logf("ten rows of scroll: %+v", d)
	if d.Made > 12*per {
		t.Errorf("a scroll of ten rows made %d nodes, more than 12 rows (%d)", d.Made, 12*per)
	}
	if tt.HasText("session 4") || !tt.HasText("session 20") {
		t.Errorf("the list did not scroll: %q", tt.Texts())
	}
}

func TestAStatusChangeMakesNoRow(t *testing.T) {
	tt, st, _, _ := setup(t, 50)
	s2 := state(50)
	s2.Sessions[3].Panes[0].Title = "vim"
	before := tt.Stats()
	st.Apply(s2)
	tt.Frame()
	if d := diff(before, tt.Stats()); d.Made != 0 || d.Bindings != 0 {
		t.Errorf("a title change of a pane the sidebar does not list: %+v", d)
	}
	s2 = state(50)
	s2.Sessions[0].Panes[1].Title = "go vet"
	before = tt.Stats()
	st.Apply(s2)
	tt.Frame()
	d := diff(before, tt.Stats())
	t.Logf("listed pane title: %+v", d)
	if d.Made != 0 || d.Bindings > 3 {
		t.Errorf("a title change of a listed pane: %+v", d)
	}
	if !tt.HasText("go vet") {
		t.Errorf("the title did not change: %q", tt.Texts())
	}
	s2 = state(50)
	s2.Sessions[3].Panes[0].Status = proto.Waiting
	before = tt.Stats()
	st.Apply(s2)
	tt.Frame()
	d = diff(before, tt.Stats())
	t.Logf("status: %+v", d)
	if d.Made > 2 {
		t.Errorf("a status change made %d nodes: rows were made again", d.Made)
	}
}

func TestNeedsBadgeCountsPanesThatNeedTheUser(t *testing.T) {
	tt, st, _, _ := setup(t, 5)
	s2 := state(5)
	s2.Sessions[0].Panes[0].Status = proto.Waiting
	s2.Sessions[0].Panes[0].Agent = "claude"
	s2.Sessions[2].Panes[0].Status = proto.Waiting
	st.Apply(s2)
	tt.Frame()
	if !tt.HasExactText("2") {
		t.Errorf("no badge of 2: %q", tt.Texts())
	}
	if !tt.HasText("Needs you") {
		t.Errorf("the pane that needs the user does not say so: %q", tt.Texts())
	}
}

func TestClickOnAPaneRowFocusesIt(t *testing.T) {
	tt, st, d, _ := setup(t, 5)
	if err := tt.Click("go test"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	p, ok := d.last("focus")
	if !ok || p.(proto.FocusParams).Pane != "b" || p.(proto.FocusParams).Session != "s0" {
		t.Errorf("focus sent %v", p)
	}
	if st.Session("s0").Focus.Peek() != "b" {
		t.Errorf("focus did not move at once")
	}
}

func TestClickOnASessionSelectsIt(t *testing.T) {
	tt, st, d, _ := setup(t, 5)
	if err := tt.Click("session 3"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st.Selected.Peek() != "s3" {
		t.Errorf("selected %q", st.Selected.Peek())
	}
	if p, ok := d.last("view"); !ok || p.(proto.ViewParams).ID != "s3" {
		t.Errorf("view sent %v", p)
	}
}

func TestRenameFromTheMenu(t *testing.T) {
	tt, _, d, _ := setup(t, 5)
	if err := tt.RightClick("session 3"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Rename"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Type("api")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	p, ok := d.last("rename")
	if !ok || p.(proto.RenameParams).ID != "s3" || p.(proto.RenameParams).Name != "api" {
		t.Fatalf("rename sent %v", p)
	}
	if !tt.HasText("api") || tt.HasText("session 3") {
		t.Errorf("the row did not take the name: %q", tt.Texts())
	}
}

func TestEscapeEndsARenameWithoutAChange(t *testing.T) {
	tt, _, d, sb := setup(t, 5)
	sb.renaming.Set("s2")
	tt.Frame()
	tt.Type("other")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, ok := d.last("rename"); ok {
		t.Errorf("escape sent a rename")
	}
	if !tt.HasText("session 2") {
		t.Errorf("the name did not come back: %q", tt.Texts())
	}
}

func TestCloseAsksOnlyWhenAProgramRuns(t *testing.T) {
	tt, st, d, _ := setup(t, 5)
	s2 := state(5)
	s2.Sessions[2].Panes[0].Running = true
	s2.Sessions[2].Panes[0].Process = "vim"
	st.Apply(s2)
	tt.Frame()

	if err := tt.RightClick("session 1"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Close session"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	if p, ok := d.last("close"); !ok || p.(proto.CloseParams).ID != "s1" {
		t.Fatalf("an idle session did not close at once: %v", p)
	}

	if err := tt.RightClick("session 2"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Close session"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p, _ := d.last("close"); p.(proto.CloseParams).ID == "s2" {
		t.Fatal("a busy session closed without a question")
	}
	if !tt.HasText("Cancel") {
		t.Fatalf("no question: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p, _ := d.last("close"); p.(proto.CloseParams).ID == "s2" {
		t.Fatal("cancel closed the session")
	}
}

func TestNewSessionButtonStartsOneAfterTheShownSession(t *testing.T) {
	tt, _, d, _ := setup(t, 5)
	if err := tt.Click("New session"); err != nil {
		t.Fatal(err)
	}
	p, ok := d.last("create")
	if !ok || p.(proto.CreateParams).After != "s0" {
		t.Errorf("create sent %v", p)
	}
}

func TestAccentFromTheMenu(t *testing.T) {
	tt, _, d, _ := setup(t, 5)
	if err := tt.RightClick("session 1"); err != nil {
		t.Fatal(err)
	}
	labels := tt.Menu()
	if err := tt.ChooseMenuItem(labels[1], "Blue"); err != nil {
		t.Fatalf("%v: %q", err, labels)
	}
	p, ok := d.last("verb")
	if !ok || p.(proto.VerbParams).Verb != "set-session-accent" || p.(proto.VerbParams).Args["accent"] != "blue" {
		t.Errorf("verb sent %v", p)
	}
}

func TestMinimizedPanesRestore(t *testing.T) {
	tt, st, d, _ := setup(t, 3)
	s2 := state(3)
	s2.Sessions[0].Minimized = []proto.Pane{pane("m", "htop")}
	st.Apply(s2)
	tt.Frame()
	if err := tt.Click(locales.SidebarMinimized("1")); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("htop"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	p, ok := d.last("arrange")
	if !ok || p.(proto.ArrangeParams).Op != "restore" || p.(proto.ArrangeParams).Pane != "m" {
		t.Errorf("arrange sent %v", p)
	}
}

func TestGlyphFallsBackToAGridWhenTilesGetThin(t *testing.T) {
	ids := make([]string, 14)
	for i := range ids {
		ids[i] = fmt.Sprintf("p%d", i)
	}
	var tree *proto.Layout
	for i, id := range slices.Backward(ids) {
		leaf := &proto.Layout{Pane: id}
		if tree == nil {
			tree = leaf
			continue
		}
		tree = &proto.Layout{Row: true, Ratio: 1 / float64(len(ids)-i), A: leaf, B: tree}
	}
	cs := glyphCells(tree, ids, "", nil, GlyphSize, func(id string) proto.Status {
		switch id {
		case "p12":
			return proto.Waiting
		case "p7":
			return proto.Working
		}
		return proto.Idle
	})
	if len(cs) != 9 {
		t.Fatalf("%d cells, want a grid of 9", len(cs))
	}
	for _, c := range cs {
		if c.r.W < 3 || c.r.H < 3 {
			t.Errorf("a grid cell is thin: %v", c.r)
		}
	}
	if cs[0].state != proto.Waiting || cs[1].state != proto.Working {
		t.Errorf("the grid does not put the urgent panes first: %v %v", cs[0].state, cs[1].state)
	}
	three := &proto.Layout{Row: true, Ratio: 0.34, A: &proto.Layout{Pane: "p0"}, B: &proto.Layout{Row: true, Ratio: 0.5, A: &proto.Layout{Pane: "p1"}, B: &proto.Layout{Pane: "p2"}}}
	few := glyphCells(three, ids[:3], "", nil, GlyphSize, func(string) proto.Status { return proto.Idle })
	if len(few) != 3 || few[0].r.H != GlyphSize {
		t.Errorf("three panes in a row are not a grid: %v", few)
	}
}

func TestGlyphCellsFollowTheSplitTree(t *testing.T) {
	tree := &proto.Layout{Row: true, Ratio: 0.5, A: &proto.Layout{Pane: "a"},
		B: &proto.Layout{Ratio: 0.5, A: &proto.Layout{Pane: "b"}, B: &proto.Layout{Pane: "c"}}}
	cs := glyphCells(tree, []string{"a", "b", "c"}, "", nil, GlyphSize, func(id string) proto.Status {
		if id == "a" {
			return proto.Waiting
		}
		return proto.Idle
	})
	if len(cs) != 3 {
		t.Fatalf("%d cells", len(cs))
	}
	a, b, c := cs[0].r, cs[1].r, cs[2].r
	if !(a.H > b.H && a.X < b.X && b.X == c.X && b.Y < c.Y) {
		t.Errorf("cells not laid out as the tree: %v %v %v", a, b, c)
	}
	if b.X+b.W > GlyphSize+0.01 || c.Y+c.H > GlyphSize+0.01 {
		t.Errorf("cells leave the glyph: %v %v", b, c)
	}
	if cs[0].state != proto.Waiting {
		t.Errorf("state %v", cs[0].state)
	}
	z := glyphCells(tree, []string{"a", "b", "c"}, "b", nil, GlyphSize, func(string) proto.Status { return proto.Idle })
	if len(z) != 1 || z[0].r.W != GlyphSize {
		t.Errorf("a zoomed pane does not fill the glyph: %v", z)
	}
}

func TestPaneNamesDoNotInventProcesses(t *testing.T) {
	tt, st, _, _ := setup(t, 1)
	st.Pane("a").Title.Set("Server")
	st.Pane("b").Title.Set("Tests")
	tt.Frame()
	if tt.HasText("4040") || tt.HasText("watch") {
		t.Fatalf("a pane name added a port or process: %q", tt.Texts())
	}
}
