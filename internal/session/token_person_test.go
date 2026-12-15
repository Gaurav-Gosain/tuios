//go:build linux || darwin

package session

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/risk"
)

// TestATokenConnectionIsNotThePerson holds a connection to agent token grants
// as the TRP server does. It then acts as a pane with the same grants, even
// with respond_from_shell on: it may not allow a risky prompt, and it gets no
// plugin-ui event, which reaches only the person.
func TestATokenConnectionIsNotThePerson(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startTestDaemon(t)
	ag := startBlockedAgent(t, d, sp, "tok", "claude-code", "approve")
	markRisky(t, d, "tok", ag.window, risk.RuleRecursiveDelete)
	d.respondFromShell = true

	tok := dialVerb(t, sp)
	result(t, callVerb(t, tok, "restrict-to-grants", map[string]any{"grants": []string{"read", "respond"}, "session": "tok", "label": "test"}))
	resp := callVerb(t, tok, "respond", map[string]any{"session": "tok", "window": ag.window, "action": "approve", "risk_ack": []string{risk.RuleRecursiveDelete}})
	if _, failed := resp["error"]; !failed {
		t.Errorf("a token connection allowed a risky prompt: %v", resp)
	}

	plain := dialVerb(t, sp)
	result(t, callVerb(t, plain, "subscribe", map[string]any{"types": []string{EventPluginUI}}))
	reader := dialVerb(t, sp)
	result(t, callVerb(t, reader, "restrict-to-grants", map[string]any{"grants": []string{"read"}, "session": "tok", "label": "test"}))
	result(t, callVerb(t, reader, "subscribe", map[string]any{"types": []string{EventPluginUI}}))
	d.publishPluginUI("a plugin notice", "info")
	if ev := readEvent(t, plain); ev["type"] != EventPluginUI {
		t.Fatalf("the person's connection got %v, want a plugin-ui event", ev)
	}
	_ = reader.conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	if line, err := reader.r.ReadBytes('\n'); err == nil {
		t.Errorf("a token connection got a plugin-ui event: %s", line)
	}
	if got := ag.received(); got != "" {
		t.Errorf("the agent read %q from a token connection", got)
	}
}
