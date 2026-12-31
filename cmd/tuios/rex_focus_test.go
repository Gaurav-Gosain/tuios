package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestRexOpenExistingPaneFocus(t *testing.T) {
	p := &session.PaneRef{Session: "work", Window: "build"}
	if got := rexFocusRequest(p, true); got != nil {
		t.Errorf("--no-focus generated a request for %v", got)
	}
	if got := rexFocusRequest(p, false); got["session"] != p.Session || got["window"] != p.Window {
		t.Errorf("wrong focus request %v", got)
	}
}
