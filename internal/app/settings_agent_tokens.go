package app

import (
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

const agentTokensPageTitle = "Agent tokens"

const agentTokenFormTitle = "Make a token"

type agentTokensState struct {
	folders string
	list    []agentTokenView
	err     string
	loading bool
	loaded  bool
	busy    bool
	made    string
	form    agentTokenForm
	formErr string
	confirm string
}

type agentTokenForm struct {
	folders                                                string
	label, grants, streams, ports, session, panes, expires string
}

type agentTokenView struct {
	FilesRoots []string `json:"files_roots"`
	ID         string   `json:"id"`
	Label      string   `json:"label"`
	Grants     []string `json:"grants"`
	Streams    []string `json:"streams"`
	Session    string   `json:"session"`
	Panes      []string `json:"panes"`
	Ports      []int    `json:"ports"`
	Expires    string   `json:"expires"`
}

// AgentTokensMsg carries the agent tokens the daemon listed for the settings
// page.
type AgentTokensMsg struct {
	Tokens []agentTokenView
	Err    error
}

// AgentTokenMadeMsg carries a token the settings page made. Token is the
// secret, shown once.
type AgentTokenMadeMsg struct {
	FoldersChanged bool
	Token          string
	View           agentTokenView
	Err            error
}

// AgentTokenRevokedMsg says the settings page revoked a token, or why not.
type AgentTokenRevokedMsg struct {
	ID  string
	Err error
}

func (m *OS) agentTokensAvailable() bool {
	return !m.ConfigReadOnly && m.AttachedHost == "" && (m.DaemonClient != nil || m.Inbox.call != nil)
}

func (m *OS) agentTokensItem() settingItem {
	return settingItem{
		Label:   agentTokensPageTitle,
		Desc:    "Tokens let an agent or a script on another machine use the TRP server of this machine. A token gets only the grants and streams you give it. TRP is experimental. Press enter.",
		Control: controlEnum,
		Options: []string{"open"},
		value: func(m *OS) string {
			if !m.agentTokens.loaded {
				return "open"
			}
			return plural.Count(len(m.agentTokens.list), "token")
		},
		activate: func(m *OS) tea.Cmd {
			m.pushSettingsPage(agentTokensPageTitle, (*OS).agentTokenRows)
			return m.loadAgentTokensCmd()
		},
	}
}

func (m *OS) agentTokenRows() []settingItem {
	st := &m.agentTokens
	var rows []settingItem
	if st.made != "" {
		tok := st.made
		rows = append(rows, settingItem{
			Label:   "New token",
			Desc:    tok + " Copy it now: tuios shows it only once. Use it in TUIOS_TRP_TOKEN or --token-file.",
			Control: controlEnum,
			Options: []string{"copy"},
			value:   func(*OS) string { return "copy" },
			activate: func(m *OS) tea.Cmd {
				m.ShowNotification("The token is on the clipboard.", "info", m.Settings.NotificationDuration)
				return m.clipboardWriteCmd(tok)
			},
		})
	}
	rows = append(rows, settingItem{
		Label:   agentTokenFormTitle,
		Desc:    "Give a token grants, streams, a session and an expiry. Press enter.",
		Control: controlEnum,
		Options: []string{"open"},
		value:   func(*OS) string { return "open" },
		activate: func(m *OS) tea.Cmd {
			if m.agentTokens.form.expires == "" {
				m.agentTokens.form.expires = "1h"
			}
			m.agentTokens.formErr = ""
			m.pushSettingsPage(agentTokenFormTitle, (*OS).agentTokenFormRows)
			return nil
		},
	})
	switch {
	case st.loading && !st.loaded:
		rows = append(rows, agentTokenStatusRow("Reading the tokens", "tuios reads the tokens from the daemon."))
	case st.err != "":
		rows = append(rows, agentTokenStatusRow("The tokens could not be read", st.err))
	case len(st.list) == 0:
		rows = append(rows, agentTokenStatusRow("No tokens", "No token works now. A token that expired is not shown."))
	}
	for _, v := range st.list {
		rows = append(rows, m.agentTokenItem(v))
	}
	return rows
}

func agentTokenStatusRow(label, desc string) settingItem {
	return settingItem{Label: label, Desc: desc, Control: controlStatus, value: func(*OS) string { return "" }}
}

func agentTokenSummary(v agentTokenView) string {
	parts := []string{"Grants: " + listOrNone(v.Grants, ", ") + ".", "Streams: " + listOrNone(v.Streams, ", ") + "."}
	if len(v.FilesRoots) > 0 {
		parts = append(parts, "Folders "+strings.Join(v.FilesRoots, ", ")+".")
	}
	if slices.Contains(v.Streams, "forward") {
		parts = append(parts, "Ports: "+agentTokenPorts(v.Ports)+".")
	}
	if v.Session != "" {
		parts = append(parts, "Session: "+v.Session+".")
	}
	if len(v.Panes) > 0 {
		short := make([]string, len(v.Panes))
		for i, p := range v.Panes {
			short[i] = shortWindowID(p)
		}
		parts = append(parts, "Panes: "+strings.Join(short, ", ")+".")
	}
	return strings.Join(parts, " ")
}

func agentTokenPorts(ports []int) string {
	if len(ports) == 0 {
		return "all"
	}
	out := make([]string, len(ports))
	for i, p := range ports {
		out[i] = strconv.Itoa(p)
	}
	return strings.Join(out, ", ")
}

func parsePorts(s string) ([]int, string) {
	var out []int
	for _, p := range splitList(s) {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, "Port " + p + " is not a number."
		}
		out = append(out, n)
	}
	return out, ""
}

