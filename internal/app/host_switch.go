package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	hostSwitchDisconnect = "disconnect"
	hostSwitchConnect    = "connect"
	hostSwitchMute       = "mute"
	hostSwitchUnmute     = "unmute"
)

type hostSwitchMsg struct {
	Host, Kind string
	Err        error
}

// OpenHostSwitchPicker asks which machine to disconnect, connect, mute or
// unmute, as kind names.
func (m *OS) OpenHostSwitchPicker(kind string) {
	if !m.IsDaemonSession || m.DaemonClient == nil {
		m.ShowNotification("Machines need the daemon.", "warning", m.Settings.NotificationWarningDuration)
		return
	}
	m.HostPickerPurpose = HostPickerSwitch
	m.hostSwitchKind = kind
	m.HostPickerItems = m.hostSwitchItems()
	if len(m.HostPickerItems) == 0 {
		m.ShowNotification(hostSwitchNone(kind), "info", m.Settings.NotificationDuration)
		return
	}
	m.hostList.Reset()
	m.hostList.Cursor = FirstPickableHostRow(m.HostPickerItems)
	m.ShowHostPicker = true
}

func hostSwitchNone(kind string) string {
	switch kind {
	case hostSwitchConnect:
		return "No machine is disconnected."
	case hostSwitchUnmute:
		return "No machine is muted."
	}
	return "No other machines are configured. Add one with 'tuios hosts add'."
}

func (m *OS) hostSwitchApplies(h FederationHost) bool {
	off := h.Status == string(federation.StatusDisconnected)
	switch m.hostSwitchKind {
	case hostSwitchDisconnect:
		return !off
	case hostSwitchConnect:
		return off
	case hostSwitchMute:
		return !h.Muted
	case hostSwitchUnmute:
		return h.Muted
	}
	return false
}

func (m *OS) hostSwitchItems() []HostPickerItem {
	var items []HostPickerItem
	for _, h := range m.FederationHosts {
		if h.Name == federation.LocalHostName || !m.hostSwitchApplies(h) {
			continue
		}
		detail := hostStatusLabel(h.Status)
		if detail == "" {
			detail = "up"
		}
		if h.Muted {
			detail += ", muted"
		}
		items = append(items, HostPickerItem{Name: h.Name, Label: h.Name, Detail: detail, Up: true})
	}
	return items
}

func hostSwitchTitle(kind string) string {
	switch kind {
	case hostSwitchDisconnect:
		return "Disconnect"
	case hostSwitchConnect:
		return "Connect"
	case hostSwitchMute:
		return "Mute in the Inbox"
	}
	return "Unmute in the Inbox"
}

// HostSwitch disconnects, connects, mutes or unmutes one machine, as kind
// names.
func (m *OS) HostSwitch(host, kind string) tea.Cmd {
	if host == "" || host == federation.LocalHostName {
		m.ShowNotification("This machine has no link.", "info", m.Settings.NotificationDuration)
		return nil
	}
	verb, params := "disconnect-host", map[string]any{"host": host}
	switch kind {
	case hostSwitchConnect:
		verb = "connect-host"
	case hostSwitchMute, hostSwitchUnmute:
		verb = "mute-host"
		params["muted"] = kind == hostSwitchMute
	}
	return func() tea.Msg {
		client, err := session.DialVerbClient()
		if err != nil {
			return hostSwitchMsg{Host: host, Kind: kind, Err: err}
		}
		defer func() { _ = client.Close() }()
		_, err = client.Call(verb, params)
		return hostSwitchMsg{Host: host, Kind: kind, Err: err}
	}
}

func (m *OS) applyHostSwitch(msg hostSwitchMsg) tea.Cmd {
	if msg.Err != nil {
		m.ShowNotification("tuios could not "+msg.Kind+" "+msg.Host+": "+msg.Err.Error(), "error", m.Settings.NotificationWarningDuration)
		return nil
	}
	var note string
	switch msg.Kind {
	case hostSwitchDisconnect:
		note = "Disconnected " + msg.Host + ". Connect it again from its menu."
	case hostSwitchConnect:
		note = "Connecting to " + msg.Host + "."
	case hostSwitchMute:
		note = "Muted " + msg.Host + " in the Inbox. Questions and approvals still come through."
	default:
		note = "Unmuted " + msg.Host + "."
	}
	m.ShowNotification(note, "info", m.Settings.NotificationDuration)
	return m.refreshFederationCmd(false)
}
