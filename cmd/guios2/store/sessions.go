package store

import (
	"encoding/json"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Rename gives the session id a name. An empty name, or the name it has,
// changes nothing. done hears the answer and may be nil.
func (st *Store) Rename(id, name string, done func(error)) {
	s := st.sessions[id]
	if s == nil || name == "" || name == s.Name.Peek() {
		return
	}
	s.Name.Set(name)
	st.sendThen("rename", proto.RenameParams{ID: id, Name: name}, done)
}

// CloseSession ends the session id and its panes. When the stage shows
// it, the stage moves to the session after it, else the one before.
func (st *Store) CloseSession(id string) {
	if st.sessions[id] == nil {
		return
	}
	if st.Selected.Peek() == id {
		ids := st.Sessions.Peek()
		i := slices.Index(ids, id)
		next := ""
		switch {
		case i >= 0 && i+1 < len(ids):
			next = ids[i+1]
		case i > 0:
			next = ids[i-1]
		}
		if next != "" {
			st.Select(next)
		}
	}
	st.sendThen("close", proto.CloseParams{ID: id}, nil)
}

// RestartSession starts an ended session's program again.
func (st *Store) RestartSession(id string) {
	st.sendThen("restart", proto.IDParams{ID: id}, nil)
}

// SetSessionAccent sets the colour of the session id: a terminal colour
// name or a #rrggbb literal, "" for none.
func (st *Store) SetSessionAccent(id, accent string) {
	s := st.sessions[id]
	if s == nil {
		return
	}
	s.Accent.Set(accent)
	st.sendThen("verb", proto.VerbParams{Verb: "set-session-accent", Session: id, Args: map[string]any{"accent": accent}}, nil)
}

// NewSession starts a session after the session after, in its project,
// or at the end when after is "".
func (st *Store) NewSession(after string) {
	p := proto.CreateParams{}
	if s := st.sessions[after]; s != nil {
		d := s.Data.Peek()
		p.Project, p.After, p.Cols, p.Rows = d.Project, after, d.Cols, d.Rows
	}
	st.sendThen("create", p, nil)
}

// RenameWorkspace names the workspace n of a session. An empty name
// clears it, so the workspace shows its number. done hears the answer
// and may be nil.
func (st *Store) RenameWorkspace(session string, n int, name string, done func(error)) {
	if s := st.sessions[session]; s != nil {
		ws := slices.Clone(s.Workspaces.Peek())
		for i := range ws {
			if ws[i].N == n {
				ws[i].Name = name
			}
		}
		s.Workspaces.Set(ws)
	}
	st.sendThen("workspace.rename", proto.NameWorkspaceParams{Session: session, Workspace: n, Name: name}, done)
}

// RestorePane brings a minimized pane back to its session's layout.
func (st *Store) RestorePane(session, pane string) {
	st.Arrange(proto.ArrangeParams{Session: session, Op: "restore", Pane: pane})
}

// CreateSession asks the daemon for a new session. The stage shows the
// first session the daemon reports after it.
func (st *Store) CreateSession(p proto.CreateParams, done func(error)) {
	st.ExpectNew()
	st.sendThen("create", p, done)
}

// ExpectNew has the stage show the next session the daemon reports, as
// one a verb is about to make.
func (st *Store) ExpectNew() {
	st.creating = map[string]bool{}
	for _, id := range st.Sessions.Peek() {
		st.creating[id] = true
	}
}

// Commander returns what the store sends its commands to, nil while the
// app is not connected.
func (st *Store) Commander() Commander { return st.cmd }

func (st *Store) showCreated(ids []string) {
	if st.creating == nil {
		return
	}
	for _, id := range ids {
		if !st.creating[id] {
			st.creating = nil
			st.Select(id)
			return
		}
	}
}

// RestartPane starts the program of a pane again.
func (st *Store) RestartPane(pane string, done func(error)) {
	st.sendThen("restart", proto.IDParams{ID: pane}, done)
}

// Verb runs a verb of the tuios daemon on a session (an id, "" for none).
// done hears the answer on another goroutine, and may be nil.
func (st *Store) Verb(session, verb string, args map[string]any, done func(error)) {
	st.sendThen("verb", proto.VerbParams{Verb: verb, Session: session, Args: args}, done)
}

// VerbRaw runs a daemon verb and returns its JSON response asynchronously.
func (st *Store) VerbRaw(session, verb string, args map[string]any, done func(json.RawMessage, error)) {
	c, ok := st.cmdForSession(session).(interface {
		Call(method string, params, out any) error
	})
	if !ok {
		if done != nil {
			done(nil, errNotConnected)
		}
		return
	}
	go func() {
		var raw json.RawMessage
		err := c.Call("verb", proto.VerbParams{Verb: verb, Session: session, Args: args}, &raw)
		if done != nil {
			done(raw, err)
		}
	}()
}

// Shutdown stops the tuios daemon and every session in it.
func (st *Store) Shutdown(done func(error)) { st.sendThen("shutdown", nil, done) }

func (st *Store) cmdForSession(sessionID string) Commander {
	if s := st.sessions[sessionID]; s != nil && s.Host != "" {
		if c := st.hostCmd[s.Host]; c != nil {
			return c
		}
	}
	return st.cmd
}

func (st *Store) sendForHost(host, method string, params any, done func(error)) {
	c := st.cmd
	if host != "" {
		if hc := st.hostCmd[host]; hc != nil {
			c = hc
		}
	}
	if c == nil {
		if done != nil {
			done(errNotConnected)
		}
		return
	}
	c.Go(method, params, done)
}

func (st *Store) sendThen(method string, params any, done func(error)) {
	st.sendForHost("", method, params, done)
}
