package session

import (
	"bytes"
	"net"
	"sync"
	"testing"
	"time"
)

type firstFlightConn struct {
	net.Conn
	mu    sync.Mutex
	read  bool
	first bytes.Buffer
}

func (c *firstFlightConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	if !c.read {
		c.first.Write(p)
	}
	c.mu.Unlock()
	return c.Conn.Write(p)
}

func (c *firstFlightConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	c.read = true
	c.mu.Unlock()
	return c.Conn.Read(p)
}

func (c *firstFlightConn) firstTypes(t *testing.T) []MessageType {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	r := bytes.NewReader(c.first.Bytes())
	var out []MessageType
	for r.Len() > 0 {
		m, err := ReadMessage(r)
		if err != nil {
			t.Fatalf("first flight: %v", err)
		}
		out = append(out, m.Type)
	}
	return out
}

func remoteThrough(t *testing.T, sp string) *firstFlightConn {
	t.Helper()
	rec := &firstFlightConn{}
	SetRemoteDaemon(&RemoteDaemon{Name: "test", Attach: func() (net.Conn, error) {
		c, err := net.DialTimeout("unix", sp, 3*time.Second)
		if err != nil {
			return nil, err
		}
		rec.Conn = c
		return rec, nil
	}})
	t.Cleanup(func() { SetRemoteDaemon(nil) })
	return rec
}

// TestEarlyAttachGoesWithTheHello checks that a client with EarlyAttach sends
// its Hello and its Attach before it reads the Welcome, and that
// AttachSession then reads the reply without a second Attach.
//
// NEGATIVE CONTROL: the same client without EarlyAttach sends only the
// Hello first, which the second half asserts.
func TestEarlyAttachGoesWithTheHello(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "early")

	rec := remoteThrough(t, sp)
	c := NewTUIClient()
	c.EarlyAttach = &EarlyAttach{Name: "early"}
	if err := c.Connect("test", 80, 24); err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()
	if got := rec.firstTypes(t); len(got) != 2 || got[0] != MsgHello || got[1] != MsgAttach {
		t.Fatalf("first flight %v, want hello and attach", got)
	}
	state, err := c.AttachSession("early", false, 80, 24)
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	if state == nil || c.SessionName() != "early" {
		t.Fatalf("attached to %q, want early", c.SessionName())
	}

	rec = remoteThrough(t, sp)
	plain := NewTUIClient()
	if err := plain.Connect("test", 80, 24); err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer plain.Close()
	if got := rec.firstTypes(t); len(got) != 1 || got[0] != MsgHello {
		t.Fatalf("first flight without EarlyAttach %v, want hello only", got)
	}
}

// TestEarlyAttachRefusesAnotherSession checks that AttachSession does not
// read the reply of the early attach as the reply to another session.
func TestEarlyAttachRefusesAnotherSession(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "early")
	makeSessionWithWindow(t, d, "other")

	remoteThrough(t, sp)
	c := NewTUIClient()
	c.EarlyAttach = &EarlyAttach{Name: "early"}
	if err := c.Connect("test", 80, 24); err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()
	if _, err := c.AttachSession("other", false, 80, 24); err == nil {
		t.Fatal("an attach to other took the reply of the early attach")
	}
}
