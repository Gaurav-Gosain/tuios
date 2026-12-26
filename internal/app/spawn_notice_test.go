package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAgentStartNotice(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.SetInboxVerbCaller(func(verb string, _ map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "fan" {
			t.Fatalf("got %s", verb)
		}
		return json.RawMessage(`{"total":1}`), nil
	}, func() string { return "nonce" })
	m.OpenInbox("")
	m.CockpitNewAgent()
	s := m.Inbox.ck.spawn
	s.read, s.repo, s.worktree = true, "notes", true
	s.agents = []spawnAgent{{id: "codex", cmd: "codex", installed: true}}
	s.machines = []spawnMachine{{name: "local", up: true}}
	s.task.SetText("Update the guide")
	s.branch.SetText("agent/update-guide")
	cmd := m.spawnStart()
	if cmd == nil {
		t.Fatal(s.notice)
	}
	got := cmd().(spawnStartedMsg).text
	if !strings.HasPrefix(got, "Task starts when ready.") || !strings.Contains(got, "agent/update-guide") {
		t.Fatalf("start notice %q", got)
	}
}
