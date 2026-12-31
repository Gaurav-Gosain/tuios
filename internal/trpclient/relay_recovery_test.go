package trpclient

import (
	"context"
	"errors"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"tuios.dev/trp/reach"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"
)

type silentLink struct {
	countConn
	quiet chan struct{}
	addr  net.Addr
}

func (s *silentLink) Silence() <-chan struct{} { return s.quiet }

func (s *silentLink) RemoteAddr() net.Addr     { return s.addr }
func (s *silentLink) Context() context.Context { return context.Background() }

func TestSilenceEndsADirectLinkOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wait := func(addr net.Addr) error {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			c := &Client{ctx: ctx}
			ln := &silentLink{quiet: make(chan struct{}), addr: addr}
			close(ln.quiet)
			return c.waitLost(ln, &control{&session.Control{}}, "")
		}
		if err := wait(&net.UDPAddr{}); !errors.Is(err, session.ErrPeerSilent) {
			t.Errorf("a silent direct link: %v", err)
		}
		if err := wait(reach.NodeAddr{}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("a silent link through a relay: %v, want it to wait for the relay", err)
		}
	})
}

func TestRelayDialsAgainBeforeAStalledHandshakeEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		c := &Client{lostAt: start, reach: relayPaths{list: []reach.Relay{{URL: "https://relay.invalid"}}}}
		winner := &countConn{}
		conn, err := c.retryDirect(t.Context(), func(ctx context.Context) (transport.Conn, error) {
			if time.Since(start) < 5*time.Second {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return winner, nil
		})
		if err != nil || conn != winner || time.Since(start) > 5*time.Second+relayRetryGap {
			t.Fatalf("recovered at %s: %v", time.Since(start), err)
		}
	})
}

func TestDirectProbeReturnsToIdleSchedule(t *testing.T) {
	limit, gap := directProbe(true, 0)
	if limit+gap > time.Second {
		t.Fatal("slow recovery")
	}
	limit, gap = directProbe(false, gap)
	if limit != directDial || gap != directSoon {
		t.Fatal("continued rapid dials")
	}
	_, gap = directProbe(false, gap)
	if gap != 2*directSoon {
		t.Fatal("lost normal backoff")
	}
}

type movingLink struct {
	countConn
	ctx context.Context
}

func (l *movingLink) Context() context.Context { return l.ctx }

func TestRelayHandoffDoesNotDiscardAFreshKey(t *testing.T) {
	b := newTestBridge(t)
	old, stop := context.WithCancel(t.Context())
	b.conn = &movingLink{ctx: old}
	b.c.conn = &countConn{}
	stop()
	lane := &inputLane{log: session.NewInputLog(), opening: true}
	b.inputs["p"] = lane
	b.input("p", []byte("y"))
	pending := lane.log.Unacked()
	if len(pending) != 1 || string(pending[0].Data) != "y" || len(b.queue) != 0 {
		t.Fatalf("during handoff got %+v and %d notices", pending, len(b.queue))
	}
}

func TestWatchDirectStopsOnClosedSilence(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := &Client{ctx: ctx, opts: Options{Once: true}}
	ln := &silentLink{quiet: make(chan struct{}), addr: &net.UDPAddr{}}
	close(ln.quiet)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.watchDirect(ln)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watchDirect kept retrying a closed silence channel")
	}
}

type closingLink struct {
	countConn
	closed bool
}

func (l *closingLink) CloseWithError(uint64, string) error {
	l.closed = true
	return nil
}

func TestMoveDuringCloseRejectsNewConnection(t *testing.T) {
	from, to := &countConn{}, &closingLink{}
	c := &Client{conn: from, err: ErrClosed, opts: Options{Token: []byte("test")}}
	err := c.move(t.Context(), from, to)
	if !errors.Is(err, ErrClosed) || !to.closed || to.opened.Load() != 0 {
		t.Fatalf("move during close: err=%v closed=%v opened=%d", err, to.closed, to.opened.Load())
	}
}
