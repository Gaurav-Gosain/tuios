package app

import (
	"net"
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	portChoiceForward = "Forward"
	portChoiceOpen    = "Open in browser"
	portChoiceIgnore  = "Ignore"
	portChoiceStop    = "Stop"
)

const portAskMax = 32

// PortSeenMsg is the daemon's report that a port in a pane opened or closed.
type PortSeenMsg struct{ Payload session.PortSeenPayload }

type portSeenKey struct {
	window string
	port   int
}

type portAsk struct {
	key   portSeenKey
	host  string
	auto  bool
	local int
	v6    bool
}

type portWatchState struct {
	next    uint64
	asks    map[uint64]portAsk
	offered map[portSeenKey]bool
	fwd     map[portSeenKey]linkForwardKey
}

type portForwardDoneMsg struct {
	ask   portAsk
	open  bool
	quiet bool
	local int
	v6    bool
	err   error
}

func (m *OS) portDetectMode() string {
	if m.UserConfig == nil {
		return config.PortDetectOffer
	}
	return m.UserConfig.Appearance.PortDetectMode()
}

func portIgnoreKey(host string, port int) string {
	return host + ":" + strconv.Itoa(port)
}

func (m *OS) portIgnored(host string, port int) bool {
	return m.portsIgnored[portIgnoreKey(host, port)]
}

func (m *OS) setPortIgnored(host string, port int) {
	if m.portsIgnored == nil {
		m.portsIgnored = map[string]bool{}
	}
	m.portsIgnored[portIgnoreKey(host, port)] = true
	m.saveSidebarState()
}

func portReachable(addr string) bool {
	ip := net.ParseIP(addr)
	return ip != nil && (ip.IsUnspecified() || ip.IsLoopback())
}

func (m *OS) notePortSeen(p session.PortSeenPayload) tea.Cmd {
	st := &m.portWatch
	key := portSeenKey{window: p.Window, port: p.Port}
	if !p.Open {
		m.dropPortAsks(key)
		if fk, ok := st.fwd[key]; ok {
			delete(st.fwd, key)
			m.linkForwards().dropPane(fk, p.Window)
		}
		return nil
	}
	mode := m.portDetectMode()
	if mode == config.PortDetectOff || m.IsRemoteClient() || !portReachable(p.Addr) {
		return nil
	}
	w := m.windowByID(p.Window)
	if w == nil {
		return nil
	}
	place := m.paneFilesPlace(w)
	if place.why != "" {
		return nil
	}
	host := place.host
	if isLocalHost(host) {
		host = ""
	}
	if m.portIgnored(host, p.Port) {
		return nil
	}
	if st.offered == nil {
		st.offered = map[portSeenKey]bool{}
	}
	seen := st.offered[key]
	st.offered[key] = true
	ask := portAsk{key: key, host: host}
	if host != "" && mode == config.PortDetectForward {
		if on, _ := m.linkForwardRules(); on {
			ask.auto = true
			return m.startPortForward(ask, false, seen)
		}
	}
	if seen {
		return nil
	}
	m.showPortAsk(ask, "Port "+strconv.Itoa(p.Port)+" is open in "+m.portPaneName(p.Window, "")+".")
	return nil
}

func (m *OS) showPortAsk(ask portAsk, text string) {
	st := &m.portWatch
	if st.asks == nil {
		st.asks = map[uint64]portAsk{}
	}
	st.next++
	st.asks[st.next] = ask
	delete(st.asks, st.next-portAskMax)
	m.ShowNotificationFrom(text, "info", m.Settings.NotificationWarningDuration, NotifTarget{
		SessionID: m.sidebarCurrentSessionID(),
		WindowID:  ask.key.window,
		PortAsk:   st.next,
	})
}

func (m *OS) dropPortAsks(key portSeenKey) {
	st := &m.portWatch
	m.Notifications = slices.DeleteFunc(m.Notifications, func(n Notification) bool {
		if n.Target == nil || n.Target.PortAsk == 0 {
			return false
		}
		a, ok := st.asks[n.Target.PortAsk]
		return ok && a.key == key
	})
}

func isPortAsk(t *NotifTarget) bool { return t != nil && t.PortAsk != 0 }

