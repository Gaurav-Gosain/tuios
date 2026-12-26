package app

import (
	"image/color"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const accessPageTitle = "Access"

type accessListState struct {
	list    []session.AccessEntry
	err     string
	loaded  bool
	busy    bool
	confirm string
}

// AccessListMsg carries the access list the daemon gave the settings page.
// Removed is the entry the page removed, if it did.
type AccessListMsg struct {
	Entries []session.AccessEntry
	Removed *session.AccessEntry
	Warning string
	Err     error
}

func (m *OS) accessItem() settingItem {
	return settingItem{
		Label:   accessPageTitle,
		Desc:    "What you let agents and other machines do, and what you refused. Press enter to see it or remove it.",
		Control: controlEnum,
		Options: []string{"open"},
		value: func(m *OS) string {
			if !m.accessList.loaded {
				return "open"
			}
			return plural.CountAs(len(m.accessList.list), "entry", "entries")
		},
		activate: func(m *OS) tea.Cmd {
			m.accessList.confirm = ""
			m.pushSettingsPage(accessPageTitle, (*OS).accessRows)
			return m.accessListCmd(nil)
		},
	}
}

func (m *OS) accessRows() []settingItem {
	st := &m.accessList
	switch {
	case st.err != "":
		return []settingItem{agentTokenStatusRow("The list could not be read", st.err)}
	case !st.loaded:
		return []settingItem{agentTokenStatusRow("Reading the list", "tuios reads the list from the daemon.")}
	case len(st.list) == 0:
		return []settingItem{agentTokenStatusRow("No access given", "No agent and no other machine has more access than the default. When one asks, tuios shows a message.")}
	}
	rows := make([]settingItem, 0, len(st.list))
	for _, e := range st.list {
		rows = append(rows, m.accessEntryItem(e))
	}
	return rows
}

func accessEntryLabel(e session.AccessEntry) string {
	return printableTitle(e.Who) + ": " + printableTitle(e.What)
}

func accessEntryDesc(e session.AccessEntry) string {
	since := ""
	if e.Since > 0 {
		since = " since " + time.Unix(0, e.Since).Format("Jan 2 2006, 15:04")
	}
	text := "Allowed" + since + "."
	switch {
	case e.State == session.AccessOpen:
		text = "Waits for your answer" + since + "."
	case e.State == session.AccessRefused:
		text = "Refused" + since + ". It cannot ask again until you remove this."
	case e.Scope == session.AccessAgent:
		text = "Allowed" + since + ", until the agent ends."
	case e.Scope == session.AccessOnce:
		text = "Allowed" + since + ", for the questions that waited then."
	}
	switch {
	case e.WithKey && e.State == session.AccessAllowed:
		text += " Only with its paired key."
	case e.WithKey:
		text += " This is only for its paired key."
	}
	if name := printableTitle(e.Name); name != "" {
		text += " Its name is " + session.QuotedAgentName(name, 40) + "."
	}
	if e.Session != "" {
		text += " Session " + printableTitle(e.Session) + "."
	}
	if e.Reason != "" {
		text += " The agent said " + quotedReason(e.Reason) + "."
	}
	return text
}

func (m *OS) accessEntryItem(e session.AccessEntry) settingItem {
	if e.State == session.AccessOpen {
		return settingItem{
			Label: accessEntryLabel(e), Desc: accessEntryDesc(e) + " Press enter to answer.",
			Control: controlEnum, Options: []string{"answer"},
			value:    func(*OS) string { return "answer" },
			activate: func(m *OS) tea.Cmd { m.OpenAccess(m.accessItemOf(e)); return nil },
		}
	}
	if m.accessList.confirm != e.ID {
		return settingItem{
			Label: accessEntryLabel(e), Desc: accessEntryDesc(e) + " Press enter to remove it.",
			Control: controlEnum, Options: []string{"remove"},
			value: func(*OS) string {
				if e.State == session.AccessRefused {
					return "refused"
				}
				return "allowed"
			},
			activate: func(m *OS) tea.Cmd {
				m.accessList.confirm = e.ID
				return nil
			},
		}
	}
	desc := "It loses this access now. What it did before does not change."
	if e.State == session.AccessRefused {
		desc = "It can then ask you again. It gets no access."
	}
	return settingItem{
		Label: "Remove this?", Desc: accessEntryLabel(e) + ". " + desc,
		Control: controlStatus,
		value: func(m *OS) string {
			if m.accessList.busy {
				return "working"
			}
			return "enter remove, esc keep"
		},
		ink:      func(pal *chromekit.Palette) color.Color { return pal.Warning },
		activate: func(m *OS) tea.Cmd { return m.accessListCmd(&e) },
	}
}

func (m *OS) accessItemOf(e session.AccessEntry) string {
	for _, it := range m.accessAsks() {
		if it.Access.Kind == e.Kind && it.Access.Access == e.Access && it.Window == e.Window && (e.Window != "" || printableTitle(it.Access.Machine) == printableTitle(e.Who)) {
			return it.ID
		}
	}
	return ""
}

func (m *OS) accessListCmd(remove *session.AccessEntry) tea.Cmd {
	st := &m.accessList
	if st.busy {
		return nil
	}
	nonce, ok := m.signedNonce()
	if !ok {
		if remove == nil {
			st.err = m.noNonceText() + "."
		}
		return nil
	}
	st.busy, st.err = true, ""
	verb, params := "list-access", map[string]any{"human_nonce": nonce}
	if m.SessionName != "" {
		params["session"] = m.SessionName
	}
	if remove != nil {
		verb, params["id"] = "remove-access", remove.ID
	}
	call := m.inboxCaller()
	return func() tea.Msg {
		raw, err := call(verb, params, 5*time.Second)
		if err != nil {
			return AccessListMsg{Removed: remove, Err: err}
		}
		var res struct {
			Entries []session.AccessEntry `json:"entries"`
			Warning string                `json:"warning"`
		}
		err = jsonx.Unmarshal(raw, &res)
		return AccessListMsg{Entries: res.Entries, Removed: remove, Warning: res.Warning, Err: err}
	}
}

func (m *OS) applyAccessList(msg AccessListMsg) {
	st := &m.accessList
	st.busy, st.confirm = false, ""
	if msg.Err != nil {
		if msg.Removed != nil {
			m.ShowNotification("The access was not removed. "+verbErrorSentence(msg.Err), "error", m.Settings.NotificationErrorDuration)
			return
		}
		st.err = verbErrorSentence(msg.Err)
		return
	}
	st.loaded, st.list = true, msg.Entries
	if msg.Removed != nil {
		if msg.Warning != "" {
			m.ShowNotification("Removed. "+accessEntryLabel(*msg.Removed)+". "+printableTitle(msg.Warning), "warning", m.Settings.NotificationErrorDuration)
			return
		}
		m.ShowNotification("Removed. "+accessEntryLabel(*msg.Removed)+".", "info", m.Settings.NotificationDuration)
	}
}
