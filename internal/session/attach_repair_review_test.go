package session

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"tuios.dev/vt"
)

func TestAwayDuringInitialFrameDropsGapRecovery(t *testing.T) {
	if !awayStopsOutput() {
		t.Skip("PTY frames are not enabled on this engine")
	}

	origInterval := frameInterval
	frameInterval = 40 * time.Millisecond
	t.Cleanup(func() { frameInterval = origInterval })

	d, sp := startTestDaemon(t)
	sess, err := d.manager.CreateSession("away-gap", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	stopSessionSaver(sess)
	w, err := sess.AddDaemonWindowWith(NewWindowOptions{Title: "p0", Focus: true, Command: []string{"sleep", "60"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	pty := sess.GetPTY(w.PTYID)

	feedPTYWithVT(pty, []byte("INITIAL_LINE\r\n"))
	snap := pty.GetTerminalStatePacked(0, 0)
	if snap == nil || snap.Seq == 0 {
		t.Fatal("failed to capture initial snapshot")
	}
	s0 := snap.Seq

	var burst bytes.Buffer
	burst.WriteString("\x1b[2J\x1b[HANCHOR_BEFORE_ROLL\r\n")
	burst.Write(bytes.Repeat([]byte("x"), 72*1024))
	burst.WriteString("\r\nAFTER_GAP_MARKER\r\n\x1b[?2026h")
	feedPTYWithVT(pty, burst.Bytes())

	cc, br, _ := dialAwayTestClient(t, sp, "away-gap", []string{
		string(FeatureClientAway),
		string(FeaturePTYFrames),
		string(FeatureRemoteHistory),
	})
	send := func(mt MessageType, payload any) {
		t.Helper()
		m, err := NewMessage(mt, payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := WriteMessage(cc, m); err != nil {
			t.Fatal(err)
		}
	}

	gotMarker := make(chan int, 4)
	go func() {
		emu := vt.NewEmulator(80, 24)
		defer func() { _ = emu.Close() }()
		ApplyTerminalState(emu, snap)
		check := func() {
			var lines []string
			for y := range 24 {
				var row strings.Builder
				for x := range 80 {
					if c := emu.CellAt(x, y); c != nil && c.Content != "" {
						row.WriteString(c.Content)
					} else {
						row.WriteByte(' ')
					}
				}
				lines = append(lines, row.String())
			}
			if strings.Contains(strings.Join(lines, "\n"), "AFTER_GAP_MARKER") {
				select {
				case gotMarker <- emu.ScrollbackLen():
				default:
				}
			}
		}
		for {
			m, err := ReadMessage(br)
			if err != nil {
				return
			}
			switch m.Type {
			case MsgPTYOutput:
				if _, data, err := ParseBinaryPTYMessage(m.Payload); err == nil {
					_, _ = emu.Write(data)
					check()
				}
			case MsgPTYFrame:
				var fp PTYFramePayload
				if m.ParsePayload(&fp) == nil && fp.State != nil {
					ApplyTerminalState(emu, fp.State)
					check()
				}
			}
		}
	}()

	send(MsgSubscribePTY, &SubscribePTYPayload{
		PTYID:        w.PTYID,
		FromSeq:      s0,
		FromSnapshot: true,
		Frames:       true,
	})

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		pty.subscribersMu.RLock()
		n := len(pty.subscribers)
		gapped := false
		for _, sub := range pty.subscribers {
			if sub.gapped.Load() {
				gapped = true
			}
		}
		pty.subscribersMu.RUnlock()
		if n > 0 && (gapped || time.Since(deadline.Add(-time.Second)) > 15*time.Millisecond) {
			break
		}
		time.Sleep(time.Millisecond)
	}

	send(MsgClientAway, &ClientAwayPayload{Away: true})
	time.Sleep(frameInterval + 25*time.Millisecond)

	send(MsgClientAway, &ClientAwayPayload{Away: false})

	select {
	case lines := <-gotMarker:
		if lines < 800 {
			t.Fatalf("only %d rows left after recovery", lines)
		}
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("client never received AFTER_GAP_MARKER after away/return during initialFrame recovery")
	}
}
