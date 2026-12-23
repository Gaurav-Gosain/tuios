package app

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

const (
	followEvery        = 250 * time.Millisecond
	followSlowEvery    = time.Second
	followSlowAfter    = 10 * time.Second
	followIdle         = 500 * time.Millisecond
	followSettle       = 30 * time.Millisecond
	inputHoldMax       = 2 * time.Second
	hostDropProbes     = 10
	hostDropProbeEvery = 50 * time.Millisecond
)

type followTarget struct {
	binary, version string
	seamless        bool
	err             error
}

func (t *followTarget) check() *followTarget {
	t.seamless, t.err = session.CheckClientBinary(t.binary)
	return t
}

type pendingFollow struct {
	target followTarget
	gen    int
	since  time.Time
	paused bool
}

type (
	followFoundMsg struct{ target *followTarget }
	followTickMsg  struct{ gen int }
	catchUpMsg     struct{ target *followTarget }
	inputHoldMsg   struct{ gen int }
)

func (m *OS) followsHere() bool {
	return m.followUpgrades && m.IsDaemonSession && m.Client == ClientLocal && !m.RemoteClient &&
		(m.UserConfig == nil || m.UserConfig.Daemon.FollowsUpgrade())
}

func (m *OS) findLocalUpgradeCmd() tea.Cmd {
	find := m.findLocalUpgrade(1)
	if find == nil {
		return nil
	}
	return func() tea.Msg {
		if t := find(); t != nil {
			return followFoundMsg{target: t}
		}
		return nil
	}
}

func (m *OS) findLocalUpgrade(probes int) func() *followTarget {
	if !m.followsHere() || m.DaemonClient == nil || m.follow != nil {
		return nil
	}
	own, since, tried, stop := m.DaemonClient.ClientVersion(), m.startedAt, m.followTried, m.stopSignal()
	return func() *followTarget {
		for i := range probes {
			if i > 0 {
				select {
				case <-stop:
					return nil
				case <-time.After(hostDropProbeEvery):
				}
			}
			up := session.ReadLocalUpgrade(own, since)
			if up == nil {
				continue
			}
			if up.Version == tried || !upgradeIsNewer(up.Version, own) {
				return nil
			}
			t := followTarget{binary: up.Binary, version: up.Version}
			return t.check()
		}
		return nil
	}
}

func (m *OS) catchUpCmd(t followTarget) tea.Cmd {
	return func() tea.Msg { return catchUpMsg{target: t.check()} }
}

func (m *OS) followFound(t *followTarget) tea.Cmd {
	if t == nil || !m.followsHere() || m.follow != nil || t.version == m.followTried {
		return nil
	}
	if t.err != nil {
		m.releaseHeldInput()
		m.followRefused(t)
		return nil
	}
	m.followGen++
	m.follow = &pendingFollow{target: *t, gen: m.followGen, since: time.Now()}
	return tea.Batch(m.followWait(0), m.dialHostSoon())
}

func (m *OS) followRefused(t *followTarget) {
	m.followTried = t.version
	m.LogError("This window cannot run %s (%s): %v", t.binary, t.version, t.err)
	m.ShowNotification("The new tuios does not start. Install it again. This window still runs the old version. To use "+t.version+", run 'tuios daemon upgrade' after that.",
		"warning", 2*m.Settings.NotificationWarningDuration)
}

func (m *OS) followWait(d time.Duration) tea.Cmd {
	gen := m.follow.gen
	return m.tickUntilStop(d, func(time.Time) tea.Msg { return followTickMsg{gen: gen} })
}

func (m *OS) handleFollowTick(msg followTickMsg) tea.Cmd {
	f := m.follow
	if f == nil || f.gen != msg.gen {
		return nil
	}
	if !m.followsHere() {
		m.dropFollow()
		return nil
	}
	if !m.followQuiet(time.Now()) || (f.paused && m.hostInput != nil && m.hostInput.Held()) {
		if f.paused {
			f.paused = false
			m.hostInput.Resume()
		}
		if time.Since(f.since) > followSlowAfter {
			return m.followWait(followSlowEvery)
		}
		return m.followWait(followEvery)
	}
	if !f.paused && m.hostInput != nil {
		f.paused = true
		m.hostInput.Pause()
		return m.followWait(followSettle)
	}
	m.SyncStateToDaemon()
	return m.followUpgrade(m.followExec(f.target), m.DaemonClient)
}

func (m *OS) followsAtOnce() bool {
	wait := m.daemonReconnect
	m.daemonReconnect = nil
	defer func() { m.daemonReconnect = wait }()
	return m.followQuiet(time.Now()) && (m.hostInput == nil || (m.inputHeld && !m.hostInput.Held()))
}

func (m *OS) dropFollow() {
	if m.follow != nil && m.follow.paused {
		m.hostInput.Resume()
	}
	m.follow = nil
}

func (m *OS) followExec(t followTarget) *UpgradeExec {
	return &UpgradeExec{Binary: t.binary, Host: m.AttachedHost, Session: m.SessionName, Version: t.version, Seamless: t.seamless}
}

