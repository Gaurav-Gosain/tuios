package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

type panePrimes struct {
	ch       chan panePrimedMsg
	inFlight map[string]*session.TUIClient
}

type panePrimedMsg struct {
	client   *session.TUIClient
	windowID string
	ptyID    string
	state    *session.TerminalState
	err      error
	resized  bool
	fallback *session.TerminalState
}

func (m *OS) ensurePanePrimeChan() chan panePrimedMsg {
	if m.panePrimes.ch == nil {
		m.panePrimes.ch = make(chan panePrimedMsg, 32)
	}
	return m.panePrimes.ch
}

func listenPanePrimesUntil(stop <-chan struct{}, ch chan panePrimedMsg) tea.Cmd {
	return listenMsg(stop, ch)
}

func (m *OS) startPanePrime(window *terminal.Window) {
	if m.panePrimes.inFlight[window.PTYID] == m.DaemonClient {
		return
	}
	if m.panePrimes.inFlight == nil {
		m.panePrimes.inFlight = make(map[string]*session.TUIClient)
	}
	m.panePrimes.inFlight[window.PTYID] = m.DaemonClient
	m.fetchPanePrime(window, false, nil)
}

func (m *OS) fetchPanePrime(window *terminal.Window, resized bool, fallback *session.TerminalState) {
	client, ch, stop := m.DaemonClient, m.panePrimes.ch, m.stopSignal()
	ptyID, windowID := window.PTYID, window.ID
	scrollback, have, end := m.SnapshotScrollback, m.snapshotHave(window), m.snapshotHaveEnd(window)
	go func() {
		if !resized {
			holdPanePrimeForTest()
		}
		st, err := client.GetTerminalStateSince(ptyID, scrollback, have, end)
		select {
		case ch <- panePrimedMsg{client: client, windowID: windowID, ptyID: ptyID, state: st, err: err, resized: resized, fallback: fallback}:
		case <-stop:
		}
	}()
}

func (m *OS) handlePanePrimed(msg panePrimedMsg) tea.Cmd {
	m.applyPanePrime(msg)
	return listenPanePrimesUntil(m.stopSignal(), m.panePrimes.ch)
}

func (m *OS) paneNeedsStream(w *terminal.Window) bool {
	return w.Workspace == m.CurrentWorkspace || m.pipKeepsStream(w) || m.cockpitKeepsStream(w) || m.railPaneKeepsStream(w)
}

func (m *OS) applyPanePrime(msg panePrimedMsg) {
	if m.panePrimes.inFlight[msg.ptyID] == msg.client {
		delete(m.panePrimes.inFlight, msg.ptyID)
	}
	if msg.client != m.DaemonClient {
		return
	}
	w := m.windowByID(msg.windowID)
	if w == nil || w.PTYID != msg.ptyID || w.Terminal == nil || m.SubscribedPTYs[msg.ptyID] {
		return
	}
	if !m.paneNeedsStream(w) {
		return
	}
	st := msg.state
	if msg.err != nil || st == nil {
		st = msg.fallback
	}
	w.DrainPendingOutput()
	if st == nil {
		m.subscribeToPTY(w, 0)
		m.afterPanePrime(w)
		return
	}
	if !msg.resized && m.windowAnimating(w) {
		w.SeedAnnouncedSize(st.Width, st.Height)
	} else if !msg.resized && (st.Width != w.ContentWidth() || st.Height != w.ContentHeight()) {
		w.SeedAnnouncedSize(st.Width, st.Height)
		w.Resize(w.Width, w.Height)
		m.panePrimes.inFlight[msg.ptyID] = msg.client
		m.fetchPanePrime(w, true, st)
		return
	}
	w.ResizeEmulatorToSnapshot(st.Width, st.Height)
	m.restoreTerminalContent(w, st)
	m.subscribeToPTY(w, st.Seq)
	m.afterPanePrime(w)
}

func (m *OS) afterPanePrime(w *terminal.Window) {
	w.MarkContentDirty()
	if ck := &m.Inbox.ck; ck.liveID == w.ID {
		ck.liveOwned = m.SubscribedPTYs[w.PTYID]
		ck.liveDirty = true
		ck.liveGen++
	}
	if m.SidebarSessionWindow() == w {
		m.railPaneView.gen++
	}
}
