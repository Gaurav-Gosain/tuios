package session

import (
	"bufio"
	"bytes"
	"net"
	"testing"
	"time"
)

// TestRefusedHelloDropsTheEarlyAttach sends a Hello with a protocol the
// daemon does not serve and an Attach in the same flight, as tuios connect
// does. The daemon must refuse the Hello, end the connection and create no
// session for the Attach.
func TestRefusedHelloDropsTheEarlyAttach(t *testing.T) {
	d, sp := startTestDaemon(t)
	c, err := net.DialTimeout("unix", sp, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	hello, err := NewMessage(MsgHello, &HelloPayload{Version: "test", Width: 80, Height: 24, Protocol: ProtocolVersion + 1})
	if err != nil {
		t.Fatal(err)
	}
	attach, err := NewMessage(MsgAttach, &AttachPayload{SessionName: "ghost", CreateNew: true, Width: 80, Height: 24})
	if err != nil {
		t.Fatal(err)
	}
	attach.ReqID = 2
	var flight bytes.Buffer
	for _, m := range []*Message{hello, attach} {
		if err := WriteMessage(&flight, m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Write(flight.Bytes()); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	br := bufio.NewReader(c)
	var got []MessageType
	for {
		m, err := ReadMessage(br)
		if err != nil {
			break
		}
		got = append(got, m.Type)
	}
	if len(got) == 0 || got[0] != MsgError {
		t.Fatalf("replies %v, want an error first", got)
	}
	for _, typ := range got {
		if typ == MsgAttached {
			t.Fatalf("replies %v: the daemon attached a client it refused", got)
		}
	}
	if d.manager.GetSession("ghost") != nil {
		t.Fatal("the daemon created a session for a client it refused")
	}
}
