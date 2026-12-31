package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/charmbracelet/x/ansi"
)

func TestLinkedAgentRail(t *testing.T) {
	m, tree := sectionsTestOS(t, 120, 32)
	m.UserConfig = config.DefaultConfig()
	h := FederationHost{Name: "lab", Status: string(federation.StatusUp), Listed: true, Sessions: []FederationSession{{Name: "main", WindowCount: 1, Agents: []FederationAgent{{ID: "far", Title: "worker", State: "needs_input"}}}}}
	m.applyFederationSnapshot(FederationHostsMsg{Configured: 1, Snapshot: FederationSnapshot{Hosts: []FederationHost{h}}})
	draw := func() string {
		lines, _ := m.sidebarPanelLinesForTree(tree)
		return ansi.Strip(strings.Join(lines, "\n"))
	}
	before := draw()
	t.Logf("Before\n%s", before)
	if strings.Contains(before, "lab:worker") {
		t.Fatal("remote row by default")
	}
	m.UserConfig.Appearance.Sidebar.LinkedAgents = true
	after := draw()
	t.Logf("After\n%s", after)
	if !strings.Contains(after, "lab:worker") {
		t.Fatal("missing machine name")
	}
	var hit sidebarRowHit
	for _, r := range m.SidebarHits {
		if r.Kind == sidebarRowHostAgent && r.WindowID == "far" {
			hit = r
		}
	}
	if hit.WindowID == "" {
		t.Fatal("no remote hit")
	}
	m.FederationHosts[0].Status = string(federation.StatusUnreachable)
	m.sidebarClick(hit.X0+2, hit.Y0, false)
	if p := m.hostOpen; p == nil || p.host != "lab" || p.name != "main" || p.paneID != "far" {
		t.Fatalf("wrong destination: %+v", p)
	}
	m.cancelHostOpen()
	if strings.Contains(draw(), "lab:worker") {
		t.Fatal("stale worker")
	}
	m.FederationHosts[0].Status = string(federation.StatusUp)
	m.SidebarAgentFilter = sidebarAgentsSession
	if strings.Contains(draw(), "lab:worker") {
		t.Fatal("same session name on a different host")
	}
}

func TestPrivacyLinkedAgentRail(t *testing.T) {
	m, tree := sectionsTestOS(t, 120, 32)
	m.UserConfig = config.DefaultConfig()
	m.UserConfig.Appearance.Sidebar.LinkedAgents = true
	h := FederationHost{Name: "lab", Status: string(federation.StatusUp), Listed: true, Sessions: []FederationSession{{Name: "main", WindowCount: 1, Agents: []FederationAgent{{ID: "far", Title: "Heron", Message: "Apricot", State: "needs_input"}}}}}
	m.applyFederationSnapshot(FederationHostsMsg{Configured: 1, Snapshot: FederationSnapshot{Hosts: []FederationHost{h}}})
	m.privacy = privacyState{on: true, panes: map[string]privacyRule{"lab\x00far": {Marked: true}}}
	lines, _ := m.sidebarPanelLinesForTree(tree)
	if s := ansi.Strip(strings.Join(lines, "\n")); strings.Contains(s, "Heron") || strings.Contains(s, "Apricot") || !strings.Contains(s, "lab:Private") {
		t.Fatal(s)
	}
}
