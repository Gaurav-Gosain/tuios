package app

import tea "charm.land/bubbletea/v2"

func (m *OS) focusCaret() *tea.Cursor {
	if top, ok := m.topOverlayHit(); ok {
		switch top.Kind {
		case "inbox":
			if c := m.inboxCaret(); c != nil {
				return c
			}
		case overlayKindFiles:
			if c := m.filesCaret(); c != nil {
				return c
			}
		}
		for _, r := range top.Rows {
			if !r.Focus {
				continue
			}
			x := r.Rect.X0
			if x == 0 {
				x = top.Geo.BodyX
			}
			return tea.NewCursor(top.OriginX+x, top.OriginY+r.Rect.Y0)
		}
		return tea.NewCursor(top.OriginX+top.Geo.BodyX, top.OriginY+top.Geo.BodyY)
	}
	if m.AnyOverlayOpen() || m.Mode == TerminalMode {
		return nil
	}
	w := m.GetFocusedWindow()
	if w == nil {
		return nil
	}
	_, title, body := m.helpPaneRects(w)
	switch {
	case !title.Empty():
		return tea.NewCursor(title.Min.X, title.Min.Y)
	case !body.Empty():
		return tea.NewCursor(body.Min.X, body.Min.Y)
	}
	return nil
}

func (m *OS) topOverlayHit() (overlayPanelHit, bool) {
	best, found := overlayPanelHit{}, false
	for _, h := range m.OverlayHits {
		if !found || h.Z >= best.Z {
			best, found = h, true
		}
	}
	return best, found
}

func (m *OS) inboxCaret() *tea.Cursor {
	ck := &m.Inbox.ck
	for _, h := range ck.hits {
		if h.kind == ckHitRow && h.key == ck.key {
			return tea.NewCursor(h.x0, h.y0)
		}
	}
	return nil
}

func (m *OS) filesCaret() *tea.Cursor {
	t := m.filesTabCur()
	if t == nil || t.focus < 0 || t.focus >= len(t.sides) || t.sides[t.focus] == nil {
		return nil
	}
	s := t.sides[t.focus]
	row := s.cursor - s.scroll
	if row < 0 || row >= s.rowsN || s.box.w <= 0 {
		return nil
	}
	return tea.NewCursor(s.box.x+1, s.rowsTop+row)
}
