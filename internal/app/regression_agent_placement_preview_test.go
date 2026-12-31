package app

import (
	"encoding/json"
	"testing"
	"time"
)

func TestAnyMachineFollowsTheAgentClickedLast(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "place-agent" || p["reserve"] != false {
			t.Fatalf("Expected a preview. Got %s.", verb)
		}
		return json.Marshal(map[string]any{"name": p["agent"]})
	}, func() string { return "test" })
	s := &spawnSheet{
		gen: 1, read: true, worktree: true,
		machines: []spawnMachine{{up: true, any: true}},
		agents:   []spawnAgent{{id: "claude-code", cmd: "claude"}, {id: "codex", cmd: "codex"}},
		hits:     []ckHit{{x0: 1, y0: 1, x1: 8, y1: 2, action: "agent:1"}},
	}
	m.Inbox.ck.spawn = s
	first := m.spawnPlaceCmd(s, false)
	next := m.spawnClick(2, 1)
	if next == nil || s.agentID() != "codex" {
		t.Fatal("The click did not request the new machine choice.")
	}
	m.applySpawnPlaced(next().(spawnPlacedMsg))
	m.applySpawnPlaced(first().(spawnPlacedMsg))
	if pick, _, _ := spawnAnyWords(s); pick != "codex" || s.placing {
		t.Fatalf("The preview kept the wrong machine. Got %q.", pick)
	}
}
