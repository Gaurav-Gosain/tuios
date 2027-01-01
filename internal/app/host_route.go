package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

func (m *OS) hostRoutesShown() bool {
	if !m.ShowSettings || m.ConfigReadOnly || len(m.FederationHosts) == 0 {
		return false
	}
	tab := m.SettingsCategory
	if m.settingsSearch.open {
		hits := m.settingsSearch.hits
		if i := m.settingsList.Cursor; i >= 0 && i < len(hits) {
			tab = hits[i].cat
		}
	}
	cats := m.settingsCategories()
	return tab >= 0 && tab < len(cats) && cats[tab].Name == "Hosts"
}

func (m *OS) hostRoutesCmd() tea.Cmd {
	shown := m.hostRoutesShown()
	if shown == m.hostRoutesAsked {
		return nil
	}
	m.hostRoutesAsked = shown
	if !shown {
		return nil
	}
	return m.refreshFederationCmd(true)
}

func (m *OS) hostRouteText(name string) string {
	for _, h := range m.FederationHosts {
		if h.Name == name && h.Status == string(federation.StatusUp) && h.Route.Relayed() {
			return federation.RelaySentence(name, h.Route.Via) + " " + federation.RelayAdvice(name)
		}
	}
	return ""
}
