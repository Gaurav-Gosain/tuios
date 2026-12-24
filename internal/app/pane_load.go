package app

import (
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

const earlyScreensWait = 10 * time.Second

type paneLoad struct {
	quick    bool
	quickSeq int64
}

type paneLoadedMsg struct {
	client   *session.TUIClient
	ptyID    string
	state    *session.TerminalState
	graphics []session.KittyReplay
	sixels   []session.SixelReplay
	err      error
}

func prefetchScreens(client *session.TUIClient, state *session.SessionState) map[string]*session.TerminalState {
	if client == nil || state == nil {
		return map[string]*session.TerminalState{}
	}
	early := client.TakeEarlyScreens(earlyScreensWait)
	out := maps.Clone(early)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, w := range state.Windows {
		if w.PTYID == "" || w.Minimized || w.Workspace != state.CurrentWorkspace {
			continue
		}
		id := w.PTYID
		if early[id] != nil {
			continue
		}
		wg.Go(func() {
			st, err := client.GetTerminalState(id, -1, 0)
			if err != nil || st == nil {
				return
			}
			mu.Lock()
			out[id] = st
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}

func (m *OS) restoreFromScreens(screens map[string]*session.TerminalState) {
	m.paneLoads = map[string]paneLoad{}
	m.paneLoadsFresh = true
	for _, w := range m.Windows {
		if !w.DaemonMode || w.PTYID == "" || w.Terminal == nil {
			continue
		}
		load := paneLoad{}
		if st := screens[w.PTYID]; st != nil {
			w.ResizeEmulatorToSnapshot(st.Width, st.Height)
			m.restoreTerminalContent(w, st)
			w.SeedAnnouncedSize(st.Width, st.Height)
			load.quick, load.quickSeq = true, st.Seq
		}
		m.paneLoads[w.PTYID] = load
	}
}

func (m *OS) paneLoadPending(ptyID string) bool {
	_, ok := m.paneLoads[ptyID]
	return ok
}

func (m *OS) paneLoadOrder() []string {
	order := make([]string, 0, len(m.paneLoads))
	add := func(keep func(w int) bool) {
		for i, w := range m.Windows {
			if _, ok := m.paneLoads[w.PTYID]; ok && keep(i) && !slices.Contains(order, w.PTYID) {
				order = append(order, w.PTYID)
			}
		}
	}
	add(func(i int) bool { return i == m.FocusedWindow })
	add(func(i int) bool { return m.Windows[i].Workspace == m.CurrentWorkspace })
	add(func(int) bool { return true })
	return order
}

func (m *OS) startPaneLoads() tea.Cmd {
	if !m.paneLoadsFresh {
		return nil
	}
	m.paneLoadsFresh = false
	if len(m.paneLoads) == 0 || m.DaemonClient == nil {
		m.paneLoads = nil
		return nil
	}
	client, graphics, scrollback := m.DaemonClient, m.drawsImages(), m.SnapshotScrollback
	order := m.paneLoadOrder()
	ch := make(chan paneLoadedMsg, len(order))
	m.paneLoadCh = ch
	go func() {
		fetch := func(id string) {
			msg := paneLoadedMsg{client: client, ptyID: id}
			if graphics {
				msg.state, msg.graphics, msg.sixels, msg.err = client.GetTerminalStateWithGraphics(id, scrollback, 0)
			} else {
				msg.state, msg.err = client.GetTerminalState(id, scrollback, 0)
			}
			ch <- msg
		}
		if len(order) == 0 {
			return
		}
		fetch(order[0])
		var wg sync.WaitGroup
		for _, id := range order[1:] {
			wg.Go(func() { fetch(id) })
		}
		wg.Wait()
	}()
	return listenPaneLoads(m.stopSignal(), ch)
}

func listenPaneLoads(stop <-chan struct{}, ch chan paneLoadedMsg) tea.Cmd {
	return listenOnce(stop, ch, func(msg paneLoadedMsg) tea.Msg { return msg })
}

func (m *OS) handlePaneLoaded(msg paneLoadedMsg) tea.Cmd {
	if msg.client == nil || msg.client != m.DaemonClient || m.paneLoadCh == nil {
		return nil
	}
	m.applyPaneLoad(msg)
	if len(m.paneLoads) == 0 {
		m.paneLoads, m.paneLoadCh = nil, nil
		return nil
	}
	return listenPaneLoads(m.stopSignal(), m.paneLoadCh)
}

func (m *OS) applyPaneLoad(msg paneLoadedMsg) {
	load, ok := m.paneLoads[msg.ptyID]
	if !ok {
		return
	}
	delete(m.paneLoads, msg.ptyID)
	m.MarkAllDirty()
	var w *terminal.Window
	for _, cand := range m.Windows {
		if cand.DaemonMode && cand.PTYID == msg.ptyID {
			w = cand
			break
		}
	}
	if w == nil || w.Terminal == nil || m.SubscribedPTYs[msg.ptyID] {
		return
	}
	live := w.Workspace == m.CurrentWorkspace
	st := msg.state
	if msg.err != nil || st == nil {
		m.LogError("Failed to load pane %s: %v", shortID(msg.ptyID), msg.err)
		if load.quick && live {
			m.subscribeToPTY(w, load.quickSeq)
		}
		return
	}
	w.LockIO()
	_, _ = w.Terminal.Write([]byte("\x1bc\x1b[3J"))
	w.UnlockIO()
	w.ResizeEmulatorToSnapshot(st.Width, st.Height)
	m.replaySixels(w, st, msg.sixels)
	m.restoreTerminalContent(w, st)
	m.replayKittyGraphics(w, msg.graphics)
	if m.RestoredStreamSeq == nil {
		m.RestoredStreamSeq = make(map[string]int64)
	}
	m.RestoredStreamSeq[w.PTYID] = st.Seq
	w.SeedAnnouncedSize(st.Width, st.Height)
	if live {
		m.subscribeToPTY(w, st.Seq)
	}
}

func (m *OS) paneLoadNote() string {
	n := len(m.paneLoads)
	if n == 0 {
		return ""
	}
	if n == 1 {
		return " Loading 1 pane "
	}
	return " Loading " + strconv.Itoa(n) + " panes "
}
