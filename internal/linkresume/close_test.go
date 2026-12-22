package linkresume

import (
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

// TestCloseEndsWhenDataWasOnItsWay closes a stream whose last bytes have no
// ack yet, while data of the peer is still on its way. The stream must take
// the ack that comes after that data, and end.
func TestCloseEndsWhenDataWasOnItsWay(t *testing.T) {
	c := New(Options{})
	mine, peer := net.Pipe()
	defer func() { _ = peer.Close() }()
	go func() { _, _ = io.Copy(io.Discard, peer) }()
	if err := c.Attach(mine, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("last words")); err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	_ = peer.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_ = writeFrame(peer, frameData, []byte("on its way"))
	_ = writeFrame(peer, frameAck, binary.AppendUvarint(nil, 10))
	select {
	case <-c.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the closed stream still waits after the peer took every byte")
	}
}
