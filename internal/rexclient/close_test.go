package rexclient

import (
	"bufio"
	"io"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

func TestControlCloseDrainsPendingEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, server := net.Pipe()
		defer client.Close()
		defer server.Close()
		_ = server.SetDeadline(time.Now().Add(2 * time.Second))
		c := &Control{ws: &conn{c: client, r: bufio.NewReader(client)}, done: make(chan struct{})}
		go c.readLoop()
		closed := make(chan error, 1)
		go func() { closed <- c.Close() }()

		var closeFrame [8]byte
		if _, err := io.ReadFull(server, closeFrame[:]); err != nil {
			t.Fatal(err)
		}
		if closeFrame[0] != 0x88 || closeFrame[1] != 0x82 {
			t.Fatalf("Expected a masked close frame. Got %x.", closeFrame)
		}
		synctest.Wait()
		if _, err := server.Write([]byte("\x81\x10" + `{"type":"event"}`)); err != nil {
			t.Fatalf("Rex could not finish its event. %v", err)
		}
		if _, err := server.Write([]byte("\x88\x02\x03\xe8")); err != nil {
			t.Fatalf("Rex could not acknowledge the close. %v", err)
		}
		if err := <-closed; err != nil {
			t.Fatal(err)
		}
		if n, err := server.Read(closeFrame[:]); n != 0 || err != io.EOF {
			t.Fatalf("Expected the socket to close after the reply. Got %d bytes and %v.", n, err)
		}
	})
}
