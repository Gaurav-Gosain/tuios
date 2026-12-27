package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/charmbracelet/x/ansi"
)

func endedList(t *testing.T, width int) *OS {
	t.Helper()
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = width, 34
	m.UserConfig = config.DefaultConfig()
	m.DaemonClient = session.NewTUIClient()
	run := session.AgentRunID("lead", "codex", "a")
	m.DaemonClient.UpdateSessionCache([]session.SessionInfo{{Name: "other", Windows: []session.WindowSummary{{ID: "lead", Title: "Rowan", AgentRun: run}}}})
	now := time.Now()
	items := []session.AttentionItem{item("question", session.AttentionQuestion, "here", "q", "Which version?", now.UnixNano())}
	for i := range 7 {
		id := strconv.Itoa(i + 1)
		it := item(id, session.AttentionResume, "here", "w"+id, "claude --resume user-"+id, now.Add(-2*time.Minute).UnixNano())
		it.Name, it.Harness, it.AgentSessionID, it.LeadRun = "Helper "+id, "claude-code", "user-"+id, run
		it.Ended, it.Batch, it.Seq = "it ended with exit status 1", "shared", uint64(i+1)
		it.EndedAt = time.Date(now.Year(), now.Month(), now.Day(), 15, 48-i, 0, 0, time.Local).UnixNano()
		it.LastActivity = "Checked item " + id
		if i == 0 {
			it.LeftOut = []string{"--append-system-prompt"}
		}
		if i == 5 {
			it.LastActivity = ""
		}
		if i == 6 {
			it.Host, it.AgentResume, it.AgentSessionID = "peer", true, ""
		}
		items = append(items, it)
	}
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: items})
	m.OpenInbox("")
	m.cockpitSync()
	return m
}

func TestEndedListAndCard(t *testing.T) {
	for _, width := range []int{74, 146} {
		m := endedList(t, width)
		frame, _, _ := m.renderInbox()
		plain := ansi.Strip(frame)
		if m.Inbox.ck.groupN[ckEnded] != 7 || m.Inbox.ck.groupN[ckNeeds] != 1 {
			t.Fatalf("groups %v", m.Inbox.ck.groupN)
		}
		for _, want := range []string{"Ended  7  ·  Rowan", "Checked item 1", "15:48", "No recorded activity", "- clear ended", "Which version?"} {
			if !strings.Contains(plain, want) {
				t.Errorf("width %d missing %s\n%s", width, want, plain)
			}
		}
		if strings.Contains(plain, "--resume") {
			t.Error("command in list")
		}
		if !m.cockpitSelectKey("i:1") {
			t.Fatal("cannot select ended child")
		}
		m.CockpitOpenFocus(true)
		m.cockpitTouch()
		frame, _, _ = m.renderInbox()
		plain = ansi.Strip(frame)
		for _, want := range []string{"Ended 15:48", "Last activity", "The agent ended with exit status 1.", "tuios cannot restore one option of its first start:", "--append-system-prompt."} {
			if !strings.Contains(plain, want) {
				t.Errorf("width %d missing %s\n%s", width, want, plain)
			}
		}
		header, body, _ := strings.Cut(strings.TrimSpace(plain), "\n")
		if !strings.Contains(header, "1 needs you") || strings.Contains(plain, "--resume") || strings.Contains(body, "needs you") || !strings.Contains(body, "Helper 1 · 2m") {
			t.Errorf("bad detail\n%s", plain)
		}
	}
}

