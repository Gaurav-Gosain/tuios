package store

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Rename gives the session id a name. An empty name, or the name it has,
// changes nothing.
func (st *Store) Rename(id, name string) {
	s := st.sessions[id]
	if s == nil || name == "" || name == s.Name.Peek() {
		return
	}
	s.Name.Set(name)
	st.send("rename", proto.RenameParams{ID: id, Name: name})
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
	st.send("close", proto.CloseParams{ID: id})
}

// RestartSession starts an ended session's program again.
func (st *Store) RestartSession(id string) {
	st.send("restart", proto.IDParams{ID: id})
}

// SetSessionAccent sets the colour of the session id: a terminal colour
// name or a #rrggbb literal, "" for none.
func (st *Store) SetSessionAccent(id, accent string) {
	s := st.sessions[id]
	if s == nil {
		return
	}
	s.Accent.Set(accent)
	st.send("verb", proto.VerbParams{Verb: "set-session-accent", Session: id, Args: map[string]any{"accent": accent}})
}

// NewSession starts a session after the session after, in its project,
// or at the end when after is "".
func (st *Store) NewSession(after string) {
	p := proto.CreateParams{}
	if s := st.sessions[after]; s != nil {
		d := s.Data.Peek()
		p.Project, p.After, p.Cols, p.Rows = d.Project, after, d.Cols, d.Rows
	}
	st.send("create", p)
}

// RenameWorkspace names the workspace n of a session. An empty name
// clears it, so the workspace shows its number.
func (st *Store) RenameWorkspace(session string, n int, name string) {
	if s := st.sessions[session]; s != nil {
		ws := slices.Clone(s.Workspaces.Peek())
		for i := range ws {
			if ws[i].N == n {
				ws[i].Name = name
			}
		}
		s.Workspaces.Set(ws)
	}
	st.send("workspace.rename", proto.NameWorkspaceParams{Session: session, Workspace: n, Name: name})
}

// RestorePane brings a minimized pane back to its session's layout.
func (st *Store) RestorePane(session, pane string) {
	st.Arrange(proto.ArrangeParams{Session: session, Op: "restore", Pane: pane})
}
