package main

import (
	"encoding/json"
	"testing"
)

func TestListAgentsFields(t *testing.T) {
	if newListAgentsCommand().Flags().Lookup("fields") == nil {
		t.Fatal("missing --fields")
	}
	fields, err := parseAgentFields("name, agent_state_at", true)
	if err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(`{"agents":[{"name":"a","agent_state_at":1800000000000000001,"state":"idle"}],"total":1,"confirm":"abc","hosts":[{"untrusted":true,"agents":[{"name":"b","message":"omit"}]}]}`)
	got, err := fields.project(raw)
	if err != nil || string(got) != `{"agents":[{"agent_state_at":1800000000000000001,"name":"a"}],"confirm":"abc","hosts":[{"agents":[{"name":"b"}],"untrusted":true}],"total":1}` {
		t.Fatalf("%s %v", got, err)
	}
	for _, bad := range []string{"", "name,", "name,typo"} {
		if _, err := parseAgentFields(bad, true); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := parseAgentFields("state", false); err == nil {
		t.Error("accepted --fields without --json")
	}
}

func TestListAgentsRunningField(t *testing.T) {
	fields, err := parseAgentFields("running", true)
	if err != nil {
		t.Fatal(err)
	}
	got, err := fields.project(json.RawMessage(`{"agents":[{"name":"a","running":"runs tests"}]}`))
	if err != nil || string(got) != `{"agents":[{"running":"runs tests"}]}` {
		t.Fatalf("%s %v", got, err)
	}
}
