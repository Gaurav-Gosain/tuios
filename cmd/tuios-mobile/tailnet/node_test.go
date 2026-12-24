package tailnet

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tailscale.com/tstest/integration/testcontrol"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/tailnet/tailtest"
)

func device(t *testing.T, c *testcontrol.Server, dir string) *Node {
	t.Helper()
	n := New(Config{
		Dir:        dir,
		Key:        func() ([]byte, error) { return bytes.Repeat([]byte{7}, keySize), nil },
		ControlURL: c.HTTPTestServer.URL,
	})
	n.Use(func() string { return "tablet" }, func() {})
	t.Cleanup(n.Close)
	return n
}

func until(t *testing.T, n *Node, what string, ok func(Status) bool) Status {
	t.Helper()
	end := time.Now().Add(time.Minute)
	for time.Now().Before(end) {
		if st := n.Status(); ok(st) {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s: the node is %+v", what, n.Status())
	return Status{}
}

func on(st Status) bool { return st.Phase == On }

func files(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(path)
			all.WriteString(path + "\n")
			all.Write(data)
		}
		return nil
	})
	return all.String()
}

// TestSignInSleepWakeSignOut: the person signs in on a page once. A node that
// slept, and one of a new process, comes back with no page. No key of the
// node is in clear text on the disk, and a sign-out leaves nothing there.
func TestSignInSleepWakeSignOut(t *testing.T) {
	c := tailtest.Control(t)
	c.RequireAuth = true
	dir := filepath.Join(t.TempDir(), "tailnet")
	n := device(t, c, dir)
	if n.Status().Phase != Off || n.On() {
		t.Fatalf("a new device is %+v", n.Status())
	}
	if err := n.SignIn(); err != nil {
		t.Fatal(err)
	}
	st := until(t, n, "a page to sign in", func(st Status) bool { return st.URL != "" })
	if n.On() {
		t.Error("a device that waits for the sign-in says it is on")
	}
	if !c.CompleteAuth(st.URL) {
		t.Fatalf("the page %s is not one of the control server", st.URL)
	}
	st = until(t, n, "signed in", on)
	if st.Name != "tablet" || st.Account == "" || st.URL != "" {
		t.Errorf("signed in as %+v", st)
	}

	n.Sleep()
	if st := n.Status(); st.Phase != Asleep || n.On() {
		t.Errorf("asleep: %+v", st)
	}
	n.Wake()
	if !n.On() {
		t.Error("a node that wakes up takes no connection")
	}
	until(t, n, "awake", on)
	n.Close()

	if disk := files(t, dir); strings.Contains(disk, "privkey:") || strings.Contains(disk, "PrivateNodeKey") {
		t.Error("the folder holds a private key in clear text")
	}

	n = device(t, c, dir)
	if n.Status().Phase != Asleep {
		t.Fatalf("a new process finds %+v", n.Status())
	}
	n.Wake()
	if !n.On() {
		t.Error("a node that wakes up takes no connection")
	}
	until(t, n, "after a restart", on)
	if err := n.SignOut(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n.Status() != (Status{Phase: Off}) || n.On() {
		t.Errorf("signed out: %+v", n.Status())
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	if err := n.SignIn(); err != nil {
		t.Fatal(err)
	}
	until(t, n, "a new page after the sign-out", func(st Status) bool { return st.URL != "" })
}

// TestTheSignInEnds: when the tailnet ends the sign-in, the node takes no more
// connections and says why, and a new sign-in brings it back.
func TestTheSignInEnds(t *testing.T) {
	c := tailtest.Control(t)
	n := device(t, c, filepath.Join(t.TempDir(), "tailnet"))
	if err := n.SignIn(); err != nil {
		t.Fatal(err)
	}
	until(t, n, "signed in", on)
	c.SetExpireAllNodes(true)
	until(t, n, "the sign-in ended", func(st Status) bool { return st.Phase == SignIn && st.Expired })
	if n.On() {
		t.Error("a node without a sign-in says it is on")
	}
	c.RequireAuth = true
	c.SetExpireAllNodes(false)
	if err := n.SignIn(); err != nil {
		t.Fatal(err)
	}
	st := until(t, n, "a page or the tailnet", func(st Status) bool { return st.URL != "" || on(st) })
	if st.URL != "" && !c.CompleteAuth(st.URL) {
		t.Fatalf("the page %s is not one of the control server", st.URL)
	}
	if st = until(t, n, "signed in again", on); st.Expired {
		t.Errorf("signed in again: %+v", st)
	}
}

// TestASlowDisk: Tailscale writes its state under its main lock, and ends the
// process when that lock is held for 30 s. So a write does not wait for the
// disk, and flush does.
func TestASlowDisk(t *testing.T) {
	dir, key := t.TempDir(), bytes.Repeat([]byte{7}, keySize)
	s, err := openStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 200 {
		if err := s.WriteState("a", fmt.Append(nil, i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}
	again, err := openStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := again.ReadState("a"); string(got) != "199" {
		t.Errorf("the disk has %q, want the last write", got)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	_ = s.WriteState("a", []byte("lost"))
	if s.flush() == nil {
		t.Error("flush hides that the state is not on the disk")
	}
}

// TestSleepWhileItWakes: a node that is put to sleep at any moment of its
// start stops cleanly, and the next wake brings it back. The control connection
// must end before the node closes: Tailscale panics on a network map that it
// still applies when its sockets close.
func TestSleepWhileItWakes(t *testing.T) {
	c := tailtest.Control(t)
	for i := range 3 {
		tailtest.Computer(t, c, fmt.Sprintf("box%d", i))
	}
	n := device(t, c, filepath.Join(t.TempDir(), "tailnet"))
	n.cfg.Logf = func(format string, args ...any) {
		if strings.Contains(format, "did not stop cleanly") {
			t.Errorf(format, args...)
		}
	}
	if err := n.SignIn(); err != nil {
		t.Fatal(err)
	}
	until(t, n, "signed in", on)
	for i := range 60 {
		n.Sleep()
		n.Wake()
		time.Sleep(time.Duration(i%30) * 4 * time.Millisecond)
	}
	until(t, n, "awake at the end", on)
}

// TestAnotherKeyAsksForANewSignIn: a state file that the key does not open,
// such as one from a backup of another device, is no sign-in.
func TestAnotherKeyAsksForANewSignIn(t *testing.T) {
	dir := t.TempDir()
	s, err := openStore(dir, bytes.Repeat([]byte{1}, keySize))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.WriteState(joinedKey, []byte("yes")), s.flush()); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[byte]Phase{1: Asleep, 2: Off} {
		n := New(Config{Dir: dir, Key: func() ([]byte, error) { return bytes.Repeat([]byte{key}, keySize), nil }})
		if n.Status().Phase != want {
			t.Errorf("key %d: %+v, want %s", key, n.Status(), want)
		}
	}
}

// TestTheWayToAMachine: the device reaches a machine by its name, short and
// full, and by its address, over TCP and UDP. The machine cannot open a
// connection to the device. The list has the machine that runs tuios first.
func TestTheWayToAMachine(t *testing.T) {
	c := tailtest.Control(t)
	studio := tailtest.Computer(t, c, "studio")
	tailtest.Computer(t, c, "attic")
	ln, err := studio.Listen("tcp", ":7000")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(nc, nc) }()
		}
	}()
	ip, _ := studio.TailscaleIPs()
	pc, err := studio.ListenPacket("udp", net.JoinHostPort(ip.String(), "7000"))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		buf := make([]byte, 1500)
		for {
			k, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = pc.WriteTo(buf[:k], from)
		}
	}()
	trp, err := studio.Listen("tcp", ":7878")
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewUnstartedServer(nil)
	web.Listener = trp
	web.TLS = &tls.Config{NextProtos: []string{transport.ALPN}}
	web.StartTLS()
	t.Cleanup(web.Close)

	n := device(t, c, filepath.Join(t.TempDir(), "tailnet"))
	if _, err := n.DialContext(t.Context(), "tcp", "studio:7000"); err == nil {
		t.Fatal("a device that is not signed in opened a connection")
	}
	if err := n.SignIn(); err != nil {
		t.Fatal(err)
	}
	until(t, n, "signed in", on)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for _, host := range []string{"studio", "studio." + tailtest.Domain, ip.String()} {
		addr := net.JoinHostPort(host, "7000")
		nc, err := n.DialContext(ctx, "tcp", addr)
		if err != nil {
			t.Fatalf("%s: %v", addr, err)
		}
		echo(t, "tcp "+host, nc, nc)
		_ = nc.Close()
		up, to, err := n.ListenPacket(ctx, addr)
		if err != nil {
			t.Fatalf("%s: %v", addr, err)
		}
		_ = up.SetDeadline(time.Now().Add(20 * time.Second))
		echo(t, "udp "+host, writeTo{up, to}, readFrom{up})
		_ = up.Close()
	}

	own, _ := n.run.srv.TailscaleIPs()
	in, err := n.run.srv.Listen("tcp", ":7001")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	short, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	if nc, err := studio.Dial(short, "tcp", net.JoinHostPort(own.String(), "7001")); err == nil {
		_ = nc.Close()
		t.Error("a machine of the tailnet opened a connection to the device")
	}

	for _, node := range c.AllNodes() {
		node.Online = new(true)
		c.UpdateNode(node)
	}
	online := func() bool {
		st, err := n.peers(n.run)
		return err == nil && len(st.Peers()) == 2 && st.Peer[st.Peers()[0]].Online && st.Peer[st.Peers()[1]].Online
	}
	for end := time.Now().Add(30 * time.Second); !online() && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	list, err := n.Machines(ctx, 7878)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "studio" || !list[0].Tuios || list[1].Name != "attic" || list[1].Tuios {
		t.Errorf("the machines are %+v", list)
	}
}

