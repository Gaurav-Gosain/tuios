package session

import (
	"strings"
	"testing"
)

func linkAs(t *testing.T, sp, peer, pane string) *verbConn {
	t.Helper()
	c := dialLink(t, sp)
	params := map[string]any{"peer": peer}
	if pane != "" {
		params["pane"] = pane
	}
	result(t, callVerb(t, c, "link-peer", params))
	return c
}

// TestTwoPanesOnOneLinkedMachineDoNotShareAHold: each connection over a link
// names the pane that opened it. A second pane on the same machine is another
// holder, so its take and its release are refused, and the first pane keeps
// the hold on a new connection.
//
// It could pass wrongly if every second connection were refused, so the last
// part renews from the first pane on a connection of its own.
//
// Negative control: with the pane left out of holdCaller, the second take
// answers renewed true.
func TestTwoPanesOnOneLinkedMachineDoNotShareAHold(t *testing.T) {
	d, sp := startTestDaemon(t)
	take := map[string]any{"name": "phone", "reason": "install one", "ttl": 60000}
	first := result(t, callVerb(t, linkAs(t, sp, "laptop", "pane-one"), "take-hold", take))
	if label := first["hold"].(map[string]any)["label"]; label != "pane pane-one on laptop" {
		t.Errorf("the label is %v", label)
	}

	other := linkAs(t, sp, "laptop", "pane-two")
	resp := callVerb(t, other, "take-hold", map[string]any{"name": "phone", "reason": "install two", "ttl": 60000})
	mustRefuse(t, resp, ErrVerbHeld, "a second pane on one linked machine took the first pane's hold")
	if msg := resp["error"].(map[string]any)["message"].(string); !strings.Contains(msg, "install one") {
		t.Errorf("the refusal does not give the first pane's reason: %s", msg)
	}
	mustRefuse(t, callVerb(t, other, "release-hold", map[string]any{"name": "phone"}), ErrVerbForbidden,
		"a second pane on one linked machine released the first pane's hold")

	mustRefuse(t, callVerb(t, linkAs(t, sp, "laptop", ""), "take-hold", take), ErrVerbHeld,
		"a caller in no pane took a pane's hold")

	again := result(t, callVerb(t, linkAs(t, sp, "laptop", "pane-one"), "take-hold", take))
	if again["renewed"] != true {
		t.Errorf("the first pane did not renew its own hold: %v", again)
	}

	saved := d.holds.handoffState()
	d2, sp2 := startTestDaemon(t)
	d2.restoreHolds(saved)
	d2.checkRestoredHolds()
	mustRefuse(t, callVerb(t, linkAs(t, sp2, "laptop", "pane-two"), "take-hold", take), ErrVerbHeld,
		"a restart forgot which pane has the hold")
	if r := result(t, callVerb(t, linkAs(t, sp2, "laptop", "pane-one"), "release-hold", map[string]any{"name": "phone"})); r["released"] != true {
		t.Errorf("the holder could not release after a restart: %v", r)
	}
}
