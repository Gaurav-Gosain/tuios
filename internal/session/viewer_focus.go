package session

import "slices"

func (d *Daemon) moveViewerFocus(src, dst *Session, window string) {
	d.hostFocusMu.Lock()
	defer d.hostFocusMu.Unlock()
	src.viewers.mu.Lock()
	defer src.viewers.mu.Unlock()
	dst.viewers.mu.Lock()
	defer dst.viewers.mu.Unlock()
	for holder, pane := range src.viewers.focus {
		if pane != window {
			continue
		}
		if dst.viewers.focus == nil {
			dst.viewers.focus = make(map[string]string)
		}
		dst.viewers.focus[holder] = window
		delete(src.viewers.focus, holder)
	}
}

func (d *Daemon) setViewerFocusLocked(s *Session, holder, window string) {
	s.viewers.mu.Lock()
	old := s.viewers.focus[holder]
	s.viewers.mu.Unlock()
	if old == window {
		return
	}
	focused := ""
	if st := s.GetState(); st != nil {
		focused = st.FocusedWindowID
	}
	var panes []string
	for _, w := range []string{old, window, focused} {
		if w != "" && !slices.Contains(panes, w) {
			panes = append(panes, w)
		}
	}
	before := make([]bool, len(panes))
	for i, w := range panes {
		before[i] = s.paneHasFocus(w)
	}
	s.viewers.mu.Lock()
	if window == "" {
		delete(s.viewers.focus, holder)
	} else {
		if s.viewers.focus == nil {
			s.viewers.focus = make(map[string]string)
		}
		s.viewers.focus[holder] = window
	}
	s.viewers.mu.Unlock()
	for i, w := range panes {
		now := s.paneHasFocus(w)
		if now == before[i] {
			continue
		}
		pty, err := d.resolvePTYForTarget(s, w)
		if err != nil || !pty.FocusReportingOn() {
			continue
		}
		report := focusOutReport
		if now {
			report = focusInReport
		}
		_, _ = pty.Write([]byte(report))
	}
}

func (s *Session) viewerFocusOn(window string) bool {
	s.viewers.mu.Lock()
	defer s.viewers.mu.Unlock()
	for _, w := range s.viewers.focus {
		if window == "" || w == window {
			return true
		}
	}
	return false
}

func (s *Session) noteViewerLooked(window string, moved bool) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if s.state == nil {
		return
	}
	s.markCompletionSeenLocked(window)
	if moved {
		s.emit(SessionEvent{Type: eventPaneFocused, Window: window})
	}
}
