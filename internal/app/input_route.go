package app

import (
	"bytes"
	"errors"
	"slices"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	unsentMax   = 4 << 20
	unsentFor   = 10 * time.Second
	dropAtLeast = time.Second
	dropQuiet   = 500 * time.Millisecond
	dropEvery   = 100 * time.Millisecond
)

type inputTarget struct {
	Host    string `json:"host,omitempty"`
	Session string `json:"session,omitempty"`
	Pane    string `json:"pane,omitempty"`
	Reply   string `json:"reply,omitempty"`
}

type unsentPiece struct {
	PTY  string `json:"pty"`
	Data []byte `json:"data"`
}

type unsentState struct {
	Since  time.Time     `json:"since"`
	Pieces []unsentPiece `json:"pieces"`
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
		return true, nil
	}
	if u.size+len(data) > unsentMax {
		return true, session.ErrPasteTooLarge
	}
	if len(u.Pieces) == 0 && !u.held {
		u.Since = time.Now()
	}
	u.size += len(data)
	const pasteStart = "\x1b[200~"
	if n := len(u.Pieces); n > 0 && u.Pieces[n-1].PTY == ptyID &&
		!bytes.HasPrefix(data, []byte(pasteStart)) && !bytes.HasPrefix(u.Pieces[n-1].Data, []byte(pasteStart)) {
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
	if len(u.Pieces) == 0 {
		return nil
	}
	return &unsentState{Since: u.Since, Pieces: slices.Clone(u.Pieces)}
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
	u.held, u.drop, u.Pieces, u.size = false, false, nil, 0
	for i, p := range pieces {
		here := false
		for _, w := range m.Windows {
			if w.DaemonMode && w.PTYID == p.PTY {
				here = true
				break
			}
		}
		if late || !here {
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
		w = m.SidebarSessionWindow()
	}
	if w != nil {
		at.Pane = w.ID
	}
	return at
}

func (m *OS) routeHeldInput() {
	if m.heldFor == nil {
		return
	}
	was, now := *m.heldFor, m.inputTarget()
	m.heldFor = nil
	if was == now {
		return
	}
	if was.Reply == "" && now.Reply == "" && was.Host == now.Host && was.Session == now.Session && m.windowByID(was.Pane) != nil {
		mode := m.chosenMode()
		if m.FocusPane(was.Pane) == nil && m.inputTarget() == was {
			m.ChooseMode(mode, ModeCauseRestore)
			m.SyncStateToDaemon()
			return
		}
	}
	m.dropInput()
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
