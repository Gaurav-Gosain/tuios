package app

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

type filesWaitHost struct {
	side uint64
	host string
}

// FilesPickMachine opens the machine picker for the side with the keys.
func (m *OS) FilesPickMachine() {
	s := m.filesCur()
	if s == nil {
		return
	}
	m.explorer.machineFor = s.id
	m.HostPickerPurpose = HostPickerFilesSide
	m.HostPickerItems = m.filesMachineItems()
	m.hostList.Reset()
	m.hostList.Cursor = FirstPickableHostRow(m.HostPickerItems)
	m.ShowHostPicker = true
	m.raiseOverlay("hostpicker")
}

func (m *OS) filesMachineItems() []HostPickerItem {
	items := []HostPickerItem{{Label: thisMachineLabel(), Up: true}}
	known := map[string]bool{}
	for _, h := range m.FederationHosts {
		if h.Name == federation.LocalHostName {
			continue
		}
		known[h.Name] = true
		up := h.Status == string(federation.StatusUp)
		detail := hostStatusLabel(h.Status)
		switch {
		case up && h.RTTMillis > 0:
			detail = "linked · " + strconv.FormatInt(h.RTTMillis, 10) + " ms"
		case up:
			detail = "linked"
		case h.Reason != "":
			detail += ": " + h.Reason
		}
		items = append(items, HostPickerItem{Name: h.Name, Label: h.Name, Detail: detail, Up: up})
	}
	for _, name := range m.configuredHostNames() {
		if !known[name] {
			known[name] = true
			items = append(items, HostPickerItem{Name: name, Label: name, Detail: "connecting"})
		}
	}
	var add []HostPickerItem
	for _, alias := range m.hostAddrCandidates() {
		if !known[alias] {
			add = append(add, HostPickerItem{Name: alias, Label: alias, Detail: "add", Add: true, Up: true})
		}
	}
	if len(add) > 0 {
		items = append(items, HostPickerItem{Label: "Add with ssh", Section: true})
		items = append(items, add...)
	}
	return items
}

// ChooseHostForFilesSide shows the picked machine on the side the picker
// was opened for. A host to add runs the add sheet, and a host that is not
// up is dialled again; either way the side opens there once the link is up.
func (m *OS) ChooseHostForFilesSide(item HostPickerItem) tea.Cmd {
	if item.Section || item.Pending {
		return nil
	}
	m.CloseHostPicker()
	m.filesMachineHintDismiss()
	e := &m.explorer
	s := m.filesSideByID(e.machineFor)
	if !e.open || s == nil {
		return nil
	}
	if e.waitHost.side == s.id {
		e.waitHost = filesWaitHost{}
	}
	switch {
	case item.Add:
		e.waitHost = filesWaitHost{side: s.id, host: item.Name}
		return m.OpenMachineSheet(item.Name)
	case item.Name != "" && !m.hostIsUp(item.Name):
		e.waitHost = filesWaitHost{side: s.id, host: item.Name}
		m.ShowNotification(printableTitle(item.Name)+" is not linked ("+item.Detail+"). tuios tries again now, and the side opens there once the link is up.", "info", m.Settings.NotificationDuration*2)
		return retryHostCmd(item.Name)
	}
	return m.filesShowMachine(s, item.Name)
}

func (m *OS) filesShowMachine(s *filesSide, host string) tea.Cmd {
	dir := "~"
	if s.Dir != "" {
		dir = s.short(s.Dir)
	}
	if host == s.host && dir == s.short(s.Dir) {
		return nil
	}
	s.host, s.home = host, ""
	s.fileListing = fileListing{}
	s.landed, s.settle = nil, 0
	s.infos, s.rows = nil, nil
	s.order, s.folded = nil, nil
	s.cursor, s.scroll = 0, 0
	s.marks = nil
	if m.explorer.prompt != filesPromptFilter || s != m.filesCur() {
		s.filter = ""
	}
	if m.quickLook.files && s == m.filesCur() {
		m.dropQuickLook()
	}
	s.homeIfMissing = dir != "~"
	m.explorer.gen++
	return m.filesReadSide(s, dir, "")
}

func (m *OS) filesMachineUp() tea.Cmd {
	e := &m.explorer
	w := e.waitHost
	if !e.open || w.host == "" || !m.hostIsUp(w.host) {
		return nil
	}
	e.waitHost = filesWaitHost{}
	s := m.filesSideByID(w.side)
	if s == nil {
		return nil
	}
	return m.filesShowMachine(s, w.host)
}

func (m *OS) filesMachinesToPick() bool {
	e := &m.explorer
	if m.filesTabCur().two || len(m.configuredHostNames()) > 0 {
		return true
	}
	for _, h := range m.FederationHosts {
		if h.Name != federation.LocalHostName {
			return true
		}
	}
	if !e.sshChecked {
		e.sshChecked, e.sshAny = true, len(m.hostAddrCandidates()) > 0
	}
	return e.sshAny
}

func (m *OS) filesMachineHint(s *filesSide) string {
	t := m.filesTabCur()
	if m.filesMachineHintDone || !t.two || s != t.sides[1] {
		return ""
	}
	if k := m.filesKey(config.ActionFilesMachine); k != "" {
		return "Press " + k + " or click the machine name to pick a machine."
	}
	return "Click the machine name to pick a machine."
}

func (m *OS) filesMachineHintDismiss() {
	if m.filesMachineHintDone {
		return
	}
	m.filesMachineHintDone = true
	m.explorer.gen++
	m.saveSidebarState()
}
