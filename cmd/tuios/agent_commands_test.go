package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestListAgentsExplainsUnknown(t *testing.T) {
	raw := []byte(`{"agents":[
	{"state":"unknown","last_state":"working","reason":"silent"},
	{"state":"unknown","reason":"no_output"},
	{"state":"unknown","reason":"sign_in_pending"},
	{"state":"unknown","reason":"no_state"}]}`)
	var out bytes.Buffer
	if err := printAgentList(&out, raw, false, ""); err != nil {
		t.Fatal(err)
	}
	for _, why := range []string{"no report for", "no recent output", "checking sign-in", "no state evidence"} {
		if !strings.Contains(out.String(), "unknown ("+why) {
			t.Errorf("missing %q in %s", why, out.String())
		}
	}
}
