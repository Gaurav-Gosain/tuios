package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

type urlMenuTarget struct {
	url    string
	window string
}

func (t urlMenuTarget) active() bool { return t.url != "" }

func webLink(rawURL string) bool {
	l := strings.ToLower(rawURL)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

func (m *OS) urlMenuAt(x, y int) (urlMenuTarget, bool) {
	link, ok := m.linkAtHow(x, y, pathNow)
	if !ok || !webLink(link.URL) || !linkTextClean(link.URL) {
		return urlMenuTarget{}, false
	}
	idx := m.WindowAt(x, y)
	if idx < 0 {
		return urlMenuTarget{}, false
	}
	return urlMenuTarget{url: link.URL, window: m.Windows[idx].ID}, true
}

// URLUnder reports whether a web link is under screen (x, y), so a right
// click there opens the link menu.
func (m *OS) URLUnder(x, y int) bool {
	_, ok := m.urlMenuAt(x, y)
	return ok
}

func (m *OS) urlMenu(t urlMenuTarget) (string, []ContextMenuItem) {
	_, far := m.linkForwardFor(m.windowByID(t.window), t.url)
	return linkHostLabel(t.url), m.menu("url", is(far, mfFar)|is(!m.IsRemoteClient(), mfOn))
}

// URLMenuAction runs a row of the link menu on the link the menu was opened
// on.
func (m *OS) URLMenuAction(action string) tea.Cmd {
	t := m.menuURL
	if !t.active() {
		return nil
	}
	w := m.windowByID(t.window)
	switch action {
	case "url_open":
		return m.openLinkFrom(w, t.url)
	case "url_forward":
		ft, ok := m.linkForwardFor(w, t.url)
		if !ok {
			m.ShowNotification("This link is not a port of another machine. tuios did not forward it.", "info", m.Settings.NotificationDuration)
			return nil
		}
		return m.addPort(portRow{kind: portAdd, host: ft.key.host, port: ft.key.port, local: -1})
	case "url_copy":
		m.ShowNotification("Copied the URL.", "success", m.Settings.NotificationDuration)
		return tea.SetClipboard(t.url)
	}
	return nil
}
