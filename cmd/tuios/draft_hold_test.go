package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestReadAgentDraftWait(t *testing.T) {
	var b bytes.Buffer
	if err := printReadAgent(&b, []byte(`{"state":"idle","wait":{"code":"prompt_box_text","since":100000000}}`), "", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "waits: text in the prompt box since ") {
		t.Fatal(b.String())
	}
}

func TestReadAgentSmallPaneWait(t *testing.T) {
	var b bytes.Buffer
	if err := printReadAgent(&b, []byte(`{"state":"idle","wait":{"code":"pane_too_small","since":100000000}}`), "", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "waits: pane too small since ") {
		t.Fatal(b.String())
	}
}

func TestSentAgentMessageWait(t *testing.T) {
	for _, tc := range []struct{ code, reason string }{
		{"prompt_box_text", "Text in the prompt box has blocked delivery"},
		{"pane_too_small", "The pane has been too small for delivery"},
	} {
		raw := []byte(`{"message_id":2,"thread_id":1,"to":"w","to_name":"Astra","wait":{"code":"` + tc.code + `","since":100000000}}`)
		got := captureStdout(t, func() {
			if err := printSentAgentMessage(&verbTarget{host: "work"}, raw, false); err != nil {
				t.Error(err)
			}
		})
		want := "Message 2 queued for Astra (w) on work in thread 1. " + tc.reason + " since "
		if !strings.HasPrefix(got, want) || strings.Contains(got, "delivered") || strings.Count(got, "\n") != 1 {
			t.Errorf("unexpected confirmation: %q", got)
		}
	}
}
