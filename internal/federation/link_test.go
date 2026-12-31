package federation

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFirstHelloReportsHeldMail(t *testing.T) {
	stub := startStubDaemon(t, func(string, json.RawMessage) (any, *RemoteError) {
		return map[string]any{
			"protocol": 1, "min_protocol": 1,
			"mail_waiting": map[string]any{"count": 2, "status": StatusApproval},
		}, nil
	})
	opts := testOptions(proxyDialer(t, stub))
	opts.Heartbeat = time.Hour
	received := make(chan MailHeld, 2)
	opts.OnMailHeld = func(_ string, held MailHeld) { received <- held }
	m := managerFor(t, opts, Host{Name: "build", Addr: "unused"})
	waitForStatus(t, m, "build", StatusUp)
	if !m.Disconnect("build") {
		t.Fatal("Could not disconnect the host")
	}
	select {
	case held := <-received:
		if held.Count != 2 || held.Status != StatusApproval {
			t.Fatalf("Expected two messages pending sign-in. Got %+v", held)
		}
	default:
		t.Fatal("The first hello did not report the pending messages")
	}
}

// TestHostThatAcceptsThenHangsDoesNotBlock is the failure the whole design
// worries about: a machine that answers the TCP connect and then says nothing.
// A build that waited on the preamble would park a goroutine forever and the
// listing would never return.
func TestHostThatAcceptsThenHangsDoesNotBlock(t *testing.T) {
	var mu sync.Mutex
	var transports []*silentTransport
	opts := testOptions(func(context.Context, Host) (Transport, error) {
		s := newSilentTransport()
		mu.Lock()
		transports = append(transports, s)
		mu.Unlock()
		return s, nil
	})
	opts.CallTimeout = 300 * time.Millisecond
	m := managerFor(t, opts, Host{Name: "build", Addr: "buildbox", ConnectTimeout: 400 * time.Millisecond})
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, s := range transports {
			_ = s.Close()
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	start := time.Now()
	reports := m.Reports(ctx)
	elapsed := time.Since(start)

	if reports[0].Status != StatusUnreachable {
		t.Fatalf("status is %q (%s), want unreachable", reports[0].Status, reports[0].Reason)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("the listing waited %v on a hung host; the connect timeout is 400ms", elapsed)
	}
	if !strings.Contains(reports[0].Reason, "did not answer") {
		t.Errorf("reason does not say the host did not answer: %q", reports[0].Reason)
	}
}

// TestHostThatAnswersThenStopsFailsTheCall covers the other half of hanging: the
// link comes up and the daemon behind it stops answering. The call must give up
// on its own deadline, and the link must be kept while its pipe is still
// carrying traffic: one slow listing is not a dead machine, and tearing the
// link down for it threw away every attached session on it. Only a run of
// failed calls ends the link.
func TestHostThatAnswersThenStopsFailsTheCall(t *testing.T) {
	hang := make(chan struct{})
	stub := startStubDaemon(t, func(verb string, _ json.RawMessage) (any, *RemoteError) {
		if verb == "hello" {
			return Handshake{Protocol: 1, MinProtocol: 1, DaemonVersion: "1.0.0"}, nil
		}
		<-hang
		return nil, &RemoteError{Code: "internal", Message: "test over"}
	})
	t.Cleanup(func() { close(hang) })
	opts := testOptions(proxyDialer(t, stub))
	opts.CallTimeout = 400 * time.Millisecond
	opts.InitialBackoff = 30 * time.Second
	opts.MaxBackoff = 30 * time.Second
	m := managerFor(t, opts, Host{Name: "build", Addr: "unused"})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if r := m.Reports(ctx)[0]; r.Status != StatusUp {
		t.Fatalf("status is %q (%s / %s), want up before the hang", r.Status, r.Reason, r.Detail)
	}

	start := time.Now()
	_, err := m.Call(ctx, "build", "list-sessions", nil)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("the call against a wedged daemon succeeded")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("the call waited %v on a wedged daemon; the call timeout is 400ms", elapsed)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("call returned %v, want a deadline", err)
	}

	if r := m.Reports(ctx)[0]; r.Status != StatusUp {
		t.Errorf("ASSERTION: the link is %q after one slow listing, want up. A slow listing is not a dead host", r.Status)
	}

	for range maxControlFailures {
		_, _ = m.Call(ctx, "build", "list-sessions", nil)
	}
	if r := m.Reports(ctx)[0]; r.Status == StatusUp {
		t.Errorf("ASSERTION: the host still reads as up after %d calls in a row went unanswered; the wedged link was never torn down", maxControlFailures)
	}
}

