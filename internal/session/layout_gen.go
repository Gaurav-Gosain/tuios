package session

// SessionLayoutGeneration is the newest layout generation this client has
// taken from the daemon, or zero when it has taken none.
func (c *TUIClient) SessionLayoutGeneration() uint64 {
	c.multiClientMu.RLock()
	defer c.multiClientMu.RUnlock()
	return c.sessionLayoutGen
}

func (s *Session) keepRectsOfStaleLayout(state *SessionState) bool {
	gen := state.LayoutGen
	state.LayoutGen = 0
	s.sizeMu.RLock()
	rectGen := s.rectGen
	s.sizeMu.RUnlock()
	if gen == 0 || gen >= rectGen {
		return false
	}
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	kept := false
	for i := range state.Windows {
		w := &state.Windows[i]
		cur, ok := findWindowState(s.state, w.ID)
		if !ok {
			continue
		}
		if w.X != cur.X || w.Y != cur.Y || w.Width != cur.Width || w.Height != cur.Height {
			w.X, w.Y, w.Width, w.Height = cur.X, cur.Y, cur.Width, cur.Height
			kept = true
		}
	}
	return kept
}

func (s *Session) layoutSnapshot() SessionResizePayload {
	s.sizeMu.RLock()
	defer s.sizeMu.RUnlock()
	return SessionResizePayload{
		Width:         s.width,
		Height:        s.height,
		Reserve:       s.reserve,
		Generation:    s.layoutGen,
		Policy:        s.sizePolicy,
		SizedBy:       s.sizedBy.Machine,
		SizedByClient: s.sizedBy.Client,
		SizedByKind:   s.sizedBy.Kind,
	}
}
