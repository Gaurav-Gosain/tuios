package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestAgentCardWidths(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		for _, kind := range []string{"lead", "job", "ended"} {
			m := inboxOS(t, zeroSettle())
			m.Width, m.Height = size[0], size[1]
			since := time.Now().Add(-3 * time.Minute).UnixNano()
			switch kind {
			case "lead":
				it := item("1", session.AttentionApproval, "work", "w-9", "Bash command", since)
				it.Name = "api-tests"
				it.Parent = &session.PaneRef{Session: "work", Window: "w-lead"}
				m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
				m.OpenInbox("")
				m.Inbox.approvals.question = inboxQuestionView{
					itemID: it.ID, summary: it.Summary,
					peek: &session.PromptPeek{
						Found: true, Answerable: true, PromptID: "abc123",
						Actions: []string{"approve", "deny"},
						Lines:   []string{"Bash command", "  go test ./...", "Do you want to proceed?"},
						Lead:    "coordinator-lead-24chars",
					},
				}
			case "job":
				m.Windows = []*terminal.Window{
					{ID: "w-1", CustomName: "builder-service", AgentState: "idle", AgentHarness: "antigravity", AgentWaitsOn: "1 background task"},
					{ID: "w-2", CustomName: "worker-two", AgentState: "idle", AgentHarness: "claude-code"},
					{ID: "w-3", CustomName: "worker-three", AgentState: "idle", AgentHarness: "codex"},
				}
				m.OpenInbox("")
			case "ended":
				items := make([]session.AttentionItem, 5)
				for i := range 5 {
					it := item(string(rune('1'+i)), session.AttentionResume, "work", "w-"+string(rune('1'+i)), "claude --resume c"+string(rune('1'+i)), since)
					it.Name = "worker-service-" + string(rune('a'+i))
					it.Ended = "the system killed it because memory ran out"
					it.Batch = "batch-1"
					if i > 2 {
						it.Harness, it.Session = "codex", "other"
					}
					items[i] = it
				}
				m.applyInboxSnapshot(InboxSnapshotMsg{Items: items})
				m.OpenInbox("")
			}
			frame, _, _ := m.renderInbox()
			plain := ansi.Strip(frame)
			for line := range strings.SplitSeq(plain, "\n") {
				if ansi.StringWidth(line) > m.Width {
					t.Fatalf("line exceeds %d columns: %s", m.Width, line)
				}
			}
			switch kind {
			case "lead":
				if !strings.Contains(plain, "Let “co") || !strings.Contains(plain, "” answer this one ") || !strings.Contains(plain, " d dismiss ") || !strings.Contains(plain, "Open the pane to answer") {
					t.Errorf("cut handover at %d:\n%s", m.Width, plain)
				}
				if m.Width == 160 && !strings.Contains(plain, "Let “coordinator-lead-24chars” answer this one") {
					t.Errorf("short name at full width:\n%s", plain)
				}
			case "job":
				if !strings.Contains(strings.ToLower(plain), "antigravity  ") || !strings.Contains(plain, "waits on a job") {
					t.Errorf("cut header at %d:\n%s", m.Width, plain)
				}
				continue
			case "ended":
				if strings.Count(plain, "Memory ran out") != 5 || !strings.Contains(plain, "Resume all") {
					t.Errorf("missing reason at %d:\n%s", m.Width, plain)
				}
				if m.Width == 160 && !strings.Contains(plain, "2 sessions") {
					t.Errorf("the row names one session for two:\n%s", plain)
				}
				for i := range 5 {
					if !strings.Contains(plain, string(rune('1'+i))+"  worker-service-"+string(rune('a'+i))+" ") {
						t.Errorf("missing button %d at %d:\n%s", i+1, m.Width, plain)
					}
				}
			}
			var last string
			for line := range strings.SplitSeq(plain, "\n") {
				if at := strings.LastIndex(line, "▌"); at >= 0 {
					last = strings.TrimSpace(line[at:])
				}
			}
			if last != "▌" {
				t.Errorf("missing padding:\n%s", plain)
			}
		}
	}
}
