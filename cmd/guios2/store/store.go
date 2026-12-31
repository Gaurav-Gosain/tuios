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
	"strconv"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/internal/config"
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
	Selected       *ui.Signal[string]
	WaitingHost    *ui.Signal[string]
	WaitingSession *ui.Signal[string]
	placePath      string
	nameSource     string
	last           place
	Restoring      *ui.Signal[bool]
	restoreTarget  string
	Conn           *ui.Signal[Conn]
	// ResolvePaneStatus overrides a pane's raw daemon status from the single
	// canonical agent-state source when set.
	ResolvePaneStatus func(paneID string) (proto.Status, bool)

	// Rules are the settings of config.toml the terminal lays out by. Nil
	// stands for the defaults.
	Rules          *config.Settings
	Notify         func(string)
	ForgetPane     func(string)
	Post           func(func())
	Deliver        func(string, []byte) bool
	opening        *splitInput
	cmd            Commander
	hostCmd        map[string]Commander
	hostStates     map[string]*proto.State
	hostOrder      []string
	sessions       map[string]*Session
	panes          map[string]*Pane
	paneAccents    map[string]string
	listeners      []func(proto.Message)
	dragging       map[string]bool
	draggingSig    *ui.Signal[string]
	lastClosed     map[string]proto.CreateParams
	viewSent       *string
	chose          bool
	grid           proto.GridParams
	creating       map[string]bool
	OpeningSession *ui.Signal[string]
	request        *sessionRequest
}

// Session is a session's record.
type Session struct {
	pending      []*change
	previousPane string
	ID           string
	// Host is the remote machine name, or "" for the local daemon.
	Host    string
	Offline *ui.Signal[bool]
	// Name is the name the sidebar shows; Project the project it is in;
	// Accent its colour as the daemon records it.
	Name, Project, Accent *ui.Signal[string]
	ordinal               *ui.Signal[int]
	// Status is the lead pane's, the one that most needs the user.
	Status *ui.Signal[proto.Status]
	// Panes are the ids of the panes of the shown workspace, in the
	// daemon's order; Layout their split tree, nil for one pane alone;
	// Arrange the arrangement of every layout but bsp.
	Panes        *ui.Signal[[]string]
	Layout       *ui.Signal[*proto.Layout]
	PendingSplit *ui.Signal[*proto.CreateParams]
	Arrange      *ui.Signal[*proto.Arrange]
	// Focus is the pane the user was in last, Zoomed the pane that fills
	// the stage, LayoutMode the shown workspace's layout.
	Focus, Zoomed, LayoutMode *ui.Signal[string]
	// Workspace is the shown workspace, Workspaces those that hold panes.
	Workspace *ui.Signal[int]
	// Box is the id of the scratch box on the screen over the session, a
	// Session of its own, or "".
	Box            *ui.Signal[string]
	scratchFocus   map[string]string
	scratchOpening map[string]time.Time
	Workspaces     *ui.Signal[[]proto.Workspace]
	// Data is the whole record as the daemon last sent it. It changes on
	// every change to the session or one of its panes: read the fields
	// above where one fits.
	Data *ui.Signal[proto.Session]
}

// Caption distinguishes sessions with the same name without renaming them.
func (s *Session) Caption() string {
	name := s.Name.Get()
	if n := s.ordinal.Get(); n > 1 {
		name += " (" + strconv.Itoa(n) + ")"
	}
	if s.Host != "" {
		return s.Host + " / " + name
	}
	return name
}

// Pane is a pane's record.
type Pane struct {
	ID string
	// Session is the id of the session the pane is in.
	Session string
	// Host is the remote machine name, or "" for the local daemon.
	Host string
	// Title is the pane's name: the one the user or its program gave, or
	// the foreground program.
	Title, Dir, Process, Agent, Kind, Accent *ui.Signal[string]
	Status                                   *ui.Signal[proto.Status]
	// Data is the whole record as the daemon last sent it. It changes on
	// every change to the pane, its activity time too.
	Data *ui.Signal[proto.Pane]
}

