package app

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/fwdlist"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
)

const overlayKindPorts = "ports"

type portKind int

const (
	portAdd portKind = iota
	portClient
	portCommand
)

type portRow struct {
	kind    portKind
	host    string
	port    int
	local   int
	v6      bool
	pinned  bool
	panes   []string
	pane    string
	session string
	sock    string
	problem string
}

type portsState struct {
	open    bool
	list    listnav.State
	cmds    []fwdlist.Record
	loading bool
	gen     uint64
}

type portsListedMsg struct {
	gen  uint64
	recs []fwdlist.Record
}

type portAddedMsg struct {
	key         linkForwardKey
	want, local int
	err         error
}

type portStoppedMsg struct {
	where string
	err   error
}

// PortsOpen reports whether the Ports list is open.
func (m *OS) PortsOpen() bool { return m.ports.open }

// OpenPorts shows the Ports list.
func (m *OS) OpenPorts() tea.Cmd {
	m.ports.open = true
	m.ports.list.Reset()
	m.raiseOverlay(overlayKindPorts)
	return m.listPortCommands()
}

// ClosePorts puts the Ports list away.
func (m *OS) ClosePorts() {
	m.ports.open = false
	m.ports.list.Reset()
}

func (m *OS) listPortCommands() tea.Cmd {
	m.ports.gen++
	m.ports.loading = true
	gen := m.ports.gen
	dir := fwdlist.Dir()
	return func() tea.Msg { return portsListedMsg{gen: gen, recs: fwdlist.List(dir)} }
}

func (m *OS) portsListed(msg portsListedMsg) {
	if msg.gen != m.ports.gen {
		return
	}
	m.ports.loading = false
	m.ports.cmds = msg.recs
	if m.ports.open {
		portsPicker().refilter(m)
	}
}

func (m *OS) portSpec(q string) (portRow, bool) {
	fields := strings.Fields(q)
	if len(fields) == 0 || len(fields) > 2 {
		return portRow{}, false
	}
	host, p, hasHost := strings.Cut(fields[0], ":")
	if !hasHost {
		host, p = "", fields[0]
	}
	port, err := strconv.Atoi(p)
	if err != nil || port < 1 || port > 65535 {
		return portRow{}, false
	}
	row := portRow{kind: portAdd, host: host, port: port, local: -1}
	if len(fields) == 2 {
		local, err := strconv.Atoi(fields[1])
		if err != nil || local < 0 || local > 65535 {
			return portRow{}, false
		}
		row.local = local
	}
	switch {
	case hasHost && host == "":
		row.problem = "Write the machine before the colon."
	case !hasHost:
		row.host = m.focusedFarHost()
		if row.host == "" {
			row.problem = "The focused pane is on this machine. Write HOST:PORT."
		}
	case isLocalHost(host):
		row.problem = host + " is this machine. Write another machine."
	}
	return row, true
}

func (m *OS) focusedFarHost() string {
	if m.FocusedWindow < 0 || m.FocusedWindow >= len(m.Windows) {
		return ""
	}
	w := m.Windows[m.FocusedWindow]
	if w == nil {
		return ""
	}
	host := m.paneFilesPlace(w).host
	if isLocalHost(host) {
		return ""
	}
	return host
}

func (m *OS) portsAll() []portRow {
	var rows []portRow
	if m.linkFwd != nil {
		for _, r := range m.linkFwd.rows() {
			rows = append(rows, portRow{
				kind: portClient, host: r.key.host, port: r.key.port, local: r.local,
				v6: r.v6, pinned: r.pinned, panes: r.panes,
			})
		}
	}
	for _, r := range m.ports.cmds {
		rows = append(rows, portRow{
			kind: portCommand, host: r.Host, port: r.Port, local: r.Local, v6: r.V6,
			pane: r.Pane, session: r.Session, sock: r.Sock,
		})
	}
	return rows
}

func (m *OS) portsRows() []portRow {
	q := m.ports.list.Query.String()
	all := m.portsAll()
	add, isAdd := m.portSpec(q)
	if q == "" {
		return all
	}
	needle := strings.ToLower(q)
	if isAdd {
		needle = strings.ToLower(add.host + ":" + strconv.Itoa(add.port))
		if add.host == "" {
			needle = ":" + strconv.Itoa(add.port)
		}
	}
	var out []portRow
	if isAdd {
		out = append(out, add)
	}
	for _, r := range all {
		if strings.Contains(strings.ToLower(m.portLabel(r)+" "+m.portOwner(r)), needle) {
			out = append(out, r)
		}
	}
	return out
}

func portWhere(host string, port int) string {
	return "port " + strconv.Itoa(port) + " on " + sanitizeLinkText(host)
}

func (m *OS) portLabel(r portRow) string {
	return sanitizeLinkText(r.host) + ":" + strconv.Itoa(r.port)
}

func (m *OS) portAddLabel(r portRow) string {
	if r.host == "" {
		return "Forward port " + strconv.Itoa(r.port)
	}
	s := "Forward " + m.portLabel(r)
	if r.local > 0 {
		return s + " to localhost:" + strconv.Itoa(r.local)
	}
	return s + " here"
}

func (m *OS) portOwner(r portRow) string {
	switch r.kind {
	case portAdd:
		return ""
	case portCommand:
		if r.pane == "" {
			return "tuios forward"
		}
		return "tuios forward in " + m.portPaneName(r.pane, r.session)
	}
	names := make([]string, 0, len(r.panes))
	for _, id := range r.panes {
		names = append(names, m.portPaneName(id, ""))
	}
	switch {
	case len(names) == 0 && r.pinned:
		return "added in this list"
	case len(names) == 0:
		return "no pane"
	case len(names) > 2:
		return names[0] + " and " + strconv.Itoa(len(names)-1) + " more panes"
	}
	return strings.Join(names, ", ")
}

