package app

import (
	"errors"
	"slices"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/hostinput"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

const (
	unsentMax   = 4 << 20
	unsentFor   = 10 * time.Second
	dropAtLeast = time.Second
	dropQuiet   = 500 * time.Millisecond
	dropEvery   = 100 * time.Millisecond
)

type inputTarget = hostinput.Target

type unsentPiece struct {
	PTY  string `json:"pty"`
	Data []byte `json:"data"`
}

type unsentState struct {
	Since   time.Time     `json:"since"`
	Pieces  []unsentPiece `json:"pieces"`
	Expired bool          `json:"expired,omitempty"`
}

type unsentInput struct {
	mu   sync.Mutex
	held bool
	drop bool
	size int
	unsentState
}

func (u *unsentInput) keep(ptyID string, data []byte, lost bool) (kept bool, err error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.held && !lost && len(u.Pieces) == 0 {
		return false, nil
	}
	if u.held && (u.drop || time.Since(u.Since) > unsentFor) {
		u.Expired = !u.drop
		return true, nil
	}
	if u.size+len(data) > unsentMax {
		return true, session.ErrPasteTooLarge
	}
	if len(u.Pieces) == 0 && !u.held {
		u.Since = time.Now()
	}
	u.size += len(data)
	if n := len(u.Pieces); n > 0 && u.Pieces[n-1].PTY == ptyID && !session.IsPasteFrame(data) && !session.IsPasteFrame(u.Pieces[n-1].Data) {
		u.Pieces[n-1].Data = append(u.Pieces[n-1].Data, data...)
	} else {
		u.Pieces = append(u.Pieces, unsentPiece{PTY: ptyID, Data: slices.Clone(data)})
	}
	return true, nil
}

func (u *unsentInput) hold(client *session.TUIClient, drop bool) {
	var first []unsentPiece
	if client != nil {
		for id, frames := range client.TakeHeldInput() {
			for _, data := range frames {
				first = append(first, unsentPiece{PTY: id, Data: data})
			}
		}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.Pieces) == 0 {
		u.Since = time.Now()
	}
	u.held, u.drop = true, drop
	if drop {
		u.Pieces, u.size = nil, 0
		return
	}
	for _, p := range first {
		u.size += len(p.Data)
	}
	u.Pieces = append(first, u.Pieces...)
}

func (u *unsentInput) state() *unsentState {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.Pieces) == 0 && !u.Expired {
		return nil
	}
	return &unsentState{Expired: u.Expired, Since: u.Since, Pieces: slices.Clone(u.Pieces)}
}

func (u *unsentInput) put(st *unsentState) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.unsentState, u.size = *st, 0
	for _, p := range st.Pieces {
		u.size += len(p.Data)
	}
}

func (m *OS) writeToPane(ptyID string, data []byte) error {
	if kept, err := m.unsent.keep(ptyID, data, false); kept {
		return err
	}
	err := m.DaemonClient.WritePTY(ptyID, data)
	if err == nil || errors.Is(err, session.ErrPasteTooLarge) {
		return err
	}
	_, err = m.unsent.keep(ptyID, data, true)
	return err
}

func (m *OS) sendUnsent() {
	u := &m.unsent
	u.mu.Lock()
	defer u.mu.Unlock()
	late := time.Since(u.Since) > unsentFor
	pieces := u.Pieces
	if u.Expired || late && len(pieces) > 0 {
		m.sayNotSent()
		pieces = nil
	}
	u.Expired = false
	u.held, u.drop, u.Pieces, u.size = false, false, nil, 0
	for i, p := range pieces {
		here := false
		for _, w := range m.Windows {
			if w.DaemonMode && w.PTYID == p.PTY {
				here = true
				break
			}
		}
		if !here {
			m.sayNotSent()
			continue
		}
		if m.DaemonClient.WritePTY(p.PTY, p.Data) != nil {
			u.held, u.Pieces = true, pieces[i:]
			for _, left := range u.Pieces {
				u.size += len(left.Data)
			}
			return
		}
	}
}

func (m *OS) inputTarget() inputTarget {
	at := inputTarget{Host: m.AttachedHost, Session: m.SessionName}
	if ed := m.Inbox.reply.editor; ed != nil && m.ShowInbox {
		at.Reply = ed.host + "/" + ed.session + "/" + ed.window
		return at
	}
	w := m.GetFocusedWindow()
	if m.SidebarSessionFocused() {
		at.Sidebar = true
		w = m.SidebarSessionWindow()
	}
	if w != nil {
		at.Pane, at.PTY = w.ID, w.PTYID
		if !at.Sidebar {
			for _, peer := range m.MultifocusPeers() {
				at.Peers = append(at.Peers, hostinput.Peer{Pane: peer.ID, PTY: peer.PTYID})
			}
		}
	}
	return at
}

func (m *OS) routeHeldInput() {
	if m.heldFor == nil {
		return
	}
	was, now := *m.heldFor, m.inputTarget()
	m.heldFor = nil
	if (was.Reply != "" || now.Reply != "") && !was.Equal(now) {
		m.dropInput()
	}
}

type droppedInput struct {
	since, last    time.Time
	typed, ticking bool
}

type dropTickMsg struct{}

func (m *OS) dropInput() {
	if m.dropped == nil {
		now := time.Now()
		m.dropped = &droppedInput{since: now, last: now}
	}
}

