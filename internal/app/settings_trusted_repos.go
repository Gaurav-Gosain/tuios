package app

import (
	"image/color"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const trustedReposPageTitle = "Trusted repositories"

type trustedReposState struct {
	list    []session.TrustedRepo
	err     string
	loaded  bool
	busy    bool
	confirm string
}

// TrustedReposMsg carries the trusted repositories the daemon listed for the
// settings page. Removed is the one the page removed, if it did.
type TrustedReposMsg struct {
	Repos   []session.TrustedRepo
	Removed string
	Err     error
}

func (m *OS) trustedReposAvailable() bool {
	return m.agentsOn() && !m.ConfigReadOnly && m.AttachedHost == "" && (m.DaemonClient != nil || m.Inbox.call != nil)
}

func (m *OS) trustedReposItem() settingItem {
	return settingItem{
		Label:   trustedReposPageTitle,
		Desc:    "An agent that tuios starts in one of these repositories, or in a git worktree of it, does not ask whether to trust the folder. Press enter.",
		Control: controlEnum,
		Options: []string{"open"},
		value: func(m *OS) string {
			if !m.trustedRepos.loaded {
				return "open"
			}
			return plural.CountAs(len(m.trustedRepos.list), "repository", "repositories")
		},
		activate: func(m *OS) tea.Cmd {
			m.trustedRepos.confirm = ""
			m.pushSettingsPage(trustedReposPageTitle, (*OS).trustedRepoRows)
			return m.trustedReposCmd(nil)
		},
	}
}

func (m *OS) trustedRepoRows() []settingItem {
	st := &m.trustedRepos
	switch {
	case st.err != "":
		return []settingItem{agentTokenStatusRow("The list could not be read", st.err)}
	case !st.loaded:
		return []settingItem{agentTokenStatusRow("Reading the list", "tuios reads the list from the daemon.")}
	case len(st.list) == 0:
		return []settingItem{agentTokenStatusRow("No repositories", "Every agent asks about a new folder. To add a repository, choose \"Trust all work folders\" when an agent asks, or run tuios trusted-repos add in a terminal outside tuios.")}
	}
	rows := make([]settingItem, 0, len(st.list))
	for _, r := range st.list {
		rows = append(rows, m.trustedRepoItem(r))
	}
	return rows
}

func (m *OS) trustedRepoItem(r session.TrustedRepo) settingItem {
	name, where := printableTitle(filepath.Base(r.Path)), printableTitle(shortenHome(r.Path))
	if m.trustedRepos.confirm != r.Path {
		return settingItem{
			Label:   name,
			Desc:    "Trusted since " + time.Unix(0, r.AddedAt).Format("Jan 2 2006") + ". Press enter to remove it. " + where,
			Control: controlEnum,
			Options: []string{"remove"},
			value:   func(*OS) string { return "remove" },
			activate: func(m *OS) tea.Cmd {
				m.trustedRepos.confirm = r.Path
				return nil
			},
		}
	}
	return settingItem{
		Label:   "Remove " + name + "?",
		Desc:    "A new agent then asks about its folders again. Agents that run now do not change. " + where,
		Control: controlStatus,
		value: func(m *OS) string {
			if m.trustedRepos.busy {
				return "working"
			}
			return "enter remove, esc keep"
		},
		ink: func(pal *chromekit.Palette) color.Color { return pal.Warning },
		activate: func(m *OS) tea.Cmd {
			return m.trustedReposCmd(map[string]any{"action": session.TrustedReposRemove, "repo": r.Path})
		},
	}
}

func (m *OS) trustedReposCmd(params map[string]any) tea.Cmd {
	st := &m.trustedRepos
	if st.busy {
		return nil
	}
	nonce, ok := m.signedNonce()
	if !ok {
		st.err = m.noNonceText() + "."
		return nil
	}
	st.busy, st.err = true, ""
	if params == nil {
		params = map[string]any{}
	}
	params["human_nonce"] = nonce
	if m.SessionName != "" {
		params["session"] = m.SessionName
	}
	removed, _ := params["repo"].(string)
	call := m.inboxCaller()
	return func() tea.Msg {
		raw, err := call("trusted-repos", params, 5*time.Second)
		if err != nil {
			return TrustedReposMsg{Removed: removed, Err: err}
		}
		var res struct {
			Repos []session.TrustedRepo `json:"repos"`
		}
		err = jsonx.Unmarshal(raw, &res)
		return TrustedReposMsg{Repos: res.Repos, Removed: removed, Err: err}
	}
}

func (m *OS) applyTrustedRepos(msg TrustedReposMsg) {
	st := &m.trustedRepos
	st.busy, st.confirm = false, ""
	if msg.Err != nil {
		if msg.Removed != "" {
			m.ShowNotification("The repository was not removed. "+verbErrorSentence(msg.Err), "error", m.Settings.NotificationErrorDuration)
			return
		}
		st.err = verbErrorSentence(msg.Err)
		return
	}
	st.loaded, st.list = true, msg.Repos
	if msg.Removed != "" {
		m.ShowNotification("Removed "+printableTitle(filepath.Base(msg.Removed))+". A new agent asks about its folders again.", "info", m.Settings.NotificationDuration)
	}
}
