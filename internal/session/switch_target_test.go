package session

import (
	"net"
	"strings"
	"testing"
)

func addSwitchClient(t *testing.T, d *Daemon, id string, change func(*connState)) *connState {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	cs := &connState{conn: a, clientID: id, done: make(chan struct{}), ptySubscriptions: map[string]*ptySubscriber{}, sessionID: "s-" + id, isTUIClient: true, attached: true}
	if change != nil {
		change(cs)
	}
	d.clientsMu.Lock()
	d.clients[id] = cs
	d.clientsMu.Unlock()
	t.Cleanup(func() {
		d.clientsMu.Lock()
		delete(d.clients, id)
		d.clientsMu.Unlock()
	})
	return cs
}

// TestSwitchTargetIsAClientThatCanSwitch: a preview and a client whose link is
// down take no commands, so switch-session must never wait for one. A client
// that a person uses goes before one that only watches.
func TestSwitchTargetIsAClientThatCanSwitch(t *testing.T) {
	d, _ := startTestDaemon(t)
	passive := func(c *connState) { c.passive = true }
	away := func(c *connState) { c.away = true }
	addSwitchClient(t, d, "preview", passive)
	addSwitchClient(t, d, "gone", away)
	if got, verr := d.switchTarget(nil, switchSessionParams{Name: "x"}); verr == nil {
		t.Errorf("with no client that can switch, the target is %s", got.clientID)
	}
	for _, id := range []string{"preview", "gone"} {
		if _, verr := d.switchTarget(nil, switchSessionParams{Name: "x", Client: id}); verr == nil {
			t.Errorf("--client %s was taken", id)
		}
	}
	addSwitchClient(t, d, "watcher", func(c *connState) { c.viewOnly = true })
	if got, verr := d.switchTarget(nil, switchSessionParams{Name: "x"}); verr != nil || got.clientID != "watcher" {
		t.Errorf("the only client that can switch was not taken: %v", verr)
	}
	addSwitchClient(t, d, "person", nil)
	if got, verr := d.switchTarget(nil, switchSessionParams{Name: "x"}); verr != nil || got.clientID != "person" {
		t.Errorf("the client a person uses was not taken: %v", verr)
	}
}

// TestSwitchFromAnOldHostIsRefused: a host that does not know the answer asked
// waits for the client to move. It then reports the answer of the person, or a
// switch that did not happen. The client must refuse and say what to do.
func TestSwitchFromAnOldHostIsRefused(t *testing.T) {
	c := &TUIClient{viaHost: "alpha"}
	for _, args := range [][]string{{"other"}, {"main", "beta", "", ""}} {
		p := &RemoteCommandPayload{CommandType: "switch_session", TapeArgs: args}
		c.askHostSwitch(p)
		if got := c.refuseHostCommand(p); !strings.Contains(got, "Update tuios on alpha") {
			t.Errorf("%q from an old host: refusal %q", args, got)
		}
	}
	p := &RemoteCommandPayload{CommandType: "switch_session", TapeArgs: switchArgs("other", "", false, "", "")}
	c.askHostSwitch(p)
	if got := c.refuseHostCommand(p); got != "" || p.CommandType != AskJumpCommand {
		t.Errorf("a new host got %q for %s", got, p.CommandType)
	}
}

// TestSwitchSendsLocalToAClientOfAnotherMachine: local is the machine of the
// client. For a client on this machine that is this daemon. A client that
// came through a link must get the word itself.
func TestSwitchSendsLocalToAClientOfAnotherMachine(t *testing.T) {
	here, linked := &connState{}, &connState{viaLink: true}
	if got := switchHost(here, "local"); got != "" {
		t.Errorf("local for a client of this machine is %q, want this daemon", got)
	}
	if got := switchHost(linked, "local"); got != "local" {
		t.Errorf("local for a client through a link is %q, want local", got)
	}
}
