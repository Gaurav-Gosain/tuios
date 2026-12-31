package session

func (s *Session) keepStripLocked(ws int, strip *ScrollStripState) {
	if s.state.CurrentWorkspace == ws {
		return
	}
	if s.strips == nil {
		s.strips = map[int]*ScrollStripState{}
	}
	s.strips[ws] = strip
	if s.state.ScrollStrip == strip {
		s.state.ScrollStrip = s.strips[s.state.CurrentWorkspace]
	}
}
