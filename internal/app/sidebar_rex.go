package app

import (
	"errors"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/sessiontree"
)

const rexHostPrefix = "rex:"

// RexServersMsg carries the daemon's list-rex answer. OK is false when the
// daemon did not answer, and the rail then keeps the rows it has.
type RexServersMsg struct {
	Servers []session.RexServerRow
	OK      bool
}

// RexChangedMsg says the daemon's Rex list changed.
type RexChangedMsg struct{}

type rexActionMsg struct {
	what string
	err  error
}

func refreshRexCmd() tea.Cmd {
	return func() tea.Msg {
		client, err := session.DialVerbClient()
		if err != nil {
			return RexServersMsg{}
		}
		defer func() { _ = client.Close() }()
		raw, err := client.Call("list-rex", nil)
		if err != nil {
			return RexServersMsg{}
		}
		var res struct {
			Servers []session.RexServerRow `json:"servers"`
		}
		if jsonx.Unmarshal(raw, &res) != nil {
			return RexServersMsg{}
		}
		return RexServersMsg{Servers: res.Servers, OK: true}
	}
}

func rexVerbCmd(what, verb string, params map[string]any) tea.Cmd {
	return func() tea.Msg {
		client, err := session.DialVerbClient()
		if err != nil {
			return rexActionMsg{what: what, err: err}
		}
		defer func() { _ = client.Close() }()
		_, err = client.Call(verb, params)
		return rexActionMsg{what: what, err: err}
	}
}

func (m *OS) applyRexServers(msg RexServersMsg) {
	if !msg.OK {
		return
	}
	m.RexServers = msg.Servers
	m.rexGen++
	m.sidebarCache.invalidate()
}

func (m *OS) applyRexAction(msg rexActionMsg) {
	if msg.err == nil {
		return
	}
	m.ShowNotification("Could not "+msg.what+": "+msg.err.Error(), "error", m.Settings.NotificationDuration*3)
}

func (m *OS) rexShown() bool {
	return m.IsDaemonSession && m.AttachedHost == ""
}

func rexHostName(server string) string { return rexHostPrefix + server }

func rexServerOf(host string) (string, bool) {
	return strings.CutPrefix(host, rexHostPrefix)
}

func rexFederationStatus(status string) string {
	switch status {
	case "up":
		return string(federation.StatusUp)
	case "connecting":
		return string(federation.StatusConnecting)
	}
	return string(federation.StatusUnreachable)
}

func (m *OS) rexServer(name string) (session.RexServerRow, bool) {
	for _, s := range m.RexServers {
		if s.Name == name {
			return s, true
		}
	}
	return session.RexServerRow{}, false
}

func (m *OS) rexBlock(server, blockID string) (session.RexServerRow, session.RexBlockRow, bool) {
	srv, ok := m.rexServer(server)
	if !ok {
		return srv, session.RexBlockRow{}, false
	}
	for _, s := range srv.Sessions {
		for _, b := range s.Blocks {
			if b.ID == blockID {
				return srv, b, true
			}
		}
	}
	return srv, session.RexBlockRow{}, false
}

func rexBlockTitle(srv session.RexServerRow, s session.RexSessionRow, b session.RexBlockRow) string {
	if len(srv.Sessions) > 1 && s.Label != "" {
		return s.Label + " / " + b.Name()
	}
	return b.Name()
}

func (m *OS) rexGroupNodes() []sessiontree.Node {
	if !m.rexShown() {
		return nil
	}
	var out []sessiontree.Node
	for _, srv := range m.RexServers {
		if srv.Status == "absent" {
			continue
		}
		host := rexHostName(srv.Name)
		count, worst, rank := 0, "", 0
		for _, s := range srv.Sessions {
			count += len(s.Blocks)
			for _, b := range s.Blocks {
				if r := sessiontree.AgentRank(b.AgentState, false); r > rank {
					worst, rank = b.AgentState, r
				}
			}
		}
		out = append(out, sessiontree.Node{
			Kind:        sessiontree.KindHost,
			ID:          hostNodeID(host),
			Title:       "Rex " + srv.Name,
			Host:        host,
			HostStatus:  rexFederationStatus(srv.Status),
			HostNote:    srv.Reason,
			HostLastOK:  srv.LastOK,
			WindowCount: count,
			AgentState:  worst,
		})
		for _, s := range srv.Sessions {
			for _, b := range s.Blocks {
				out = append(out, sessiontree.Node{
					Kind:       sessiontree.KindSession,
					ID:         hostNodeID(host) + ":" + b.ID,
					Title:      rexBlockTitle(srv, s, b),
					Host:       host,
					Attached:   b.Pane != nil,
					AgentState: b.AgentState,
					Quiet:      b.Minimized,
					Message:    b.Command,
				})
			}
		}
	}
	return out
}

func (m *OS) rexAttention(host string) (blocked int, worst string, ok bool) {
	name, ok := rexServerOf(host)
	if !ok {
		return 0, "", false
	}
	srv, found := m.rexServer(name)
	if !found || srv.Status != "up" {
		return 0, "", true
	}
	rank := 0
	for _, s := range srv.Sessions {
		for _, b := range s.Blocks {
			if !sidebarAttention(b.AgentState) {
				continue
			}
			blocked++
			if r := sessiontree.AgentRank(b.AgentState, false); r > rank {
				worst, rank = b.AgentState, r
			}
		}
	}
	return blocked, worst, true
}

