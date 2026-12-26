package agenthook

import (
	"bytes"
	"encoding/json"
	"testing"
)

type shortContext struct{}

func (shortContext) Write(p []byte) (int, error) {
	return len(p) - 1, nil
}

func TestHookMailOnlyInCompleteContext(t *testing.T) {
	out := agentHookOutcome{MailNotice: "subject-marker body-marker"}
	if writeContext(out, shortContext{}) {
		t.Fatal("an incomplete write acknowledged the message")
	}
	var context bytes.Buffer
	if !writeContext(out, &context) || context.String() != out.MailNotice+"\n" {
		t.Fatal("missing context")
	}
	diagnostic, err := json.Marshal(out)
	if err != nil || bytes.Contains(diagnostic, []byte("marker")) {
		t.Fatal("the diagnostic must omit mail")
	}
}

type legacyNotice struct{ attempts int }

func (l *legacyNotice) Call(_ string, params any) (json.RawMessage, error) {
	l.attempts++
	if params.(map[string]any)["inline"] == true {
		return nil, &testVerbError{code: "invalid_params", message: "unknown parameter inline"}
	}
	return json.RawMessage(`{"notice":"one message","lease":8}`), nil
}

func TestHookMailFallsBackToCount(t *testing.T) {
	c := &legacyNotice{}
	var out agentHookOutcome
	out.Harness = "claude-code"
	fetchMailNotice(&out, c)
	if c.attempts != 2 || out.MailError != "" || out.MailNotice != "one message" || out.MailLease != 8 {
		t.Fatal("an older daemon must still announce unread mail")
	}
}
