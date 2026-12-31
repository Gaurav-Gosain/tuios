package app

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/listnav"
)

type settingsPage struct {
	title string
	rows  func(m *OS) []settingItem
	back  listnav.State
}

func (m *OS) pushSettingsPage(title string, rows func(m *OS) []settingItem) {
	if m.settingsSearch.open {
		m.SettingsSearchJump()
	}
	m.leaveSettingsPage()
	m.settingsPages = append(m.settingsPages, settingsPage{title: title, rows: rows, back: m.settingsList})
	m.settingsList.Cursor, m.settingsList.Scroll = 0, 0
}

func (m *OS) popSettingsPage() bool {
	n := len(m.settingsPages)
	if n == 0 {
		return false
	}
	if m.trustedRepos.confirm != "" && m.settingsPages[n-1].title == trustedReposPageTitle {
		m.trustedRepos.confirm = ""
		return true
	}
	if m.accessList.confirm != "" && m.settingsPages[n-1].title == accessPageTitle {
		m.accessList.confirm = ""
		return true
	}
	m.leaveSettingsPage()
	m.settingsList = m.settingsPages[n-1].back
	m.settingsPages = m.settingsPages[:n-1]
	return true
}

func (m *OS) clearSettingsPages() {
	m.forgetAgentTokenSecret()
	if len(m.settingsPages) > 0 {
		m.settingsList = m.settingsPages[0].back
	}
	m.settingsPages = nil
}

func (m *OS) leaveSettingsPage() {
	if n := len(m.settingsPages); n > 0 && m.settingsPages[n-1].title == agentTokensPageTitle {
		m.forgetAgentTokenSecret()
	}
}

func (m *OS) settingsPagePath() string {
	titles := make([]string, len(m.settingsPages))
	for i, p := range m.settingsPages {
		titles[i] = p.title
	}
	return strings.Join(titles, " › ")
}

func (m *OS) setConfigApplyPending(pending bool) {
	if m.configApplyPending == pending {
		return
	}
	m.configApplyPending = pending
	if m.ConfigReadOnly {
		return
	}
	list := &m.settingsList
	if m.settingsSearch.open {
		list = &m.settingsSearch.back
	} else if len(m.settingsPages) > 0 {
		list = &m.settingsPages[0].back
	}
	if pending {
		list.Cursor++
	} else {
		list.Cursor = max(0, list.Cursor-1)
	}
}

func (m *OS) withSettingsPage(cats []settingsCategory) []settingsCategory {
	if len(cats) == 0 || m.settingsSearch.open {
		return cats
	}
	i := clampInt(m.SettingsCategory, 0, len(cats)-1)
	if n := len(m.settingsPages); n > 0 {
		cats[i].Items = m.settingsPages[n-1].rows(m)
		return cats
	}
	if m.configApplyPending && !m.ConfigReadOnly {
		cats[i].Items = append([]settingItem{m.applyConfigItem()}, cats[i].Items...)
	}
	return cats
}