// New returns an empty store that sends its commands to cmd. cmd may be
// nil until the app connects: see SetCommander.
func New(cmd Commander) *Store {
	return &Store{
		OpeningSession: ui.NewSignal(""),
		Sessions:       ui.NewSignalFunc[[]string](nil, slices.Equal),
		Selected:       ui.NewSignal(""),
		WaitingHost:    ui.NewSignal(""),
		WaitingSession: ui.NewSignal(""),
		Restoring:      ui.NewSignal(false),
		Conn:           ui.NewSignal(Conn{}),
		cmd:            cmd,
		hostCmd:        map[string]Commander{},
		hostStates:     map[string]*proto.State{},
		sessions:       map[string]*Session{},
		panes:          map[string]*Pane{},
		paneAccents:    map[string]string{},
		dragging:       map[string]bool{},
		draggingSig:    ui.NewSignal(""),
	}
}

// SetHostCommander registers cmd for remote machine host.
func (st *Store) SetHostCommander(host string, cmd Commander) {
	if host == "" {
		st.SetCommander(cmd)
		return
	}
	if cmd == nil {
		delete(st.hostCmd, host)
		return
	}
	st.hostCmd[host] = cmd
	st.sendGrid(cmd)
}

// SetPaneAccent sets or clears the accent color for pane id.
func (st *Store) SetPaneAccent(id, accent string) {
	if id == "" {
		return
	}
	if accent == "" {
		delete(st.paneAccents, id)
	} else {
		st.paneAccents[id] = accent
	}
	if p := st.panes[id]; p != nil && p.Accent != nil {
		p.Accent.Set(accent)
	}
}

// PaneAccent returns the stored accent color for pane id.
func (st *Store) PaneAccent(id string) string {
	return st.paneAccents[id]
}

// IsDragging reports whether session has an active pointer split drag.
func (st *Store) IsDragging(session string) bool {
	return st.draggingSig.Get() == session && session != ""
}

