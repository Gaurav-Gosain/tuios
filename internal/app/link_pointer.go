package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

// LinkHoverActive reports whether the pointer is on a link. The motion filter
// reads it so one event still arrives after the pointer leaves, which is what
// clears the highlight.
func (m *OS) LinkHoverActive() bool { return m.linkHoverOn }

// HoveredLink returns the run under the pointer and whether there is one.
func (m *OS) HoveredLink() (PaneLink, bool) {
	if !m.linkHoverOn {
		return PaneLink{}, false
	}
	return m.linkHover, true
}

func (m *OS) linkHoverFor(window *terminal.Window) (PaneLink, bool) {
	if !m.linkHoverOn || window == nil || m.linkHover.WindowID != window.ID {
		return PaneLink{}, false
	}
	return m.linkHover, true
}

// PointerOverLink reports whether a link sits under absolute screen (x, y),
// without recording anything.
//
// It is what the motion filter asks. A link can be anywhere a program printed,
// but a filter that passed every motion over a pane's content box would
// compose a frame per cell the pointer crossed over any pane at all: a sweep
// across an idle shell would cost one full compose per cell. Asking the pane
// whether there is a link under the cell costs one cell read (marked links) or
// one row scan (bare URLs), which is a hundredth of the frame it decides
// against.
//
// The tests are the ones LinkHoverAt applies, so a motion the filter passes
// on this answer is a motion the handler will underline something for.
func (m *OS) PointerOverLink(x, y int) bool {
	if !linksEnabled(&m.Settings) {
		return false
	}
	idx := m.WindowAt(x, y)
	if idx < 0 {
		return false
	}
	window := m.Windows[idx]
	if m.hoverSuppressedByGuest(window) {
		return false
	}
	termX, termY, inContent := window.ScreenToTerminal(x, y)
	if !inContent {
		return false
	}
	if _, ok := resolvePaneLink(window, termX, termY, &m.Settings); ok {
		return true
	}
	_, ok := m.panePathAt(window, termX, termY, pathPeek)
	return ok
}

// NotePointerSeen records where the host last put the pointer. The motion
// filter calls it for every motion, including the ones it then drops, so the
// answer is current wherever the pointer is and not only where a hover lives.
func (m *OS) NotePointerSeen(x, y int) {
	m.pointerSeenX, m.pointerSeenY = x, y
}

// PointerSeen is the position NotePointerSeen last recorded, falling back to
// the last motion that reached Update for a client whose filter never ran.
func (m *OS) PointerSeen() (x, y int) {
	if m.pointerSeenX > 0 || m.pointerSeenY > 0 {
		return m.pointerSeenX, m.pointerSeenY
	}
	return m.LastMouseX, m.LastMouseY
}

// TrackLinkPointer is what the motion handler calls. It refuses the whole
// question wherever pane content is not what the pointer is really on, and
// clears the run when it does, so a pointer that leaves a link for the rail,
// the dock, an overlay or a gesture takes the underline with it.
//
// It also owns the pointer shape for the run, which is why it runs after
// UpdatePointerForPosition rather than before: the border and corner shapes are
// geometry and win, and the hand is only offered over content that has a link
// under it.
func (m *OS) TrackLinkPointer(x, y int) {
	if m.Dragging || m.Resizing || m.ScrollbarDragging ||
		m.AnyOverlayOpen() || m.ContextMenuActive() || m.PathPickerOpen() ||
		m.SidebarBandContains(x, y) || m.InDockBand(y) {
		m.clearLinkHover()
		m.TimeMarkHoverAt(-1, -1)
		return
	}
	m.TimeMarkHoverAt(x, y)
	if m.LinkHoverAt(x, y) {
		m.SetPointerShape(PointerPointer)
	}
}

// DropLinkHover clears the run under the pointer. A chrome surface that takes
// a motion before TrackLinkPointer runs calls it, so a pointer that leaves a
// link straight for that surface does not leave the label behind.
func (m *OS) DropLinkHover() { m.clearLinkHover() }

