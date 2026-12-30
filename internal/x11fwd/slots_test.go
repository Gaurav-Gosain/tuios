package x11fwd

import (
	"bytes"
	"io"
	"net"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func listenToHub(t *testing.T, h *Hub) string {
	t.Helper()
	d, err := Listen(filepath.Join(t.TempDir(), "x11.auth"), h.fake, func() (io.ReadWriteCloser, error) {
		a, b := net.Pipe()
		go h.Serve(b)
		return a, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return "127.0.0.1:" + strconv.Itoa(6000+d.Number())
}

func askDisplay(t *testing.T, addr string, cookie []byte) string {
	t.Helper()
	c, err := net.Dial("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	return askOn(c, cookie)
}

func askOn(c net.Conn, cookie []byte) string {
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write(setupBytes('l', MagicCookie, cookie)); err != nil {
		return err.Error()
	}
	out, _ := io.ReadAll(c)
	return string(out)
}

// TestIdleConnectionsLeaveRoomForAnXProgram: connections that send nothing
// must not keep an X program with the right cookie off the display.
func TestIdleConnectionsLeaveRoomForAnXProgram(t *testing.T) {
	h := testHub(t, startFakeX(t), bytes.Repeat([]byte{9}, 16))
	addr := listenToHub(t, h)
	for range 3 * maxConns {
		c, err := net.Dial("tcp4", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
	}
	if got := askDisplay(t, addr, h.fake); got != "ACCEPTED" {
		t.Fatalf("ASSERTION: with idle connections open, the X program got %q", got)
	}
	if got := askDisplay(t, addr, bytes.Repeat([]byte{8}, 16)); len(got) == 0 || got[0] != 0 {
		t.Fatalf("ASSERTION: a wrong cookie got %q, want a failed setup reply", got)
	}
}

// TestASilentConnectionIsClosed: both ends close a connection that sends no
// setup request.
func TestASilentConnectionIsClosed(t *testing.T) {
	setupWaitOverride.Store(int64(100 * time.Millisecond))
	t.Cleanup(func() { setupWaitOverride.Store(0) })
	h := testHub(t, startFakeX(t), nil)
	c, err := net.Dial("tcp4", listenToHub(t, h))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	a, b := net.Pipe()
	defer func() { _ = a.Close() }()
	go h.Serve(b)
	for name, conn := range map[string]net.Conn{"the display": c, "the hub": a} {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, err := conn.Read(make([]byte, 1)); err != io.EOF {
			t.Errorf("ASSERTION: %s kept a silent connection: %v", name, err)
		}
	}
}

type plainListener struct {
	net.Listener
	fails atomic.Int32
}

func (l *plainListener) Accept() (net.Conn, error) {
	if l.fails.Add(-1) >= 0 {
		return nil, &net.OpError{Op: "accept", Err: syscall.EMFILE}
	}
	return l.Listener.Accept()
}

func plainDisplay(t *testing.T, h *Hub, fails int32) string {
	t.Helper()
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := &plainListener{Listener: tcp}
	l.fails.Store(fails)
	d, err := ListenOn(FirstDisplay, []net.Listener{l}, filepath.Join(t.TempDir(), "x11.auth"), h.fake, func() (io.ReadWriteCloser, error) {
		a, b := net.Pipe()
		go h.Serve(b)
		return a, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return tcp.Addr().String()
}

// TestSilentConnectionsCloseNoXProgram: 1025 connections that sent nothing
// closed an X program that had connected before them and was about to send its
// cookie.
func TestSilentConnectionsCloseNoXProgram(t *testing.T) {
	for name, start := range map[string]func(*testing.T, *Hub) string{
		"held by the kernel": listenToHub,
		"held by tuios":      func(t *testing.T, h *Hub) string { return plainDisplay(t, h, 0) },
	} {
		h := testHub(t, startFakeX(t), bytes.Repeat([]byte{9}, 16))
		addr := start(t, h)
		first, err := net.Dial("tcp4", addr)
		if err != nil {
			t.Fatal(err)
		}
		for range 1500 {
			c, err := net.Dial("tcp4", addr)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.Close() }()
		}
		if got := askDisplay(t, addr, h.fake); got != "ACCEPTED" {
			t.Errorf("ASSERTION: %s: a new X program got %q", name, got)
		}
		if got := askOn(first, h.fake); got != "ACCEPTED" {
			t.Errorf("ASSERTION: %s: the X program that connected first got %q", name, got)
		}
	}
}

// TestADisplaySurvivesAFullDescriptorTable: one failed accept ended the display
// until the link started again.
func TestADisplaySurvivesAFullDescriptorTable(t *testing.T) {
	h := testHub(t, startFakeX(t), bytes.Repeat([]byte{9}, 16))
	if got := askDisplay(t, plainDisplay(t, h, 3), h.fake); got != "ACCEPTED" {
		t.Errorf("ASSERTION: after three failed accepts the X program got %q", got)
	}
}