type writeTo struct {
	net.PacketConn
	to net.Addr
}

func (w writeTo) Write(p []byte) (int, error) { return w.WriteTo(p, w.to) }

type readFrom struct{ net.PacketConn }

func (r readFrom) Read(p []byte) (int, error) {
	n, _, err := r.ReadFrom(p)
	return n, err
}

func echo(t *testing.T, what string, w io.Writer, r io.Reader) {
	t.Helper()
	if _, err := io.WriteString(w, "hello"); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(r, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("%s: %q, %v", what, buf, err)
	}
}

// TestInterfacesOfAndroid: the lines that the app's Android side writes give
// the interfaces, and a line that is broken is left out.
func TestInterfacesOfAndroid(t *testing.T) {
	got := parseInterfaces("wlan0 30 1500 true true false false true | 192.168.1.23/24 fe80::1c2b:3cff:fe4d:5e6f%wlan0/64\nbroken\nlo 1 65536 true false true false false | 127.0.0.1/8\n")
	if len(got) != 2 || got[0].Name != "wlan0" || got[0].Flags&net.FlagUp == 0 || len(got[0].AltAddrs) != 2 || got[1].Flags&net.FlagLoopback == 0 {
		t.Fatalf("the interfaces are %+v", got)
	}
}

// TestTheLogHidesKeys: no key and no sign-in page reaches the log.
func TestTheLogHidesKeys(t *testing.T) {
	for _, s := range []string{"use tskey-auth-abc123-def", "go to https://login.tailscale.com/a/1234abcd now", strings.Repeat("ab", 24)} {
		if got := clean(s); !strings.Contains(got, "[hidden]") || strings.Contains(got, "abc123") || strings.Contains(got, "1234abcd") {
			t.Errorf("%q gives %q", s, got)
		}
	}
}
