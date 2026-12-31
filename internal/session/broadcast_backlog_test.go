package session

import (
	"net"
	"testing"
)

func TestUnreadClientHasBoundedBroadcastBacklog(t *testing.T) {
	d := new(Daemon)
	server, peer := net.Pipe()
	defer peer.Close()
	defer server.Close()
	cs := &connState{conn: server, done: make(chan struct{})}
	msg, err := NewMessage(MsgPong, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs.sendMu.Lock()
	for range 257 {
		d.queueBroadcast(cs, msg, "test")
	}
	select {
	case <-cs.done:
	default:
		t.Error("the stalled connection still accepts broadcasts")
	}
	cs.bcastMu.Lock()
	n := cs.bcastNext - cs.bcastDone
	cs.bcastMu.Unlock()
	if n > 256 {
		t.Errorf("queued %d broadcasts for a blocked writer", n)
	}
	_ = peer.Close()
	cs.sendMu.Unlock()
	d.wg.Wait()
}
