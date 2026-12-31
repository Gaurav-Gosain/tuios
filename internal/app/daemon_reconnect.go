package app

import (
	"cmp"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const daemonDropBudget = 6 * time.Second

func (m *OS) daemonRestartBudget() time.Duration {
	return time.Duration(cmp.Or(max(m.Settings.ReconnectSeconds, 0), config.DefaultReconnectSeconds)) * time.Second
}

const daemonDialTimeout = 2 * time.Second

const (
	daemonWaitNote    = "Waiting for the daemon. Keys are not sent."
	daemonUpgradeNote = "Waiting for the new version. Your keys are kept."
	daemonOfflineNote = "The daemon was upgraded. This window restarts when it is free."
)

func (m *OS) daemonWaitText() string {
	if m.follow != nil && m.follow.offline {
		return daemonOfflineNote
	}
	if m.droppedByUpgrade() && m.daemonReconnect != nil && time.Since(m.daemonReconnect.since) < unsentFor {
		return daemonUpgradeNote
	}
	return daemonWaitNote
}

const (
	daemonReconnectEvery = 500 * time.Millisecond
	daemonUpgradeEvery   = 100 * time.Millisecond
)

type daemonReconnect struct {
	gen           int
	sessionName   string
	since         time.Time
	budget        time.Duration
	width, height int
}

type (
	daemonReconnectTickMsg   struct{ gen int }
	daemonReconnectResultMsg struct {
		gen    int
		client *session.TUIClient
		state  *session.SessionState
		err    error
		follow *followTarget
	}
)

func (m *OS) beginDaemonReconnect() tea.Cmd {
	if m.QuitRequested || m.AttachedHost != "" || m.Client != ClientLocal || m.RemoteClient ||
		!m.IsDaemonSession || m.SessionName == "" || m.daemonReconnect != nil || m.DaemonClient == nil {
		return nil
	}
	if bye := m.DaemonClient.Goodbye(); bye != nil && bye.Reason == session.GoodbyeStop {
		return nil
	}
	since, budget := time.Now(), min(daemonDropBudget, m.daemonRestartBudget())
	if bye := m.DaemonClient.Goodbye(); bye != nil && bye.Reason == session.GoodbyeRestart {
		since, budget = bye.At, m.daemonRestartBudget()
	}
	if m.droppedByUpgrade() {
		budget = m.daemonRestartBudget()
	}
	m.daemonReconnectGen++
	m.daemonReconnect = &daemonReconnect{
		gen:         m.daemonReconnectGen,
		sessionName: m.SessionName,
		since:       since,
		budget:      budget,
		width:       m.Width,
		height:      m.Height,
	}
	m.unsent.hold(m.DaemonClient, !m.droppedByUpgrade())
	m.LogWarn("The daemon connection was lost. tuios tries to connect again.")
	m.MarkAllDirty()
	return tea.Batch(m.daemonReconnectWait(), m.holdInputForUpgrade())
}

func (m *OS) daemonReconnectWait() tea.Cmd {
	gen := m.daemonReconnect.gen
	every := daemonReconnectEvery
	if m.droppedByUpgrade() {
		every = daemonUpgradeEvery
	}
	return tea.Tick(every, func(time.Time) tea.Msg { return daemonReconnectTickMsg{gen: gen} })
}

func (m *OS) handleDaemonReconnectTick(msg daemonReconnectTickMsg) tea.Cmd {
	r := m.daemonReconnect
	if r == nil || r.gen != msg.gen {
		return nil
	}
	if m.swap != nil {
		return m.daemonReconnectWait()
	}
	gen, name, width, height := r.gen, r.sessionName, r.width, r.height
	end := r.since.Add(r.budget)
	version := m.clientVersionForReconnect()
	caps := m.clientCapabilities()
	reserve := m.ownLayoutReserveForReconnect()
	agent, display := "", session.ClientDisplay{}
	upgradeDialog, pluginDialog := false, false
	if m.DaemonClient != nil {
		agent, display = m.DaemonClient.SSHAuthSock, m.DaemonClient.Display
		upgradeDialog, pluginDialog = m.DaemonClient.UpgradeDialog, m.DaemonClient.PluginDialog
	}
	var follow *followTarget
	if exec := m.upgradeToFollow(); exec != nil {
		follow = &followTarget{binary: exec.Binary, version: exec.Version}
	}
	return func() tea.Msg {
		client := session.NewTUIClient()
		client.SetOwnLayoutReserve(reserve)
		client.Reconnect = true
		client.HandshakeTimeout = max(min(daemonDialTimeout, time.Until(end)), time.Millisecond)
		client.AttachDeadline = end
		client.SSHAuthSock, client.Display = agent, display
		client.UpgradeDialog, client.PluginDialog = upgradeDialog, pluginDialog
		client.UseCallerTerm()
		if err := client.ConnectWithCapabilities(version, width, height, caps); err != nil {
			_ = client.Close()
			if follow != nil && session.ProtocolRefused(err) {
				follow.check()
			}
			return daemonReconnectResultMsg{gen: gen, err: err, follow: follow}
		}
		state, err := client.AttachSession(name, false, width, height)
		if err != nil {
			_ = client.Close()
			return daemonReconnectResultMsg{gen: gen, err: err}
		}
		if follow != nil {
			follow.check()
		}
		return daemonReconnectResultMsg{gen: gen, client: client, state: state, follow: follow}
	}
}

func (m *OS) handleDaemonReconnectResult(msg daemonReconnectResultMsg) tea.Cmd {
	r := m.daemonReconnect
	if r == nil || r.gen != msg.gen {
		if msg.client != nil {
			_ = msg.client.Close()
		}
		return nil
	}
	if msg.err == nil && msg.client != nil {
		return m.resumeOnNewDaemon(msg.client, msg.state, msg.follow)
	}
	if t := msg.follow; t != nil && t.err == nil && session.ProtocolRefused(msg.err) {
		m.releaseHeldInput()
		return m.followSoon(&pendingFollow{target: *t, offline: true})
	}
	if session.AttachRefused(msg.err) || session.ProtocolRefused(msg.err) || time.Since(r.since) > r.budget {
		m.LogWarn("No new daemon took the session back: %v", msg.err)
		m.daemonReconnect = nil
		m.ExitReason = m.daemonGoneReason()
		return m.QuitCmd()
	}
	return m.daemonReconnectWait()
}

func (m *OS) resumeOnNewDaemon(client *session.TUIClient, state *session.SessionState, follow *followTarget) tea.Cmd {
	upgraded := m.droppedByUpgrade()
	restarted := false
	kept, copying := m.WindowState(), m.copyModes()
	m.daemonReconnect = nil
	if old := m.DaemonClient; old != nil {
		bye := old.Goodbye()
		restarted = bye != nil && bye.Reason == session.GoodbyeRestart
		m.UnwireDaemonClient(old)
		_ = old.Close()
	}
	m.DaemonClient = client
	m.WireDaemonClient(client)
	client.StartReadLoop()
	m.SessionName = client.SessionName()
	m.forgetSyncedState()
	m.SubscribedPTYs = make(map[string]bool)
	m.paneRequests = nil
	m.rebuildForSessionOn(state, m.Width, m.Height)
	m.TakeWindowState(kept)
	m.putCopyModes(copying)
	if m.taken == nil || m.taken.agents == nil {
		m.releaseHeldInput()
	}
	take := m.takenTick()
	m.SyncDockContext()
	m.MarkAllDirty()
	m.clearRestartNotice()
	m.upgradeOfferReattached()
	if cmd := m.followFound(follow); cmd != nil {
		m.LogInfo("The daemon was upgraded. This window runs %s at the next quiet moment.", follow.version)
		return tea.Batch(cmd, take, m.CockpitSideFetch())
	}
	if m.followTried != "" && follow != nil {
		return tea.Batch(take, m.CockpitSideFetch())
	}
	text := "The connection is back. tuios reattached."
	if restarted {
		text = "The daemon restarted. tuios reattached."
	}
	if upgraded {
		text = "The daemon was upgraded. tuios reattached."
	}
	if c, d := client.BuildMismatch(); c != "" {
		on := "runs " + d
		if restarted {
			on = "restarted on " + d
		}
		if upgraded {
			on = "was upgraded to " + d
		}
		text = fmt.Sprintf("The daemon %s. tuios reattached. This window still runs %s: start tuios again to use %s.", on, c, d)
	}
	m.LogInfo("%s", text)
	m.ShowNotification(text, "success", 2*m.Settings.NotificationDuration)
	return tea.Batch(take, m.CockpitSideFetch())
}

func (m *OS) droppedByUpgrade() bool {
	if m.DaemonClient == nil {
		return false
	}
	_, upgraded := m.DaemonClient.UpgradedTo()
	return upgraded
}

func (m *OS) daemonGoneReason() ExitReason {
	if m.droppedByUpgrade() {
		return ExitDaemonUpgraded
	}
	return ExitDaemonLost
}

// ReconnectingToDaemon reports whether the client waits for a new daemon.
func (m *OS) ReconnectingToDaemon() bool { return m.daemonReconnect != nil }
