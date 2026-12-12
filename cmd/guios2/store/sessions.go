package store

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// CloseSession ends the session id and its panes. When the stage shows
// it, the stage moves to the next session first.
func (st *Store) CloseSession(id string) {
	if st.sessions[id] == nil {
		return
	}
	if st.Selected.Peek() == id {
		ids := st.Sessions.Peek()
		i := slices.Index(ids, id)
		next := ""
		if i+1 < len(ids) {
			next = ids[i+1]
		} else if i > 0 {
			next = ids[i-1]
		}
		if next != "" {
			st.Select(next)
		}
	}
	st.sendThen("close", proto.CloseParams{ID: id}, nil)
}

// RenameSession gives the session id a new name.
func (st *Store) RenameSession(id, name string, done func(error)) {
	if s := st.sessions[id]; s != nil && name != "" {
		s.Name.Set(name)
		st.sendThen("rename", proto.RenameParams{ID: id, Name: name}, done)
	}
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

// RenameWorkspace names workspace n of the session id. An empty name
// gives it its number back.
func (st *Store) RenameWorkspace(id string, n int, name string, done func(error)) {
	st.sendThen("workspace.rename", proto.NameWorkspaceParams{Session: id, Workspace: n, Name: name}, done)
}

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

// Shutdown stops the tuios daemon and every session in it.
func (st *Store) Shutdown(done func(error)) { st.sendThen("shutdown", nil, done) }

func (st *Store) sendThen(method string, params any, done func(error)) {
	if st.cmd == nil {
		if done != nil {
			done(errNotConnected)
		}
		return
	}
	st.cmd.Go(method, params, done)
}