func listOrNone(xs []string, sep string) string {
	if len(xs) == 0 {
		return "none"
	}
	return strings.Join(xs, sep)
}

func shortWindowID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func agentTokenExpiry(rfc string) string {
	t, err := time.Parse(time.RFC3339, rfc)
	if err != nil {
		return rfc
	}
	return "until " + t.Local().Format("Jan 2 15:04")
}

func (m *OS) agentTokenItem(v agentTokenView) settingItem {
	return settingItem{
		Label:   v.Label,
		Desc:    agentTokenSummary(v) + " Id " + v.ID + ". Press enter to open it.",
		Control: controlStatus,
		value:   func(*OS) string { return agentTokenExpiry(v.Expires) },
		activate: func(m *OS) tea.Cmd {
			m.agentTokens.confirm = ""
			m.agentTokens.folders = strings.Join(v.FilesRoots, ", ")
			m.pushSettingsPage(v.Label, func(m *OS) []settingItem { return m.agentTokenDetailRows(v) })
			return nil
		},
	}
}

func (m *OS) agentTokenDetailRows(v agentTokenView) []settingItem {
	rows := []settingItem{
		agentTokenStatusRow("Scope", agentTokenSummary(v)),
		{Label: "Expires", Desc: "The token stops working at this time.", Control: controlStatus, value: func(*OS) string { return agentTokenExpiry(v.Expires) }},
	}
	if len(v.FilesRoots) > 0 {
		rows = append(rows, settingItem{Label: "Which folders?", Desc: "Separate folder paths with commas. Select Save folders to apply the change.", Control: controlString, value: func(m *OS) string { return m.agentTokens.folders }, setStr: func(m *OS, v string) { m.agentTokens.folders = v }},
			settingItem{Label: "Save folders", Desc: "Use these folders for the next transfer.", Control: controlEnum, Options: []string{"save"}, value: func(*OS) string { return "save" }, activate: func(m *OS) tea.Cmd {
				if m.agentTokens.busy {
					return nil
				}
				m.agentTokens.busy = true
				dirs := tokenFolders(m.agentTokens.folders)
				call := m.inboxCaller()
				return func() tea.Msg {
					_, err := call("trp-token-folders", map[string]any{"id": v.ID, "files_roots": dirs}, 5*time.Second)
					return AgentTokenMadeMsg{FoldersChanged: true, Err: err}
				}
			}})
	}
	return append(rows, m.agentTokenRevokeRow(v))
}

