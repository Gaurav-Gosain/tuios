package app

import "testing"

func TestFilesNewChoiceSupersedesPendingConnection(t *testing.T) {
	m := hostsOS(t, false)
	m.filesMachineHintDone = true
	m.explorer.open = true
	s := m.filesCur()
	s.Dir = "/work"
	m.explorer.machineFor = s.id
	m.explorer.waitHost = filesWaitHost{side: s.id, host: "build"}
	m.ChooseHostForFilesSide(HostPickerItem{Up: true})
	if cmd := m.filesMachineUp(); cmd != nil || s.host != "" {
		t.Fatal("The previous machine replaced the local choice.")
	}
	m.explorer.waitHost = filesWaitHost{side: s.id + 1, host: "build"}
	m.ChooseHostForFilesSide(HostPickerItem{Up: true})
	if m.explorer.waitHost.host != "build" {
		t.Fatal("The choice cancelled the request for the other side.")
	}
}
