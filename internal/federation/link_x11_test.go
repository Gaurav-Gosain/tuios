package federation

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/x11fwd"
)

type fakeXServer struct {
	display string
	mu      sync.Mutex
	cookies [][]byte
}

func startFakeXServer(t *testing.T) *fakeXServer {
	t.Helper()
	dir, err := os.MkdirTemp("", "fx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "x:0")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	f := &fakeXServer{display: sock}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				var head [12]byte
				if _, err := io.ReadFull(c, head[:]); err != nil {
					return
				}
				n, d := int(binary.LittleEndian.Uint16(head[6:])), int(binary.LittleEndian.Uint16(head[8:]))
				rest := make([]byte, n+(4-n%4)%4+d+(4-d%4)%4)
				if _, err := io.ReadFull(c, rest); err != nil {
					return
				}
				off := n + (4-n%4)%4
				f.mu.Lock()
				f.cookies = append(f.cookies, append([]byte(nil), rest[off:off+d]...))
				f.mu.Unlock()
				_, _ = c.Write([]byte("ACCEPTED"))
			}()
		}
	}()
	return f
}

func (f *fakeXServer) seen() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.cookies...)
}

func realCookieFile(t *testing.T, real []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Xauthority")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := x11fwd.WriteAuthority(f, []x11fwd.AuthEntry{{Family: 65535, Number: "0", Name: x11fwd.MagicCookie, Data: real}}); err != nil {
		t.Fatal(err)
	}
	return path
}

type x11Far struct {
	display atomic.Pointer[x11fwd.Display]
	allowed error
	dir     string
}

func x11ProxyDialer(t *testing.T, d *stubDaemon, far *x11Far) Dialer {
	t.Helper()
	far.dir = t.TempDir()
	return func(_ context.Context, _ Host) (Transport, error) {
		hub, remote := duplexPipe(t)
		go func() {
			_ = ServeProxy(remote, remote, ProxyConfig{
				Dial: func(StreamOpen) (net.Conn, error) { return d.dial() },
				X11: func(offer *Stream, _ StreamOpen, openBack func() (io.ReadWriteCloser, error)) {
					x11fwd.ServeOffer(offer, x11fwd.FarConfig{
						AuthPath: filepath.Join(far.dir, "x11.auth"),
						Allowed:  func() error { return far.allowed },
						Open:     openBack,
						Publish:  func(d *x11fwd.Display) { far.display.Store(d) },
					})
				},
			})
		}()
		return hub, nil
	}
}

