package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRunningCommandInListAndLog(t *testing.T) {
	const command = "runs make test for 12 minutes"
	for _, print := range []func(*bytes.Buffer) error{
		func(b *bytes.Buffer) error {
			return printAgentList(b, json.RawMessage(`{"agents":[{"state":"working","running":"`+command+`","message":"tests"}]}`), false, "")
		},
		func(b *bytes.Buffer) error { return printAgentLog(b, json.RawMessage(`{"running":"`+command+`"}`)) },
		func(b *bytes.Buffer) error {
			return printAgentRecap(b, json.RawMessage(`{"running":"`+command+`","recap":{"state":"working"}}`), time.Now())
		},
	} {
		var b bytes.Buffer
		if err := print(&b); err != nil || !strings.Contains(b.String(), command) || !strings.Contains(b.String(), "working") {
			t.Errorf("missing live command: %q (%v)", b.String(), err)
		}
	}
}
