// Package store turns the daemon's state into signals. The daemon is the
// source of truth: the app's connection hands each event to Apply on the
// main thread, Apply writes only the signals whose values changed, views
// read the signals, and handlers call the commands, which go to the daemon.
// Nothing polls.
//
// Records are kept by id for as long as the daemon has them, so a view that
// holds a *Session or a *Pane keeps following it while it lives.
//
// The commands (Select, FocusPane, Zoom, ShowWorkspace, Arrange, DragSplit,
// EndDrag, SetMasterShare) are the only way views change the daemon's
// state. Call them from handlers. Each one writes what it can show at once,
// then sends the change to the daemon, whose next state confirms it.
package store

import (
	"reflect"
	"slices"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Commander sends a control method to the daemon: *client.Client.
type Commander interface {
	Go(method string, params any, fn func(error))
}

// Phase is the state of the connection to the daemon.
type Phase int

// Phases of the connection.
const (
	Connecting Phase = iota
	Connected
	Lost
)

// Conn is the connection's state and, when it failed, why.
type Conn struct {
	Phase Phase
	Err   string
}

// Store holds the daemon's sessions and panes as signals.
type Store struct {
	// Sessions are the ids of the sessions, in the daemon's order.
	Sessions *ui.Signal[[]string]
	// Selected is the id of the session the stage shows, "" for none.
	Selected *ui.Signal[string]
	Conn     *ui.Signal[Conn]
	// ResolvePaneStatus overrides a pane's raw daemon status from the single
	// canonical agent-state source when set.
	ResolvePaneStatus func(paneID string) (proto.Status, bool)

	cmd       Commander
	sessions  map[string]*Session
	panes     map[string]*Pane
	listeners []func(proto.Message)
	dragging    map[string]bool
	draggingSig *ui.Signal[string]
	lastClosed  map[string]proto.CreateParams
	viewSent   *string
	chose     bool
	creating  map[string]bool
}

// Session is a session's record.
type Session struct {
	ID string
	// Name is the name the sidebar shows; Project the project it is in;
	// Accent its colour as the daemon records it.
	Name, Project, Accent *ui.Signal[string]
	// Status is the lead pane's, the one that most needs the user.
	Status *ui.Signal[proto.Status]
	// Panes are the ids of the panes of the shown workspace, in the
	// daemon's order; Layout their split tree, nil for one pane alone;
	// Arrange the arrangement of every layout but bsp.
	Panes   *ui.Signal[[]string]
	Layout  *ui.Signal[*proto.Layout]
	Arrange *ui.Signal[*proto.Arrange]
	// Focus is the pane the user was in last, Zoomed the pane that fills
	// the stage, LayoutMode the shown workspace's layout.
	Focus, Zoomed, LayoutMode *ui.Signal[string]
	// Workspace is the shown workspace, Workspaces those that hold panes.
	Workspace  *ui.Signal[int]
	Workspaces *ui.Signal[[]proto.Workspace]
	// Data is the whole record as the daemon last sent it. It changes on
	// every change to the session or one of its panes: read the fields
	// above where one fits.
	Data *ui.Signal[proto.Session]
}

// Pane is a pane's record.
type Pane struct {
	ID string
	// Session is the id of the session the pane is in.
	Session string
	// Title is the pane's name: the one the user or its program gave, or
	// the foreground program.
	Title, Dir, Process, Agent, Kind *ui.Signal[string]
	Status                           *ui.Signal[proto.Status]
	// Data is the whole record as the daemon last sent it. It changes on
	// every change to the pane, its activity time too.
	Data *ui.Signal[proto.Pane]
}

// New returns an empty store that sends its commands to cmd. cmd may be
// nil until the app connects: see SetCommander.
func New(cmd Commander) *Store {
	return &Store{
		Sessions: ui.NewSignalFunc[[]string](nil, slices.Equal),
		Selected: ui.NewSignal(""),
		Conn:     ui.NewSignal(Conn{}),
		cmd:      cmd,
		sessions:    map[string]*Session{},
		panes:       map[string]*Pane{},
		dragging:    map[string]bool{},
		draggingSig: ui.NewSignal(""),
	}
}

// IsDragging reports whether session has an active pointer split drag.
func (st *Store) IsDragging(session string) bool {
	return st.draggingSig.Get() == session && session != ""
}

// SetCommander sets where commands go, as the app connects or connects
// again. Call it on the main thread.
func (st *Store) SetCommander(cmd Commander) {
	st.cmd = cmd
	st.viewSent = nil
	if cmd != nil {
		st.reportView()
	}
}

// Session returns the record of the session id, nil when the daemon has none.
func (st *Store) Session(id string) *Session { return st.sessions[id] }

// Pane returns the record of the pane id, nil when the daemon has none.
func (st *Store) Pane(id string) *Pane { return st.panes[id] }

// PaneStatus returns the canonical status for pane id, preferring
// ResolvePaneStatus when wired so every view agrees on one state per agent.
func (st *Store) PaneStatus(id string) proto.Status {
	if st == nil {
		return proto.Idle
	}
	if st.ResolvePaneStatus != nil {
		if status, ok := st.ResolvePaneStatus(id); ok {
			return status
		}
	}
	if p := st.panes[id]; p != nil && p.Status != nil {
		return p.Status.Get()
	}
	return proto.Idle
}

// Listen has fn called with each event of the daemon other than a state:
// notices and daemon events, for the views that show them.
func (st *Store) Listen(fn func(proto.Message)) { st.listeners = append(st.listeners, fn) }

// Event applies a message of the daemon. Call it on the main thread, as
// from Context.Post.
func (st *Store) Event(m proto.Message) {
	if m.Event == "state" && m.State != nil {
		st.Apply(m.State)
		return
	}
	for _, fn := range st.listeners {
		fn(m)
	}
}

// Apply writes the daemon's state into the signals. Only the signals whose
// values changed wake their readers.
func (st *Store) Apply(s *proto.State) {
	ids := make([]string, 0, len(s.Sessions))
	seenSess := make(map[string]bool, len(s.Sessions))
	seen := make(map[string]bool, len(st.panes))
	for i := range s.Sessions {
		ss := &s.Sessions[i]
		ids = append(ids, ss.ID)
		seenSess[ss.ID] = true
		rec := st.sessions[ss.ID]
		if rec == nil {
			rec = newSession(ss.ID)
			st.sessions[ss.ID] = rec
		}
		for j := range ss.Panes {
			p := &ss.Panes[j]
			seen[p.ID] = true
			pr := st.panes[p.ID]
			if pr == nil {
				pr = newPane(p.ID, ss.ID)
				st.panes[p.ID] = pr
			}
			pr.Session = ss.ID
			applyPane(pr, p)
		}
		st.applySession(rec, ss)
	}
	st.Sessions.Set(ids)
	for id := range st.sessions {
		if !seenSess[id] {
			delete(st.sessions, id)
		}
	}
	for id := range st.panes {
		if !seen[id] {
			delete(st.panes, id)
		}
	}
	sel := st.Selected.Peek()
	if st.sessions[sel] == nil {
		sel = ""
		if !st.chose && st.sessions[s.Viewed] != nil {
			sel = s.Viewed
		} else if len(ids) > 0 {
			sel = ids[0]
		}
		st.Selected.Set(sel)
		st.reportView()
	}
	st.showCreated(ids)
}

func newSession(id string) *Session {
	return &Session{
		ID:         id,
		Name:       ui.NewSignal(""),
		Project:    ui.NewSignal(""),
		Accent:     ui.NewSignal(""),
		Status:     ui.NewSignal(proto.Status("")),
		Panes:      ui.NewSignalFunc[[]string](nil, slices.Equal),
		Layout:     ui.NewSignalFunc[*proto.Layout](nil, layout.SameTree),
		Arrange:    ui.NewSignalFunc[*proto.Arrange](nil, func(a, b *proto.Arrange) bool { return reflect.DeepEqual(a, b) }),
		Focus:      ui.NewSignal(""),
		Zoomed:     ui.NewSignal(""),
		LayoutMode: ui.NewSignal(""),
		Workspace:  ui.NewSignal(0),
		Workspaces: ui.NewSignalFunc[[]proto.Workspace](nil, proto.SameWorkspaces),
		Data:       ui.NewSignalFunc(proto.Session{}, func(a, b proto.Session) bool { return reflect.DeepEqual(a, b) }),
	}
}

func newPane(id, session string) *Pane {
	return &Pane{
		ID:      id,
		Session: session,
		Title:   ui.NewSignal(""),
		Dir:     ui.NewSignal(""),
		Process: ui.NewSignal(""),
		Agent:   ui.NewSignal(""),
		Kind:    ui.NewSignal(""),
		Status:  ui.NewSignal(proto.Status("")),
		Data:    ui.NewSignalFunc(proto.Pane{}, func(a, b proto.Pane) bool { return reflect.DeepEqual(a, b) }),
	}
}

func (st *Store) applySession(r *Session, s *proto.Session) {
	r.Name.Set(s.DisplayName(""))
	r.Project.Set(s.Project)
	r.Accent.Set(s.Accent)
	r.Status.Set(s.Status)
	prevPanes := r.Panes.Peek()
	panesSame := len(prevPanes) == len(s.Panes)
	if panesSame {
		for i, p := range s.Panes {
			if prevPanes[i] != p.ID {
				panesSame = false
				break
			}
		}
	}
	if !panesSame {
		ids := make([]string, len(s.Panes))
		for i, p := range s.Panes {
			ids[i] = p.ID
		}
		r.Panes.Set(ids)
	}
	if !st.dragging[s.ID] {
		if !layout.SameTree(r.Layout.Peek(), s.Layout) {
			r.Layout.Set(s.Layout.Clone())
		}
		r.Arrange.Set(s.Arrange)
	}
	r.Focus.Set(s.Focus)
	r.Zoomed.Set(s.Zoomed)
	r.LayoutMode.Set(s.LayoutMode)
	r.Workspace.Set(s.Workspace)
	r.Workspaces.Set(s.Workspaces)
	r.Data.Set(*s)
}

func applyPane(r *Pane, p *proto.Pane) {
	r.Title.Set(p.PaneName())
	r.Dir.Set(proto.ShortDir(p.WorkDir()))
	r.Process.Set(p.Process)
	r.Agent.Set(p.Agent)
	r.Kind.Set(p.Kind)
	r.Status.Set(p.Status)
	r.Data.Set(*p)
}

func (st *Store) reportView() {
	id := st.Selected.Peek()
	if st.cmd == nil || st.viewSent != nil && *st.viewSent == id {
		return
	}
	st.viewSent = &id
	st.sendThen("view", proto.ViewParams{ID: id}, nil)
}