func TestEndedClearOnlyHidesCurrentRows(t *testing.T) {
	m := endedList(t, 146)
	before := slices.Clone(m.Inbox.Items)
	m.rememberInboxUndo("other", "Earlier")
	m.ProcessingRemoteKeys = true
	m.InboxWorkAction(config.ActionInboxClearEnded)
	if len(m.Inbox.life.hiddenEnded) > 0 {
		t.Fatal("remote clear")
	}
	m.ProcessingRemoteKeys = false
	m.Inbox.ck.folded[ckEnded], m.Inbox.ck.foldSet[ckEnded] = true, true
	m.cockpitTouchRows()
	m.cockpitSync()
	if cmd, ok := m.InboxWorkAction(config.ActionInboxClearEnded); !ok || cmd != nil {
		t.Fatal("clear must be local")
	}
	if len(m.Inbox.life.hiddenEnded) != 7 || m.Inbox.ck.groupN[ckNeeds] != 1 || m.Inbox.ck.groupN[ckEnded] != 0 {
		t.Fatal(m.Inbox.ck.groupN)
	}
	if len(m.Inbox.Items) != len(before) || len(m.shownResumes()) != 0 || len(m.Inbox.life.undo) != 2 {
		t.Fatal("clear changed offers or lost undo")
	}
	if cmd, ok := m.InboxWorkAction(config.ActionInboxUndo); !ok || cmd != nil {
		t.Fatal("undo must be local")
	}
	if m.Inbox.ck.groupN[ckEnded] != 7 || len(m.Inbox.life.undo) != 1 || m.Inbox.life.undo[0].id != "other" {
		t.Fatal("undo stack")
	}
	m.Inbox.agents.query = "Helper 3"
	m.cockpitTouchRows()
	m.cockpitSync()
	if !m.clearEnded() || len(m.Inbox.life.hiddenEnded) != 1 {
		t.Fatal("filtered group")
	}
	m.Inbox.agents.query = ""
	m.cockpitTouchRows()
	m.cockpitSync()
	if m.Inbox.ck.groupN[ckEnded] != 6 {
		t.Fatal("clear escaped filter")
	}
	for i := range before {
		if before[i].ID == "3" {
			before[i].Seq++
		}
	}
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: before})
	m.cockpitSync()
	if m.Inbox.ck.groupN[ckEnded] != 7 || len(m.Inbox.life.hiddenEnded) != 0 {
		t.Fatal("hidden replacement")
	}
}

func TestEndedRequiresCurrentLead(t *testing.T) {
	m := endedList(t, 146)
	if !m.clearEnded() {
		t.Fatal("nothing cleared")
	}
	m.DaemonClient.UpdateSessionCache([]session.SessionInfo{{Name: "other", Windows: []session.WindowSummary{{ID: "lead", AgentRun: session.AgentRunID("lead", "codex", "replacement")}}}})
	m.cockpitSync()
	if m.Inbox.ck.groupN[ckNeeds] != 8 || m.Inbox.ck.groupN[ckEnded] != 0 {
		t.Fatalf("replaced lead %v", m.Inbox.ck.groupN)
	}
	m.DaemonClient.UpdateSessionCache(nil)
	m.cockpitSync()
	if len(m.shownResumes()) != 7 {
		t.Fatal("crash lost resumes")
	}
	for _, it := range m.shownResumes() {
		if verb, words := ckItemVerb(it); verb != "Resume" || words != agentRowText(it) || strings.Contains(words, "--resume") {
			t.Fatal(verb, words)
		}
	}
}

func TestEndedMixedBatch(t *testing.T) {
	m := endedList(t, 146)
	items := slices.Clone(m.Inbox.Items)
	for i := range items {
		it := &items[i]
		switch it.ID {
		case "1":
			it.LeadRun = ""
		case "2":
			it.WaitsFor = "memory"
		case "3":
			it.Ended = ""
		case "4":
			it.LeadMachine = "elsewhere"
		case "5":
			it.AgentSessionID, it.Ended, it.Summary = "", "", "restart program"
		case "7":
			it.Stale = true
		}
	}
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: items})
	m.cockpitSync()
	if m.Inbox.ck.groupN[ckEnded] != 1 || m.Inbox.ck.groupN[ckNeeds] != 7 {
		t.Fatal(m.Inbox.ck.groupN)
	}
	if !m.clearEnded() || m.Inbox.ck.groupN[ckNeeds] != 7 {
		t.Fatal("mixed batch")
	}
	if got := agentRowText(items[m.inboxIndex("5")]); got != "restart program" {
		t.Fatal(got)
	}
	if endedClock(0, time.Now()) != "" {
		t.Fatal("invented exit time")
	}
}

