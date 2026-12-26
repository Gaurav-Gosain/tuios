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

func awayStopsOutput() bool { return featureOn(FeaturePTYFrames) }

// TestAwayClientSuppressesPTYAndBroadcastsAndResyncsOnReturn checks what a
// client gets while it is away and when it returns. The daemon stops the
// output of a pane only when it can replace it with a frame on return, and
// frames need an engine that numbers its history. With another engine the
// client gets all the output, so that no line is lost. The broadcasts stop
// with both.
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

	var ptyOut, ptyBytes, ptyFrames, stateSyncs, hostsChanged, sessChanged atomic.Int64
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
					ptyBytes.Add(int64(len(data)))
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

	send(MsgClientAway, &ClientAwayPayload{Away: true})
	time.Sleep(100 * time.Millisecond)

	rx0 := rxBytes.Load()
	po0, pb0, pf0 := ptyOut.Load(), ptyBytes.Load(), ptyFrames.Load()
	ss0, hc0, sc0 := stateSyncs.Load(), hostsChanged.Load(), sessChanged.Load()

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

	wantFrames := int64(1)
	if !awayStopsOutput() {
		wantFrames = 0
		if got := ptyBytes.Load() - pb0; got != 200_000 {
			t.Fatalf("away client of a pane without frames received %d bytes of output, want all 200000", got)
		}
		if ss, hc, sc := stateSyncs.Load()-ss0, hostsChanged.Load()-hc0, sessChanged.Load()-sc0; ss+hc+sc != 0 {
			t.Fatalf("away client received broadcasts (stateSync=%d hosts=%d sessions=%d), want 0", ss, hc, sc)
		}
		for len(gotLiveOutCh) > 0 {
			<-gotLiveOutCh
		}
	} else if got := rxBytes.Load() - rx0; got != 0 {
		t.Fatalf("away client received %d bytes (pty=%d frames=%d stateSync=%d hosts=%d sessions=%d), want 0",
			got, ptyOut.Load()-po0, ptyFrames.Load()-pf0, stateSyncs.Load()-ss0, hostsChanged.Load()-hc0, sessChanged.Load()-sc0)
	}

	send(MsgClientAway, &ClientAwayPayload{Away: false})
	if awayStopsOutput() {
		select {
		case <-gotFrameCh:
		case <-time.After(3 * time.Second):
			t.Fatal("returning client did not receive resync MsgPTYFrame")
		}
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
	if got := ptyFrames.Load() - pf0; got != wantFrames {
		t.Fatalf("PTYFrame after return = %d, want %d", got, wantFrames)
	}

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

func feedPTYWithVT(p *PTY, data []byte) {
	p.outputMu.Lock()
	seq := p.appendToBuffer(data)
	p.outputMu.Unlock()
	p.terminalMu.Lock()
	if p.terminal != nil {
		_, _ = p.terminal.Write(data)
		p.vtSeq = seq
	}
	p.terminalMu.Unlock()
	p.broadcast(ptyChunk{data: data}, seq)
}

func awayScreenContains(t *testing.T, st *TerminalState, needle string) bool {
	t.Helper()
	if st == nil {
		return false
	}
	if st.Packed() {
		if err := st.Unpack(); err != nil {
			t.Fatalf("unpack frame state: %v", err)
		}
	}
	var b bytes.Buffer
	for _, row := range st.Screen {
		for _, c := range row {
			b.WriteString(c.Content)
		}
		b.WriteByte('\n')
	}
	return bytes.Contains(b.Bytes(), []byte(needle))
}

func awayOutputHas(out <-chan []byte, needle string) bool {
	var got []byte
	deadline := time.After(3 * time.Second)
	for !bytes.Contains(got, []byte(needle)) {
		select {
		case data := <-out:
			got = append(got, data...)
		case <-deadline:
			return false
		}
	}
	return true
}

// TestAwayClearedOnLiveInteractionNeverShowsOldScreen ensures a client wrongly
// held in away=true (e.g., a tablet with the keyboard open or a link whose
// away=false raced) immediately clears away on live input or focus-in, receives
// a fresh MsgPTYFrame with the current screen and any dirty StateSync, and
// resumes live output. With an engine that has no frames, the output arrives
// while the client is away, so its screen is never old.
func TestAwayClearedOnLiveInteractionNeverShowsOldScreen(t *testing.T) {
	for _, tc := range []struct {
		name string
		wake func(cc net.Conn, send func(MessageType, any), ptyID string)
	}{
		{
			name: "tablet keyboard MsgInput",
			wake: func(cc net.Conn, _ func(MessageType, any), ptyID string) {
				if err := WritePTYInput(cc, ptyID, []byte(" ")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "window MsgClientFocus true",
			wake: func(_ net.Conn, send func(MessageType, any), _ string) {
				send(MsgClientFocus, &ClientFocusPayload{Focused: true})
			},
		},
		{
			name: "MsgClientActivity",
			wake: func(_ net.Conn, send func(MessageType, any), _ string) {
				send(MsgClientActivity, nil)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, sp := startTestDaemon(t)
			sess, err := d.manager.CreateSession("tablet", &SessionConfig{}, 120, 40)
			if err != nil {
				t.Fatal(err)
			}
			stopSessionSaver(sess)
			w, err := sess.AddDaemonWindow("p0", nil)
			if err != nil {
				t.Fatal(err)
			}
			pty := sess.GetPTY(w.PTYID)

			cc, br, rxBytes := dialAwayTestClient(t, sp, "tablet", []string{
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

			gotFrame := make(chan *TerminalState, 8)
			gotStateSync := make(chan struct{}, 8)
			gotLive := make(chan []byte, 64)
			go func() {
				for {
					m, err := ReadMessage(br)
					if err != nil {
						return
					}
					switch m.Type {
					case MsgPTYFrame:
						var fp PTYFramePayload
						if m.ParsePayload(&fp) == nil {
							select {
							case gotFrame <- fp.State:
							default:
							}
						}
					case MsgStateSync:
						select {
						case gotStateSync <- struct{}{}:
						default:
						}
					case MsgPTYOutput:
						if _, data, err := ParseBinaryPTYMessage(m.Payload); err == nil {
							select {
							case gotLive <- append([]byte(nil), data...):
							default:
							}
						}
					}
				}
			}()
			time.Sleep(100 * time.Millisecond)

			send(MsgClientAway, &ClientAwayPayload{Away: true})
			time.Sleep(100 * time.Millisecond)
			rx0 := rxBytes.Load()
			feedPTYWithVT(pty, []byte("\x1b[HFRESH_SCREEN_MARKER"))
			d.broadcastStateSync(sess.ID, sess.GetState(), "update", "")
			time.Sleep(150 * time.Millisecond)
			if !awayStopsOutput() {
				if !awayOutputHas(gotLive, "FRESH_SCREEN_MARKER") {
					t.Fatal("the output of a pane without frames did not arrive while away")
				}
				if len(gotStateSync) != 0 {
					t.Fatal("a StateSync arrived while away")
				}
			} else if got := rxBytes.Load() - rx0; got != 0 {
				t.Fatalf("while away received %d bytes, want 0", got)
			}

			tc.wake(cc, send, w.PTYID)

			if awayStopsOutput() {
				select {
				case st := <-gotFrame:
					if !awayScreenContains(t, st, "FRESH_SCREEN_MARKER") {
						t.Fatalf("resync MsgPTYFrame missing FRESH_SCREEN_MARKER (state=%v)", st != nil)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("live interaction did not trigger fresh MsgPTYFrame resync")
				}
			}
			select {
			case <-gotStateSync:
			case <-time.After(3 * time.Second):
				t.Fatal("live interaction did not flush dirty MsgStateSync")
			}

			pty.injectStream([]byte("AFTER_WAKE_LIVE"))
			deadline := time.After(3 * time.Second)
			for {
				select {
				case data := <-gotLive:
					if bytes.Contains(data, []byte("AFTER_WAKE_LIVE")) {
						return
					}
				case <-deadline:
					t.Fatal("live output did not resume after live interaction cleared away")
				}
			}
		})
	}
}

// TestAwayTwoWindowsSameDeviceIndependent ensures two connections attached to
// the same session (such as two windows of the same device) isolate away state:
// window A going away stops traffic to A without dropping a byte or state sync
// to window B. With an engine that has no frames, the output still goes to A,
// and only the state syncs stop.
func TestAwayTwoWindowsSameDeviceIndependent(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, err := d.manager.CreateSession("dual", &SessionConfig{}, 120, 40)
	if err != nil {
		t.Fatal(err)
	}
	stopSessionSaver(sess)
	w, err := sess.AddDaemonWindow("p0", nil)
	if err != nil {
		t.Fatal(err)
	}
	pty := sess.GetPTY(w.PTYID)

	feats := []string{string(FeatureClientAway), string(FeaturePTYFrames), string(FeatureRemoteHistory)}
	ccA, brA, rxA := dialAwayTestClient(t, sp, "dual", feats)
	ccB, brB, _ := dialAwayTestClient(t, sp, "dual", feats)

	sendOn := func(c net.Conn, mt MessageType, payload any) {
		m, err := NewMessage(mt, payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := WriteMessage(c, m); err != nil {
			t.Fatal(err)
		}
	}
	sendOn(ccA, MsgSubscribePTY, &SubscribePTYPayload{PTYID: w.PTYID, Frames: true})
	sendOn(ccB, MsgSubscribePTY, &SubscribePTYPayload{PTYID: w.PTYID, Frames: true})

	gotFrameA := make(chan *TerminalState, 8)
	gotOutA := make(chan []byte, 64)
	var syncA atomic.Int64
	go func() {
		for {
			m, err := ReadMessage(brA)
			if err != nil {
				return
			}
			if m.Type == MsgStateSync {
				syncA.Add(1)
			}
			if m.Type == MsgPTYOutput {
				if _, data, err := ParseBinaryPTYMessage(m.Payload); err == nil {
					select {
					case gotOutA <- append([]byte(nil), data...):
					default:
					}
				}
			}
			if m.Type == MsgPTYFrame {
				var fp PTYFramePayload
				if m.ParsePayload(&fp) == nil {
					select {
					case gotFrameA <- fp.State:
					default:
					}
				}
			}
		}
	}()

	gotOutB := make(chan []byte, 64)
	var syncB atomic.Int64
	go func() {
		for {
			m, err := ReadMessage(brB)
			if err != nil {
				return
			}
			switch m.Type {
			case MsgPTYOutput:
				if _, data, err := ParseBinaryPTYMessage(m.Payload); err == nil {
					select {
					case gotOutB <- append([]byte(nil), data...):
					default:
					}
				}
			case MsgStateSync:
				syncB.Add(1)
			}
		}
	}()
	time.Sleep(120 * time.Millisecond)

	sendOn(ccA, MsgClientAway, &ClientAwayPayload{Away: true})
	time.Sleep(100 * time.Millisecond)

	rxA0 := rxA.Load()
	syncA0 := syncA.Load()
	syncB0 := syncB.Load()

	feedPTYWithVT(pty, []byte("\x1b[HBOTH_WINDOWS_TEXT"))
	d.broadcastStateSync(sess.ID, sess.GetState(), "update", "")

	deadline := time.After(3 * time.Second)
	for {
		select {
		case data := <-gotOutB:
			if bytes.Contains(data, []byte("BOTH_WINDOWS_TEXT")) {
				goto gotB
			}
		case <-deadline:
			t.Fatal("active window B did not receive live PTY output while window A was away")
		}
	}
gotB:
	for wait := time.Now().Add(2 * time.Second); time.Now().Before(wait); {
		if syncB.Load() > syncB0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if syncB.Load() <= syncB0 {
		t.Fatal("active window B did not receive StateSync while window A was away")
	}
	if !awayStopsOutput() {
		if !awayOutputHas(gotOutA, "BOTH_WINDOWS_TEXT") {
			t.Fatal("away window A lost the output of a pane without frames")
		}
		if got := syncA.Load() - syncA0; got != 0 {
			t.Fatalf("away window A received %d state syncs, want 0", got)
		}
		return
	}
	if got := rxA.Load() - rxA0; got != 0 {
		t.Fatalf("away window A received %d bytes, want 0", got)
	}

	sendOn(ccA, MsgClientAway, &ClientAwayPayload{Away: false})
	select {
	case st := <-gotFrameA:
		if !awayScreenContains(t, st, "BOTH_WINDOWS_TEXT") {
			t.Fatal("returning window A did not receive BOTH_WINDOWS_TEXT in resync frame")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("returning window A did not receive MsgPTYFrame")
	}
}

// TestAwayOldClientWithoutFramesGetsAllOutput ensures a legacy client that did
// not negotiate FeaturePTYFrames still receives all PTY output while away.
func TestAwayOldClientWithoutFramesGetsAllOutput(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, err := d.manager.CreateSession("old", &SessionConfig{}, 120, 40)
	if err != nil {
		t.Fatal(err)
	}
	stopSessionSaver(sess)
	w, err := sess.AddDaemonWindow("p0", nil)
	if err != nil {
		t.Fatal(err)
	}
	pty := sess.GetPTY(w.PTYID)

	cc, br, _ := dialAwayTestClient(t, sp, "old", []string{
		string(FeatureClientAway),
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
	send(MsgSubscribePTY, &SubscribePTYPayload{PTYID: w.PTYID, Frames: false})

	gotOut := make(chan []byte, 64)
	go func() {
		for {
			m, err := ReadMessage(br)
			if err != nil {
				return
			}
			if m.Type == MsgPTYOutput {
				if _, data, err := ParseBinaryPTYMessage(m.Payload); err == nil {
					select {
					case gotOut <- append([]byte(nil), data...):
					default:
					}
				}
			}
		}
	}()
	time.Sleep(100 * time.Millisecond)

	send(MsgClientAway, &ClientAwayPayload{Away: true})
	time.Sleep(80 * time.Millisecond)
	pty.feedReads([]byte("WHILE_AWAY_OLD_CLIENT"))
	send(MsgClientAway, &ClientAwayPayload{Away: false})

	deadline := time.After(3 * time.Second)
	for {
		select {
		case data := <-gotOut:
			if bytes.Contains(data, []byte("WHILE_AWAY_OLD_CLIENT")) {
				return
			}
		case <-deadline:
			t.Fatal("legacy client without FeaturePTYFrames lost output while away")
		}
	}
}
