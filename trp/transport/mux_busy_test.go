package transport

import (
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

type closedPeer struct {
	net.Conn
	frames chan []byte
	rest   []byte
	last   error
}

func (c *closedPeer) Write([]byte) (int, error) {
	return 0, &net.OpError{Op: "write", Net: "tcp", Err: os.NewSyscallError("write", syscall.EPIPE)}
}

func (c *closedPeer) Read(p []byte) (int, error) {
	if len(c.rest) == 0 {
		b, ok := <-c.frames
		if !ok {
			return 0, c.last
		}
		c.rest = b
	}
	n := copy(p, c.rest)
	c.rest = c.rest[n:]
	return n, nil
}

func (c *closedPeer) SetReadDeadline(time.Time) error { return nil }
func (c *closedPeer) Close() error                    { return nil }

// TestABusyCloseBeatsABrokenPipe: a server that is busy sends the reason and
// closes. A write of the client that failed before the client read the reason
// hid it, so the client showed "broken pipe" and did not try again.
func TestABusyCloseBeatsABrokenPipe(t *testing.T) {
	c := &closedPeer{frames: make(chan []byte, 1), last: io.EOF}
	m := newMuxConn(c, nil, true)
	time.AfterFunc(50*time.Millisecond, func() {
		c.frames <- appendMuxFrame(nil, muxClose, 0, append(binary.BigEndian.AppendUint64(nil, CodeBusy), busyReason...))
	})
	_, err := m.OpenStream(t.Context())
	var ce *CloseError
	if !errors.As(err, &ce) || ce.Code != CodeBusy || !errors.Is(err, ErrDialRefused) {
		t.Errorf("ASSERTION: the client saw %v, want the busy close of the server", err)
	}
}

// TestAServerThatEndsANewConnectionRefusedIt: the server can end a connection
// before its side of TLS is ready, and then it cannot send a reason. The
// client counts that as a refusal while the server has said nothing, and not
// later.
func TestAServerThatEndsANewConnectionRefusedIt(t *testing.T) {
	for name, tc := range map[string]struct {
		heard bool
		last  error
	}{
		"end of file":              {false, io.EOF},
		"reset":                    {false, syscall.ECONNRESET},
		"broken pipe":              {false, syscall.EPIPE},
		"broken pipe after a pong": {true, syscall.EPIPE},
	} {
		c := &closedPeer{frames: make(chan []byte, 1), last: tc.last}
		m := newMuxConn(c, nil, true)
		if tc.heard {
			c.frames <- appendMuxFrame(nil, muxPong, 0, make([]byte, 8))
		}
		close(c.frames)
		_, err := m.OpenStream(t.Context())
		if err == nil {
			t.Fatalf("%s: a stream opened", name)
		}
		<-m.Context().Done()
		for what, err := range map[string]error{"the open": err, "the cause": Cause(m)} {
			if errors.Is(err, ErrDialRefused) == tc.heard {
				t.Errorf("ASSERTION: %s: %s gives %v", name, what, err)
			}
		}
	}
}

type closesAfterWrite struct{ net.Conn }

func (c closesAfterWrite) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	_ = c.Conn.Close()
	return n, err
}

// TestAServerThatClosesInTheHandshakeRefusedIt: the server closed the
// connection while the client finished its handshake, so a write of the
// client failed with a broken pipe.
func TestAServerThatClosesInTheHandshakeRefusedIt(t *testing.T) {
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = tls.Server(closesAfterWrite{c}, id.serverTLS()).Handshake() }()
		}
	}()
	d := &Dialer{Pin: id.Pin(), NoQUIC: true}
	for range 200 {
		c, err := d.dialOnce(t.Context(), ln.Addr().String())
		if err == nil {
			<-c.Context().Done()
			err = Cause(c)
		}
		if !errors.Is(err, ErrDialRefused) {
			t.Fatalf("ASSERTION: the dial gives %v, want ErrDialRefused", err)
		}
	}
}

// TestTheBusyCodeGoesOutBeforeTheEnd: the server closed the connection at the
// moment it sent the reason, so a client that was writing got a broken pipe.
func TestTheBusyCodeGoesOutBeforeTheEnd(t *testing.T) {
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen("127.0.0.1:0", id, ListenOptions{NoQUIC: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown() }()
	c, err := tls.Dial("tcp", ln.Addr().String(), clientTLS(id.Pin(), "tuios", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if _, err := ln.Accept(t.Context()); err != nil {
		t.Fatal(err)
	}
	ln.gate.mu.Lock()
	ln.gate.evictLocked(ln.gate.waiting, func(*ticket) bool { return true })
	ln.gate.mu.Unlock()
	time.Sleep(50 * time.Millisecond)
	for range 3 {
		if _, err := c.Write(appendMuxFrame(nil, muxPong, 0, make([]byte, 8))); err != nil {
			t.Fatalf("ASSERTION: a write beside the busy close gives %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	f, err := readMuxFrame(c, new([muxHeaderSize]byte), make([]byte, muxMaxPayload))
	if err != nil || f.typ != muxClose || binary.BigEndian.Uint64(f.payload) != CodeBusy {
		t.Errorf("ASSERTION: the client read frame %d, %v, want the busy close", f.typ, err)
	}
	if err := c.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, c); errors.Is(err, os.ErrDeadlineExceeded) {
		t.Error("ASSERTION: the server never closed the connection")
	}
}
