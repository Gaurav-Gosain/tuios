package app

import (
	"encoding/json"
	"testing"
	"time"
)

func TestCommitKeyChecksDaemonFirst(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Inbox.nonce = func() string { return "test" }
	m.Inbox.ck.ship = &ckShip{}
	m.Inbox.call = func(verb string, _ map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "ship-status" {
			t.Fatalf("sent %s without checking for staged commits", verb)
		}
		return json.RawMessage(`{}`), nil
	}
	msg := m.CockpitShipKey("c")().(ckShipMsg)
	if msg.err == nil {
		t.Fatal("accepted a daemon without staged commits")
	}
}