func tokenFolders(v string) []string {
	var dirs []string
	for dir := range strings.SplitSeq(v, ",") {
		if dir = strings.TrimSpace(dir); dir != "" {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func (m *OS) agentTokenRevokeRow(v agentTokenView) settingItem {
	if m.agentTokens.confirm != v.ID {
		return settingItem{
			Label:   "Revoke",
			Desc:    "Stop the token now. The TRP server ends the sessions that use it within a second. You cannot undo this. Press enter, then tuios asks you to make sure.",
			Control: controlEnum,
			Options: []string{"revoke"},
			value:   func(*OS) string { return "revoke" },
			activate: func(m *OS) tea.Cmd {
				m.agentTokens.confirm = v.ID
				return nil
			},
		}
	}
	return settingItem{
		Label:   "Revoke " + v.Label + "?",
		Desc:    "Press enter to revoke the token. Press esc to keep it.",
		Control: controlStatus,
		value: func(m *OS) string {
			if m.agentTokens.busy {
				return "working"
			}
			return "enter revoke, esc keep"
		},
		ink:      func(pal *chromekit.Palette) color.Color { return pal.Warning },
		activate: func(m *OS) tea.Cmd { return m.revokeAgentTokenCmd(v.ID) },
	}
}

func (m *OS) agentTokenFormRows() []settingItem {
	f := &m.agentTokens.form
	field := func(label, desc, placeholder string, get func() string, set func(string)) settingItem {
		return settingItem{
			Label:       label,
			Desc:        desc,
			Control:     controlString,
			Placeholder: placeholder,
			Unset:       "(none)",
			value:       func(*OS) string { return get() },
			setStr: func(m *OS, v string) {
				set(strings.TrimSpace(v))
				m.agentTokens.formErr = ""
			},
		}
	}
	makeDesc := "Make the token. It is shown once, on the page before this one. Press enter."
	if e := m.agentTokens.formErr; e != "" {
		makeDesc = "The token was not made. " + e
	}
	return []settingItem{
		field("Label", "A name for the token, for you. At most 64 bytes.", "ci reader", func() string { return f.label }, func(v string) { f.label = v }),
		field("Grants", "Pane grants, with commas: read, write, mail, fan, respond, files, task or admin. Every grant but admin needs a session.", "read,write", func() string { return f.grants }, func(v string) { f.grants = v }),
		field("Streams", "TRP streams, with commas: attach, transfer or forward. Only attach needs admin if you specify ports for forward.", "none", func() string { return f.streams }, func(v string) { f.streams = v }),
		field("Which folders?", "For transfer, separate folder paths with commas. Leave this field empty for ~/Downloads/tuios.", "~/Downloads/tuios", func() string { return f.folders }, func(v string) { f.folders = v }),
		field("Ports", "The only ports a forward may reach, with commas. Needs the stream forward. Empty for all ports, which needs admin.", "8080", func() string { return f.ports }, func(v string) { f.ports = v }),
		field("Session", "The session the grants reach, by name. tuios keeps its id, so a rename changes nothing.", "work", func() string { return f.session }, func(v string) { f.session = v }),
		field("Panes", "The only panes of the session the token may type into, with commas. Needs write.", "build", func() string { return f.panes }, func(v string) { f.panes = v }),
		field("Expires", "How long the token works: 30m, 8h or 7d, from 1 minute to 30 days.", "1h", func() string { return f.expires }, func(v string) { f.expires = v }),
		{
			Label:   "Make",
			Desc:    makeDesc,
			Control: controlEnum,
			Options: []string{"make"},
			value: func(m *OS) string {
				if m.agentTokens.busy {
					return "working"
				}
				return "make"
			},
			activate: func(m *OS) tea.Cmd { return m.makeAgentTokenCmd() },
		},
	}
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (m *OS) loadAgentTokensCmd() tea.Cmd {
	m.agentTokens.loading = true
	call := m.inboxCaller()
	return func() tea.Msg {
		raw, err := call("trp-token-list", nil, 5*time.Second)
		if err != nil {
			return AgentTokensMsg{Err: err}
		}
		var r struct {
			Tokens []agentTokenView `json:"tokens"`
		}
		if err := jsonx.Unmarshal(raw, &r); err != nil {
			return AgentTokensMsg{Err: err}
		}
		return AgentTokensMsg{Tokens: r.Tokens}
	}
}

func (m *OS) applyAgentTokens(msg AgentTokensMsg) {
	st := &m.agentTokens
	st.loading = false
	if msg.Err != nil {
		st.err = msg.Err.Error()
		return
	}
	st.err, st.loaded, st.list = "", true, msg.Tokens
}

func (m *OS) makeAgentTokenCmd() tea.Cmd {
	st := &m.agentTokens
	if st.busy {
		return nil
	}
	f := st.form
	ports, bad := parsePorts(f.ports)
	if bad != "" {
		st.formErr = bad
		return nil
	}
	st.busy = true
	params := map[string]any{"label": f.label, "grants": splitList(f.grants), "streams": splitList(f.streams), "expires": f.expires}
	if dirs := tokenFolders(f.folders); len(dirs) > 0 {
		params["files_roots"] = dirs
	}
	if len(ports) > 0 {
		params["ports"] = ports
	}
	if f.session != "" {
		params["session"] = f.session
	}
	if p := splitList(f.panes); len(p) > 0 {
		params["panes"] = p
	}
	call := m.inboxCaller()
	return func() tea.Msg {
		raw, err := call("trp-token-create", params, 5*time.Second)
		if err != nil {
			return AgentTokenMadeMsg{Err: err}
		}
		var r struct {
			Token string `json:"token"`
			agentTokenView
		}
		if err := jsonx.Unmarshal(raw, &r); err != nil {
			return AgentTokenMadeMsg{Err: err}
		}
		return AgentTokenMadeMsg{Token: r.Token, View: r.agentTokenView}
	}
}

func (m *OS) applyAgentTokenMade(msg AgentTokenMadeMsg) tea.Cmd {
	st := &m.agentTokens
	st.busy = false
	if msg.FoldersChanged {
		if msg.Err != nil {
			m.ShowNotification(verbErrorSentence(msg.Err), "error", m.Settings.NotificationErrorDuration)
			return nil
		}
		if n := len(m.settingsPages); n > 1 && m.settingsPages[n-2].title == agentTokensPageTitle {
			m.popSettingsPage()
		}
		m.ShowNotification("Saved the folders.", "info", m.Settings.NotificationDuration)
		return m.loadAgentTokensCmd()
	}
	if msg.Err != nil {
		st.formErr = verbErrorSentence(msg.Err)
		return nil
	}
	st.made, st.form, st.formErr = msg.Token, agentTokenForm{}, ""
	if n := len(m.settingsPages); n > 0 && m.settingsPages[n-1].title == agentTokenFormTitle {
		m.popSettingsPage()
		m.settingsList.Cursor = 0
	}
	m.ShowNotification("Made the token. Copy it now.", "info", m.Settings.NotificationDuration)
	return m.loadAgentTokensCmd()
}

func (m *OS) revokeAgentTokenCmd(id string) tea.Cmd {
	st := &m.agentTokens
	if st.busy {
		return nil
	}
	st.busy = true
	call := m.inboxCaller()
	return func() tea.Msg {
		_, err := call("trp-token-revoke", map[string]any{"id": id}, 5*time.Second)
		return AgentTokenRevokedMsg{ID: id, Err: err}
	}
}

func (m *OS) applyAgentTokenRevoked(msg AgentTokenRevokedMsg) tea.Cmd {
	st := &m.agentTokens
	st.busy = false
	if msg.Err != nil {
		m.ShowNotification("The token was not revoked. "+verbErrorSentence(msg.Err), "error", m.Settings.NotificationErrorDuration)
		return nil
	}
	st.confirm = ""
	m.forgetAgentTokenSecret()
	if n := len(m.settingsPages); n > 1 && m.settingsPages[n-2].title == agentTokensPageTitle {
		m.popSettingsPage()
	}
	m.ShowNotification("Revoked the token. Its sessions end.", "info", m.Settings.NotificationDuration)
	return m.loadAgentTokensCmd()
}

func (m *OS) forgetAgentTokenSecret() {
	m.agentTokens.made = ""
}

func verbErrorSentence(err error) string {
	s := strings.TrimSpace(err.Error())
	if i := strings.LastIndex(s, " ("); i > 0 && strings.HasSuffix(s, ")") && !strings.ContainsAny(s[i+2:len(s)-1], " .") {
		s = s[:i]
	}
	s = strings.TrimSuffix(s, ".")
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}
