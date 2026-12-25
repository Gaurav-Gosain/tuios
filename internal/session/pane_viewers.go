package session

import (
	"encoding/json"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// ViewerReport is what a viewer says about the terminal it shows a pane in.
// See daemonclient.ViewerReport.
type ViewerReport = daemonclient.ViewerReport

type sessionViewers struct {
	mu    sync.Mutex
	order []string
	by    map[string]ViewerReport
	panes map[string]string
	focus map[string]string

	tuiKitty, tuiSixel bool
}

func (s *Session) addViewer(holder, window string, r ViewerReport) {
	s.viewers.mu.Lock()
	if s.viewers.by == nil {
		s.viewers.by = make(map[string]ViewerReport)
		s.viewers.panes = make(map[string]string)
	}
	s.viewers.panes[holder] = window
	if _, ok := s.viewers.by[holder]; !ok {
		s.viewers.order = append(s.viewers.order, holder)
	}
	s.viewers.by[holder] = r
	s.viewers.mu.Unlock()
	s.applyViewers()
}

func (s *Session) removeViewer(holder string) {
	s.viewers.mu.Lock()
	if _, ok := s.viewers.by[holder]; !ok {
		s.viewers.mu.Unlock()
		return
	}
	delete(s.viewers.by, holder)
	delete(s.viewers.panes, holder)
	for i, h := range s.viewers.order {
		if h == holder {
			s.viewers.order = append(s.viewers.order[:i], s.viewers.order[i+1:]...)
			break
		}
	}
	s.viewers.mu.Unlock()
	s.applyViewers()
}

func (s *Session) noteTUIGraphics(kitty, sixel bool) {
	s.viewers.mu.Lock()
	s.viewers.tuiKitty, s.viewers.tuiSixel = kitty, sixel
	s.viewers.mu.Unlock()
}

func (s *Session) rexBlocksOf(window string) []string {
	s.viewers.mu.Lock()
	defer s.viewers.mu.Unlock()
	var out []string
	for _, h := range s.viewers.order {
		if r := s.viewers.by[h]; r.RexBlock != "" && s.viewers.panes[h] == window {
			out = append(out, r.RexBlock)
		}
	}
	return out
}

func (s *Session) applyViewers() {
	tui := s.tuiClients.Load() > 0
	s.viewers.mu.Lock()
	kitty, sixel := false, false
	if tui {
		kitty, sixel = s.viewers.tuiKitty, s.viewers.tuiSixel
	}
	for _, r := range s.viewers.by {
		kitty = kitty || r.Kitty
		sixel = sixel || r.Sixel
	}
	if tui {
		s.viewers.mu.Unlock()
		s.SetKittyAdvertised(kitty)
		s.SetSixelAdvertised(sixel || kitty)
		return
	}
	if len(s.viewers.order) == 0 {
		s.viewers.mu.Unlock()
		return
	}
	newest := s.viewers.by[s.viewers.order[len(s.viewers.order)-1]]
	for _i := len(s.viewers.order) - 1; _i >= 0; _i-- {
		h := s.viewers.order[_i]
		if r := s.viewers.by[h]; r.Bg != "" || r.Fg != "" || r.Palette != "" {
			newest = r
			break
		}
	}
	s.viewers.mu.Unlock()
	s.applyReportColors(newest.Bg, newest.Fg, newest.Palette)
	s.SetKittyAdvertised(kitty)
	s.SetSixelAdvertised(sixel || kitty)
}

func (s *Session) noteTUIClients(n int) {
	s.tuiClients.Store(int32(n))
	s.ptysMu.RLock()
	ptys := make([]*PTY, 0, len(s.ptys))
	for _, p := range s.ptys {
		ptys = append(ptys, p)
	}
	s.ptysMu.RUnlock()
	for _, p := range ptys {
		p.setNoClients(n == 0)
	}
	s.applyViewers()
}

func (d *Daemon) verbReportViewer(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string        `json:"session"`
		Window  string        `json:"window"`
		Viewer  *ViewerReport `json:"viewer"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if cs == nil {
		return nil, newVerbError(ErrVerbForbidden, "report-viewer needs a connection")
	}
	if p.Window == "" {
		return nil, invalidParam("window", "report-viewer needs window: the id or name of the pane the viewer shows.")
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	state := sess.GetState()
	idx, err := findWindowStateIndex(state.Windows, p.Window)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	window := state.Windows[idx].ID
	d.dropConnViewer(cs)
	if p.Viewer != nil {
		cs.mu.Lock()
		cs.viewerSess, cs.viewerReport = sess, *p.Viewer
		cs.mu.Unlock()
		sess.addViewer(cs.clientID, window, *p.Viewer)
		d.rexViewersChanged(*p.Viewer)
	}
	return map[string]any{"type": "viewer", "session": sess.Name(), "window": window}, nil
}

func (d *Daemon) dropConnViewer(cs *connState) {
	cs.mu.Lock()
	sess, r := cs.viewerSess, cs.viewerReport
	cs.viewerSess, cs.viewerReport = nil, ViewerReport{}
	cs.mu.Unlock()
	if sess != nil {
		sess.removeViewer(cs.clientID)
		d.rexViewersChanged(r)
	}
}
