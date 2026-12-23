package x11fwd

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseDisplay(t *testing.T) {
	cases := []struct {
		in, network, addr, num string
	}{
		{":0", "unix", "/tmp/.X11-unix/X0", "0"},
		{":1.0", "unix", "/tmp/.X11-unix/X1", "1"},
		{"unix:3", "unix", "/tmp/.X11-unix/X3", "3"},
		{"localhost:10.0", "tcp", "localhost:6010", "10"},
		{"[::1]:12", "tcp", "[::1]:6012", "12"},
		{"/private/tmp/com.apple.launchd.abc/org.xquartz:0", "unix", "/private/tmp/com.apple.launchd.abc/org.xquartz:0", "0"},
	}
	for _, c := range cases {
		got, err := ParseDisplay(c.in)
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if got.Network != c.network || got.Addr != c.addr || got.Number != c.num {
			t.Errorf("%q parsed to %+v, want %s %s %s", c.in, got, c.network, c.addr, c.num)
		}
	}
	for _, bad := range []string{"", "localhost", ":x", "host:"} {
		if _, err := ParseDisplay(bad); err == nil {
			t.Errorf("%q parsed, want an error", bad)
		}
	}
}

func TestAuthorityRoundTrip(t *testing.T) {
	cookie := bytes.Repeat([]byte{0xab}, 16)
	entries := []AuthEntry{
		{Family: familyLocal, Address: "box", Number: "0", Name: MagicCookie, Data: cookie},
		{Family: familyWild, Number: "10", Name: MagicCookie, Data: []byte{1, 2, 3}},
	}
	var buf bytes.Buffer
	if err := WriteAuthority(&buf, entries); err != nil {
		t.Fatal(err)
	}
	got, err := ReadAuthority(bytes.NewReader(buf.Bytes()))
	if err != nil || len(got) != 2 || !bytes.Equal(got[0].Data, cookie) || got[1].Number != "10" {
		t.Fatalf("round trip gave %+v, %v", got, err)
	}
	if c, ok := findCookie(got, Target{Network: "unix", Number: "0"}, "box"); !ok || !bytes.Equal(c, cookie) {
		t.Errorf("findCookie for :0 on box gave %x, %v", c, ok)
	}
	if _, ok := findCookie(got, Target{Network: "unix", Number: "7"}, "box"); ok {
		t.Error("findCookie found a cookie for a display with none")
	}
	if _, err := ReadAuthority(bytes.NewReader(buf.Bytes()[:buf.Len()-3])); err == nil {
		t.Error("a cut file read without an error")
	}
}

// TestXauthReadsTheFileTheFarSideWrites checks the file format against the
// real xauth tool, which reads it the way Xlib does.
func TestXauthReadsTheFileTheFarSideWrites(t *testing.T) {
	if _, err := exec.LookPath("xauth"); err != nil {
		t.Skip("xauth is not installed")
	}
	path := filepath.Join(t.TempDir(), "auth")
	cookie := bytes.Repeat([]byte{0x5a}, 16)
	if err := writeAuthFile(path, "10", cookie); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("the Xauthority file has mode %v, want 0600", fi.Mode().Perm())
	}
	out, err := exec.Command("xauth", "-f", path, "list").CombinedOutput()
	if err != nil {
		t.Fatalf("xauth list: %v %s", err, out)
	}
	if !strings.Contains(string(out), "5a5a5a5a5a5a5a5a5a5a5a5a5a5a5a5a") || !strings.Contains(string(out), ":10") {
		t.Errorf("xauth list shows %q", out)
	}
}

func setupBytes(order byte, name string, data []byte) []byte {
	req := setupRequest{orderByte: order, major: 11, name: name, data: data}
	if order == 'B' {
		req.order = binary.BigEndian
	} else {
		req.order = binary.LittleEndian
	}
	return req.encode()
}

func TestSetupRoundTripBothByteOrders(t *testing.T) {
	for _, order := range []byte{'B', 'l'} {
		raw := setupBytes(order, MagicCookie, []byte("0123456789abcdef"))
		req, err := readSetup(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%c: %v", order, err)
		}
		if req.name != MagicCookie || string(req.data) != "0123456789abcdef" || req.major != 11 {
			t.Errorf("%c: read %+v", order, req)
		}
		if !bytes.Equal(req.encode(), raw) {
			t.Errorf("%c: encode does not give back the bytes read", order)
		}
	}
	if _, err := readSetup(bytes.NewReader([]byte("Xjunkjunkjunk"))); err == nil {
		t.Error("a setup with a bad byte order read without an error")
	}
}

