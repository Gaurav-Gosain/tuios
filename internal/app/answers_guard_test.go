package app

import (
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestInboxPeekWarnsWhenReplyIsLost(t *testing.T) {

	c1, c2 := net.Pipe()
	go func() {
		buf := make([]byte, 4096)
		_, _ = c2.Read(buf)
		_ = c2.Close()
	}()
	vc := daemonclient.New(c1, nil)
	_, lostErr := vc.Call("respond", map[string]any{"action": "approve"})
	_ = vc.Close()
	if !daemonclient.VerbReplyLost(lostErr) {
		t.Fatalf("expected VerbReplyLost error, got %v", lostErr)
	}

	f := &fakeDaemon{
		peeks: []session.PromptPeek{claudePeek("p1")},
		respond: func(map[string]any) (json.RawMessage, error) {
			return nil, lostErr
		},
	}
	m := peekOS(t, f)
	run(t, m, m.InboxPeek())
	run(t, m, m.InboxAnswer(harness.ActionApprove, ""))

	if m.Inbox.Peek == nil {
		t.Fatal("expected peek to stay open on error")
	}
	if !strings.Contains(m.Inbox.Peek.Err, "may have reached") || len(m.Inbox.Peek.Peek.Actions) > 0 || m.Inbox.Peek.Peek.Answerable {
		t.Errorf("applyInboxResponded told the user %q on a VerbReplyLost error (%v), claiming the answer did not go through when the daemon may already have pressed the key", m.Inbox.Peek.Err, errors.Unwrap(lostErr))
	}
}

func TestOptionHintsUseSingleDigits(t *testing.T) {
	pk := claudePeek("p1")
	pk.Options = []harness.Option{{N: 1, Label: "Yes"}, {N: 10, Label: "No"}}
	m := peekOS(t, &fakeDaemon{})
	hints := m.inboxPeekHints(&pk)
	if len(hints) == 0 || hints[0].Key != "1" {
		t.Errorf("inboxPeekHints advertised unpressable multi-digit shortcut %v for options %+v", hints, pk.Options)
	}
}