// TestIncompatibleDaemonIsReportedNotUsed is section 8: version skew is normal,
// so a peer outside the served range gets its own state with both numbers on
// it, and no call is made against it.
func TestIncompatibleDaemonIsReportedNotUsed(t *testing.T) {
	stub := startStubDaemon(t, func(verb string, _ json.RawMessage) (any, *RemoteError) {
		if verb == "hello" {
			return Handshake{Protocol: 9, MinProtocol: 9, DaemonVersion: "99.0.0"}, nil
		}
		return nil, &RemoteError{Code: "unknown_verb", Message: verb}
	})
	m := managerFor(t, testOptions(proxyDialer(t, stub)), Host{Name: "build", Addr: "unused"})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := m.Reports(ctx)[0]
	if r.Status != StatusIncompatible {
		t.Fatalf("status is %q (%s), want incompatible", r.Status, r.Reason)
	}
	if r.Protocol != 9 {
		t.Errorf("report does not carry the remote protocol: %d", r.Protocol)
	}
	if !strings.Contains(r.Reason, "9") || !strings.Contains(r.Reason, "1") {
		t.Errorf("reason does not name both protocol versions: %q", r.Reason)
	}
	_, err := m.Call(ctx, "build", "list-sessions", nil)
	if err == nil {
		t.Fatal("a call was made against an incompatible daemon")
	}
	var ue *UnreachableError
	if !errors.As(err, &ue) {
		t.Fatalf("call returned %v, want an UnreachableError naming the state", err)
	}
	if ue.Status != StatusIncompatible {
		t.Errorf("the call was refused as %q, want incompatible; the caller cannot tell a version problem from a dead machine", ue.Status)
	}
}

// TestHubRefusesAStreamOpenedByTheRemote is invariant 1 of section 1: a remote
// daemon never gets a channel into the hub.
//
// The assertion this test used to make was that the remote's read on the stream
// ended with some error. That is satisfied by the link being torn down at the
// end of the test, so it passed whether the hub refused the stream or simply
// went away, and deleting the refusal left it green. Three things are asserted
// instead, and none of them survives teardown:
//
//  1. Nothing the remote writes into the stream is ever answered.
//  2. The stream ends inside a budget far shorter than the test's own life, so
//     a refusal that arrives only when the link dies is not a refusal.
//  3. The link is still up afterwards and still answers a real verb. That is
//     what separates "the hub closed one stream" from "everything collapsed",
//     and it is the assertion the earlier version was missing.
func TestHubRefusesAStreamOpenedByTheRemote(t *testing.T) {
	hub, remote := duplexPipe(t)

	const refusedIn = 2 * time.Second

	type refusal struct {
		err      error
		gotBytes int
		elapsed  time.Duration
	}
	answered := make(chan refusal, 1)
	failed := make(chan error, 1)

	go func() {
		if _, err := io.WriteString(remote, LinkPreamble+"\n"); err != nil {
			failed <- err
			return
		}
		m := newMux(remote, func(s *Stream) {
			br := bufio.NewReader(s)
			for {
				line, err := br.ReadBytes('\n')
				if len(line) == 0 || err != nil {
					return
				}
				var req struct {
					ID   json.RawMessage `json:"id"`
					Verb string          `json:"verb"`
				}
				if json.Unmarshal(line, &req) != nil {
					return
				}
				var result any = map[string]any{"sessions": []any{}}
				if req.Verb == "hello" {
					result = Handshake{Protocol: 1, MinProtocol: 1, DaemonVersion: "1.0.0"}
				}
				resp, _ := json.Marshal(map[string]any{"id": req.ID, "result": result})
				if _, werr := s.Write(append(resp, '\n')); werr != nil {
					return
				}
			}
		}, answererFirstID)
		go func() { _ = m.run() }()

		time.Sleep(200 * time.Millisecond)
		s, err := m.Open()
		if err != nil {
			failed <- err
			return
		}
		_, _ = s.Write([]byte(`{"id":99,"verb":"list-sessions"}` + "\n"))

		started := time.Now()
		buf := make([]byte, 4096)
		n, rerr := s.Read(buf)
		answered <- refusal{err: rerr, gotBytes: n, elapsed: time.Since(started)}
	}()

	opts := testOptions(func(context.Context, Host) (Transport, error) { return hub, nil })
	mgr := managerFor(t, opts, Host{Name: "build", Addr: "unused"})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if r := mgr.Reports(ctx)[0]; r.Status != StatusUp {
		t.Fatalf("status is %q (%s / %s), want up", r.Status, r.Reason, r.Detail)
	}

	var got refusal
	select {
	case err := <-failed:
		t.Fatalf("the remote half of the fixture failed: %v", err)
	case got = <-answered:
	case <-time.After(refusedIn):
		t.Fatalf("the hub did not refuse the remote's stream within %v; a stream a peer opened is still open", refusedIn)
	}

	if got.err == nil {
		t.Fatalf("the hub served a stream the remote opened: %d byte(s) came back on it", got.gotBytes)
	}
	if got.gotBytes != 0 {
		t.Errorf("the hub answered %d byte(s) on a refused stream; a refusal carries no payload", got.gotBytes)
	}
	if got.elapsed >= refusedIn {
		t.Errorf("the refusal took %v, which is not a refusal but a timeout", got.elapsed)
	}

	if r := mgr.Reports(ctx)[0]; r.Status != StatusUp {
		t.Fatalf("the link is %q after refusing one stream; refusing a stream must not cost the link", r.Status)
	}
	if _, err := mgr.Call(ctx, "build", "list-sessions", nil); err != nil {
		t.Errorf("the link stopped answering after refusing a stream: %v", err)
	}
}

