package shell

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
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
	for i := len(f.sent) - 1; i >= 0; i-- {
		if f.sent[i].method == method {
			return f.sent[i].params, true
		}
	}
	return nil, false
}

func pane(id, title string) proto.Pane {
	return proto.Pane{ID: id, Title: title, Process: "zsh", Dir: "/src/" + id, Status: proto.Idle}
}

func state() *proto.State {
	st := &proto.State{}
	for i := range 20 {
		id := fmt.Sprintf("s%d", i)
		ss := proto.Session{ID: id, Name: fmt.Sprintf("session %d", i), Project: "devbox", Workspace: 1,
			Workspaces: []proto.Workspace{{N: 1, Panes: 1}, {N: 2, Panes: 1}}}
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

func setup(t *testing.T) (*ui.Tester, *store.Store, *fakeDaemon) {
	t.Helper()
	d := &fakeDaemon{}
	st := store.New(d)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	st.Apply(state())
	sh := New(st, Options{})
	tt := ui.NewTester(sh.View, 1440, 900)
	t.Cleanup(tt.Close)
	t.Cleanup(func() {
		if w := tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("writes in owned scopes: %v", w)
		}
		if e := tt.StaticEffects(); len(e) > 0 {
			t.Errorf("effects that follow nothing: %v", e)
		}
	})
	return tt, st, d
}

func diff(a, b ui.Stats) ui.Stats {
	return ui.Stats{Frames: b.Frames - a.Frames, Made: b.Made - a.Made, Measured: b.Measured - a.Measured,
		Arranged: b.Arranged - a.Arranged, Shaped: b.Shaped - a.Shaped, Painted: b.Painted - a.Painted,
		Bindings: b.Bindings - a.Bindings, Restyled: b.Restyled - a.Restyled}
}

func TestEmptyWorkspaceWithPanesElsewhere(t *testing.T) {
	tt, st, _ := setup(t)
	s := state()
	s.Sessions[0].Panes = nil
	s.Sessions[0].Layout = nil
	s.Sessions[0].Focus = ""
	s.Sessions[0].Workspaces[0].Panes = 0
	st.Apply(s)
	tt.Frame()
	if !tt.HasText("This workspace has no windows.") {
		t.Fatal("the session still has a pane in workspace 2")
	}
}

func TestShowsSessionsAndPanes(t *testing.T) {
	tt, _, _ := setup(t)
	for _, s := range []string{"session 0", "session 19", "auth refresh", "go test", "tail logs"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	a, _ := tt.Find("auth refresh")
	b, _ := tt.Find("go test")
	c, _ := tt.Find("tail logs")
	if !(a.X < b.X && b.X == c.X && b.Y < c.Y) {
		t.Fatalf("panes not laid out as the tree: a %v b %v c %v", a, b, c)
	}
}

func TestPaneTitleChangeRunsOneBinding(t *testing.T) {
	tt, st, _ := setup(t)
	s2 := state()
	s2.Sessions[0].Panes[1].Title = "go vet"
	before := tt.Stats()
	st.Apply(s2)
	tt.Frame()
	d := diff(before, tt.Stats())
	t.Logf("title change: %+v", d)
	if d.Made != 0 {
		t.Errorf("a title change made %d nodes", d.Made)
	}
	if d.Bindings > 2 {
		t.Errorf("a title change ran %d bindings, want at most 2", d.Bindings)
	}
	if !tt.HasText("go vet") || tt.HasText("go test") {
		t.Errorf("title did not change: %q", tt.Texts())
	}
}

func TestSessionSwitchMakesOnlyTheStage(t *testing.T) {
	tt, st, d := setup(t)
	before := tt.Stats()
	st.Select("s7")
	tt.Frame()
	first := diff(before, tt.Stats())
	before = tt.Stats()
	st.Select("s8")
	tt.Frame()
	second := diff(before, tt.Stats())
	t.Logf("switch: %+v", second)
	if first.Made != second.Made {
		t.Errorf("two switches to one-pane sessions made %d and %d nodes", first.Made, second.Made)
	}
	const stageNodes = 18
	if second.Made > stageNodes {
		t.Errorf("a switch made %d nodes, more than one stage (%d): the sidebar was made again", second.Made, stageNodes)
	}
	if !tt.HasText("shell s8") || tt.HasText("auth refresh") {
		t.Errorf("stage did not switch: %q", tt.Texts())
	}
	if p, ok := d.last("view"); !ok || p.(proto.ViewParams).ID != "s8" {
		t.Errorf("view sent %v", p)
	}
}

func TestResizeKeepsTheSlots(t *testing.T) {
	tt, _, _ := setup(t)
	a0, _ := tt.Find("go test")
	before := tt.Stats()
	tt.Resize(1100, 700)
	tt.Frame()
	d := diff(before, tt.Stats())
	if d.Made != 0 {
		t.Errorf("a resize made %d nodes", d.Made)
	}
	a1, _ := tt.Find("go test")
	if a1.X >= a0.X {
		t.Errorf("pane b did not move left as the window narrowed: %v then %v", a0, a1)
	}
}

func TestSplitDragKeepsTheSlotsAndSendsTheRatio(t *testing.T) {
	tt, st, d := setup(t)
	b0, _ := tt.Find("go test")
	before := tt.Stats()
	st.DragSplit("s0", "", 0.3)
	tt.Frame()
	if m := diff(before, tt.Stats()).Made; m != 0 {
		t.Errorf("a drag made %d nodes", m)
	}
	b1, _ := tt.Find("go test")
	if b1.X >= b0.X {
		t.Errorf("pane b did not follow the drag: %v then %v", b0, b1)
	}
	st.Apply(state())
	tt.Frame()
	if b2, _ := tt.Find("go test"); b2.X != b1.X {
		t.Errorf("a state during the drag moved the split back: %v", b2)
	}
	st.EndDrag("s0", layout.Split{A: "a", B: "b"}, 0.3)
	p, ok := d.last("arrange")
	if !ok {
		t.Fatal("no arrange sent")
	}
	ap := p.(proto.ArrangeParams)
	if ap.Op != "split.ratio" || ap.Pane != "a" || ap.Target != "b" || ap.Ratio != 0.3 {
		t.Errorf("arrange %+v", ap)
	}
}

func TestWorkspaceButtonSendsTheWorkspace(t *testing.T) {
	tt, _, d := setup(t)
	if err := tt.Click("Workspace 2"); err != nil {
		t.Fatal(err)
	}
	p, ok := d.last("workspace")
	if !ok || p.(proto.WorkspaceParams).Workspace != 2 || p.(proto.WorkspaceParams).Session != "s0" {
		t.Errorf("workspace sent %v", p)
	}
}

func TestClickOnASessionSelectsIt(t *testing.T) {
	tt, st, _ := setup(t)
	if err := tt.Click("session 3"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := st.Selected.Peek(); got != "s3" {
		t.Errorf("selected %q", got)
	}
}

func TestSessionsThatGoLeaveTheList(t *testing.T) {
	tt, st, _ := setup(t)
	s2 := state()
	s2.Sessions = slices.Delete(s2.Sessions, 0, 1)
	st.Apply(s2)
	tt.Frame()
	if tt.HasText("session 0") || tt.HasText("auth refresh") {
		t.Errorf("session 0 still shows: %q", tt.Texts())
	}
	if got := st.Selected.Peek(); got != "s1" {
		t.Errorf("selected %q after the shown session went", got)
	}
}

func TestNarrowStageKeepsPageControlsInOneRow(t *testing.T) {
	tt, st, _ := setup(t)
	tt.Resize(420, 248)
	tt.Frame()
	for i, label := range []string{"1 of 3", "2 of 3"} {
		tt.Frame()
		prev, left := tt.Find("Previous")
		count, middle := tt.Find(label)
		next, right := tt.Find("Next")
		if !left || !middle || !right || count.H > layout.PageBar || prev.X+prev.W > count.X || count.X+count.W > next.X || next.X+next.W > 420 {
			t.Fatalf("page %d: previous %v, count %v, next %v", i+1, prev, count, next)
		}
		if err := tt.Click("Next"); err != nil {
			t.Fatal(err)
		}
	}
	if got := st.Session("s0").Focus.Peek(); got != "c" {
		t.Fatalf("focus = %q, want c", got)
	}
}