func (m *OS) rexStatus(host string) (string, bool) {
	name, ok := rexServerOf(host)
	if !ok {
		return "", false
	}
	srv, ok := m.rexServer(name)
	if !ok {
		return string(federation.StatusUnreachable), true
	}
	return rexFederationStatus(srv.Status), true
}

func rexSelf() string {
	self, err := os.Executable()
	if err != nil {
		return "tuios"
	}
	return self
}

func rexDownNote(srv session.RexServerRow) string {
	note := "The Rex server " + srv.Name + " is not connected."
	if srv.Reason != "" {
		note += " " + srv.Reason
	}
	return note
}

func (m *OS) openRexBlock(server, blockID string) {
	m.clearSidebarReturn()
	m.cancelHostOpen()
	m.queueSidebarCmd(openRexBlockCmd(server, blockID, m.SessionName))
}

func openRexBlockCmd(server, blockID, sessionName string) tea.Cmd {
	return func() tea.Msg {
		const what = "open the Rex block"
		client, err := session.DialVerbClient()
		if err != nil {
			return rexActionMsg{what: what, err: err}
		}
		defer func() { _ = client.Close() }()
		raw, err := client.Call("list-rex", nil)
		if err != nil {
			return rexActionMsg{what: what, err: err}
		}
		var res struct {
			Servers []session.RexServerRow `json:"servers"`
		}
		if err := jsonx.Unmarshal(raw, &res); err != nil {
			return rexActionMsg{what: what, err: err}
		}
		m := &OS{RexServers: res.Servers}
		srv, b, ok := m.rexBlock(server, blockID)
		if ok && b.Minimized {
			if _, err := client.Call("rex-show", map[string]any{"server": server, "block_id": blockID}); err != nil {
				return rexActionMsg{what: "show the Rex block", err: err}
			}
		}
		switch {
		case !ok:
			return rexActionMsg{what: what, err: errRexBlockGone}
		case b.Pane != nil:
			_, err = client.Call("focus-window", map[string]any{"session": b.Pane.Session, "window": b.Pane.Window})
		case srv.Status != "up":
			return rexActionMsg{what: what, err: errors.New(rexDownNote(srv))}
		default:
			_, err = client.Call("new-window", map[string]any{
				"session":       sessionName,
				"name":          b.Label,
				"focus":         true,
				"command":       []string{rexSelf(), "rex-attach", srv.Target, "--block", b.ID, "--view"},
				"close_on_exit": true,
			})
		}
		return rexActionMsg{what: what, err: err}
	}
}

func rexMinimizedGlyph() string {
	if chromekit.UseASCII() {
		return "_"
	}
	return "▁"
}

var errRexBlockGone = errors.New("the Rex block is closed")

func (m *OS) createRexBlock(server string) {
	m.clearSidebarReturn()
	m.cancelHostOpen()
	srv, ok := m.rexServer(server)
	if !ok || srv.Status != "up" {
		if !ok {
			srv.Name = server
		}
		m.ShowNotification(rexDownNote(srv), "warning", m.Settings.NotificationWarningDuration)
		return
	}
	m.queueSidebarCmd(rexVerbCmd("start a Rex shell", "new-window", map[string]any{
		"session":       m.SessionName,
		"focus":         true,
		"command":       []string{rexSelf(), "rex-attach", srv.Target},
		"close_on_exit": true,
	}))
}

func closeRexBlock(server, blockID string) tea.Cmd {
	return rexVerbCmd("close the Rex block", "rex-close", map[string]any{"server": server, "block_id": blockID})
}

func rexPaletteItems(m *OS) []CommandPaletteItem {
	if !m.rexShown() {
		return nil
	}
	var items []CommandPaletteItem
	for _, srv := range m.RexServers {
		if srv.Status == "absent" {
			continue
		}
		server := srv.Name
		if srv.Status == "up" {
			items = append(items, CommandPaletteItem{
				Name:     "Rex: new shell @ " + server,
				Category: "Sessions",
				Action: func(m *OS) (*OS, tea.Cmd) {
					m.createRexBlock(server)
					return m, m.TakeSidebarCmd()
				},
			})
		}
		for _, s := range srv.Sessions {
			for _, b := range s.Blocks {
				id, title := b.ID, rexBlockTitle(srv, s, b)
				items = append(items, CommandPaletteItem{
					Name:     "Rex: " + title + " @ " + server,
					Shortcut: "Rex",
					Category: "Sessions",
					Action: func(m *OS) (*OS, tea.Cmd) {
						m.sidebarLeaveForJump()
						m.openRexBlock(server, id)
						return m, m.TakeSidebarCmd()
					},
				})
				items = append(items, CommandPaletteItem{
					Name:     "Rex: close " + title + " @ " + server,
					Category: "Sessions",
					Action: func(m *OS) (*OS, tea.Cmd) {
						return m, closeRexBlock(server, id)
					},
				})
			}
		}
	}
	return items
}
