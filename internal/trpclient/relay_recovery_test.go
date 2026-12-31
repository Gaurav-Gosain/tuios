package trpclient

import (
	"context"
	"errors"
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
}

func (s *silentLink) Silence() <-chan struct{} { return s.quiet }

func TestRelaySilenceReachesSupervisor(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	c := &Client{ctx: ctx, reach: relayPaths{list: []reach.Relay{{URL: "https://relay.invalid"}}}}
	ln := &silentLink{quiet: make(chan struct{})}
	close(ln.quiet)
	if err := c.waitLost(ln, &control{&session.Control{}}, ""); !errors.Is(err, session.ErrPeerSilent) {
		t.Fatalf("silence with relay: %v", err)
	}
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
