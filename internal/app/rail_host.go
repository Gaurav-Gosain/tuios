package app

import (
	"path/filepath"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/fileops"
)

// RailHost is what tuios rail-view does with a row that the tuios client
// would act on itself: a pane, a session, a file, mail, an answer or a link.
// rail-view is no client of any session and has no panes, so the program
// it runs in shows them. A host is empty for this machine.
type RailHost interface {
	ShowPane(host, session, window string) error
	ShowSession(host, session string) error
	NewPane(session string) error
	NewRemoteSession(host, session string) error
	OpenFile(session, dir, path string, editor []string) error
	OpenMail(session, window string) error
	Answer(session, window string) error
	OpenURL(rawURL string) error
}

// RailFocus tells rail-view which pane the program it runs in shows in its
// focused place, and the folder there. The terminals section marks the pane,
// and the files section lists the folder, as the tuios rail does for the
// focused pane.
type RailFocus struct {
	Session, Window, Dir string
}

type railHostDone struct{ err error }

func (m *OS) railHostRun(f func(RailHost) error) tea.Cmd {
	host := m.railHost
	if host == nil {
		return nil
	}
	return func() tea.Msg { return railHostDone{err: f(host)} }
}

func (m *OS) railHostShowPane(sessionID, windowID string) {
	m.queueSidebarCmd(m.railHostRun(func(h RailHost) error { return h.ShowPane("", sessionID, windowID) }))
}

func (m *OS) railHostShowSession(host, name string) {
	if host == "" {
		m.railViewSession = name
	}
	m.queueSidebarCmd(m.railHostRun(func(h RailHost) error { return h.ShowSession(host, name) }))
}

func (m *OS) railHostOpenFile(dir, name string) tea.Cmd {
	argv, err := fileops.EditorArgv(m.Settings.SidebarEditor)
	if err != nil {
		m.ShowNotification(editorCommandNote, "warning", m.Settings.NotificationDuration)
		return nil
	}
	session, path := m.railViewSession, filepath.Join(dir, name)
	return m.railHostRun(func(h RailHost) error { return h.OpenFile(session, dir, path, argv) })
}

func (m *OS) railHostNewSession(global bool) {
	client := m.DaemonClient
	if client == nil {
		m.ShowNotification("Sessions need the daemon", "info", m.Settings.NotificationDuration)
		return
	}
	name := m.nextSessionName()
	if global {
		name = m.nextGlobalSessionName()
	}
	m.queueSidebarCmd(func() tea.Msg {
		create := client.CreateDetachedSession
		if global {
			create = client.CreateGlobalSession
		}
		err := create(name, 80, 24)
		if err == nil {
			_, _ = client.RefreshSessionList()
		}
		return railSessionMade{name: name, err: err}
	})
}

func (m *OS) nextHostSessionName(host string) string {
	taken := map[string]bool{}
	for _, h := range m.FederationHosts {
		if h.Name != host {
			continue
		}
		for _, s := range h.Sessions {
			taken[s.Name] = true
		}
	}
	for i := 0; ; i++ {
		name := "session-" + strconv.Itoa(i)
		if !taken[name] {
			return name
		}
	}
}

type railSessionMade struct {
	name string
	err  error
}
