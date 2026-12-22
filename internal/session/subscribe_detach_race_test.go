package session

import (
	"net"
	"sync"
	"testing"
)

// TestADetachDuringASubscribeLeavesNoSubscriber detaches a client from another
// goroutine while the client subscribes to a pane, as a forced detach does. The
// pane must not keep a subscriber for a client that has left the session.
func TestADetachDuringASubscribeLeavesNoSubscriber(t *testing.T) {
	d, sess := newTestDaemonSession(t)
	pty, err := sess.CreatePTY("w1", 80, 24, nil)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := NewMessage(MsgSubscribePTY, &SubscribePTYPayload{PTYID: pty.ID})
	if err != nil {
		t.Fatal(err)
	}
	left := 0
	const rounds = 2000
	for range rounds {
		server, client := net.Pipe()
		go func() {
			for {
				if _, err := ReadMessage(client); err != nil {
					return
				}
			}
		}()
		cs := &connState{
			conn: server, clientID: "leaver", done: make(chan struct{}), sessionID: sess.ID, sessionName: sess.Name(),
			ptySubscriptions: map[string]*ptySubscriber{}, ptyResume: map[string]int64{},
		}
		var wg sync.WaitGroup
		wg.Go(func() { _ = d.handleSubscribePTY(cs, msg) })
		wg.Go(func() { d.detachClientFrom(cs, "") })
		wg.Wait()
		if pty.subscriberFor(cs.clientID) != nil {
			left++
			pty.Unsubscribe(cs.clientID)
		}
		cs.drop()
		_ = client.Close()
	}
	if left > 0 {
		t.Fatalf("%d of %d detached clients still get the output of the pane", left, rounds)
	}
}
