package main

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestLinkedRequestID(t *testing.T) {
	for _, cmd := range []*cobra.Command{newQueueCommand(), newTellAgentCommand(), newSendAgentMessageCommand()} {
		if err := cmd.ParseFlags([]string{"--request-id", "send-42"}); err != nil {
			t.Fatal(cmd.Name(), err)
		}
		if id, err := cmd.Flags().GetString("request-id"); err != nil || id != "send-42" {
			t.Fatal(cmd.Name(), id, err)
		}
	}
	if checkRequestID("retry", "build:work", "worker") != nil || checkRequestID("retry", "work", "worker") == nil || checkRequestID(strings.Repeat("a", 81), "build:work", "worker") == nil {
		t.Fatal("Wrong request ID scope or length")
	}
}