func waitX11State(t *testing.T, m *Manager, host, prefix string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		r, _ := m.Report(host)
		if r.Status == StatusUp && strings.HasPrefix(r.X11, prefix) {
			return r.X11
		}
		if time.Now().After(deadline) {
			t.Fatalf("host %s: status %s, X11 %q, want X11 starting %q", host, r.Status, r.X11, prefix)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func xClient(t *testing.T, d *x11fwd.Display, cookie []byte) []byte {
	t.Helper()
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(6000+d.Number())), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	name := x11fwd.MagicCookie
	req := make([]byte, 12)
	req[0] = 'l'
	binary.LittleEndian.PutUint16(req[2:], 11)
	binary.LittleEndian.PutUint16(req[6:], uint16(len(name)))
	binary.LittleEndian.PutUint16(req[8:], uint16(len(cookie)))
	req = append(req, name...)
	req = append(req, make([]byte, (4-len(name)%4)%4)...)
	req = append(req, cookie...)
	req = append(req, make([]byte, (4-len(cookie)%4)%4)...)
	if _, err := c.Write(req); err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(c)
	return out
}

func farCookie(t *testing.T, far *x11Far) []byte {
	t.Helper()
	f, err := os.Open(filepath.Join(far.dir, "x11.auth"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	e, err := x11fwd.ReadAuthority(f)
	if err != nil || len(e) != 1 {
		t.Fatalf("the far Xauthority file holds %+v, %v", e, err)
	}
	return e[0].Data
}

func TestX11ForwardingCarriesAClientToTheHubDisplay(t *testing.T) {
	x := startFakeXServer(t)
	real := bytes.Repeat([]byte{0x42}, 16)
	auth := realCookieFile(t, real)
	d := startStubDaemon(t, helloOK("1.0.0", 0))
	far := &x11Far{}
	opts := testOptions(x11ProxyDialer(t, d, far))
	opts.X11Display = func() (string, string) { return x.display, auth }
	m := managerFor(t, opts, Host{Name: "box", Addr: "box", ForwardX11: true, ForwardX11Trusted: true})

	state := waitX11State(t, m, "box", "On (trusted)")
	disp := far.display.Load()
	if disp == nil {
		t.Fatal("the far side published no display")
	}
	if !strings.Contains(state, "localhost:") {
		t.Errorf("the X11 state %q names no display", state)
	}
	fake := farCookie(t, far)
	if bytes.Equal(fake, real) {
		t.Fatal("ASSERTION: the far side holds the real cookie")
	}
	if got := xClient(t, disp, fake); string(got) != "ACCEPTED" {
		t.Fatalf("the X client got %q, want the X server's reply", got)
	}
	seen := x.seen()
	if len(seen) != 1 || !bytes.Equal(seen[0], real) {
		t.Fatalf("the X server saw cookies %x, want the real one", seen)
	}

	if got := xClient(t, disp, bytes.Repeat([]byte{1}, 16)); len(got) == 0 || got[0] != 0 {
		t.Fatalf("a wrong cookie got %q, want a failed setup reply", got)
	}
	if n := len(x.seen()); n != 1 {
		t.Fatalf("ASSERTION: a client with a wrong cookie reached the X server (%d setups)", n)
	}
}

// TestX11HubRefusesStreamsItDidNotOffer: a far side that opens an X11 stream
// to a hub that did not ask for forwarding gets it closed, and the hub logs
// it once.
func TestX11HubRefusesStreamsItDidNotOffer(t *testing.T) {
	x := startFakeXServer(t)
	d := startStubDaemon(t, helloOK("1.0.0", 0))
	var farMux atomic.Pointer[mux]
	dial := func(_ context.Context, _ Host) (Transport, error) {
		hub, remote := duplexPipe(t)
		go func() {
			_, _ = io.WriteString(remote, linkCapPrefix+linkCapX11+"\n"+LinkPreamble+"\n")
			fm := newMux(remote, func(s *Stream) { serveStream(s, func(StreamOpen) (net.Conn, error) { return d.dial() }) }, answererFirstID)
			farMux.Store(fm)
			_ = fm.run()
		}()
		return hub, nil
	}
	var logs atomic.Int32
	opts := testOptions(dial)
	opts.X11Display = func() (string, string) { return x.display, "" }
	opts.Log = func(format string, _ ...any) {
		if strings.Contains(format, "refused an X11 connection") {
			logs.Add(1)
		}
	}
	m := managerFor(t, opts, Host{Name: "box", Addr: "box"})
	deadline := time.Now().Add(5 * time.Second)
	for r, _ := m.Report("box"); r.Status != StatusUp; r, _ = m.Report("box") {
		if time.Now().After(deadline) {
			t.Fatalf("the host never came up: %+v", r)
		}
		time.Sleep(10 * time.Millisecond)
	}
	fm := farMux.Load()
	for range 3 {
		s, err := fm.open(0, StreamOpen{X11: true})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = s.Write([]byte("lsome bytes"))
		got := make(chan error, 1)
		go func() {
			_, err := io.ReadAll(s)
			got <- err
		}()
		select {
		case <-got:
		case <-time.After(5 * time.Second):
			t.Fatal("ASSERTION: the hub kept an X11 stream it never offered")
		}
	}
	if n := len(x.seen()); n != 0 {
		t.Fatalf("ASSERTION: an X11 stream the hub did not offer reached its X server (%d)", n)
	}
	if n := logs.Load(); n != 1 {
		t.Errorf("the hub logged the refusal %d times, want once", n)
	}
	if r, _ := m.Report("box"); r.X11 != "" {
		t.Errorf("a host without forward_x11 reports X11 %q", r.X11)
	}
}

func TestX11OfferRefusedByTheHostLeavesForwardingOff(t *testing.T) {
	x := startFakeXServer(t)
	d := startStubDaemon(t, helloOK("1.0.0", 0))
	far := &x11Far{allowed: errors.New("this machine does not allow x11 for laptop")}
	opts := testOptions(x11ProxyDialer(t, d, far))
	opts.X11Display = func() (string, string) { return x.display, "" }
	m := managerFor(t, opts, Host{Name: "box", Addr: "box", ForwardX11: true, ForwardX11Trusted: true})
	state := waitX11State(t, m, "box", "Off. The host refused")
	if !strings.Contains(state, "does not allow x11") {
		t.Errorf("the state %q does not say why", state)
	}
	if far.display.Load() != nil {
		t.Error("ASSERTION: a refused offer opened a display")
	}
}

func TestX11AgainstAnOldProxySendsNoOffer(t *testing.T) {
	x := startFakeXServer(t)
	var verbs sync.Map
	d := startStubDaemon(t, func(verb string, p json.RawMessage) (any, *RemoteError) {
		verbs.Store(verb, true)
		return helloOK("1.0.0", 0)(verb, p)
	})
	opts := testOptions(proxyDialer(t, d))
	opts.X11Display = func() (string, string) { return x.display, "" }
	m := managerFor(t, opts, Host{Name: "box", Addr: "box", ForwardX11: true, ForwardX11Trusted: true})
	waitX11State(t, m, "box", "Off. tuios on the host is too old")
	n := 0
	verbs.Range(func(k, _ any) bool { n++; return true })
	if n != 1 {
		t.Errorf("the far daemon saw %d verbs, want only hello", n)
	}
}

func TestX11WithNoDisplayOnTheHubSaysSo(t *testing.T) {
	d := startStubDaemon(t, helloOK("1.0.0", 0))
	far := &x11Far{}
	opts := testOptions(x11ProxyDialer(t, d, far))
	opts.X11Display = func() (string, string) { return "", "" }
	m := managerFor(t, opts, Host{Name: "box", Addr: "box", ForwardX11: true})
	state := waitX11State(t, m, "box", "Off.")
	if !strings.Contains(state, "DISPLAY") {
		t.Errorf("the state %q does not name DISPLAY", state)
	}
}