// TestOversizedRemoteResponseIsRefused bounds what an untrusted peer can make
// the hub allocate on the JSON plane, the way the frame test bounds it on the
// wire plane.
func TestOversizedRemoteResponseIsRefused(t *testing.T) {
	huge := strings.Repeat("a", maxResponseLine+16)
	stub := startStubDaemon(t, func(verb string, _ json.RawMessage) (any, *RemoteError) {
		if verb == "hello" {
			return Handshake{Protocol: 1, MinProtocol: 1, DaemonVersion: "1.0.0"}, nil
		}
		return map[string]any{"blob": huge}, nil
	})
	opts := testOptions(proxyDialer(t, stub))
	opts.CallTimeout = 3 * time.Second
	m := managerFor(t, opts, Host{Name: "build", Addr: "unused"})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if r := m.Reports(ctx)[0]; r.Status != StatusUp {
		t.Fatalf("status is %q (%s), want up", r.Status, r.Reason)
	}
	l := m.link("build")
	l.mu.Lock()
	old := l.ctrl.rw.(*Stream)
	l.mu.Unlock()
	_, err := m.Call(ctx, "build", "list-sessions", nil)
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("an oversized response returned %v, want ErrResponseTooLarge", err)
	}
	select {
	case <-old.closed:
	default:
		t.Error("The old stream is still open after the oversized reply")
	}
	if _, err := m.Call(ctx, "build", "hello", nil); err != nil {
		t.Fatalf("The next call failed. Got %v", err)
	}
}

var proxySocket = flag.String("fed.proxysock", "", "helper process: serve the link proxy against this daemon socket")

