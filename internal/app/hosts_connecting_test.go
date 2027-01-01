package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

func hostNews(hosts ...FederationHost) FederationHostsMsg {
	local := FederationHost{Name: federation.LocalHostName, Status: string(federation.StatusUp)}
	return FederationHostsMsg{Configured: len(hosts), Snapshot: FederationSnapshot{Hosts: append([]FederationHost{local}, hosts...)}}
}

// TestTheFirstHostListDoesNotWaitForASilentHost covers the time one refresh of
// the rail may take: short until every machine has a state, so a machine that
// is off does not hold back the others.
func TestTheFirstHostListDoesNotWaitForASilentHost(t *testing.T) {
	m := sidebarTestOS(t, 120, 40, "left")
	if got := m.federationWait(); got != hostsFirstWait {
		t.Errorf("the first list waits %s", got)
	}
	m.applyFederationSnapshot(hostNews(
		FederationHost{Name: "build", Status: string(federation.StatusUp)},
		FederationHost{Name: "gone", Status: string(federation.StatusConnecting)},
	))
	if got := m.federationWait(); got != hostsFirstWait {
		t.Errorf("a list waits %s while a machine is connecting", got)
	}
	m.applyFederationSnapshot(hostNews(
		FederationHost{Name: "build", Status: string(federation.StatusUp)},
		FederationHost{Name: "gone", Status: string(federation.StatusUnreachable)},
	))
	if got := m.federationWait(); got != hostsWait {
		t.Errorf("a list waits %s when every machine has a state", got)
	}
}

// TestALateHostKeepsItsSessions covers a machine that did not answer in time
// and has no saved rows: the rail keeps the sessions that it showed.
func TestALateHostKeepsItsSessions(t *testing.T) {
	m := sidebarTestOS(t, 120, 40, "left")
	rows := []FederationSession{{Name: "work", WindowCount: 1}}
	m.applyFederationSnapshot(hostNews(FederationHost{Name: "build", Status: string(federation.StatusUp), Sessions: rows, Listed: true}))
	m.applyFederationSnapshot(hostNews(FederationHost{Name: "build", Status: string(federation.StatusConnecting), late: true}))
	if got := m.FederationHosts[1].Sessions; len(got) != 1 {
		t.Errorf("a late machine lost its sessions: %v", got)
	}
	m.applyFederationSnapshot(hostNews(FederationHost{Name: "build", Status: string(federation.StatusUp), Listed: true}))
	if got := m.FederationHosts[1].Sessions; len(got) != 0 {
		t.Errorf("a machine with no sessions shows %v", got)
	}
}

// TestTheMachinePickerWaitsForConnectingMachines covers a picker opened just
// after a start. It must not make a session here while the other machines are
// still connecting, and it must keep the selected row when one more comes up.
func TestTheMachinePickerWaitsForConnectingMachines(t *testing.T) {
	m := waitingSessionPicker(t)
	connecting, up := string(federation.StatusConnecting), string(federation.StatusUp)
	m.applyFederationSnapshot(hostNews(FederationHost{Name: "build", Status: connecting}, FederationHost{Name: "lab", Status: connecting}))
	if !m.ShowHostPicker || !hostPickerWaiting(m.HostPickerItems) {
		t.Fatalf("the picker decided before a machine was up: %+v", m.HostPickerItems)
	}
	select {
	case <-m.sessionCreateChan():
		t.Fatal("a session was made here while the machines are connecting")
	default:
	}
	m.CloseHostPicker()
	m.OpenNewSessionPicker()
	if !m.ShowHostPicker {
		t.Fatal("no machine was offered while the machines are connecting")
	}
	m.applyFederationSnapshot(hostNews(FederationHost{Name: "build", Status: up}, FederationHost{Name: "lab", Status: connecting}))
	at := -1
	for i, it := range m.hostPickerRows() {
		if it.Name == "build" && it.Up {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("the picker does not offer the machine that is up: %+v", m.HostPickerItems)
	}
	m.hostList.Cursor = at
	m.applyFederationSnapshot(hostNews(FederationHost{Name: "build", Status: up}, FederationHost{Name: "lab", Status: up}))
	rows := m.hostPickerRows()
	if got := rows[m.hostList.Cursor].Name; got != "build" {
		t.Errorf("the selection moved from build to %q", got)
	}
	if hostPickerWaiting(m.HostPickerItems) {
		t.Errorf("the picker still waits when every machine is up: %+v", m.HostPickerItems)
	}
}
