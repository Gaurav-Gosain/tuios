// Package tailtest runs a private tailnet on this machine for tests: a control
// server, a relay, and computers that pass connections on to a server of the
// test. Nothing leaves the machine.
package tailtest

import (
	"context"
	"io"
	"net"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"tailscale.com/net/netns"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"
	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"
	"tailscale.com/types/logger"
)

// Domain is the name of the tailnet.
const Domain = "example.ts.net"

// Control starts a control server and a relay.
func Control(t testing.TB) *testcontrol.Server {
	t.Helper()
	return ControlAt(t, "127.0.0.1")
}

// ControlAt is Control on another address of this machine.
func ControlAt(t testing.TB, ip string) *testcontrol.Server {
	t.Helper()
	netns.SetEnabled(false)
	t.Cleanup(func() { netns.SetEnabled(true) })
	c := &testcontrol.Server{
		DERPMap:        integration.RunDERPAndSTUN(t, logger.Discard, ip),
		DNSConfig:      &tailcfg.DNSConfig{Proxied: true},
		MagicDNSDomain: Domain,
		Logf:           logger.Discard,
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Fatal(err)
	}
	c.HTTPTestServer = httptest.NewUnstartedServer(c)
	_ = c.HTTPTestServer.Listener.Close()
	c.HTTPTestServer.Listener = ln
	c.HTTPTestServer.Start()
	t.Cleanup(c.HTTPTestServer.Close)
	return c
}

// Computer adds a computer to the tailnet.
func Computer(t testing.TB, c *testcontrol.Server, name string) *tsnet.Server {
	t.Helper()
	s := &tsnet.Server{Dir: t.TempDir(), Hostname: name, ControlURL: c.HTTPTestServer.URL, Logf: logger.Discard, UserLogf: logger.Discard}
	t.Cleanup(func() { _ = s.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := s.Up(ctx); err != nil {
		t.Fatal(err)
	}
	return s
}

// Pass passes the TCP and UDP connections to port of the computer s on to a
// server of the test.
func Pass(t testing.TB, s *tsnet.Server, port int, to string) {
	t.Helper()
	ln, err := s.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	ip, _ := s.TailscaleIPs()
	pc, err := s.ListenPacket("udp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(Forward(ln, pc, to, Line{}))
}

// Line is a bad network: it holds each UDP packet back for Delay, and loses
// one of each Lose packets.
type Line struct {
	Delay time.Duration
	Lose  int
}

type late struct {
	at time.Time
	b  []byte
}

func (l Line) queue(send func([]byte)) (put func([]byte), stop func()) {
	if l == (Line{}) {
		return send, func() {}
	}
	ch := make(chan late, 4096)
	go func() {
		for p := range ch {
			time.Sleep(time.Until(p.at))
			send(p.b)
		}
	}()
	n := 0
	var mu sync.Mutex
	closed := false
	return func(b []byte) {
			mu.Lock()
			defer mu.Unlock()
			n++
			if closed || l.Lose > 0 && n%l.Lose == 0 {
				return
			}
			select {
			case ch <- late{time.Now().Add(l.Delay), append([]byte(nil), b...)}:
			default:
			}
		}, func() {
			mu.Lock()
			defer mu.Unlock()
			if !closed {
				closed = true
				close(ch)
			}
		}
}

// Forward passes what comes to ln and pc on to the server at to, over line.
// stop closes both and each connection.
func Forward(ln net.Listener, pc net.PacketConn, to string, line Line) (stop func()) {
	var mu sync.Mutex
	open := map[io.Closer]struct{}{}
	closed := false
	keep := func(c io.Closer) bool {
		mu.Lock()
		defer mu.Unlock()
		if closed {
			_ = c.Close()
			return false
		}
		open[c] = struct{}{}
		return true
	}
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", to)
			if err != nil {
				_ = in.Close()
				continue
			}
			if !keep(in) || !keep(out) {
				return
			}
			pipe := func(a, b net.Conn) {
				_, _ = io.Copy(a, b)
				_ = a.Close()
			}
			go pipe(in, out)
			go pipe(out, in)
		}
	}()
	go func() {
		puts := map[string]func([]byte){}
		buf := make([]byte, 2048)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			put := puts[from.String()]
			if put == nil {
				out, err := net.Dial("udp", to)
				if err != nil {
					continue
				}
				if !keep(out) {
					return
				}
				put, _ = line.queue(func(b []byte) { _, _ = out.Write(b) })
				puts[from.String()] = put
				back, _ := line.queue(func(b []byte) { _, _ = pc.WriteTo(b, from) })
				go func() {
					b := make([]byte, 2048)
					for {
						n, err := out.Read(b)
						if err != nil {
							return
						}
						back(b[:n])
					}
				}()
			}
			put(buf[:n])
		}
	}()
	return func() {
		_ = ln.Close()
		_ = pc.Close()
		mu.Lock()
		defer mu.Unlock()
		closed = true
		for c := range open {
			_ = c.Close()
		}
	}
}
