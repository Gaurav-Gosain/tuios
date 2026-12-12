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
