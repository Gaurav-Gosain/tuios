package session

import (
	"net"
	"testing"
	"time"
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
	for range 300 {
		d.queueBroadcast(cs, msg, "test")
	}
	select {
	case <-cs.done:
		t.Error("a client that is slow for a moment lost its connection")
	default:
	}
	cs.bcastMu.Lock()
	cs.bcastMoved = time.Now().Add(-broadcastStall)
	cs.bcastMu.Unlock()
	d.queueBroadcast(cs, msg, "test")
	select {
	case <-cs.done:
	default:
		t.Error("the stalled connection still accepts broadcasts")
	}
	cs.bcastMu.Lock()
	n := cs.bcastNext - cs.bcastDone
	cs.bcastMu.Unlock()
	if n > 300 {
		t.Errorf("queued %d broadcasts for a blocked writer", n)
	}
	_ = peer.Close()
	cs.sendMu.Unlock()
	d.wg.Wait()
}

func TestLargeBroadcastBacklog(t *testing.T) {
	d := new(Daemon)
	server, peer := net.Pipe()
	defer peer.Close()
	defer server.Close()
	cs := &connState{conn: server, done: make(chan struct{})}
	cs.sendMu.Lock()
	msg := &Message{Type: MsgStateSync, Payload: make([]byte, 1<<20)}
	for range 64 {
		d.queueBroadcast(cs, msg, "test")
	}
	select {
	case <-cs.done:
		t.Error("the client disconnected before it exceeded the byte limit")
	default:
	}
	d.queueBroadcast(cs, msg, "test")
	select {
	case <-cs.done:
	default:
		t.Error("a stalled client queued more than 64 MiB")
	}
	_ = peer.Close()
	cs.sendMu.Unlock()
	d.wg.Wait()
}
