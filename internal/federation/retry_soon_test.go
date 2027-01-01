package federation

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestRetryRightAfterATryIsKept: a Retry that comes less than retryMinGap
// after a failed dial makes the next dial at the end of that gap, and does not
// leave it to the backoff.
func TestRetryRightAfterATryIsKept(t *testing.T) {
	table, problems := NewTable([]Host{{Name: "box", Addr: "box"}})
	if len(problems) > 0 {
		t.Fatal(problems[0])
	}
	dials := make(chan time.Time, 8)
	m := New(table, Options{
		InitialBackoff: time.Minute,
		MaxBackoff:     time.Minute,
		Dial: func(context.Context, Host) (Transport, error) {
			dials <- time.Now()
			return nil, errors.New("no network")
		},
	})
	m.Start(t.Context())
	t.Cleanup(m.Stop)
	<-dials
	time.Sleep(100 * time.Millisecond)
	m.Retry("box")
	select {
	case <-dials:
	case <-time.After(retryMinGap + 2*time.Second):
		t.Fatal("the link did not dial again")
	}
}

// TestAHostThatCallsIsDialedAgain covers a machine that was off and is back: it
// opens its own link to this machine, and the link to it must not wait for the
// end of its backoff. A machine that calls again and again, and that this
// machine cannot reach, costs one more dial and not one per call.
func TestAHostThatCallsIsDialedAgain(t *testing.T) {
	table, problems := NewTable([]Host{{Name: "box", Addr: "box"}})
	if len(problems) > 0 {
		t.Fatal(problems[0])
	}
	dials := make(chan time.Time, 8)
	m := New(table, Options{
		InitialBackoff: time.Minute,
		MaxBackoff:     time.Minute,
		Dial: func(context.Context, Host) (Transport, error) {
			dials <- time.Now()
			return nil, errors.New("the host is off")
		},
	})
	m.Start(t.Context())
	t.Cleanup(m.Stop)
	<-dials
	if got := m.SettledReport(t.Context(), "box").Status; got != StatusUnreachable {
		t.Fatalf("the host has the status %s", got)
	}
	m.PeerCame("box")
	select {
	case <-dials:
	case <-time.After(5 * time.Second):
		t.Fatal("the link did not dial the host that called")
	}
	for range 5 {
		m.PeerCame("box")
	}
	m.PeerCame("nobody")
	select {
	case <-dials:
		t.Fatal("a host that calls often is dialed each time")
	case <-time.After(300 * time.Millisecond):
	}
}

// TestALinkSomethingWaitsForDialsOften: a pane that waits for its machine makes
// the redial quick, for a short time, and only where one more dial can help.
func TestALinkSomethingWaitsForDialsOften(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	for _, c := range []struct {
		name    string
		status  Status
		failure SSHFailure
		was     bool
		wanted  bool
		later   time.Duration
		want    bool
	}{
		{"no answer", StatusUnreachable, FailTimeout, true, true, 0, true},
		{"no name lookup", StatusUnreachable, FailDNS, true, true, 0, true},
		{"the port is closed", StatusUnreachable, FailRefused, true, true, 0, true},
		{"nothing waits", StatusUnreachable, FailTimeout, true, false, 0, false},
		{"nothing waits any more", StatusUnreachable, FailTimeout, true, true, wantedFor, false},
		{"never up", StatusUnreachable, FailTimeout, false, true, 0, false},
		{"the key is refused", StatusUnreachable, FailAuth, true, true, 0, false},
		{"the host key is new", StatusUnreachable, FailHostKeyNew, true, true, 0, false},
		{"the host key changed", StatusUnreachable, FailHostKeyChanged, true, true, 0, false},
		{"a sign-in waits", StatusApproval, "", true, true, 0, false},
		{"no tuios there", StatusNoBinary, "", true, true, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			at := now
			l := &link{status: c.status, failure: c.failure, opts: Options{now: func() time.Time { return at }}}
			if c.was {
				l.lastOK = now.Add(-time.Hour)
			}
			if c.wanted {
				l.want()
			}
			at = at.Add(c.later)
			if got := l.eager(); got != c.want {
				t.Fatalf("eager is %v, want %v", got, c.want)
			}
		})
	}
}