type fakeX struct {
	display string
	mu      sync.Mutex
	got     []setupRequest
}

func startFakeX(t *testing.T) *fakeX {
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
	f := &fakeX{display: sock}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				req, err := readSetup(c)
				if err != nil {
					return
				}
				f.mu.Lock()
				f.got = append(f.got, req)
				f.mu.Unlock()
				_, _ = c.Write([]byte("ACCEPTED"))
			}()
		}
	}()
	return f
}

func (f *fakeX) setups() []setupRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]setupRequest(nil), f.got...)
}

func testHub(t *testing.T, x *fakeX, real []byte) *Hub {
	t.Helper()
	target, err := ParseDisplay(x.display)
	if err != nil {
		t.Fatal(err)
	}
	return &Hub{target: target, display: x.display, real: real, fake: bytes.Repeat([]byte{7}, 16), trusted: true}
}

func waitIdle(t *testing.T, h *Hub) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.mu.Lock()
		active := h.active
		h.mu.Unlock()
		if active == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the hub still holds %d connections", active)
		}
		time.Sleep(time.Millisecond)
	}
}

func roundTrip(t *testing.T, h *Hub, setup []byte) []byte {
	t.Helper()
	client, far := net.Pipe()
	go h.Serve(far)
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := client.Write(setup); err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(client)
	return out
}

func TestHubSwapsTheFakeCookieForTheRealOne(t *testing.T) {
	x := startFakeX(t)
	real := bytes.Repeat([]byte{9}, 16)
	h := testHub(t, x, real)
	got := roundTrip(t, h, setupBytes('l', MagicCookie, h.fake))
	if string(got) != "ACCEPTED" {
		t.Fatalf("the client got %q, want the server's reply", got)
	}
	s := x.setups()
	if len(s) != 1 || s[0].name != MagicCookie || !bytes.Equal(s[0].data, real) {
		t.Fatalf("the server saw %+v, want the real cookie", s)
	}
}

func TestHubRefusesAWrongCookieAndLogsOnce(t *testing.T) {
	x := startFakeX(t)
	h := testHub(t, x, bytes.Repeat([]byte{9}, 16))
	var logs []string
	var mu sync.Mutex
	h.Logf = func(format string, args ...any) {
		mu.Lock()
		logs = append(logs, format)
		mu.Unlock()
	}
	wrong := bytes.Repeat([]byte{8}, 16)
	for range 3 {
		got := roundTrip(t, h, setupBytes('B', MagicCookie, wrong))
		if len(got) < 8 || got[0] != 0 {
			t.Fatalf("a wrong cookie got %q, want a failed setup reply", got)
		}
	}
	if got := roundTrip(t, h, setupBytes('l', "XDM-AUTHORIZATION-1", h.fake)); len(got) < 1 || got[0] != 0 {
		t.Fatalf("another protocol got %q, want a failed setup reply", got)
	}
	if n := len(x.setups()); n != 0 {
		t.Fatalf("ASSERTION: the X server was reached %d times by refused clients", n)
	}
	if h.Refused() != 4 {
		t.Errorf("Refused is %d, want 4", h.Refused())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(logs) != 1 {
		t.Errorf("the refusals logged %d lines, want 1", len(logs))
	}
}

func TestListenTakesTheFirstFreeDisplayFromTenAndReleasesIt(t *testing.T) {
	dir := t.TempDir()
	var held net.Listener
	heldN := 0
	for n := FirstDisplay; n < FirstDisplay+50; n++ {
		l, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(6000+n))
		if err == nil {
			held, heldN = l, n
			break
		}
	}
	if held == nil {
		t.Skip("no free display port to hold")
	}
	defer func() { _ = held.Close() }()

	path := filepath.Join(dir, "x11.auth")
	opened := make(chan struct{}, 1)
	cookie := bytes.Repeat([]byte{1}, 16)
	d, err := Listen(path, cookie, func() (io.ReadWriteCloser, error) {
		opened <- struct{}{}
		a, _ := net.Pipe()
		return a, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.Number() <= heldN {
		t.Fatalf("Listen took display %d, want one after the held %d", d.Number(), heldN)
	}
	display, auth := d.Env()
	if display != "localhost:"+strconv.Itoa(d.Number())+".0" || auth != path {
		t.Errorf("Env is %q %q", display, auth)
	}
	addr := "127.0.0.1:" + strconv.Itoa(6000+d.Number())
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Write(setupBytes('l', MagicCookie, cookie)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("a connection to the display opened no stream")
	}

	d.Close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the Xauthority file is still there after Close: %v", err)
	}
	if _, err := net.Dial("tcp", addr); err == nil {
		t.Error("ASSERTION: the display still listens after Close")
	}
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		t.Errorf("the display port is not free after Close: %v", err)
	} else {
		_ = l.Close()
	}
}

