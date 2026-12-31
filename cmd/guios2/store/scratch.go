package store

import (
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const scratchOpenMax = 10 * time.Second

// Scratch is a scratch terminal: the one of [scratch], or a command entry of
// type scratch. Title is the name its box shows, and Width and Height are
// cells or a percent of the pane area.
type Scratch struct {
	Name, Title   string
	Width, Height string
	Command       []string
}

// BoxCells is the size of the box of a scratch terminal in a pane area of cols
// by rows cells, its frame of one cell on each side included.
func (sc Scratch) BoxCells(cols, rows int) (w, h int) {
	return session.ResolvePopupSize(sc.Width, session.PopupDefaultWidth, cols, session.PopupMinWidth+2),
		session.ResolvePopupSize(sc.Height, session.PopupDefaultHeight, rows, session.PopupMinHeight+2)
}

// ScratchName is the name of the scratch terminal the pane p belongs to.
func ScratchName(p proto.Pane) string {
	if p.ScratchName == "" {
		return config.DefaultScratchName
	}
	return p.ScratchName
}

// Active is the session the keys act on: the scratch box while one is on the
// screen, else the session the stage shows. It is nil when there is none.
func (st *Store) Active() *Session {
	s := st.sessions[st.Selected.Peek()]
	if s == nil {
		return nil
	}
	if b := st.sessions[s.Box.Peek()]; b != nil {
		return b
	}
	return s
}

// WatchActive is Active for a component, which it wakes on a change.
func (st *Store) WatchActive() *Session {
	s := st.sessions[st.Selected.Get()]
	if s == nil {
		return nil
	}
	if b := st.sessions[s.Box.Get()]; b != nil {
		return b
	}
	return s
}

// Under is the session under the scratch box id, or the session id itself.
func (st *Store) Under(id string) *Session { return st.sessions[proto.BoxOwner(id)] }

func (st *Store) inBox(id string) bool { return proto.BoxOwner(id) != id }

func (st *Store) homeOf(session, pane string) string {
	if p := st.panes[pane]; p != nil && proto.BoxOwner(p.Session) == proto.BoxOwner(session) && st.sessions[p.Session] != nil {
		return p.Session
	}
	return proto.BoxOwner(session)
}

// ToggleScratch shows a scratch terminal of the session, or hides it when it is
// on the screen. The first call starts it, in the folder of the pane with the
// focus. fail hears why it did not start.
func (st *Store) ToggleScratch(id string, sc Scratch, fail func(error)) {
	s := st.Under(id)
	if s == nil || s.Offline.Peek() {
		return
	}
	d := s.Data.Peek()
	if b := st.sessions[s.Box.Peek()]; b != nil && b.Name.Peek() == sc.Name {
		st.HideScratch(s.ID)
		return
	}
	first, last := "", ""
	for _, p := range d.Scratch {
		if ScratchName(p) != sc.Name {
			continue
		}
		if first == "" {
			first = p.ID
		}
		if s.scratchFocus[sc.Name] == p.ID {
			last = p.ID
		}
	}
	if last == "" {
		last = first
	}
	if last != "" {
		st.FocusPane(s.ID, last)
		return
	}
	if at, ok := s.scratchOpening[sc.Name]; ok && time.Since(at) < scratchOpenMax {
		return
	}
	if s.scratchOpening == nil {
		s.scratchOpening = map[string]time.Time{}
	}
	s.scratchOpening[sc.Name] = time.Now()
	from := s
	if b := st.sessions[s.Box.Peek()]; b != nil {
		from = b
	}
	p := proto.ScratchParams{Session: s.ID, Name: sc.Name, Title: sc.Title, Width: sc.Width, Height: sc.Height, Command: sc.Command}
	if pane := st.panes[from.Focus.Peek()]; pane != nil {
		pd := pane.Data.Peek()
		if p.Dir = pd.WorkDir(); pd.Host == "" {
			p.From = pane.ID
		}
	}
	post := st.Post
	st.sendTo(s.ID, "scratch", p, func(err error) {
		end := func() {
			delete(s.scratchOpening, sc.Name)
			if err != nil && fail != nil {
				fail(err)
			}
		}
		if post != nil {
			post(end)
		} else {
			end()
		}
	})
}

// HideScratch hides the scratch box of the session and gives the focus back to
// the pane under it. It reports whether a box was on the screen.
func (st *Store) HideScratch(id string) bool {
	s := st.Under(id)
	if s == nil || st.sessions[s.Box.Peek()] == nil {
		return false
	}
	if back := s.Focus.Peek(); slices.Contains(s.Panes.Peek(), back) {
		st.FocusPane(s.ID, back)
		return true
	}
	st.change(s.ID, "workspace", proto.WorkspaceParams{Session: s.ID, Workspace: s.Workspace.Peek()}, nil)
	return true
}

func (st *Store) refuseScratchMove(pane string) bool {
	p := st.panes[pane]
	if p == nil || !st.inBox(p.Session) {
		return false
	}
	if st.Notify != nil {
		st.Notify("A scratch pane stays in its scratch group.")
	}
	return true
}

// SetBoxGrid tells the daemon connections how many cells the inside of the
// scratch box holds.
func (st *Store) SetBoxGrid(cols, rows int) {
	p := st.grid
	p.BoxCols, p.BoxRows = cols, rows
	st.setGrid(p)
}

// GridOf is the area in cells the panes of s are laid out in: the inside of the
// box for a scratch box.
func (st *Store) GridOf(s *Session) (cols, rows int) {
	if st.inBox(s.ID) && st.grid.BoxCols > 0 {
		return st.grid.BoxCols, st.grid.BoxRows
	}
	return st.grid.Cols, st.grid.Rows
}
