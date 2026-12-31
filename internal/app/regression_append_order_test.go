package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestLateAppendCannotReplaceANewerCopy(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.SetInboxVerbCaller(func(verb string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
		return json.RawMessage(`{"name":"one","data":"first"}`), nil
	}, nil)
	msg := m.AppendToNewestBuffer(" second", false)().(PasteBufferAppendedMsg)
	if msg.Data != "first second" {
		t.Fatalf("The buffer contains %q.", msg.Data)
	}
	m.CopyToClipboard("third")
	if cmd := m.handlePasteBufferAppended(msg); cmd != nil {
		t.Fatal("A late reply queued a clipboard write.")
	}
	if n := m.Notifications[len(m.Notifications)-1].Message; !strings.HasPrefix(n, "Added") {
		t.Fatalf("The late reply gave the notice %q.", n)
	}
	current := m.AppendToNewestBuffer(" fourth", false)().(PasteBufferAppendedMsg)
	if cmd := m.handlePasteBufferAppended(current); cmd == nil {
		t.Fatal("The current reply did not queue a copy.")
	}
}
