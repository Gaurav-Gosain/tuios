package session

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/charmbracelet/x/xpty"
)

type expiryPTY struct{ xpty.Pty }

func (*expiryPTY) Close() error { return nil }

func TestHostedExpiryOwnsCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := &captureConn{}
		hp := &hostedPane{id: "12345678", pty: &expiryPTY{}, grace: time.Second, conn: conn, stop: make(chan struct{})}
		hp.startOnce.Do(func() {})
		hp.calls.mu.Lock()
		defer hp.calls.mu.Unlock()
		hp.detach(conn)
		<-hp.stop
		if !hp.ended() {
			t.Error("The pane still appears open after expiry.")
		}
		if hp.attach(&captureConn{}, 0) {
			t.Error("The pane accepted a connection during cleanup.")
		}
	})
}

func TestHostedOldDisconnectCannotShortenGrace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first, second := &captureConn{}, &captureConn{}
		hp := &hostedPane{id: "12345678", pty: &expiryPTY{}, grace: time.Second, conn: first}
		hp.startOnce.Do(func() {})
		hp.detach(first)
		time.Sleep(time.Second / 2)
		if !hp.attach(second, 0) {
			t.Fatal("The new connection failed.")
		}
		hp.detach(first)
		time.Sleep(time.Second)
		if hp.ended() {
			t.Fatal("The first timer closed the replacement.")
		}
		hp.detach(second)
		time.Sleep(time.Second + 1)
		if !hp.ended() {
			t.Fatal("The second timer did not close the pane.")
		}
	})
}
