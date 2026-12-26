package trpserver

import (
	"context"
	"net"
	"testing"
	"time"

	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestAwayLinkReconnectRaceNeverLeavesClientAway verifies that when a link
// comes back (new linkConn connects) and the old linkConn's disconnect runs
// late, neither window (attachment) of the clientSession is wrongly marked
// away on the daemon.
func TestAwayLinkReconnectRaceNeverLeavesClientAway(t *testing.T) {
	makeAttachment := func(id uint64) (*attachment, net.Conn) {
		clientEnd, daemonEnd := net.Pipe()
		t.Cleanup(func() {
			_ = clientEnd.Close()
			_ = daemonEnd.Close()
		})
		ctx, end := context.WithCancel(context.Background())
		t.Cleanup(end)
		a := &attachment{
			id:     id,
			daemon: &daemonConn{conn: clientEnd},
			ctx:    ctx,
			end:    end,
			awayOK: true,
		}
		return a, daemonEnd
	}

	a1, d1 := makeAttachment(1)
	a2, d2 := makeAttachment(2)

	readAway := func(c net.Conn, timeout time.Duration) (bool, bool) {
		_ = c.SetReadDeadline(time.Now().Add(timeout))
		m, err := tuiosession.ReadMessage(c)
		if err != nil {
			return false, false
		}
		if m.Type != tuiosession.MsgClientAway {
			t.Fatalf("got message type %v, want MsgClientAway", m.Type)
		}
		var p tuiosession.ClientAwayPayload
		if err := m.ParsePayload(&p); err != nil {
			t.Fatalf("parse ClientAway: %v", err)
		}
		return p.Away, true
	}

	lc1 := &linkConn{ctx: context.Background()}
	lc2 := &linkConn{ctx: context.Background()}
	lc3 := &linkConn{ctx: context.Background()}

	// Both windows connect on lc1.
	a1.connected(lc1)
	a2.connected(lc1)

	// Link switches to lc2 BEFORE lc1's disconnect callback runs.
	a1.connected(lc2)
	a2.connected(lc2)

	// Late disconnect of old lc1 MUST NOT mark either window away.
	a1.disconnected(lc1)
	a2.disconnected(lc1)

	if away, ok := readAway(d1, 50*time.Millisecond); ok {
		t.Fatalf("window 1 unexpectedly sent MsgClientAway{Away:%v} after stale lc1 disconnect", away)
	}
	if away, ok := readAway(d2, 50*time.Millisecond); ok {
		t.Fatalf("window 2 unexpectedly sent MsgClientAway{Away:%v} after stale lc1 disconnect", away)
	}

	// Genuine disconnect of active lc2 marks both windows away.
	go a1.disconnected(lc2)
	go a2.disconnected(lc2)
	if away, ok := readAway(d1, time.Second); !ok || !away {
		t.Fatalf("window 1 after lc2 disconnect = (%v, %v), want (true, true)", away, ok)
	}
	if away, ok := readAway(d2, time.Second); !ok || !away {
		t.Fatalf("window 2 after lc2 disconnect = (%v, %v), want (true, true)", away, ok)
	}

	// Reconnect on lc3 immediately clears away on both windows.
	go a1.connected(lc3)
	go a2.connected(lc3)
	if away, ok := readAway(d1, time.Second); !ok || away {
		t.Fatalf("window 1 after lc3 reconnect = (%v, %v), want (false, true)", away, ok)
	}
	if away, ok := readAway(d2, time.Second); !ok || away {
		t.Fatalf("window 2 after lc3 reconnect = (%v, %v), want (false, true)", away, ok)
	}
}
