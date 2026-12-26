package session

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"testing"
	"time"
)

func TestHostedReplayKeepsAnnouncedOffset(t *testing.T) {
	hp := &hostedPane{id: "12345678", resumeToken: "test", pty: &expiryPTY{}, grace: time.Minute}
	hp.startOnce.Do(func() {})
	defer hp.close()
	d := &Daemon{ctx: t.Context(), hostedPanes: map[string]*hostedPane{hp.id: hp}}
	wire := &captureConn{}
	cs := &connState{conn: wire}
	hp.deliver(bytes.Repeat([]byte("x"), hostedRingSize))
	reply, verr := d.resumeHostedPane(cs, &hostedResume{Pane: hp.id, Token: hp.resumeToken})
	if verr != nil {
		t.Fatal(verr)
	}
	start := reply.(map[string]any)["start"].(int64)
	early := hp.out.TryLock()
	if early {
		hp.out.Unlock()
		hp.deliver([]byte("!"))
	}
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		cs.takeover(bufio.NewReader(reader))
	}()
	if !early {
		hp.deliver([]byte("!"))
	}
	_ = writer.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("The relay did not end.")
	}
	received := start + int64(wire.buf.Len())
	next, gap := hp.replayFromLocked(received)
	if received != hp.outSeq || gap || len(next) != 0 {
		t.Fatalf("Client offset %d, host offset %d, gap %v, next replay %q", received, hp.outSeq, gap, next)
	}
}

func TestHostedAbandonedReplyRestoresGrace(t *testing.T) {
	hp := &hostedPane{id: "12345678", resumeToken: "test", pty: &expiryPTY{}, grace: time.Minute, conn: &captureConn{}}
	defer hp.close()
	hp.detach(hp.conn)
	d := &Daemon{hostedPanes: map[string]*hostedPane{hp.id: hp}}
	cs := &connState{conn: &captureConn{}}
	if _, verr := d.resumeHostedPane(cs, &hostedResume{Pane: hp.id, Token: hp.resumeToken}); verr != nil {
		t.Fatal(verr)
	}
	if cs.abandon == nil {
		t.Fatal("The reply has no cleanup handler.")
	}
	hp.connMu.Lock()
	waiting := hp.orphan != nil
	hp.connMu.Unlock()
	cs.abandon()
	if waiting {
		t.Error("The timer remained active during the reply.")
	}
	if !hp.out.TryLock() {
		t.Fatal("The failed reply blocked output.")
	}
	hp.out.Unlock()
	hp.connMu.Lock()
	defer hp.connMu.Unlock()
	if hp.orphan == nil || hp.conn != nil || hp.closed {
		t.Error("The failed reply did not restore the grace period.")
	}
}

func TestHostedAbandonKeepsReplySocket(t *testing.T) {
	hp := &hostedPane{id: "12345678", resumeToken: "test", pty: &expiryPTY{}, grace: time.Minute}
	defer hp.close()
	d := &Daemon{hostedPanes: map[string]*hostedPane{hp.id: hp}}
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(3 * time.Second))
	cs := &connState{conn: server}
	if _, verr := d.resumeHostedPane(cs, &hostedResume{Pane: hp.id, Token: hp.resumeToken}); verr != nil {
		t.Fatal(verr)
	}
	if cs.abandon == nil {
		t.Fatal("The reply has no cleanup handler.")
	}
	cs.abandon()
	done := make(chan error, 1)
	go func() {
		_, err := server.Write([]byte("reply"))
		done <- err
	}()
	b := make([]byte, 5)
	if _, err := io.ReadFull(client, b); err != nil || string(b) != "reply" {
		t.Fatalf("Could not read the reply: %q, %v", b, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestHostedLateInitialTakeover(t *testing.T) {
	hp := &hostedPane{id: "12345678", pty: &expiryPTY{}, grace: time.Minute}
	hp.startOnce.Do(func() {})
	defer hp.close()
	fresh, stale := &captureConn{}, &captureConn{}
	if !hp.attach(fresh, 0) {
		t.Fatal("The new connection failed.")
	}
	hp.deliver([]byte("one"))
	d := &Daemon{ctx: t.Context()}
	d.relayHostedPane(&connState{conn: stale}, bufio.NewReader(bytes.NewReader(nil)), hp, nil)
	hp.deliver([]byte("two"))
	if fresh.buf.String() != "onetwo" || stale.buf.Len() != 0 {
		t.Errorf("New connection got %q, late connection got %q", fresh.buf.String(), stale.buf.String())
	}
}

type delayedCloseConn struct {
	captureConn
	closing chan struct{}
	release chan struct{}
}

func (c *delayedCloseConn) Close() error {
	close(c.closing)
	<-c.release
	return nil
}

func TestHostedReplacedResumeCanRetry(t *testing.T) {
	previous := &delayedCloseConn{closing: make(chan struct{}), release: make(chan struct{})}
	hp := &hostedPane{id: "12345678", pty: &expiryPTY{}, resumeToken: "test", grace: time.Minute, conn: previous}
	defer hp.close()
	hp.startOnce.Do(func() {})
	d := &Daemon{hostedPanes: map[string]*hostedPane{hp.id: hp}}
	result := make(chan *verbError, 1)
	go func() {
		_, verr := d.resumeHostedPane(&connState{conn: &captureConn{}}, &hostedResume{Pane: hp.id, Token: hp.resumeToken})
		result <- verr
	}()
	<-previous.closing
	ok := hp.attach(&captureConn{}, 0)
	close(previous.release)
	verr := <-result
	if !ok || verr == nil || verr.Code != ErrVerbBusy {
		t.Fatalf("Replacement attached = %v, first result = %v", ok, verr)
	}
}
