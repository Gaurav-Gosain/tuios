package main

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestHoldRunNeedsANewerTuiosAtTheHome: the machine that has the thing runs a
// tuios without hold-thing. The caller gets no hold, the status of a command
// that did not run, and the machine to upgrade.
//
// Negative control: with the unknown_verb case cut from take, the message does
// not say what to do.
func TestHoldRunNeedsANewerTuiosAtTheHome(t *testing.T) {
	c, server := net.Pipe()
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	go func() {
		defer server.Close()
		_, _ = bufio.NewReader(server).ReadString('\n')
		fmt.Fprintln(server, `{"error":{"code":"unknown_verb","message":"unknown verb hold-thing"}}`)
	}()
	h := heldThings{
		host: "west", ttl: session.ThingTTL, target: &verbTarget{host: "west", client: daemonclient.New(c, bufio.NewReader(c))},
		ask: session.HoldThing{ID: "request-01", Things: []string{"checkout:/src/app"}, Reason: "rebase"},
	}
	err := h.take()
	if err == nil || h.hold.Number != 0 || exitStatus(err) != holdNotRunStatus {
		t.Fatalf("ASSERTION: an old tuios gave a hold, or the status is not %d: %v", holdNotRunStatus, err)
	}
	if msg := err.Error(); !strings.Contains(msg, "tuios on west is too old to hold a thing. Upgrade tuios on west. The command did not run.") {
		t.Errorf("ASSERTION: the message does not say what to do: %s", msg)
	}
}
