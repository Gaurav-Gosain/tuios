package store

import (
	"encoding/json"
	"os"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type place struct {
	Host, Session, Pane    string
	Index, Workspace, Tile int
}

// Remember restores the last selection once and records later changes.
func (st *Store) Remember(path string) {
	st.placePath = path
	b, err := os.ReadFile(path)
	if err == nil && json.Unmarshal(b, &st.last) == nil && st.last.Session != "" {
		st.restoring = true
	}
}

func (st *Store) savePlace() {
	if st.placePath == "" || st.restoring || st.cmd == nil {
		return
	}
	s := st.sessions[st.Selected.Peek()]
	if s == nil {
		return
	}
	p := place{Host: s.Host, Session: s.ID, Workspace: s.Workspace.Peek(), Pane: s.Focus.Peek()}
	p.Tile = slices.Index(s.Panes.Peek(), p.Pane)
	for _, id := range st.Sessions.Peek() {
		if id == s.ID {
			break
		}
		if st.sessions[id].Host == s.Host {
			p.Index++
		}
	}
	if st.last == p {
		return
	}
	b, err := json.Marshal(p)
	if err == nil && atomicfile.WritePrivate(st.placePath, b, false) == nil {
		st.last = p
	}
}

// CheckHosts releases a saved selection if the daemon no longer lists its machine.
func (st *Store) CheckHosts(known map[string]bool) {
	for _, host := range slices.Clone(st.hostOrder) {
		if host != "" && !known[host] {
			if st.WaitingHost.Peek() == host {
				st.WaitingHost.Set("")
				st.WaitingSession.Set("")
			}
			st.forgetHost(host)
		}
	}
	if st.restoring && st.last.Host != "" && !known[st.last.Host] {
		st.restoring = false
		st.applyMerged()
	}
}

func (st *Store) restorePlace() bool {
	p := st.last
	state, ok := st.hostStates[p.Host]
	if !ok {
		return true
	}
	st.restoring = false
	if len(state.Sessions) == 0 {
		return false
	}
	s := st.sessions[p.Session]
	if s == nil || s.Host != p.Host {
		st.Select(state.Sessions[min(max(0, p.Index), len(state.Sessions)-1)].ID)
		return true
	}
	st.Select(s.ID)
	target := p.nearest(s.Data.Peek())
	if target != "" && target != s.Focus.Peek() {
		st.sendTo(s.ID, "focus", proto.FocusParams{Session: s.ID, Pane: target}, nil)
	}
	return true
}

func (p place) nearest(s proto.Session) string {
	var ids []string
	best := 10
	for _, w := range s.Workspaces {
		if slices.Contains(w.PaneIDs, p.Pane) {
			return p.Pane
		}
		distance := max(w.N-p.Workspace, p.Workspace-w.N)
		if len(w.PaneIDs) > 0 && distance < best {
			best, ids = distance, w.PaneIDs
		}
	}
	if len(ids) == 0 {
		return ""
	}
	return ids[min(max(0, p.Tile), len(ids)-1)]
}