func (m *OS) dropsInput(msg tea.Msg) bool {
	d := m.dropped
	if d == nil {
		return false
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		d.last, d.typed = time.Now(), true
	case tea.KeyReleaseMsg, tea.PasteStartMsg, tea.PasteEndMsg, tea.MouseMsg, StripTouchMsg:
	default:
		return false
	}
	return true
}

func (m *OS) dropTick() tea.Cmd {
	if m.dropped == nil || m.dropped.ticking {
		return nil
	}
	m.dropped.ticking = true
	return m.tickUntilStop(dropEvery, func(time.Time) tea.Msg { return dropTickMsg{} })
}

func (m *OS) handleDropTick() {
	d := m.dropped
	if d == nil {
		return
	}
	d.ticking = false
	now := time.Now()
	if m.inputHeld || m.notDrawn || now.Sub(d.since) < dropAtLeast || now.Sub(d.last) < dropQuiet || (m.hostInput != nil && m.hostInput.Pasting()) {
		return
	}
	m.dropped = nil
	if d.typed {
		m.sayNotSent()
	}
}

func (m *OS) sayNotSent() {
	m.ShowNotification("The text you typed was not sent.", "warning", 2*m.Settings.NotificationWarningDuration)
}

type queuedInput struct {
	msg    tea.Msg
	target *inputTarget
}

func (m *OS) startTarget() {
	if r, ok := m.hostInput.(*hostinput.Reader); ok {
		at := m.inputTarget()
		if m.heldFor != nil {
			at = *m.heldFor
		}
		r.Drawn(at)
		m.readTarget = r.Visible()
		if m.partialTarget != nil {
			r.TargetRest(m.partialTarget)
			m.partialTarget = nil
		}
	}
}

func (m *OS) visibleTarget() inputTarget {
	if r, ok := m.hostInput.(*hostinput.Reader); ok {
		if t := r.Visible(); t != nil {
			return *t
		}
	}
	return m.inputTarget()
}

func (m *OS) stageTarget() {
	r, ok := m.hostInput.(*hostinput.Reader)
	if !ok {
		return
	}
	at := m.inputTarget()
	if m.stagedTarget != nil && m.stagedTarget.Equal(at) {
		return
	}
	m.stagedTarget = &at
	if m.screen != nil {
		m.screen.AfterFrame(func() { r.Drawn(at) })
	} else if m.frameWriter != nil {
		m.frameWriter.SetFrameWritten(func() { m.frameWritten.note(); r.Drawn(at) })
	}
}

func (m *OS) takeTarget(mode int) bool {
	if r, ok := m.hostInput.(*hostinput.Reader); ok {
		if t := r.TakeTarget(mode); t != nil {
			m.readTarget = t
			return true
		}
	}
	return false
}

func (m *OS) targetFor(msg tea.Msg) *inputTarget {
	if m.ProcessingRemoteKeys {
		return nil
	}
	switch k := msg.(type) {
	case tea.KeyReleaseMsg:
		if at, ok := m.paneKeysDown[k.Code]; ok {
			return &at
		}
		return m.readTarget
	case tea.KeyPressMsg, tea.PasteMsg:
		return m.readTarget
	}
	return nil
}

func (m *OS) dispatchInput(handler InputHandler, msg tea.Msg, t *inputTarget) (tea.Model, tea.Cmd) {
	if t == nil {
		return handler(msg, m)
	}
	prev := m.keyTarget
	m.keyTarget = t
	defer func() { m.keyTarget = prev }()
	if t.Reply != "" || t.Sidebar || m.SidebarSessionFocused() {
		if !t.Equal(m.inputTarget()) {
			m.sayNotSent()
			return m, nil
		}
	} else if t.Pane != "" && m.InputWindow() == nil {
		if key, ok := msg.(tea.KeyReleaseMsg); ok {
			delete(m.paneKeysDown, key.Code)
		}
		m.sayNotSent()
		return m, nil
	}
	return handler(msg, m)
}

// InputWindow resolves the pane for the current event without changing
// focus. A replacement PTY in the same pane cannot take the original input.
func (m *OS) InputWindow() *terminal.Window {
	t := m.keyTarget
	if t == nil {
		return m.GetFocusedWindow()
	}
	return m.resolveTarget(t)
}

func (m *OS) eventTarget() inputTarget {
	if m.keyTarget != nil {
		return *m.keyTarget
	}
	return m.inputTarget()
}

func (m *OS) InputPeers(w *terminal.Window) []*terminal.Window {
	return m.inputPeers(w, m.keyTarget)
}

func (m *OS) inputPeers(w *terminal.Window, at *inputTarget) []*terminal.Window {
	if at == nil {
		if w == m.GetFocusedWindow() {
			return m.MultifocusPeers()
		}
		return nil
	}
	if w.ID != at.Pane {
		return nil
	}
	var peers []*terminal.Window
	for _, id := range at.Peers {
		peer := m.windowByID(id.Pane)
		if peer == nil || peer.PTYID != id.PTY {
			m.sayNotSent()
			continue
		}
		peers = append(peers, peer)
	}
	return peers
}

func (m *OS) ClipboardWindow() *terminal.Window {
	if m.pasteTarget == nil {
		return nil
	}
	w := m.resolveTarget(m.pasteTarget)
	if w == nil {
		m.sayNotSent()
	}
	return w
}

func (m *OS) resolveTarget(t *inputTarget) *terminal.Window {
	if t.Host != m.AttachedHost || t.Session != m.SessionName {
		return nil
	}
	w := m.windowByID(t.Pane)
	if w == nil || t.PTY != "" && w.PTYID != t.PTY {
		return nil
	}
	return w
}