func TestEndedClearLargeGroupIsOneUndo(t *testing.T) {
	m := endedList(t, 146)
	items := slices.Clone(m.Inbox.Items)
	child := items[m.inboxIndex("2")]
	for i := range 14 {
		it := child
		it.ID = "extra" + strconv.Itoa(i)
		it.Window = it.ID
		it.Batch = strconv.Itoa(i % 3)
		items = append(items, it)
	}
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: items})
	m.Inbox.ck.oneLine = true
	m.cockpitSync()
	m.rememberInboxUndo("prior", "Previous")
	if !m.clearEnded() || len(m.Inbox.life.hiddenEnded) != 21 || len(m.Inbox.life.undo) != 2 {
		t.Fatal("clear must include folded rows in one step")
	}
	m.InboxUndo()
	if len(m.Inbox.life.hiddenEnded) != 0 || m.Inbox.ck.groupN[ckEnded] != 21 || len(m.Inbox.life.undo) != 1 {
		t.Fatal("incomplete undo")
	}
	m.Inbox.agents.marks = map[string]bool{"\x01question": true}
	if m.clearEnded() || !m.Inbox.agents.marks["\x01question"] {
		t.Fatal("clear changed a marked selection")
	}
}

func TestEndedColdBatchShowsBothResumes(t *testing.T) {
	m := endedList(t, 146)
	m.DaemonClient.UpdateSessionCache(nil)
	first, second := m.Inbox.Items[m.inboxIndex("1")], m.Inbox.Items[m.inboxIndex("2")]
	first.LeadRun, first.LeftOut = "", nil
	first.Ended, first.EndedAt, second.Ended, second.EndedAt = "", 0, "", 0
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{first, second}})
	m.cockpitSync()
	if m.Inbox.ck.groupN[ckNeeds] != 2 || m.Inbox.ck.groupN[ckEnded] != 0 || m.clearEnded() {
		t.Fatal("cold crash")
	}
	for _, r := range m.cockpitRows() {
		if r.hasItem && (len(r.batch) != 0 || r.group != ckNeeds) {
			t.Fatal("missing individual resume")
		}
	}
	frame, _, _ := m.renderInbox()
	plain := ansi.Strip(frame)
	for _, s := range []string{"Resume  Checked item 1", "Resume  Checked item 2"} {
		if !strings.Contains(plain, s) {
			t.Fatalf("missing %s\n%s", s, plain)
		}
	}
	if strings.Contains(plain, "--resume") || strings.Contains(plain, "clear ended") {
		t.Fatal(plain)
	}
}

func TestEndedLinkedWorkerAfterRefresh(t *testing.T) {
	m := endedList(t, 146)
	it := m.Inbox.Items[m.inboxIndex("7")]
	m.Windows = []*terminal.Window{{ID: "lead", CustomName: "chief", Workspace: 1, AgentHarness: "codex", AgentState: "working"}}
	refresh := func(id string) {
		agents := []FederationAgent{{ID: "lead", Title: "chief", State: "working", Harness: "codex"}, {ID: id, Title: it.Name, State: "idle", Harness: it.Harness}}
		host := FederationHost{Name: it.Host, Status: "up", Sessions: []FederationSession{{Name: it.Session, Agents: agents}}}
		m.applyFederationSnapshot(FederationHostsMsg{Snapshot: FederationSnapshot{Hosts: []FederationHost{host}}})
		m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
		m.cockpitSync()
	}
	check := func(group, live int) {
		t.Helper()
		seen, agents := 0, 0
		for _, r := range m.cockpitRows() {
			if r.hasItem && r.item.ID == it.ID {
				seen++
				if r.group != group || r.agent >= 0 {
					t.Fatal("exit joined a different pane")
				}
			}
			if r.agent >= 0 {
				agents++
			}
		}
		if seen != 1 || agents != live {
			t.Fatalf("exit count %d live %d groups %v", seen, agents, m.Inbox.ck.groupN)
		}
	}
	refresh(it.Window)
	check(ckEnded, 2)
	refresh("new-child")
	check(ckEnded, 3)
	m.Windows[0].ID = "new-lead"
	m.DaemonClient.UpdateSessionCache([]session.SessionInfo{{Name: "here", Windows: []session.WindowSummary{{ID: "new-lead", Title: "chief", AgentRun: session.AgentRunID("new-lead", "codex", "a")}}}})
	refresh("new-child")
	check(ckNeeds, 3)
}
