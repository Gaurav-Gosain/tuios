package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

// TestIntegrationNoticeStaysUnderNewerNotices: the integration notice waits
// for the overview, which reads the harness configs. A notice that a key
// raised while the overview loaded stays on top when the integration notice
// arrives. The agents view test that pressed enter on a closed agent lost
// "gamma is closed." under the integration notice that way.
func TestIntegrationNoticeStaysUnderNewerNotices(t *testing.T) {
	m := &OS{Settings: config.Global, Windows: []*terminal.Window{{AgentHarness: "claude-code"}}, WorkspaceFocus: map[int]int{}}
	asked := time.Now()
	m.agentsPage.loadFor = m.agentPanesUnnoticed()
	m.ShowNotification("gamma is closed. Its thread is gone.", "info", time.Minute)
	m.applyAgentsOverview(agentsOverviewMsg{at: asked, overview: integration.Overview{Harnesses: []integration.Status{
		{Harness: "claude-code", Name: "Claude Code", ConfigDirExists: true},
	}}})
	if len(m.Notifications) != 2 {
		t.Fatalf("want the key's notice and the integration notice, got %d", len(m.Notifications))
	}
	if top := m.Notifications[1].Message; !strings.HasPrefix(top, "gamma is closed.") {
		t.Fatalf("the integration notice covers the newer notice: the top one is %q", top)
	}
	if !strings.Contains(m.Notifications[0].Message, "integration is not installed") {
		t.Fatalf("the integration notice is not queued under it: %q", m.Notifications[0].Message)
	}
}
