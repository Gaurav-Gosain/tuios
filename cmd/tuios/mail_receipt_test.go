package main

import (
	"strings"
	"testing"
)

func TestMailReceiptNamesTheMailbox(t *testing.T) {
	got := captureStdout(t, func() {
		if err := printSentAgentMessage(&verbTarget{}, []byte(`{"message_id":7,"to":"a","to_name":"Build"}`), false); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(got, "mailbox") || strings.Contains(got, "delivered") {
		t.Fatal(got)
	}
}
