package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
)

// TestAccessAnswerNeedsATerminalOutsideEveryPane: the command stops before it
// talks to the daemon when it runs in a pane or with no terminal.
//
// Negative control: without the inPane check, the pane gets the words about
// the terminal.
func TestAccessAnswerNeedsATerminalOutsideEveryPane(t *testing.T) {
	for _, name := range []string{envvars.PaneID, envvars.WindowID} {
		t.Setenv(envvars.PaneID, "")
		t.Setenv(envvars.WindowID, "")
		t.Setenv(name, "7f3c")
		if err := runAccessAnswer("once", "alpha"); err == nil || !strings.Contains(err.Error(), "a pane cannot answer") {
			t.Errorf("with %s set the command says %v", name, err)
		}
	}
	t.Setenv(envvars.PaneID, "")
	t.Setenv(envvars.WindowID, "")
	if err := runAccessAnswer("once", "alpha"); err == nil || !strings.Contains(err.Error(), "needs a terminal") {
		t.Errorf("with no terminal the command says %v", err)
	}
}
