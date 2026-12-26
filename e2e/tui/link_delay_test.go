package tuie2e

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

type delayLink struct {
	rtt        time.Duration
	noLoss     bool
	resume     atomic.Pointer[time.Time]
	sent, lost atomic.Int64
}

type delayedWrite struct {
	at   time.Time
	data []byte
}

func (l *delayLink) forward(src io.Reader, dst io.Writer, down, reliable bool) {
	seed := uint64(1)
	if down {
		seed++
	}
	rng := rand.New(rand.NewPCG(42, seed))
	queue := make(chan delayedWrite, 512)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for w := range queue {
			<-time.After(time.Until(w.at))
			if end := l.resume.Load(); end != nil {
				<-time.After(time.Until(*end))
			}
			if _, err := dst.Write(w.data); err != nil {
				return
			}
		}
	}()
	defer func() { close(queue); <-done }()
	size := 65536
	if reliable {
		size = 1400
	}
	buf := make([]byte, size)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			at := time.Now().Add(l.rtt/2 + time.Duration(rng.Int64N(int64(l.rtt/10))) - l.rtt/20)
			l.sent.Add(1)
			if rng.IntN(100) == 0 && !l.noLoss {
				l.lost.Add(1)
				if !reliable {
					continue
				}
				at = at.Add(l.rtt)
			}
			select {
			case queue <- delayedWrite{at, bytes.Clone(buf[:n])}:
			case <-done:
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (l *delayLink) udp(t *testing.T, port int) int {
	loopback := net.IPv4(127, 0, 0, 1)
	in, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopback})
	if err != nil {
		t.Fatal(err)
	}
	out, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: loopback, Port: port})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = out.Close() })
	peer := &delayPeer{UDPConn: in}
	go l.forward(peer, out, false, false)
	go l.forward(out, peer, true, false)
	return in.LocalAddr().(*net.UDPAddr).Port
}

type delayPeer struct {
	*net.UDPConn
	addr atomic.Pointer[net.UDPAddr]
}

func (p *delayPeer) Read(b []byte) (int, error) {
	n, a, err := p.ReadFromUDP(b)
	if err == nil {
		p.addr.Store(a)
	}
	return n, err
}
func (p *delayPeer) Write(b []byte) (int, error) {
	return p.WriteToUDP(b, p.addr.Load())
}

func (l *delayLink) pipe(t *testing.T, near, far string) string {
	relay := startSSHRelay(t)
	dir, err := os.MkdirTemp("", "lag")
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close(); _ = os.RemoveAll(dir) })
	go func() {
		for {
			a, err := ln.Accept()
			if err != nil {
				return
			}
			b, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: relay, Net: "unix"})
			if err != nil {
				_ = a.Close()
				return
			}
			go func() {
				defer func() { _ = a.Close() }()
				defer func() { _ = b.Close() }()
				go func() {
					l.forward(a, b, false, true)
					_ = b.CloseWrite()
				}()
				l.forward(b, a, true, true)
			}()
		}
	}()
	run := fmt.Sprintf("TUIOS_E2E_RELAY_CMD=\"$*\" exec env %s=%s %s -test.run='^$'", relaySockEnv, posixQuote(sock), posixQuote(testBinary(t)))
	return writeFakeSSHCommand(t, near, far, run)
}