// TestHelperStdioProxy is not a test. It is this binary re-executed as the
// remote proxy by the far machine the link tests stand up (farMachine.install
// in remote_test.go), so the framing runs over a real process's real stdio.
func TestHelperStdioProxy(t *testing.T) {
	sock := *proxySocket
	if sock == "" {
		t.Skip("helper process only")
	}
	err := ServeProxyFor(os.Stdin, os.Stdout, func(StreamOpen) (net.Conn, error) {
		return net.Dial("unix", sock)
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// TestALinkKeepsAnAttachWhileAListingTimesOut is the bug the maintainer hit.
//
// He was working in a session on a cloud host and the client kept being thrown
// back to his own machine. The rail polls a host listing every five seconds
// while it is open, that listing rides the same ssh pipe as the attached
// session, and a listing that missed its deadline used to kill the ssh child.
// Killing the ssh child killed the attach. So a link that was slow once, which
// a busy pane across an ocean is, cost him the session he was typing into.
func TestALinkKeepsAnAttachWhileAListingTimesOut(t *testing.T) {
	hang := make(chan struct{})
	stub := startStubDaemon(t, func(verb string, _ json.RawMessage) (any, *RemoteError) {
		switch verb {
		case "hello":
			return Handshake{Protocol: 1, MinProtocol: 1, DaemonVersion: "1.0.0"}, nil
		case "echo":
			return map[string]any{"ok": true}, nil
		}
		<-hang
		return nil, &RemoteError{Code: "internal", Message: "test over"}
	})
	t.Cleanup(func() { close(hang) })
	opts := testOptions(proxyDialer(t, stub))
	opts.CallTimeout = 300 * time.Millisecond
	m := managerFor(t, opts, Host{Name: "build", Addr: "unused"})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if r := m.Reports(ctx)[0]; r.Status != StatusUp {
		t.Fatalf("status is %q (%s), want up", r.Status, r.Reason)
	}

	conn := openTo(t, m, "build")
	br := bufio.NewReader(conn)
	ask := func(id string) string {
		t.Helper()
		if _, err := io.WriteString(conn, `{"id":`+id+`,"verb":"echo"}`+"\n"); err != nil {
			return "write failed: " + err.Error()
		}
		line, err := br.ReadString('\n')
		if err != nil {
			return "read failed: " + err.Error()
		}
		return line
	}
	if line := ask("1"); !strings.Contains(line, `"ok":true`) {
		t.Fatalf("the attach did not answer before the listing: %q", line)
	}

	if _, err := m.Call(ctx, "build", "list-sessions", nil); err == nil {
		t.Fatal("the listing against the hanging stub answered; the timeout cannot be forced")
	}

	if line := ask("2"); !strings.Contains(line, `"ok":true`) {
		t.Fatalf("ASSERTION: the attached connection stopped answering after a listing timed out: %q", line)
	}
	if r := m.Reports(ctx)[0]; r.Status != StatusUp {
		t.Errorf("ASSERTION: the link is %q after a listing timed out, want up", r.Status)
	}
}

// TestAListingTheCallerGaveUpOnDoesNotEndListings is the stale rail of
// 2026-12-21: one listing whose caller went away closed the control stream,
// and every listing after it failed at once with "the link stream is closed"
// while the heartbeat kept the host up. The rail showed sessions two hours old.
func TestAListingTheCallerGaveUpOnDoesNotEndListings(t *testing.T) {
	hang := make(chan struct{})
	stub := startStubDaemon(t, func(verb string, _ json.RawMessage) (any, *RemoteError) {
		switch verb {
		case "hello":
			return Handshake{Protocol: 1, MinProtocol: 1, DaemonVersion: "1.0.0"}, nil
		case "list-sessions":
			return map[string]any{"ok": true}, nil
		}
		<-hang
		return nil, &RemoteError{Code: "internal", Message: "test over"}
	})
	t.Cleanup(func() { close(hang) })
	m := managerFor(t, testOptions(proxyDialer(t, stub)), Host{Name: "build", Addr: "unused"})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if r := m.Reports(ctx)[0]; r.Status != StatusUp {
		t.Fatalf("status is %q (%s), want up", r.Status, r.Reason)
	}
	if _, err := m.Call(ctx, "build", "list-sessions", nil); err != nil {
		t.Fatalf("the first listing failed: %v", err)
	}

	gone, leave := context.WithCancel(ctx)
	time.AfterFunc(100*time.Millisecond, leave)
	if _, err := m.Call(gone, "build", "slow-listing", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("the listing the caller left returned %v, want context.Canceled", err)
	}

	if _, err := m.Call(ctx, "build", "list-sessions", nil); err != nil {
		t.Fatalf("ASSERTION: a listing after one the caller gave up on failed: %v", err)
	}
}

func TestDisconnectClearsHeldMail(t *testing.T) {
	stub := startStubDaemon(t, helloOK("1", 1))
	opts := testOptions(proxyDialer(t, stub))
	opts.Heartbeat = time.Hour
	counts := make(chan int, 2)
	opts.OnMailHeld = func(_ string, held MailHeld) { counts <- held.Count }
	m := managerFor(t, opts, Host{Name: "build", Addr: "unused"})
	waitForStatus(t, m, "build", StatusUp)
	m.link("build").noteMailHeld(MailHeld{Count: 1})
	if <-counts != 1 || !m.Disconnect("build") {
		t.Fatal("Could not disconnect the host with pending mail")
	}
	select {
	case n := <-counts:
		if n != 0 {
			t.Fatalf("The host still reports %d messages", n)
		}
	default:
		t.Fatal("The host did not clear its mail count")
	}
}
