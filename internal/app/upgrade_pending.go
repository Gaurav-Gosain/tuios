package app

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/handover"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

const (
	followEvery        = 250 * time.Millisecond
	followSlowEvery    = time.Second
	followSlowAfter    = 10 * time.Second
	followIdle         = 500 * time.Millisecond
	followDrain        = 250 * time.Millisecond
	followRetry        = 30 * time.Second
	followLimit        = 20 * time.Second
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
	target           followTarget
	gen              int
	since            time.Time
	paused           bool
	offline, catchUp bool
	told             bool
}

type (
	followFoundMsg struct{ target *followTarget }
	followTickMsg  struct{ gen int }
	swapMsg        struct {
		follow *pendingFollow
		err    error
	}
	catchUpMsg   struct{ target *followTarget }
	inputHoldMsg struct{ gen int }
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
	if !m.followsHere() || m.DaemonClient == nil {
		return nil
	}
	own, since, tried, stop := m.DaemonClient.ClientVersion(), m.startedAt, m.followTried, m.stopSignal()
	pending := ""
	if m.follow != nil {
		pending = m.follow.target.version
	}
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
			if up.Version == tried || up.Version == pending || !upgradeIsNewer(up.Version, own) {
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
	if t == nil || m.swap != nil || !m.followsHere() || t.version == m.followTried {
		return nil
	}
	offline := false
	if f := m.follow; f != nil {
		if !upgradeIsNewer(t.version, f.target.version) {
			return nil
		}
		offline = f.offline
		m.dropFollow()
	}
	if t.err != nil {
		m.releaseHeldInput()
		m.followRefused(t)
		return nil
	}
	return tea.Batch(m.followSoon(&pendingFollow{target: *t, offline: offline}), m.dialHostSoon())
}

func (m *OS) followSoon(f *pendingFollow) tea.Cmd {
	m.dropFollow()
	f.since = time.Now()
	m.follow = f
	return m.followWait(0)
}

func (m *OS) followRefused(t *followTarget) {
	m.followTried = t.version
	m.LogError("This window cannot run %s (%s): %v", t.binary, t.version, t.err)
	m.ShowNotification("The new tuios does not start. Install it again. This window still runs the old version. To use "+t.version+", run 'tuios daemon upgrade' after that.",
		"warning", 2*m.Settings.NotificationWarningDuration)
}

func (m *OS) tellFollowWaits(f *pendingFollow) {
	if f.told {
		return
	}
	text := ""
	switch {
	case !m.takesOver(f.target) && m.hasUnsentReply():
		text = "This window still runs the old version. Version " + f.target.version + " cannot open your unsent replies. Send them or clear them, and this window restarts."
	case (f.offline || f.catchUp) && m.followBusy(!f.offline):
		text = "This window restarts on " + f.target.version + " when it is free. Close open dialogs and menus, and end copy mode selections and transfers."
	default:
		return
	}
	f.told = true
	m.ShowNotification(text, "info", 2*m.Settings.NotificationDuration)
}

func (m *OS) takesOver(t followTarget) bool {
	return t.seamless && handover.Possible && (m.screen != nil || m.stringConsole != nil) && m.hostInput != nil && m.windowCommand != nil
}

func (m *OS) followWait(d time.Duration) tea.Cmd {
	m.followGen++
	m.follow.gen = m.followGen
	gen := m.follow.gen
	return m.tickUntilStop(d, func(time.Time) tea.Msg { return followTickMsg{gen: gen} })
}

func (m *OS) handleFollowTick(msg followTickMsg) tea.Cmd {
	f := m.follow
	if m.swap != nil || f == nil || f.gen != msg.gen {
		return nil
	}
	if !f.catchUp && !f.offline && !m.followsHere() {
		m.dropFollow()
		return nil
	}
	if !m.followReady(f) || (f.paused && !m.inputDrained) {
		m.standDown(f)
		m.tellFollowWaits(f)
		if time.Since(f.since) > followSlowAfter {
			return m.followWait(followSlowEvery)
		}
		return m.followWait(followEvery)
	}
	if m.hostInput != nil && !m.inputDrained {
		f.paused = true
		m.hostInput.Pause()
		return m.followWait(followDrain)
	}
	if !f.offline {
		m.SyncStateToDaemon()
	}
	if m.takesOver(f.target) {
		return m.startSwap(f)
	}
	return m.followUpgrade(m.followExec(f.target), m.DaemonClient)
}

func (m *OS) startSwap(f *pendingFollow) tea.Cmd {
	st := &handover.State{Version: session.HandoverVersion, App: m.WindowState(), Keys: m.hostInput.Rest()}
	var ok bool
	if st.Mode, st.Clear, ok = m.lendScreen(); !ok {
		m.standDown(f)
		return m.followWait(followSlowEvery)
	}
	sw := handover.NewSwap()
	m.swap = sw
	args, env := m.windowCommand(m.followExec(f.target))
	argv := append([]string{f.target.binary}, args...)
	return func() tea.Msg { return swapMsg{follow: f, err: sw.Run(argv, env, st, followLimit)} }
}

func (m *OS) handleSwap(msg swapMsg) tea.Cmd {
	f := msg.follow
	if msg.err == nil {
		return m.followUpgrade(m.followExec(f.target), m.DaemonClient)
	}
	if m.quitting {
		return nil
	}
	m.swap = nil
	m.takeLentScreen()
	var redraw tea.Cmd
	if m.stringConsole != nil {
		redraw = tea.ClearScreen
	}
	f.paused = false
	if !m.inputHeld {
		m.resumeInput()
	}
	m.LogError("Version %s did not open this window: %v", f.target.version, msg.err)
	if !f.told {
		f.told = true
		m.ShowNotification(f.target.version+" did not open this window. The window still runs the old version. Start tuios again to use the new version.",
			"warning", 2*m.Settings.NotificationWarningDuration)
	}
	if f.offline {
		return tea.Batch(redraw, m.followWait(followRetry))
	}
	m.followTried = f.target.version
	m.follow = nil
	return redraw
}

// EndSwap stops a change to another build that has not finished. It is nil
// when this process still has the terminal. Else the new build has it, and
// only Finish is left to do.
func (m *OS) EndSwap() *handover.Swap {
	if m.swap != nil && m.swap.End() {
		return m.swap
	}
	return nil
}

func (m *OS) noteInputDrained(mode int) tea.Cmd {
	if m.hostInput == nil || !m.hostInput.Drained(mode) {
		return nil
	}
	m.inputDrained = true
	if m.quitting {
		//tuios:allow-quit QuitCmd set quitting before this, so the flags stay still
		return tea.Quit
	}
	if f := m.follow; f != nil && f.paused && m.swap == nil {
		return m.handleFollowTick(followTickMsg{gen: f.gen})
	}
	return nil
}

func (m *OS) resumeInput() {
	if m.hostInput == nil || m.swap != nil || m.notDrawn {
		return
	}
	m.inputDrained = false
	m.hostInput.Resume()
}

// WindowDrawn starts to take input, now that the terminal shows a frame of
// this process.
func (m *OS) WindowDrawn() {
	m.notDrawn = false
	m.sendUnsent()
	m.releaseHeldInput()
	m.resumeInput()
}

func (m *OS) standDown(f *pendingFollow) {
	if f.paused {
		f.paused = false
		m.resumeInput()
	}
}

func (m *OS) dropFollow() {
	if m.follow != nil {
		m.standDown(m.follow)
	}
	m.follow = nil
}

func (m *OS) followExec(t followTarget) *UpgradeExec {
	return &UpgradeExec{Binary: t.binary, Host: m.AttachedHost, Session: m.SessionName, Version: t.version,
		CatchUp: m.follow != nil && m.follow.catchUp}
}

func (m *OS) followReady(f *pendingFollow) bool {
	if !f.offline && m.paneEdits != nil {
		return false
	}
	if m.hostInput != nil && m.hostInput.Pasting() {
		return false
	}
	if !m.takesOver(f.target) && m.hasUnsentReply() {
		return false
	}
	if f.offline {
		return m.followIdleAt(time.Now()) && !m.followBusy(false)
	}
	return m.followQuiet(time.Now())
}

func (m *OS) followQuiet(now time.Time) bool {
	if m.daemonReconnect != nil || m.hostReconnect != nil || m.hostOpen != nil || m.hostReconnectDeferred {
		return false
	}
	return m.followIdleAt(now) && !m.followBusy(true)
}

func (m *OS) followIdleAt(now time.Time) bool {
	if m.QuitRequested || m.crash != nil || m.SessionName == "" || m.taken != nil || m.switchFrames.queue || m.restart.running() {
		return false
	}
	return m.lastActivity.IsZero() || now.Sub(m.lastActivity) >= followIdle
}

func (m *OS) followBusy(online bool) bool {
	return m.followKeysHeld() || m.followPointerHeld() || m.followCopying(online) || m.followPrompted()
}

func (m *OS) hasUnsentReply() bool {
	return len(m.Inbox.reply.draftOrder) > 0 || m.Inbox.reply.editor != nil
}

func (m *OS) followKeysHeld() bool {
	if m.SidebarSessionFocused() || m.PrefixActive || m.SubMenu != SubMenuNone || m.LockHeld || m.PrefixRepeatLive() ||
		m.ScriptMode || (m.TapeRecorder != nil && m.TapeRecorder.IsRecording()) {
		return true
	}
	return m.screen != nil && m.screen.Released() || m.stringConsole != nil && m.stringConsole.released
}

func (m *OS) followPointerHeld() bool {
	ck := &m.Inbox.ck
	return m.Dragging || m.Resizing || m.BorderResizing || m.InteractionMode || m.ScrollbarDragging || m.AutoScrollActive ||
		m.PointerCaptureOwner != "" || m.CtrlDragPending || m.SidebarEdgeActive() || m.DnDActive() ||
		m.dockWorkspaceDrag.PressActive || m.dockWorkspaceDrag.Dragging || m.OverlayDragActive() || m.accentDragging ||
		m.CaptureActive() || m.draftMouse.down || m.SidebarDragActive() || m.SidebarMarqueeActive() || m.SidebarSplitActive() ||
		ck.mouse.Armed || ck.div.drag || ck.kb.drag != nil
}

func (m *OS) followCopying(online bool) bool {
	if m.pastePending || m.pendingCopy != "" || len(m.clipboardAsks) > 0 || m.transfers.dialog != nil {
		return true
	}
	if online {
		if len(m.transfers.drops) > 0 {
			return true
		}
		for _, r := range m.transfers.rows {
			if !transferEnded(r.State) {
				return true
			}
		}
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
	if m.heldFor == nil {
		at := m.inputTarget()
		m.heldFor = &at
	}
	m.inputHeld = true
	m.inputHoldGen++
	gen := m.inputHoldGen
	return m.tickUntilStop(inputHoldMax, func(time.Time) tea.Msg { return inputHoldMsg{gen: gen} })
}

func (m *OS) releaseHeldInput() {
	if m.inputHeld {
		m.inputHeld = false
		m.routeHeldInput()
		m.resumeInput()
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
		m.upgradeNotNow()
		return m.followSoon(&pendingFollow{target: *msg.target, catchUp: true})
	case swapMsg:
		return m.handleSwap(msg)
	case followTickMsg:
		return m.handleFollowTick(msg)
	case inputHoldMsg:
		if msg.gen == m.inputHoldGen {
			m.releaseHeldInput()
		}
	}
	return nil
}