// LinkHoverAt resolves what the pointer at absolute screen (x, y) is on and
// records it. It returns whether that is a link.
//
// Called from the motion handler on every move that is not owned by a gesture.
// The cost of a move over ordinary content is one window lookup and one cell
// read; the cost of a move over a link is that plus one row scan. Nothing here
// is reached from a render.
func (m *OS) LinkHoverAt(x, y int) bool {
	if !linksEnabled(&m.Settings) {
		return m.clearLinkHover()
	}

	idx := m.WindowAt(x, y)
	if idx < 0 {
		return m.clearLinkHover()
	}
	window := m.Windows[idx]
	if m.hoverSuppressedByGuest(window) {
		return m.clearLinkHover()
	}

	termX, termY, inContent := window.ScreenToTerminal(x, y)
	if !inContent {
		return m.clearLinkHover()
	}

	link, ok := resolvePaneLink(window, termX, termY, &m.Settings)
	if ok {
		link.URL = m.placePaneFileURL(window, link.URL)
	} else {
		link, ok = m.panePathAt(window, termX, termY, pathAsk)
	}
	if !ok {
		return m.clearLinkHover()
	}
	m.setLinkHover(link)
	return true
}

// LinkAt returns the link at absolute screen (x, y), resolved now rather than
// read back from the hover.
//
// A click is answered from the click's own coordinates on purpose. The hover is
// built from motion, and a press can arrive without any: a touch client has no
// pointer to move, and a press one cell away from where the pointer last
// reported would otherwise act on the run it left behind.
//
// It does not apply the guest-owns-the-pointer test that the hover does. The
// caller reaches this only with the modifier held, and holding it is the user
// saying this click is the terminal's rather than the program's.
func (m *OS) LinkAt(x, y int) (PaneLink, bool) {
	return m.linkAtHow(x, y, pathClick)
}

func (m *OS) linkAtHow(x, y, how int) (PaneLink, bool) {
	if !linksEnabled(&m.Settings) {
		return PaneLink{}, false
	}
	idx := m.WindowAt(x, y)
	if idx < 0 {
		return PaneLink{}, false
	}
	window := m.Windows[idx]
	termX, termY, inContent := window.ScreenToTerminal(x, y)
	if !inContent {
		return PaneLink{}, false
	}
	if link, ok := resolvePaneLink(window, termX, termY, &m.Settings); ok {
		link.URL = m.placePaneFileURL(window, link.URL)
		return link, true
	}
	return m.panePathAt(window, termX, termY, how)
}

func (m *OS) hoverSuppressedByGuest(window *terminal.Window) bool {
	return m.Settings.LinkHover != config.LinkHoverAlways && m.guestOwnsPointer(window)
}

func (m *OS) guestOwnsPointer(window *terminal.Window) bool {
	if window == nil || window.Terminal == nil || m.Mode != TerminalMode {
		return false
	}
	if f := m.GetFocusedWindow(); f == nil || f.ID != window.ID {
		return false
	}
	return window.Terminal.HasMouseMode()
}

func (m *OS) setLinkHover(link PaneLink) {
	if m.linkHoverOn && m.linkHover.Same(link) {
		m.linkHover.Row, m.linkHover.Col = link.Row, link.Col
		return
	}
	prev := m.linkHover.WindowID
	if m.linkHoverOn && prev != link.WindowID {
		m.repaintWindowID(prev)
	}
	m.linkHover = link
	m.linkHoverOn = true
	m.repaintWindowID(link.WindowID)
}

func (m *OS) clearLinkHover() bool {
	if !m.linkHoverOn {
		return false
	}
	id := m.linkHover.WindowID
	m.linkHover = PaneLink{}
	m.linkHoverOn = false
	m.repaintWindowID(id)
	return false
}

func (m *OS) repaintWindowID(id string) {
	if id == "" {
		return
	}
	for _, w := range m.Windows {
		if w != nil && w.ID == id {
			w.MarkContentDirty()
			return
		}
	}
}
