package store

import (
	"encoding/json"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Rename gives the session id a name. An empty name, or the name it has,
// changes nothing. done hears the answer and may be nil.
func (st *Store) Rename(id, name string, done func(error)) {
	id = proto.BoxOwner(id)
	s := st.sessions[id]
	if s == nil || name == "" || name == s.Name.Peek() {
		return
	}
	st.change(id, "rename", proto.RenameParams{ID: id, Name: name}, done)
}

// CloseSession ends the session id and its panes. When the stage shows
// it, the stage moves to the session after it, else the one before.
func (st *Store) CloseSession(id string) {
	id = proto.BoxOwner(id)
	if st.sessions[id] == nil {
		return
	}
	next := ""
	if st.Selected.Peek() == id {
		ids := st.Sessions.Peek()
		i := slices.Index(ids, id)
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
	post := st.Post
	st.sendTo(id, "close", proto.CloseParams{ID: id}, func(err error) {
		if err == nil {
			return
		}
		restore := func() {
			if next != "" && st.Selected.Peek() == next {
				st.Select(id)
			}
			if st.Notify != nil {
				st.Notify(err.Error())
			}
		}
		if post != nil {
			post(restore)
		} else {
			restore()
		}
	})
}

// RestartSession starts an ended session's program again.
func (st *Store) RestartSession(id string) {
	id = proto.BoxOwner(id)
	st.sendTo(id, "restart", proto.IDParams{ID: id}, nil)
}

// SetSessionAccent sets the colour of the session id: a terminal colour
// name or a #rrggbb literal, "" for none.
func (st *Store) SetSessionAccent(id, accent string) {
	id = proto.BoxOwner(id)
	s := st.sessions[id]
	if s == nil {
		return
	}
	s.Accent.Set(accent)
	st.sendTo(id, "verb", proto.VerbParams{Verb: "set-session-accent", Session: id, Args: map[string]any{"accent": accent}}, nil)
}

// NewSession starts a session after the session after, in its project,
// or at the end when after is "".
func (st *Store) NewSession(after string) {
	after = proto.BoxOwner(after)
	p := proto.CreateParams{}
	if s := st.sessions[after]; s != nil {
		d := s.Data.Peek()
		p.Project, p.After, p.Cols, p.Rows = d.Project, after, d.Cols, d.Rows
	}
	st.CreateSession(p, nil)
}

// RenameWorkspace names the workspace n of a session. An empty name
// clears it, so the workspace shows its number. done hears the answer
// and may be nil.
func (st *Store) RenameWorkspace(session string, n int, name string, done func(error)) {
	session = proto.BoxOwner(session)
	st.change(session, "workspace.rename", proto.NameWorkspaceParams{Session: session, Workspace: n, Name: name}, done)
}

// RestorePane brings a minimized pane back to its session's layout.
func (st *Store) RestorePane(session, pane string) {
	st.Arrange(proto.ArrangeParams{Session: session, Op: "restore", Pane: pane})
}

type sessionRequest struct {
	id    string
	input *splitInput
}

// CreateSession selects the session identified by the creation reply.
func (st *Store) CreateSession(p proto.CreateParams, done func(error)) {
	cl, ok := st.cmd.(interface {
		CreateID(proto.CreateParams) (string, error)
	})
	post := st.Post
	if !ok || post == nil {
		st.ExpectNew()
		st.sendThen("create", p, done)
		return
	}
	q := &sessionRequest{input: &splitInput{session: st.Selected.Peek()}}
	st.request = q
	st.opening = q.input
	name := p.Name
	if name == "" {
		name = "New session"
	}
	st.OpeningSession.Set(name)
	go func() {
		id, err := cl.CreateID(p)
		post(func() {
			if st.request != q {
				return
			}
			if err != nil || id == "" {
				st.cancelCreate()
				if done == nil && st.Notify != nil {
					msg := "The daemon did not return a session. Try again."
					if err != nil {
						msg = err.Error()
					}
					st.Notify(msg)
				}
				return
			}
			q.id = id
			st.showCreated(st.Sessions.Peek())
		})
		if done != nil {
			done(err)
		}
	}()
}

func (st *Store) cancelCreate() {
	if st.request == nil {
		return
	}
	if st.opening == st.request.input {
		st.opening = nil
	}
	st.request = nil
	st.OpeningSession.Set("")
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
	if q := st.request; q != nil {
		if s := st.sessions[q.id]; s != nil && s.Host == "" && s.Focus.Peek() != "" {
			active := st.opening == q.input
			st.cancelCreate()
			st.Select(q.id)
			if active && len(q.input.keys) > 0 && len(s.Panes.Peek()) == 1 {
				q.input.session, q.input.target = q.id, s.Focus.Peek()
				st.opening = q.input
				st.FlushSplit(q.input.target)
			}
		}
		return
	}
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
	st.sendTo(pane, "restart", proto.IDParams{ID: pane}, done)
}

// Verb runs a verb of the tuios daemon on a session (an id, "" for none).
// done hears the answer on another goroutine, and may be nil.
func (st *Store) Verb(session, verb string, args map[string]any, done func(error)) {
	st.sendTo(session, "verb", proto.VerbParams{Verb: verb, Session: session, Args: args}, done)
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
		return st.hostCmd[s.Host]
	}
	return st.cmd
}

func (st *Store) sendTo(id, method string, params any, done func(error)) {
	if p := st.panes[id]; p != nil {
		id = p.Session
	}
	c := st.cmdForSession(id)
	if c == nil {
		if done != nil {
			done(errNotConnected)
		}
		return
	}
	c.Go(method, params, done)
}

func (st *Store) sendThen(method string, params any, done func(error)) {
	st.sendTo("", method, params, done)
}