func (m *OS) portPaneName(id, session string) string {
	for _, w := range m.Windows {
		if w == nil || w.ID != id && !strings.HasPrefix(w.ID, id) {
			continue
		}
		if name := m.getWindowDisplayName(w); name != "" {
			return sanitizeLinkText(name)
		}
		break
	}
	short := id
	if len(short) > 8 {
		short = short[:8]
	}
	if session != "" && session != m.SessionName {
		return sanitizeLinkText(session) + ":" + sanitizeLinkText(short)
	}
	return "pane " + sanitizeLinkText(short)
}

func portURL(r portRow) string {
	host := "127.0.0.1"
	if r.v6 {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(r.local)) + "/"
}

func (m *OS) selectedPort() (portRow, bool) {
	rows := m.portsRows()
	i := m.ports.list.Cursor
	if i < 0 || i >= len(rows) {
		return portRow{}, false
	}
	return rows[i], true
}

func (m *OS) portsAccept() tea.Cmd {
	r, ok := m.selectedPort()
	if !ok {
		return nil
	}
	if r.kind == portAdd {
		return m.addPort(r)
	}
	return m.openWebLink(portURL(r), "Opening localhost:"+strconv.Itoa(r.local)+" ("+m.portLabel(r)+").")
}

func (m *OS) addPort(r portRow) tea.Cmd {
	if r.problem != "" {
		m.ShowNotification(r.problem, "warning", m.Settings.NotificationWarningDuration)
		return nil
	}
	set := m.linkForwards()
	key := linkForwardKey{host: r.host, port: r.port}
	want := r.local
	m.ShowNotification("Forwarding "+portWhere(r.host, r.port)+".", "info", m.Settings.NotificationDuration)
	return func() tea.Msg {
		local, _, err := set.openAt(key, want, "", true)
		return portAddedMsg{key: key, want: want, local: local, err: err}
	}
}

func (m *OS) portAdded(msg portAddedMsg) {
	where := portWhere(msg.key.host, msg.key.port)
	if msg.err != nil {
		m.LogError("Port forward to %s failed: %v", where, msg.err)
		m.ShowNotification("tuios did not forward "+where+": "+sanitizeLinkText(linkForwardReason(msg.err)),
			"warning", m.Settings.NotificationWarningDuration)
		return
	}
	text := "Forwarded " + where + " to localhost:" + strconv.Itoa(msg.local) + "."
	if msg.want > 0 && msg.want != msg.local {
		text = "A forward of " + where + " runs already, on localhost:" + strconv.Itoa(msg.local) + ". tuios keeps it."
	}
	m.ShowNotification(text, "success", m.Settings.NotificationDuration)
	if !m.ports.open {
		return
	}
	m.ports.list.Query.Set("")
	m.ports.list.Refiltered(0)
	for i, r := range m.portsRows() {
		if r.kind == portClient && r.host == msg.key.host && r.port == msg.key.port {
			m.ports.list.Cursor = i
			break
		}
	}
}

func (m *OS) portsStop() tea.Cmd {
	r, ok := m.selectedPort()
	if !ok || r.kind == portAdd {
		return nil
	}
	where := portWhere(r.host, r.port)
	switch r.kind {
	case portClient:
		if m.linkForwards().close(linkForwardKey{host: r.host, port: r.port}) {
			m.ShowNotification("Stopped the forward of "+where+".", "success", m.Settings.NotificationDuration)
		} else {
			m.ShowNotification("The forward of "+where+" stopped already.", "info", m.Settings.NotificationDuration)
		}
		portsPicker().refilter(m)
		return nil
	}
	sock := r.sock
	return func() tea.Msg { return portStoppedMsg{where: where, err: fwdlist.Stop(sock)} }
}

func (m *OS) portStopped(msg portStoppedMsg) tea.Cmd {
	if msg.err != nil {
		m.ShowNotification("tuios did not stop the forward of "+msg.where+": "+sanitizeLinkText(linkForwardReason(msg.err)),
			"warning", m.Settings.NotificationWarningDuration)
	} else {
		m.ShowNotification("Stopped the forward of "+msg.where+".", "success", m.Settings.NotificationDuration)
	}
	if !m.ports.open {
		return nil
	}
	return m.listPortCommands()
}

func portsFirst(rows []portRow) int {
	for i, r := range rows {
		if r.kind != portAdd || r.problem == "" {
			return i
		}
	}
	return 0
}

var portsPickerDef listPicker

func init() {
	portsPickerDef = listPicker{
		kind:  overlayKindPorts,
		state: func(m *OS) *listnav.State { return &m.ports.list },
		count: func(m *OS) int { return len(m.portsRows()) },
		first: func(m *OS) int { return portsFirst(m.portsRows()) },
		keys: func(m *OS, key string) (tea.Cmd, bool) {
			switch key {
			case "ctrl+c":
				m.ClosePorts()
				return nil, true
			case "ctrl+d":
				return m.portsStop(), true
			}
			return nil, false
		},
		accept: func(m *OS) tea.Cmd { return m.portsAccept() },
		close: func(m *OS) tea.Cmd {
			m.ClosePorts()
			return nil
		},
		clearKey: true,
	}
}

func portsPicker() *listPicker { return &portsPickerDef }

func (m *OS) portsHint() string {
	if add, ok := m.portSpec(m.ports.list.Query.String()); ok {
		return add.problem
	}
	return fmt.Sprintf("Type HOST:PORT to add a forward. Add a local port after a space, as in %s.", "build:5173 3000")
}
