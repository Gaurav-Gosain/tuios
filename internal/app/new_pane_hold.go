package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

const newPaneHoldFor = 3 * time.Second

type newPaneHold struct {
	on      bool
	scratch string
	at      inputTarget
	known   map[string]bool
	gen     int
	keys    []tea.Msg
	repeat  string
	played  int
}

type newPaneLateMsg struct{ gen int }

func (m *OS) holdForNewPane(scratch string) {
	if m.newPaneHold.on || m.Mode != TerminalMode || m.GetFocusedWindow() == nil || m.previewPanes() {
		return
	}
	known := make(map[string]bool, len(m.Windows))
	for _, w := range m.Windows {
		known[w.ID] = true
	}
	h := &m.newPaneHold
	h.on, h.scratch, h.at, h.known = true, scratch, m.inputTarget(), known
	h.gen++
}

func (m *OS) holdKeyForNewPane(msg tea.Msg) (bool, tea.Cmd) {
	h := &m.newPaneHold
	if !h.on {
		return false, nil
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.KeyReleaseMsg, tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg:
	default:
		return false, nil
	}
	h.keys = append(h.keys, msg)
	if len(h.keys) > 1 {
		return true, nil
	}
	gen := h.gen
	return true, m.tickUntilStop(newPaneHoldFor, func(time.Time) tea.Msg { return newPaneLateMsg{gen} })
}

func (m *OS) newPaneShown() bool {
	h := &m.newPaneHold
	if h.scratch != "" {
		return m.scratchPending != h.scratch
	}
	for _, w := range m.Windows {
		if !h.known[w.ID] {
			return true
		}
	}
	return false
}

func (m *OS) settleNewPaneHold() tea.Cmd {
	h := &m.newPaneHold
	if !h.on {
		return nil
	}
	if h.at.Host != m.AttachedHost || h.at.Session != m.SessionName {
		m.dropNewPaneHold()
		return nil
	}
	if !m.newPaneShown() {
		return nil
	}
	if h.scratch != "" && m.scratchIndexNamed(h.scratch) < 0 {
		m.dropNewPaneHold()
		return nil
	}
	keys, handler := h.keys, getInputHandler()
	h.repeat, h.played = h.scratch, 0
	h.on, h.keys, h.known = false, nil, nil
	var cmds []tea.Cmd
	for i, msg := range keys {
		if h.on {
			_, late := m.holdKeyForNewPane(msg)
			h.keys = append(h.keys, keys[i+1:]...)
			cmds = append(cmds, late)
			break
		}
		if handler == nil || m.holdKeyForPaste(msg) {
			continue
		}
		if _, ok := msg.(tea.KeyPressMsg); ok {
			h.played++
		}
		_, cmd := handler(msg, m)
		cmds = append(cmds, cmd)
	}
	h.repeat = ""
	return batchCmds(cmds...)
}

func (m *OS) dropNewPaneHold() {
	h := &m.newPaneHold
	typed := false
	for _, msg := range h.keys {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg:
			typed = true
		}
	}
	h.on, h.keys, h.known = false, nil, nil
	if typed {
		m.sayNotSent()
	}
}

func (m *OS) newPaneLate(msg newPaneLateMsg) {
	if m.newPaneHold.on && msg.gen == m.newPaneHold.gen {
		m.dropNewPaneHold()
	}
}

func (m *OS) scratchRepeat(name string) bool {
	return m.newPaneHold.repeat == name && m.newPaneHold.played <= 2
}