func TestServeOfferRefusedByPolicyOpensNoDisplay(t *testing.T) {
	hub, far := net.Pipe()
	path := filepath.Join(t.TempDir(), "x11.auth")
	go ServeOffer(far, FarConfig{
		AuthPath: path,
		Allowed:  func() error { return io.ErrClosedPipe },
		Open:     func() (io.ReadWriteCloser, error) { t.Error("a refused offer opened a stream"); return nil, io.EOF },
	})
	_ = hub.SetDeadline(time.Now().Add(5 * time.Second))
	if err := WriteOffer(hub, Offer{Proto: MagicCookie, Cookie: bytes.Repeat([]byte{3}, 16)}); err != nil {
		t.Fatal(err)
	}
	a, err := ReadAnswer(bufio.NewReader(hub))
	if err != nil || a.Error == "" || a.Display != "" {
		t.Fatalf("the answer is %+v, %v, want a refusal", a, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a refused offer wrote an Xauthority file")
	}
}

func TestServeOfferHoldsTheDisplayWhileTheStreamLives(t *testing.T) {
	hub, far := net.Pipe()
	path := filepath.Join(t.TempDir(), "x11.auth")
	var published sync.Map
	done := make(chan struct{})
	go func() {
		defer close(done)
		ServeOffer(far, FarConfig{
			AuthPath: path,
			Open:     func() (io.ReadWriteCloser, error) { return nil, io.EOF },
			Publish: func(d *Display) {
				if d == nil {
					published.Store("closed", true)
				} else {
					published.Store("open", true)
				}
			},
		})
	}()
	_ = hub.SetDeadline(time.Now().Add(5 * time.Second))
	if err := WriteOffer(hub, Offer{Proto: MagicCookie, Cookie: bytes.Repeat([]byte{3}, 16)}); err != nil {
		t.Fatal(err)
	}
	a, err := ReadAnswer(bufio.NewReader(hub))
	if err != nil || !strings.HasPrefix(a.Display, "localhost:") {
		t.Fatalf("the answer is %+v, %v", a, err)
	}
	if _, ok := published.Load("open"); !ok {
		t.Error("the display was not published")
	}
	_ = hub.Close()
	<-done
	if _, ok := published.Load("closed"); !ok {
		t.Error("the display was not withdrawn when the offer stream ended")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the Xauthority file outlived the offer stream")
	}
}

func TestHubRenewsAnUntrustedCookieAfterItsTimeout(t *testing.T) {
	x := startFakeX(t)
	h := testHub(t, x, []byte("first-cookie-16b"))
	var clock atomic.Int64
	clock.Store(time.Unix(1000, 0).UnixNano())
	var gens atomic.Int32
	h.now = func() time.Time { return time.Unix(0, clock.Load()) }
	h.gen = func() ([]byte, error) { gens.Add(1); return []byte("fresh-cookie-16b"), nil }
	h.idleSince = h.now()

	roundTrip(t, h, setupBytes('l', MagicCookie, h.fake))
	waitIdle(t, h)
	clock.Add(int64(UntrustedTimeout / 2))
	roundTrip(t, h, setupBytes('l', MagicCookie, h.fake))
	waitIdle(t, h)
	if n := gens.Load(); n != 0 {
		t.Fatalf("the cookie was renewed %d times inside its timeout", n)
	}
	clock.Add(int64(UntrustedTimeout + time.Second))
	roundTrip(t, h, setupBytes('l', MagicCookie, h.fake))
	if n := gens.Load(); n != 1 {
		t.Fatalf("the cookie was renewed %d times after its timeout, want 1", n)
	}
	s := x.setups()
	if len(s) != 3 || string(s[1].data) != "first-cookie-16b" || string(s[2].data) != "fresh-cookie-16b" {
		t.Fatalf("the server saw %q %q %q", s[0].data, s[1].data, s[2].data)
	}
}
