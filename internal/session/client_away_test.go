package session

import (
	"bufio"
	"bytes"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

type awayMeterConn struct {
	net.Conn
	rBytes *atomic.Int64
}

func (c *awayMeterConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 && c.rBytes != nil {
		c.rBytes.Add(int64(n))
	}
	return n, err
}

func dialAwayTestClient(t *testing.T, sp, sessName string, features []string) (net.Conn, *bufio.Reader, *atomic.Int64) {
	t.Helper()
	raw, err := net.DialTimeout("unix", sp, 3*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	var rxBytes atomic.Int64
	cc := &awayMeterConn{Conn: raw, rBytes: &rxBytes}
	br := bufio.NewReaderSize(cc, 64<<10)

	send := func(mt MessageType, payload any) {
		m, err := NewMessage(mt, payload)
		if err != nil {
			t.Fatalf("NewMessage(%v): %v", mt, err)
		}
		if err := WriteMessage(cc, m); err != nil {
			t.Fatalf("WriteMessage(%v): %v", mt, err)
		}
	}
	send(MsgHello, &HelloPayload{
		Version:     "test",
		Protocol:    ProtocolVersion,
		Features:    features,
		ListingPush: true,
	})
	if _, err := ReadMessage(br); err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	send(MsgAttach, &AttachPayload{SessionName: sessName, Width: 120, Height: 40})
	if _, err := ReadMessage(br); err != nil {
		t.Fatalf("read attached: %v", err)
	}
	return cc, br, &rxBytes
}

func TestAwayClientSuppressesPTYAndBroadcastsAndResyncsOnReturn(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, err := d.manager.CreateSession("work", &SessionConfig{}, 120, 40)
	if err != nil {
		t.Fatal(err)
	}
	stopSessionSaver(sess)
	w, err := sess.AddDaemonWindow("p0", nil)
	if err != nil {
		t.Fatal(err)
	}
	pty := sess.GetPTY(w.PTYID)

	cc, br, rxBytes := dialAwayTestClient(t, sp, "work", []string{
		string(FeatureClientAway),
		string(FeaturePTYFrames),
		string(FeatureRemoteHistory),
	})
	send := func(mt MessageType, payload any) {
		m, err := NewMessage(mt, payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := WriteMessage(cc, m); err != nil {
			t.Fatal(err)
		}
	}
	send(MsgSubscribePTY, &SubscribePTYPayload{PTYID: w.PTYID, Frames: true})

	var ptyOut, ptyFrames, stateSyncs, hostsChanged, sessChanged atomic.Int64
	gotFrameCh := make(chan struct{}, 16)
	gotLiveOutCh := make(chan []byte, 64)
	go func() {
		for {
			m, err := ReadMessage(br)
			if err != nil {
				return
			}
			switch m.Type {
			case MsgPTYOutput:
				ptyOut.Add(1)
				if _, data, err := ParseBinaryPTYMessage(m.Payload); err == nil {
					select {
					case gotLiveOutCh <- append([]byte(nil), data...):
					default:
					}
				}
			case MsgPTYFrame:
				ptyFrames.Add(1)
				select {
				case gotFrameCh <- struct{}{}:
				default:
				}
			case MsgStateSync:
				stateSyncs.Add(1)
			case MsgHostsChanged:
				hostsChanged.Add(1)
			case MsgSessionsChanged:
				sessChanged.Add(1)
			}
		}
	}()
	time.Sleep(100 * time.Millisecond)

	// Mark client away.
	send(MsgClientAway, &ClientAwayPayload{Away: true})
	time.Sleep(100 * time.Millisecond)

	rx0 := rxBytes.Load()
	po0, pf0 := ptyOut.Load(), ptyFrames.Load()
	ss0, hc0, sc0 := stateSyncs.Load(), hostsChanged.Load(), sessChanged.Load()

	// Feed 200 KiB of PTY output plus 10 state syncs, 5 host changes, and 2 session listing pushes.
	chunk := bytes.Repeat([]byte("A"), 200)
	for i := range 1000 {
		pty.feedReads(chunk)
		if i%100 == 0 {
			d.broadcastStateSync(sess.ID, sess.GetState(), "update", "")
		}
	}
	for range 5 {
		d.broadcastHostsChanged(federation.TableChange{}, []string{"mac"})
	}
	d.broadcastSessionsChanged()
	d.broadcastSessionsChanged()
	time.Sleep(200 * time.Millisecond)

	if got := rxBytes.Load() - rx0; got != 0 {
		t.Fatalf("away client received %d bytes (pty=%d frames=%d stateSync=%d hosts=%d sessions=%d), want 0",
			got, ptyOut.Load()-po0, ptyFrames.Load()-pf0, stateSyncs.Load()-ss0, hostsChanged.Load()-hc0, sessChanged.Load()-sc0)
	}

	// Client returns: must receive exactly 1 resync PTYFrame + 1 StateSync + 1 HostsChanged + 1 SessionsChanged.
	send(MsgClientAway, &ClientAwayPayload{Away: false})
	select {
	case <-gotFrameCh:
	case <-time.After(3 * time.Second):
		t.Fatal("returning client did not receive resync MsgPTYFrame")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if stateSyncs.Load()-ss0 == 1 && hostsChanged.Load()-hc0 == 1 && sessChanged.Load()-sc0 == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := stateSyncs.Load() - ss0; got != 1 {
		t.Fatalf("StateSync after return = %d, want 1", got)
	}
	if got := hostsChanged.Load() - hc0; got != 1 {
		t.Fatalf("HostsChanged after return = %d, want 1", got)
	}
	if got := sessChanged.Load() - sc0; got != 1 {
		t.Fatalf("SessionsChanged after return = %d, want 1", got)
	}
	if got := ptyFrames.Load() - pf0; got != 1 {
		t.Fatalf("PTYFrame after return = %d, want 1", got)
	}

	// Live PTY output resumes normally after return.
	pty.feedReads([]byte("LIVE_AFTER_RETURN"))
	found := false
	timeout := time.After(3 * time.Second)
	for !found {
		select {
		case data := <-gotLiveOutCh:
			if bytes.Contains(data, []byte("LIVE_AFTER_RETURN")) {
				found = true
			}
		case <-timeout:
			t.Fatal("live PTY output did not resume after away=false")
		}
	}
}

func TestAwayClientNoDirtyFlushWhenNothingChanged(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, err := d.manager.CreateSession("idle", &SessionConfig{}, 120, 40)
	if err != nil {
		t.Fatal(err)
	}
	stopSessionSaver(sess)
	w, err := sess.AddDaemonWindow("p0", nil)
	if err != nil {
		t.Fatal(err)
	}

	cc, br, rxBytes := dialAwayTestClient(t, sp, "idle", []string{
		string(FeatureClientAway),
		string(FeaturePTYFrames),
		string(FeatureRemoteHistory),
	})
	send := func(mt MessageType, payload any) {
		m, err := NewMessage(mt, payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := WriteMessage(cc, m); err != nil {
			t.Fatal(err)
		}
	}
	send(MsgSubscribePTY, &SubscribePTYPayload{PTYID: w.PTYID, Frames: true})
	go func() {
		for {
			if _, err := ReadMessage(br); err != nil {
				return
			}
		}
	}()
	time.Sleep(150 * time.Millisecond)

	send(MsgClientAway, &ClientAwayPayload{Away: true})
	time.Sleep(100 * time.Millisecond)
	rx0 := rxBytes.Load()
	send(MsgClientAway, &ClientAwayPayload{Away: false})
	time.Sleep(200 * time.Millisecond)

	if got := rxBytes.Load() - rx0; got != 0 {
		t.Fatalf("returning idle away client received %d unexpected bytes, want 0", got)
	}
}

func TestAwayClientUnsubscribeWhileAwayExitsCleanly(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, err := d.manager.CreateSession("unsub", &SessionConfig{}, 120, 40)
	if err != nil {
		t.Fatal(err)
	}
	stopSessionSaver(sess)
	w, err := sess.AddDaemonWindow("p0", nil)
	if err != nil {
		t.Fatal(err)
	}
	pty := sess.GetPTY(w.PTYID)

	cc, br, _ := dialAwayTestClient(t, sp, "unsub", []string{
		string(FeatureClientAway),
		string(FeaturePTYFrames),
		string(FeatureRemoteHistory),
	})
	send := func(mt MessageType, payload any) {
		m, err := NewMessage(mt, payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := WriteMessage(cc, m); err != nil {
			t.Fatal(err)
		}
	}
	send(MsgSubscribePTY, &SubscribePTYPayload{PTYID: w.PTYID, Frames: true})
	go func() {
		for {
			if _, err := ReadMessage(br); err != nil {
				return
			}
		}
	}()
	time.Sleep(100 * time.Millisecond)

	send(MsgClientAway, &ClientAwayPayload{Away: true})
	time.Sleep(100 * time.Millisecond)
	pty.feedReads(bytes.Repeat([]byte("X"), 1024))
	send(MsgUnsubscribePTY, &UnsubscribePTYPayload{PTYID: w.PTYID})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if pty.subscriberCount.Load() == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("subscriber still attached after unsubscribe while away: count=%d", pty.subscriberCount.Load())
}
