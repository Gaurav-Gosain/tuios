package session

import (
	"encoding/json"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type treeLink struct {
	startedBy string
	root      string
}

func (d *Daemon) ownTreeLinks() map[string]treeLink {
	links := make(map[string]treeLink)
	for _, sess := range d.manager.AllSessions() {
		sess.addTreeLinks(links)
	}
	return links
}

func (s *Session) addTreeLinks(links map[string]treeLink) {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	if s.state == nil {
		return
	}
	for i := range s.state.Windows {
		w := &s.state.Windows[i]
		var l treeLink
		if w.StartedBy != nil {
			l.startedBy = w.StartedBy.Window
		}
		if w.AgentLink != nil {
			l.root = w.AgentLink.Root.Window
		}
		links[w.ID] = l
	}
}

func inOwnTree(links map[string]treeLink, id, root string) bool {
	if root == "" || id == root {
		return false
	}
	link, ok := links[id]
	if !ok {
		return false
	}
	if link.root == root {
		return true
	}
	seen := map[string]bool{id: true}
	for range paneOriginMaxDepth {
		up := link.startedBy
		if up == "" {
			return false
		}
		if up == root {
			return true
		}
		if seen[up] {
			return false
		}
		seen[up] = true
		if link, ok = links[up]; !ok {
			return false
		}
	}
	return false
}

func (d *Daemon) holdToOwnTree(verb string, pa *paneAuth, params json.RawMessage, deny func(string) *verbError) (out json.RawMessage, verr *verbError, ok bool) {
	if !pa.grants.Has(GrantFan) || pa.window == "" {
		return nil, nil, false
	}
	var m map[string]json.RawMessage
	if len(strings.TrimSpace(string(params))) > 0 {
		if err := jsonx.Unmarshal(params, &m); err != nil {
			return nil, nil, false
		}
	}
	str := func(name string) string {
		var s string
		if raw, ok := m[name]; ok {
			_ = jsonx.Unmarshal(raw, &s)
		}
		return s
	}
	if m == nil {
		m = map[string]json.RawMessage{}
	}
	set := func(name, value string) {
		raw, _ := jsonx.Marshal(value)
		m[name] = raw
	}
	switch verb {
	case "close-window":
		window := strings.TrimSpace(str("window"))
		if window == "" {
			return nil, nil, false
		}
		name := strings.TrimSpace(str("session"))
		if name == "" {
			name = pa.session
		}
		sess := d.manager.GetSession(name)
		var (
			st  *SessionState
			idx = -1
		)
		if sess != nil {
			st = sess.GetState()
			idx, _ = findWindowStateIndex(st.Windows, window)
		}
		if idx < 0 {
			if sess = d.sessionHoldingWindow(window); sess == nil {
				return nil, nil, false
			}
			st = sess.GetState()
			if idx, _ = findWindowStateIndex(st.Windows, window); idx < 0 {
				return nil, nil, false
			}
		}
		w := st.Windows[idx]
		if !inOwnTree(d.ownTreeLinks(), w.ID, pa.window) {
			return nil, deny(verb + " needs the admin grant for window " + shortWindowID(w.ID) +
				". Without it, a pane with the fan grant closes only the panes it started and the panes they started"), true
		}
		set("session", sess.Name())
		set("window", w.ID)
	case "wait-for":
		if strings.TrimSpace(str("select")) == "" {
			return nil, nil, false
		}
		set("under", pa.window)
	default:
		return nil, nil, false
	}
	out, err := jsonx.Marshal(m)
	if err != nil {
		return nil, newVerbError(ErrVerbInternal, "could not encode the params: "+err.Error()), true
	}
	return out, nil, true
}
