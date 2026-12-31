//go:build !windows

package relay

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"net"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"tuios.dev/trp/frame"
)

func (r *testRelay) stuckGuest(t *testing.T, from string) net.Conn {
	t.Helper()
	d := net.Dialer{
		LocalAddr: &net.TCPAddr{IP: net.ParseIP(from)},
		Control: func(_, _ string, c syscall.RawConn) error {
			return c.Control(func(fd uintptr) { _ = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, 4096) })
		},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	up, err := upgrade(ctx, ClientConfig{URL: r.url, Pin: r.pin, Dial: d.DialContext})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = up.nc.Close() })
	_ = up.nc.SetDeadline(time.Time{})
	key := newKey(t)
	h := Hello{Node: NodeOf(key)}
	h.Sig = SignProof(key, up.url, up.binding)
	if err := frame.NewWriter(up.nc).WriteFrame(TypeHello, h.Append(nil)); err != nil {
		t.Fatal(err)
	}
	return up.nc
}

// TestRelayStrangersDoNotFillTheQueues lets one address open all the connections
// it may have, with keys that are not in the allow list. Each sends pings and
// reads no answer. The machines of the relay must not lose a packet.
func TestRelayStrangersDoNotFillTheQueues(t *testing.T) {
	home, machine := newKey(t), newKey(t)
	r := startRelay(t, nil, home, machine)
	h, c := r.mustDial(t, home, true), r.mustDial(t, machine, false)
	pings := bytes.Repeat(encodeFrame(TypePing, appendPing(nil, make([]byte, maxPingData))), 200)
	for range r.srv.limits.ConnsPerIP {
		nc := r.stuckGuest(t, "127.0.0.2")
		go func() {
			for {
				if _, err := nc.Write(pings); err != nil {
					return
				}
			}
		}()
	}
	const each, rounds = 10, 60
	var got atomic.Int64
	go func() {
		for ev := range h.Events() {
			if ev.Kind == EventPacket {
				got.Add(1)
			}
		}
	}()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	var most int64
	for range rounds {
		for range each {
			if err := c.Send(NodeOf(home), 0, make([]byte, 1200)); err != nil {
				t.Fatal(err)
			}
		}
		<-tick.C
		most = max(most, r.srv.Stats().QueuedBytes)
	}
	for end := time.Now().Add(time.Second); got.Load() < each*rounds && time.Now().Before(end); {
		<-tick.C
	}
	t.Logf("%d of %d packets came. The queues held at most %d of %d bytes", got.Load(), each*rounds, most, r.srv.limits.QueueBytes)
	if n := got.Load(); n < each*rounds {
		t.Fatalf("strangers cost the machines %d of %d packets", each*rounds-n, each*rounds)
	}
}

// TestRelayEndsStuckMachinesForRoom fills the queues with packets for machines
// that never read, and goes on with it. A machine that reads must still get its
// packets, long before the write to a stuck one times out.
func TestRelayEndsStuckMachinesForRoom(t *testing.T) {
	home, loud, quiet := newKey(t), newKey(t), newKey(t)
	stuck := []ed25519.PrivateKey{newKey(t), newKey(t), newKey(t), newKey(t)}
	r := startRelay(t, func(c *Config) {
		c.Limits.QueueBytes = 1 << 20
		c.Limits.BytesPerSecond, c.Limits.Burst = 1<<30, 1<<30
		c.Limits.FramesPerSecond = 1 << 20
	}, append([]ed25519.PrivateKey{home, loud, quiet}, stuck...)...)
	for _, k := range stuck {
		up := r.upgrade(t)
		defer func() { _ = up.nc.Close() }()
		hello := Hello{Node: NodeOf(k), Home: true}
		hello.Sig = SignProof(k, up.url, up.binding)
		if err := frame.NewWriter(up.nc).WriteFrame(TypeHello, hello.Append(nil)); err != nil {
			t.Fatal(err)
		}
	}
	within(t, "the stuck machines homed", func() bool { return r.srv.Stats().Homes == 4 })
	h, l, q := r.mustDial(t, home, true), r.mustDial(t, loud, false), r.mustDial(t, quiet, false)
	go func() {
		for i := 0; ; i++ {
			if l.Send(NodeOf(stuck[i%len(stuck)]), 0, make([]byte, 1300)) != nil {
				return
			}
		}
	}()
	within(t, "the queues are full", func() bool { return r.srv.Stats().QueuedBytes > 1<<20-maxWire })
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	end := time.After(8 * time.Second)
	for got := 0; got < 20; {
		select {
		case <-tick.C:
			if err := q.Send(NodeOf(home), 0, []byte("x")); err != nil {
				t.Fatal(err)
			}
		case ev := <-h.Events():
			if ev.Kind == EventPacket {
				got++
			}
		case <-end:
			t.Fatalf("%d of 20 packets came to a machine that reads", got)
		}
	}
}

// TestRelayEndsLoudGuests sends many pings from a node that is not in the allow
// list and has no ticket. The relay must end it early. A node of the allow list
// may send as much.
func TestRelayEndsLoudGuests(t *testing.T) {
	machine := newKey(t)
	r := startRelay(t, nil, machine)
	pings := bytes.Repeat(encodeFrame(TypePing, appendPing(nil, make([]byte, 8))), 4000)
	loud := func(key ed25519.PrivateKey) *Client {
		c := r.mustDial(t, key, false)
		c.wmu.Lock()
		defer c.wmu.Unlock()
		_, _ = c.nc.Write(pings)
		return c
	}
	select {
	case <-loud(newKey(t)).Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the relay kept a stranger that sent 4000 frames at once")
	}
	select {
	case <-loud(machine).Done():
		t.Fatal("the relay ended a machine that sent 4000 frames")
	case <-time.After(time.Second):
	}
}

// TestRelayTellsStrangersNothingAboutHomes asks for a machine that is connected
// and for one that is not. A stranger must get the same answer for both, and a
// machine of the relay must get the true one.
func TestRelayTellsStrangersNothingAboutHomes(t *testing.T) {
	here, away, machine := newKey(t), newKey(t), newKey(t)
	r := startRelay(t, nil, here, away, machine)
	r.mustDial(t, here, true)
	ask := func(c *Client) GoneReason {
		if err := c.Send(NodeOf(away), 0, []byte("x")); err != nil {
			t.Fatal(err)
		}
		return waitEvent(t, c, EventPeerGone).Reason
	}
	stranger := r.mustDial(t, newKey(t), false)
	if err := stranger.Send(NodeOf(here), 0, []byte("x")); err != nil {
		t.Fatal(err)
	}
	online := waitEvent(t, stranger, EventPeerGone).Reason
	if offline := ask(stranger); online != offline {
		t.Fatalf("a stranger learns who is connected: %q for a connected machine, %q for another", online, offline)
	}
	if got := ask(r.mustDial(t, machine, false)); got != GoneNotHomed {
		t.Fatalf("a machine of the relay got %q for a machine that is not connected, want %q", got, GoneNotHomed)
	}
}
