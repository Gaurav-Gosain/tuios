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

func pipeHold(t *testing.T, ttl time.Duration, answer func(call int) string) *heldThings {
	t.Helper()
	c, server := net.Pipe()
	t.Cleanup(func() { _ = c.Close() })
	go func() {
		defer server.Close()
		r := bufio.NewReader(server)
		for call := 1; ; call++ {
			if _, err := r.ReadString('\n'); err != nil {
				return
			}
			fmt.Fprintln(server, answer(call))
		}
	}()
	return &heldThings{
		host: "west", ttl: ttl, wait: time.Minute, target: &verbTarget{host: "west", client: daemonclient.New(c, bufio.NewReader(c))},
		ask: session.HoldThing{ID: "request-01", Things: []string{"checkout:/src/app"}, Reason: "rebase", Wait: true},
	}
}

// TestHoldRunDoesNotTrustALateAnswer: the answer that gives the hold comes when
// half of the ttl has passed. The hold may have ended by then, so hold run asks
// again before it starts the command.
//
// Negative control: with the age of the answer not looked at in take, the first
// answer counts.
func TestHoldRunDoesNotTrustALateAnswer(t *testing.T) {
	const ttl = 2 * time.Second
	h := pipeHold(t, ttl, func(call int) string {
		if call == 1 {
			<-time.After(ttl/2 + 50*time.Millisecond)
		}
		return fmt.Sprintf(`{"result":{"hold":{"name":"checkout:/src/app","number":%d}}}`, 40+call)
	})
	if err := h.take(); err != nil || h.hold.Number != 42 {
		t.Fatalf("ASSERTION: take ended with the number %d, want 42 of the second answer: %v", h.hold.Number, err)
	}
}

// TestHoldRunCountsSilenceOnBothClocks: a wall clock that went back does not
// hide silence, or nothing renews the hold until it catches up. A wall clock
// that went ahead, as in a sleep, counts too.
//
// Negative control: with ago reading the wall clock alone, the first is
// negative.
func TestHoldRunCountsSilenceOnBothClocks(t *testing.T) {
	now := time.Now()
	back := moment{now.Add(-time.Minute), now.Add(time.Hour).Round(0)}
	slept := moment{now, now.Add(-time.Hour).Round(0)}
	if back.ago() < time.Minute || slept.ago() < time.Hour {
		t.Fatalf("ASSERTION: the silence is %s and %s, want 1m and 1h", back.ago(), slept.ago())
	}
}

// TestHoldRunNamesTheFolderOnTheOtherMachine: the command on another machine
// runs in the held checkout. A comma in its name does not cut it.
//
// Negative control: with the name cut at the first comma, the first command
// runs in /src/a.
func TestHoldRunNamesTheFolderOnTheOtherMachine(t *testing.T) {
	for _, c := range []struct {
		name   string
		things int
		want   string
	}{
		{"checkout:/src/a, b", 1, "--cwd|/src/a, b|--|make test"},
		{"checkout:/src/a, b, phone:R5, checkout:/x", 3, "--cwd|/src/a, b|--|make test"},
		{"phone:R5, checkout:/x", 2, "--|make test"},
	} {
		h := heldThings{host: "west", ask: session.HoldThing{Things: make([]string, c.things)}, hold: session.HoldRow{Name: c.name}}
		got := strings.Join(h.runThere([]string{"make", "test"})[1:], "|")
		if want := "run|--host|west|--timeout|3600000|" + c.want; got != want {
			t.Errorf("ASSERTION: for %q the command is\n%s\nwant\n%s", c.name, got, want)
		}
	}
}