// SetCommander sets where commands go, as the app connects or connects
// again. Call it on the main thread.
func (st *Store) SetCommander(cmd Commander) {
	if cmd == nil {
		st.cancelCreate()
		for _, s := range st.sessions {
			if s.Host == "" && len(s.pending) > 0 {
				s.pending = nil
				d := s.Data.Peek()
				st.display(s, &d)
			}
		}
	}
	st.cmd = cmd
	st.viewSent = nil
	if cmd != nil {
		st.reportView()
		st.sendGrid(cmd)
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

// Apply writes the local daemon's state into the signals. Only the signals
// whose values changed wake their readers.
func (st *Store) Apply(s *proto.State) {
	st.ApplyHost("", s)
}

// ApplyHost writes a daemon's state for host ("" for local) and merges all
// connected hosts' sessions into the store signals.
func (st *Store) ApplyHost(host string, s *proto.State) {
	if s == nil {
		return
	}
	if st.hostStates == nil {
		st.hostStates = map[string]*proto.State{}
	}
	if _, ok := st.hostStates[host]; !ok {
		if host == "" {
			st.hostOrder = append([]string{""}, st.hostOrder...)
		} else {
			st.hostOrder = append(st.hostOrder, host)
		}
	}
	for _, rec := range st.sessions {
		if rec.Host == host {
			rec.Offline.Set(false)
		}
	}
	st.hostStates[host] = s
	if host != "" && st.WaitingHost.Peek() == host && !slices.ContainsFunc(s.Sessions, func(x proto.Session) bool { return x.ID == st.WaitingSession.Peek() }) {
		st.WaitingHost.Set("")
		st.WaitingSession.Set("")
	}
	st.applyMerged()
}

// RemoveHost keeps the last rows visible while a machine reconnects.
func (st *Store) RemoveHost(host string) {
	if host == "" {
		return
	}
	if s := st.sessions[st.Selected.Peek()]; s != nil && s.Host == host {
		st.WaitingSession.Set(s.ID)
		st.WaitingHost.Set(host)
		st.Selected.Set("")
	}
	if st.Restoring.Peek() && st.last.Host == host {
		st.restoreTarget = ""
	}
	delete(st.hostCmd, host)
	for _, s := range st.sessions {
		if s.Host == host {
			st.cancelInput(s.ID)
			s.pending = nil
			d := s.Data.Peek()
			st.display(s, &d)
			s.Offline.Set(true)
			s.PendingSplit.Set(nil)
		}
	}
}

func (st *Store) forgetHost(host string) {
	delete(st.hostStates, host)
	delete(st.hostCmd, host)
	st.hostOrder = slices.DeleteFunc(st.hostOrder, func(h string) bool { return h == host })
	st.applyMerged()
}

func (st *Store) applyMerged() {
	var ids []string
	seenSess := map[string]bool{}
	seen := map[string]bool{}
	stillInSession := map[string]bool{}
	viewed := ""
	for _, host := range st.hostOrder {
		s := st.hostStates[host]
		if s == nil {
			continue
		}
		if host == "" {
			viewed = s.Viewed
		}
		counts := make(map[string]int, len(s.Sessions))
		for i := range s.Sessions {
			ss := &s.Sessions[i]
			ids = append(ids, ss.ID)
			seenSess[ss.ID] = true
			rec := st.sessions[ss.ID]
			if rec == nil {
				rec = newSession(ss.ID)
				st.sessions[ss.ID] = rec
			}
			rec.Host = host
			for _, group := range [][]proto.Pane{ss.Panes, ss.Others} {
				for j := range group {
					p := &group[j]
					seen[p.ID] = true
					stillInSession[p.ID] = true
					pr := st.panes[p.ID]
					if pr == nil {
						pr = newPane(p.ID, ss.ID)
						if acc := st.paneAccents[p.ID]; acc != "" {
							pr.Accent.Set(acc)
						}
						st.panes[p.ID] = pr
					}
					pr.Session = ss.ID
					pr.Host = host
					applyPane(pr, p)
				}
			}
			for j := range ss.Scratch {
				p := &ss.Scratch[j]
				seen[p.ID] = true
				pr := st.panes[p.ID]
				if pr == nil {
					pr = newPane(p.ID, ss.ID)
					st.panes[p.ID] = pr
				}
				pr.Session, pr.Host = proto.BoxID(ss.ID, p.Workspace), host
				applyPane(pr, p)
			}
			if ss.Box != nil {
				st.applyBox(rec, ss.Box, host)
				seenSess[ss.Box.ID] = true
			}
			for j := range ss.Minimized {
				stillInSession[ss.Minimized[j].ID] = true
			}
			for j := range ss.Stacked {
				stillInSession[ss.Stacked[j].ID] = true
			}
			st.applySession(rec, ss)
			name := rec.Name.Peek()
			counts[name]++
			rec.ordinal.Set(counts[name])
		}
	}
	for id, pr := range st.panes {
		if !seen[id] {
			if !stillInSession[id] && seenSess[pr.Session] {
				d := pr.Data.Peek()
				if st.lastClosed == nil {
					st.lastClosed = map[string]proto.CreateParams{}
				}
				if _, already := st.lastClosed[pr.Session]; !already || d.WorkDir() != "" || d.URL != "" {
					st.lastClosed[pr.Session] = proto.CreateParams{
						Split: pr.Session,
						Dir:   d.WorkDir(),
						URL:   d.URL,
					}
				}
			}
			delete(st.panes, id)
			if st.ForgetPane != nil {
				st.ForgetPane(id)
			}
		}
	}
	st.Sessions.Set(ids)
	for id := range st.sessions {
		if !seenSess[id] {
			delete(st.sessions, id)
		}
	}
	if st.Restoring.Peek() && st.restorePlace() {
		st.showCreated(ids)
		return
	}
	if host := st.WaitingHost.Peek(); host != "" {
		if s := st.sessions[st.WaitingSession.Peek()]; s != nil && s.Host == host && !s.Offline.Peek() {
			st.Select(s.ID)
		}
		st.showCreated(ids)
		return
	}
	sel := st.Selected.Peek()
	if st.sessions[sel] == nil {
		sel = ""
		if !st.chose && st.sessions[viewed] != nil && !st.sessions[viewed].Offline.Peek() {
			sel = viewed
		} else {
			for _, id := range ids {
				if !st.sessions[id].Offline.Peek() {
					sel = id
					break
				}
			}
		}
		st.Selected.Set(sel)
		st.reportView()
	}
	st.showCreated(ids)
	st.savePlace()
}

func newSession(id string) *Session {
	return &Session{
		Offline: ui.NewSignal(false), ordinal: ui.NewSignal(0),
		ID:           id,
		Name:         ui.NewSignal(""),
		Project:      ui.NewSignal(""),
		Accent:       ui.NewSignal(""),
		Status:       ui.NewSignal(proto.Status("")),
		Panes:        ui.NewSignalFunc[[]string](nil, slices.Equal),
		PendingSplit: ui.NewSignal[*proto.CreateParams](nil),
		Layout:       ui.NewSignalFunc[*proto.Layout](nil, layout.SameTree),
		Arrange:      ui.NewSignalFunc[*proto.Arrange](nil, func(a, b *proto.Arrange) bool { return reflect.DeepEqual(a, b) }),
		Focus:        ui.NewSignal(""),
		Box:          ui.NewSignal(""),
		Zoomed:       ui.NewSignal(""),
		LayoutMode:   ui.NewSignal(""),
		Workspace:    ui.NewSignal(0),
		Workspaces:   ui.NewSignalFunc[[]proto.Workspace](nil, proto.SameWorkspaces),
		Data:         ui.NewSignalFunc(proto.Session{}, func(a, b proto.Session) bool { return reflect.DeepEqual(a, b) }),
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
		Accent:  ui.NewSignal(""),
		Status:  ui.NewSignal(proto.Status("")),
		Data:    ui.NewSignalFunc(proto.Pane{}, func(a, b proto.Pane) bool { return reflect.DeepEqual(a, b) }),
	}
}

func (st *Store) applySession(r *Session, s *proto.Session) {
	if old := r.Data.Peek().Focus; old != "" && old != s.Focus {
		r.previousPane = old
	}
	r.Data.Set(*s)
	if len(r.pending) == 0 {
		st.display(r, s)
	}
}

func (st *Store) applyBox(under *Session, b *proto.Session, host string) {
	rec := st.sessions[b.ID]
	if rec == nil {
		rec = newSession(b.ID)
		st.sessions[b.ID] = rec
	}
	rec.Host = host
	st.applySession(rec, b)
	if under.scratchFocus == nil {
		under.scratchFocus = map[string]string{}
	}
	under.scratchFocus[b.Name] = b.Focus
	delete(under.scratchOpening, b.Name)
}

func (st *Store) display(r *Session, s *proto.Session) {
	r.Name.Set(s.DisplayName(st.nameSource))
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
	if r.Workspace.Peek() != s.Workspace {
		st.cancelInput(s.ID)
	}
	if !panesSame || r.Workspace.Peek() != s.Workspace {
		r.PendingSplit.Set(nil)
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
	focus := ""
	if p := s.FocusPane(); p != nil {
		focus = p.ID
	}
	r.Focus.Set(focus)
	if s.Box != nil {
		r.Box.Set(s.Box.ID)
	} else {
		r.Box.Set("")
	}
	r.Zoomed.Set(s.Zoomed)
	r.LayoutMode.Set(s.LayoutMode)
	r.Workspace.Set(s.Workspace)
	r.Workspaces.Set(s.Workspaces)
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
	st.sendTo(id, "view", proto.ViewParams{ID: id}, nil)
}

// SetNameSource selects which pane supplies the folder of an unnamed session.
func (st *Store) SetNameSource(source string) {
	if source == st.nameSource {
		return
	}
	st.nameSource = source
	for _, state := range st.hostStates {
		counts := map[string]int{}
		for i := range state.Sessions {
			d := &state.Sessions[i]
			name := d.DisplayName(source)
			counts[name]++
			s := st.sessions[d.ID]
			s.Name.Set(name)
			s.ordinal.Set(counts[name])
		}
	}
}
