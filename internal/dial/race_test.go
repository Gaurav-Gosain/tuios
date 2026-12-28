package dial

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

// TestRaceTriesTheNextAddress: the first address that works wins, a failure
// starts the next one at once, a slow address does not hold the others back,
// and a late winner is dropped.
func TestRaceTriesTheNextAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var dropped []string
		took := map[string]time.Duration{"slow": 2 * time.Second, "good": 100 * time.Millisecond}
		try := func(_ context.Context, addr string) (string, error) {
			time.Sleep(took[addr])
			if addr == "dead" {
				return "", errors.New("no such host")
			}
			return addr, nil
		}
		start := time.Now()
		v, addr, err := Race(t.Context(), []string{"dead", "slow", "good"}, Stagger, try, func(s string) { dropped = append(dropped, s) })
		if err != nil || v != "good" || addr != "good" {
			t.Fatalf("Race gave %q at %q, %v", v, addr, err)
		}
		if got, want := time.Since(start), Stagger+100*time.Millisecond; got != want {
			t.Errorf("Race took %v, want %v", got, want)
		}
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if len(dropped) != 1 || dropped[0] != "slow" {
			t.Errorf("dropped %v, want the late slow one", dropped)
		}
	})
}

// TestRaceNamesEveryAddress: when all addresses fail, the error has the
// reason of each one.
func TestRaceNamesEveryAddress(t *testing.T) {
	_, _, err := Race(t.Context(), []string{"a:1", "b:2"}, Stagger, func(context.Context, string) (int, error) {
		return 0, errors.New("off")
	}, func(int) {})
	if err == nil || !strings.Contains(err.Error(), "a:1: off") || !strings.Contains(err.Error(), "b:2: off") {
		t.Fatalf("error %v", err)
	}
}

// TestFaultOf: the words of a failure follow what the addresses said.
func TestFaultOf(t *testing.T) {
	dns := &AddrError{"m.ts.net:22", &net.DNSError{Err: "no such host", Name: "m.ts.net"}}
	refused := &AddrError{"192.0.2.7:22", &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}}
	stranger := &AddrError{"192.0.2.8:22", ErrHostKeyChanged}
	auth := &AddrError{"192.0.2.9:22", errors.New("ssh: unable to authenticate, attempted methods [none publickey]")}
	for _, c := range []struct {
		err  error
		want Fault
	}{
		{nil, ""},
		{errors.New("other"), ""},
		{errors.Join(dns, &AddrError{"192.0.2.7:22", context.DeadlineExceeded}), FaultUnreachable},
		{errors.Join(dns, refused), FaultRefused},
		{errors.Join(dns, refused, stranger), FaultHostKey},
		{errors.Join(dns, stranger, auth), FaultAuth},
		{fmt.Errorf("dial: %w", session.ErrRefused), FaultAuth},
		{fmt.Errorf("dial: %w", transport.ErrPinMismatch), FaultHostKey},
		{&HelloError{&daemonclient.ProtocolMismatchError{ClientProtocol: 1, DaemonProtocol: 2}}, FaultVersion},
		{&HelloError{context.DeadlineExceeded}, FaultNoTuios},
		{fmt.Errorf("list: %w", daemonclient.ErrNoHello), FaultNoTuios},
		{fmt.Errorf("list: %w", &federation.UnreachableError{Host: "computer", Status: federation.StatusNoDaemon}), FaultNoDaemon},
		{&federation.UnreachableError{Host: "computer", Status: federation.StatusNoBinary}, FaultNoProgram},
		{&federation.UnreachableError{Host: "computer", Status: federation.StatusIncompatible}, FaultVersion},
		{&federation.UnreachableError{Host: "computer", Status: federation.StatusUnreachable}, ""},
	} {
		if got := FaultOf(c.err); got != c.want {
			t.Errorf("FaultOf(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}

// TestOnTailnet: a MagicDNS name and an address of the shared range are on a
// tailnet, a home address is not.
func TestOnTailnet(t *testing.T) {
	for addr, want := range map[string]bool{
		"m.example.ts.net:22": true, "100.101.1.2:22": true, "100.64.0.1": true,
		"192.168.1.20:22": false, "100.128.0.1:22": false, "m.local:22": false,
	} {
		if OnTailnet(addr) != want {
			t.Errorf("OnTailnet(%s) = %v", addr, !want)
		}
	}
}

func signer(t *testing.T) ssh.Signer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func sshServer(t *testing.T, hostKey ssh.Signer) string {
	t.Helper()
	conf := &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
		return &ssh.Permissions{}, nil
	}}
	conf.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				sc, chans, reqs, err := ssh.NewServerConn(nc, conf)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for c := range chans {
					_ = c.Reject(ssh.Prohibited, "test")
				}
				_ = sc.Close()
			}()
		}
	}()
	return ln.Addr().String()
}

func deadAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

// TestSignInChecksTheHostKeyOnEachAddress: a machine with another host key at
// one of the addresses loses, and the computer at the next address wins.
// Alone, the other machine is refused as a changed host key.
func TestSignInChecksTheHostKeyOnEachAddress(t *testing.T) {
	right := signer(t)
	cfg := &SSHConfig{Key: signer(t), User: "me", HostKey: string(ssh.MarshalAuthorizedKey(right.PublicKey())), KnownHostFile: filepath.Join(t.TempDir(), "k")}
	stranger, computer := sshServer(t, signer(t)), sshServer(t, right)
	try := func(ctx context.Context, addr string) (*ssh.Client, error) { return signIn(ctx, cfg, addr) }
	drop := func(c *ssh.Client) { _ = c.Close() }

	c, addr, err := Race(t.Context(), []string{deadAddr(t), stranger, computer}, Stagger, try, drop)
	if err != nil || addr != computer {
		t.Fatalf("Race gave %q, %v, want %q", addr, err, computer)
	}
	_ = c.Close()

	if _, _, err := Race(t.Context(), []string{stranger}, Stagger, try, drop); FaultOf(err) != FaultHostKey {
		t.Fatalf("the other machine gave %v, want a changed host key", err)
	}
}

// TestLinkTriesTheLastGoodAddressFirst: the address of a connection that
// worked moves to the front, and a failure keeps the order.
func TestLinkTriesTheLastGoodAddressFirst(t *testing.T) {
	w := &way{addrs: []string{"a:22", "b:22", "c:22"}}
	w.note("b:22", nil)
	if got := strings.Join(w.order(), " "); got != "b:22 a:22 c:22" {
		t.Errorf("order %s", got)
	}
	w.note("", errors.New("off"))
	if got := strings.Join(w.order(), " "); got != "b:22 a:22 c:22" || w.used != "" {
		t.Errorf("after a failure: order %s, used %q", got, w.used)
	}
}