func (m *OS) followQuiet(now time.Time) bool {
	if m.QuitRequested || m.crash != nil || m.SessionName == "" ||
		m.taken != nil || m.daemonReconnect != nil || m.hostReconnect != nil || m.hostOpen != nil || m.hostReconnectDeferred ||
		m.switchFrames.queue || m.restart.running() {
		return false
	}
	if !m.lastActivity.IsZero() && now.Sub(m.lastActivity) < followIdle {
		return false
	}
	return !m.followKeysHeld() && !m.followPointerHeld() && !m.followCopying() && !m.followPrompted()
}

func (m *OS) followKeysHeld() bool {
	if m.PrefixActive || m.SubMenu != SubMenuNone || m.LockHeld || m.PrefixRepeatLive() ||
		m.ScriptMode || (m.TapeRecorder != nil && m.TapeRecorder.IsRecording()) {
		return true
	}
	return m.screen != nil && m.screen.Released()
}

func (m *OS) followPointerHeld() bool {
	ck := &m.Inbox.ck
	return m.Dragging || m.Resizing || m.BorderResizing || m.InteractionMode || m.ScrollbarDragging || m.AutoScrollActive ||
		m.dockWorkspaceDrag.PressActive || m.dockWorkspaceDrag.Dragging || m.OverlayDragActive() || m.accentDragging ||
		m.CaptureActive() || m.draftMouse.down || m.SidebarDragActive() || m.SidebarMarqueeActive() || m.SidebarSplitActive() ||
		ck.mouse.Armed || ck.div.drag || ck.kb.drag != nil
}

func (m *OS) followCopying() bool {
	if m.pastePending || m.pendingCopy != "" || len(m.clipboardAsks) > 0 || len(m.transfers.drops) > 0 || m.transfers.dialog != nil {
		return true
	}
	if slices.ContainsFunc(m.transfers.rows, func(r session.TransferRow) bool { return !transferEnded(r.State) }) {
		return true
	}
	for _, w := range m.Windows {
		if !w.InCopyMode() {
			continue
		}
		cm := w.CopyMode
		if cm.State.InVisual() || cm.Pending != terminal.CopyPendingNone || cm.PendingCount != 0 || cm.State == terminal.CopyModeSearch {
			return true
		}
	}
	return false
}

func (m *OS) followPrompted() bool {
	if m.Renaming() || m.ContextMenuActive() || m.PathPickerOpen() || m.QuickLookOpen() || m.ReviewOpen() || m.HintsOpen() ||
		m.ShowScrollbackBrowser || m.ShowTapeManager || m.ProjectNoticeOpen() || len(m.Inbox.reply.sending) > 0 {
		return true
	}
	prompted := false
	m.eachOverlayGate(func(kind string, on bool) bool {
		prompted = on && kind != "inbox" && !(kind == overlayKindUpgradeOffer && m.upgradeOffer.phase == offerRunning)
		return !prompted
	})
	if prompted || !m.ShowInbox {
		return prompted
	}
	top := m.CockpitTop()
	return (top != CockpitBase && top != CockpitLayerReply) || m.Inbox.approvals.answer.step == answerArmed
}

func (m *OS) holdInputForUpgrade() tea.Cmd {
	if m.hostInput == nil || !m.droppedByUpgrade() {
		return nil
	}
	return m.holdInput()
}

func (m *OS) holdInputForHost() tea.Cmd {
	find := m.findLocalUpgrade(hostDropProbes)
	if m.hostInput == nil || find == nil {
		return nil
	}
	hold := m.holdInput()
	gen := m.inputHoldGen
	return tea.Batch(hold, func() tea.Msg {
		if t := find(); t != nil {
			return followFoundMsg{target: t}
		}
		return inputHoldMsg{gen: gen}
	})
}

func (m *OS) dialHostSoon() tea.Cmd {
	r := m.hostReconnect
	if r == nil || r.attempt > 0 {
		return nil
	}
	m.hostReconnectGen++
	r.gen = m.hostReconnectGen
	return tea.Batch(m.hostReconnectWait(), m.hostDropNoticeTick())
}

func (m *OS) holdInput() tea.Cmd {
	m.hostInput.Pause()
	m.inputHeld = true
	m.inputHoldGen++
	gen := m.inputHoldGen
	return m.tickUntilStop(inputHoldMax, func(time.Time) tea.Msg { return inputHoldMsg{gen: gen} })
}

func (m *OS) releaseHeldInput() {
	if m.inputHeld {
		m.inputHeld = false
		m.hostInput.Resume()
		m.MarkAllDirty()
		m.renderSkipped = false
	}
}

func (m *OS) handleFollowMsg(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case followFoundMsg:
		return m.followFound(msg.target)
	case catchUpMsg:
		if msg.target.err != nil {
			m.followRefused(msg.target)
			return nil
		}
		exec := m.followExec(*msg.target)
		exec.CatchUp = true
		return m.followUpgrade(exec, m.DaemonClient)
	case followTickMsg:
		return m.handleFollowTick(msg)
	case inputHoldMsg:
		if msg.gen == m.inputHoldGen {
			m.releaseHeldInput()
		}
	}
	return nil
}