func (m *OS) portAskChoices(id uint64) []string {
	a, ok := m.portWatch.asks[id]
	switch {
	case !ok:
		return nil
	case a.auto:
		return []string{portChoiceOpen, portChoiceStop}
	case a.host == "":
		return []string{portChoiceOpen, portChoiceIgnore}
	}
	return []string{portChoiceForward, portChoiceOpen, portChoiceIgnore}
}

func (m *OS) answerPortAsk(id uint64, choice int) tea.Cmd {
	m.Notifications = slices.DeleteFunc(m.Notifications, func(n Notification) bool {
		return n.Target != nil && n.Target.PortAsk == id
	})
	choices := m.portAskChoices(id)
	a, ok := m.portWatch.asks[id]
	if !ok || choice < 0 || choice >= len(choices) {
		return nil
	}
	delete(m.portWatch.asks, id)
	switch choices[choice] {
	case portChoiceForward:
		return m.startPortForward(a, false, false)
	case portChoiceOpen:
		if a.host == "" {
			u := "http://localhost:" + strconv.Itoa(a.key.port) + "/"
			return m.openWebLink(u, "Opening localhost:"+strconv.Itoa(a.key.port)+".")
		}
		if a.auto && a.local > 0 {
			return m.openWebLink(portLocalURL(a.local, a.v6), "Opening localhost:"+strconv.Itoa(a.local)+".")
		}
		return m.startPortForward(a, true, false)
	case portChoiceIgnore:
		m.setPortIgnored(a.host, a.key.port)
		m.ShowNotification("tuios does not offer port "+strconv.Itoa(a.key.port)+" again.", "info", m.Settings.NotificationDuration)
	case portChoiceStop:
		fk := linkForwardKey{host: a.host, port: a.key.port}
		delete(m.portWatch.fwd, a.key)
		if m.linkForwards().close(fk) {
			m.ShowNotification("Stopped the forward of "+portWhere(a.host, a.key.port)+".", "success", m.Settings.NotificationDuration)
		}
	}
	return nil
}

func portLocalURL(local int, v6 bool) string {
	host := "127.0.0.1"
	if v6 {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(local)) + "/"
}

func (m *OS) startPortForward(a portAsk, open, quiet bool) tea.Cmd {
	set := m.linkForwards()
	key := linkForwardKey{host: a.host, port: a.key.port}
	return func() tea.Msg {
		local, v6, err := set.openWatched(key, a.key.window)
		return portForwardDoneMsg{ask: a, open: open, quiet: quiet, local: local, v6: v6, err: err}
	}
}

func (m *OS) portForwardDone(msg portForwardDoneMsg) tea.Cmd {
	a := msg.ask
	where := portWhere(a.host, a.key.port)
	if msg.err != nil {
		m.LogError("Port forward to %s failed: %v", where, msg.err)
		if !msg.quiet {
			m.ShowNotification("tuios did not forward "+where+": "+sanitizeLinkText(linkForwardReason(msg.err)),
				"warning", m.Settings.NotificationWarningDuration)
		}
		return nil
	}
	if m.windowByID(a.key.window) == nil {
		m.linkForwards().paneClosed(a.key.window)
		return nil
	}
	if m.portWatch.fwd == nil {
		m.portWatch.fwd = map[portSeenKey]linkForwardKey{}
	}
	m.portWatch.fwd[a.key] = linkForwardKey{host: a.host, port: a.key.port}
	url := portLocalURL(msg.local, msg.v6)
	text := "Forwarded " + where + " to localhost:" + strconv.Itoa(msg.local) + "."
	if msg.local != a.key.port {
		text += " Port " + strconv.Itoa(a.key.port) + " is in use here."
	}
	if msg.open {
		return m.openWebLink(url, text)
	}
	if msg.quiet {
		return nil
	}
	a.auto, a.local, a.v6 = true, msg.local, msg.v6
	m.showPortAsk(a, text)
	return nil
}

func (m *OS) portSeenPaneClosed(id string) {
	st := &m.portWatch
	for k := range st.offered {
		if k.window == id {
			delete(st.offered, k)
		}
	}
	for k := range st.fwd {
		if k.window == id {
			delete(st.fwd, k)
		}
	}
}
