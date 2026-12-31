package store

import (
	"errors"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type delayedView struct {
	recorder
	replies []func(error)
}

func (c *delayedView) GoSynced(_ string, _ any, fn func(error)) { c.replies = append(c.replies, fn) }

func delayedStore() (*Store, *Session, *delayedView, *proto.State) {
	c := &delayedView{}
	st := New(c)
	tree := &proto.Layout{Row: true, Ratio: .7, A: &proto.Layout{Pane: "a"}, B: &proto.Layout{Pane: "b"}}
	d := &proto.State{Sessions: []proto.Session{{ID: "s", Name: "one", Workspace: 1, Focus: "a", Layout: tree, Panes: []proto.Pane{{ID: "a"}, {ID: "b"}}, Others: []proto.Pane{{ID: "c", Workspace: 2}}, Workspaces: []proto.Workspace{{N: 1, Panes: 2, PaneIDs: []string{"a", "b"}, Layout: tree}, {N: 2, Panes: 1, PaneIDs: []string{"c"}}}}}}
	st.Apply(d)
	return st, st.Session("s"), c, d
}

func TestLocalChange(t *testing.T) {
	st, s, c, d := delayedStore()
	reason := ""
	st.Notify = func(text string) { reason = text }
	st.Zoom("s", "a")
	st.Apply(d)
	if s.Zoomed.Peek() != "a" {
		t.Fatal("zoom lost before reply")
	}
	st.Zoom("s", "a")
	if len(c.replies) != 1 || s.Zoomed.Peek() != "" {
		t.Fatal("second zoom")
	}
	first := d.Sessions[0]
	first.Zoomed = "a"
	st.Apply(&proto.State{Sessions: []proto.Session{first}})
	c.replies[0](nil)
	if len(c.replies) != 2 || s.Zoomed.Peek() != "" {
		t.Fatal("first reply displaced second zoom")
	}
	c.replies[1](errors.New("offline"))
	if s.Zoomed.Peek() != "a" || reason != "offline" {
		t.Fatal("refusal", reason)
	}
}

func TestLocalLayout(t *testing.T) {
	st, s, c, d := delayedStore()
	st.Arrange(proto.ArrangeParams{Session: "s", Op: "equalize"})
	if s.Layout.Peek().Ratio != .5 || d.Sessions[0].Layout.Ratio != .7 {
		t.Fatal("equalize")
	}
	st.SwapPanes("s", "a", "b")
	c.replies[0](errors.New("refused"))
	if s.Layout.Peek().A.Pane != "b" || s.Layout.Peek().Ratio != .7 {
		t.Fatal("swap after refusal")
	}
	c.replies[1](errors.New("refused"))
	st.DragSplit("s", "", .4)
	st.EndDrag("s", layout.Split{A: "a", B: "b"}, .42)
	st.Apply(d)
	if s.Layout.Peek().Ratio != .42 {
		t.Fatal("stale ratio")
	}
	c.replies[2](errors.New("refused"))
	if s.Layout.Peek().Ratio != .7 {
		t.Fatal("failed drag")
	}
	st.ClosePane("a")
	if len(s.Panes.Peek()) != 1 || s.Focus.Peek() != "b" || s.Layout.Peek().Pane != "b" {
		t.Fatal("close")
	}
	c.replies[3](errors.New("refused"))
	if s.Focus.Peek() != "a" || len(s.Panes.Peek()) != 2 {
		t.Fatal("restore")
	}
}

func TestLocalWorkspace(t *testing.T) {
	st, s, c, d := delayedStore()
	st.ShowWorkspace("s", 2)
	if s.Workspace.Peek() != 2 || s.Focus.Peek() != "c" || st.Pane("c") == nil {
		t.Fatal("workspace")
	}
	st.ShowWorkspace("s", 1)
	if s.Workspace.Peek() != 1 || s.Focus.Peek() != "a" {
		t.Fatal("return")
	}
	c.replies[0](errors.New("refused"))
	c.replies[1](nil)
	st.MovePaneAndFollow("s", "a", 2)
	if s.Workspace.Peek() != 2 || s.Focus.Peek() != "a" || len(s.Panes.Peek()) != 2 {
		t.Fatal("follow")
	}
	c.replies[2](errors.New("refused"))
	st.Rename("s", "new", nil)
	st.Apply(d)
	if s.Name.Peek() != "new" {
		t.Fatal("rename")
	}
	c.replies[3](errors.New("refused"))
	if s.Name.Peek() != "one" {
		t.Fatal("name rollback")
	}
	released := ""
	st.ForgetPane = func(id string) { released = id }
	d.Sessions[0].Others = nil
	st.Apply(d)
	if released != "c" {
		t.Fatal("hidden stream retained")
	}
}

type delayedCreate struct {
	recorder
	fail bool
}

func (c *delayedCreate) CreateID(proto.CreateParams) (string, error) {
	if c.fail {
		return "", errors.New("busy")
	}
	return "mine", nil
}

func TestCreationUsesReplyID(t *testing.T) {
	cmd := &delayedCreate{}
	st := New(cmd)
	post := make(chan func(), 2)
	st.Post = func(fn func()) { post <- fn }
	d := &proto.State{Sessions: []proto.Session{{ID: "s", Panes: []proto.Pane{{ID: "old"}}}}}
	st.Apply(d)
	st.CreateSession(proto.CreateParams{Name: "Atlas"}, nil)
	if st.OpeningSession.Peek() != "Atlas" || !st.BufferSplit("old", []byte("make")) {
		t.Fatal("missing preview")
	}
	d.Sessions = append(d.Sessions, proto.Session{ID: "other", Panes: []proto.Pane{{ID: "x"}}})
	st.Apply(d)
	(<-post)()
	if st.Selected.Peek() != "s" {
		t.Fatal("selected another session")
	}
	sent := ""
	st.Deliver = func(id string, b []byte) bool { sent = id + string(b); return true }
	d.Sessions = append(d.Sessions, proto.Session{ID: "mine", Panes: []proto.Pane{{ID: "new"}}})
	st.Apply(d)
	if sent != "newmake" || st.Selected.Peek() != "mine" || st.OpeningSession.Peek() != "" {
		t.Fatal("input", sent)
	}
	cmd.fail = true
	st.CreateSession(proto.CreateParams{}, nil)
	(<-post)()
	if st.OpeningSession.Peek() != "" || st.BufferSplit("new", nil) {
		t.Fatal("retained rejected preview")
	}
}

func TestDisconnectWithChanges(t *testing.T) {
	st, s, c, _ := delayedStore()
	st.Zoom("s", "a")
	st.Rename("s", "new", nil)
	st.SetCommander(nil)
	if len(s.pending) != 0 {
		t.Fatal("retained the command queue")
	}
	c.replies[0](nil)
	if len(s.pending) != 0 || s.Name.Peek() != "one" || s.Zoomed.Peek() != "" {
		t.Fatal("retained local changes after disconnect")
	}
}

type refuseClose struct{ recorder }

func (c *refuseClose) Go(_ string, _ any, done func(error)) {
	if done != nil {
		done(errors.New("busy"))
	}
}

func TestCloseSessionRefusal(t *testing.T) {
	st := New(&refuseClose{})
	st.Apply(&proto.State{Sessions: []proto.Session{{ID: "a"}, {ID: "b"}, {ID: "c"}}})
	post := make(chan func(), 2)
	st.Post = func(fn func()) { post <- fn }
	var reason string
	st.Notify = func(s string) { reason = s }
	st.Select("a")
	st.CloseSession("a")
	if st.Selected.Peek() != "b" {
		t.Fatal("delayed selection")
	}
	(<-post)()
	if st.Selected.Peek() != "a" || reason != "busy" {
		t.Fatal("did not restore the session")
	}
	st.CloseSession("a")
	st.Select("c")
	(<-post)()
	if st.Selected.Peek() != "c" {
		t.Fatal("lost the new selection")
	}
}
