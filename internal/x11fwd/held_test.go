//go:build unix

package x11fwd

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func unixPair(t *testing.T) (*net.UnixConn, *net.UnixConn) {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	conn := func(fd int) *net.UnixConn {
		f := os.NewFile(uintptr(fd), "pair")
		c, err := net.FileConn(f)
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		return c.(*net.UnixConn)
	}
	return conn(fds[0]), conn(fds[1])
}

func serveHeldOffer(t *testing.T, h *Held, path string) (display string, drop func()) {
	t.Helper()
	hub, far := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ServeOffer(far, FarConfig{
			AuthPath: path,
			Open:     func() (io.ReadWriteCloser, error) { return nil, io.EOF },
			Reserve: func() (int, []net.Listener, func(), error) {
				daemon, proxy := unixPair(t)
				go func() { _ = h.Send(daemon) }()
				ls, err := Receive(proxy)
				if err != nil {
					return 0, nil, nil, err
				}
				return h.Number(), ls, func() { _ = proxy.Close(); _ = daemon.Close(); h.Refuse() }, nil
			},
		})
	}()
	_ = hub.SetDeadline(time.Now().Add(5 * time.Second))
	if err := WriteOffer(hub, Offer{Proto: MagicCookie, Cookie: bytes.Repeat([]byte{3}, 16)}); err != nil {
		t.Fatal(err)
	}
	a, err := ReadAnswer(bufio.NewReader(hub))
	if err != nil || a.Error != "" {
		t.Fatalf("the answer is %+v, %v", a, err)
	}
	return a.Display, func() { _ = hub.Close(); <-done }
}

func TestHeldDisplayOutlivesALinkDrop(t *testing.T) {
	h, err := Reserve()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	want := "localhost:" + strconv.Itoa(h.Number()) + ".0"
	addr := "127.0.0.1:" + strconv.Itoa(6000+h.Number())
	path := filepath.Join(t.TempDir(), "x11.auth")

	display, drop := serveHeldOffer(t, h, path)
	if display != want {
		t.Fatalf("ASSERTION: the offer got display %s, want the held %s", display, want)
	}
	drop()

	if l, err := net.Listen("tcp4", addr); err == nil {
		_ = l.Close()
		t.Fatalf("ASSERTION: another listener took %s after the link dropped", addr)
	}
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("a dial to the held display failed: %v", err)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, err := c.Read(make([]byte, 1)); n != 0 || err == nil || os.IsTimeout(err) {
		t.Errorf("ASSERTION: the held display did not close a connection while no link serves it: %d %v", n, err)
	}
	_ = c.Close()

	display, drop = serveHeldOffer(t, h, path)
	defer drop()
	if display != want {
		t.Fatalf("ASSERTION: the redial got display %s, want the held %s", display, want)
	}
}
