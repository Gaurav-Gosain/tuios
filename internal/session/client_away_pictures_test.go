package session

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAwayClientGetsAPicturePrintedWhileAway(t *testing.T) {
	var kitty bytes.Buffer
	body := strings.Repeat("QUJD", 1024)
	for i := range 80 {
		keys, more := "", 1
		if i == 0 {
			keys = "a=T,f=100,i=7,q=2,c=4,r=2,"
		}
		if i == 79 {
			more = 0
		}
		fmt.Fprintf(&kitty, "\x1b_G%sm=%d;%s\x1b\\", keys, more, body)
	}
	sixel := []byte("\x1bPq" + strings.Repeat("#0;2;0;0;0#0~~@@vv@@~~@@~~$-", 8000) + "\x1b\\")
	for _, tc := range []struct {
		name    string
		picture []byte
	}{{"kitty", kitty.Bytes()}, {"sixel", sixel}} {
		t.Run(tc.name, func(t *testing.T) {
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
			cc, br, _ := dialAwayTestClient(t, sp, "work", []string{
				string(FeatureClientAway), string(FeaturePTYFrames), string(FeatureRemoteHistory),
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
			send(MsgSubscribePTY, &SubscribePTYPayload{PTYID: w.PTYID, Frames: true})
			waitFor(t, "the subscription", func() bool { return pty.subscriberCount.Load() == 1 })
			pty.subscribersMu.RLock()
			var sub *ptySubscriber
			for _, s := range pty.subscribers {
				sub = s
			}
			pty.subscribersMu.RUnlock()
			send(MsgClientAway, &ClientAwayPayload{Away: true})
			waitFor(t, "the pause", func() bool { return sub.isAwayPaused() })

			for range 1000 {
				pty.injectStream(bytes.Repeat([]byte("A"), 200))
			}
			pty.injectStream([]byte("\r\nBEFORE-THE-PICTURE\r\n"))
			for rest := tc.picture; len(rest) > 0; {
				n := min(len(rest), 16<<10)
				pty.injectStream(rest[:n])
				rest = rest[n:]
			}
			pty.injectStream([]byte("AFTER-THE-PICTURE"))
			send(MsgClientAway, &ClientAwayPayload{Away: false})

			var out []byte
			screen := false
			_ = cc.SetReadDeadline(time.Now().Add(10 * time.Second))
			for !bytes.Contains(out, []byte("AFTER-THE-PICTURE")) {
				m, err := ReadMessage(br)
				if err != nil {
					t.Fatalf("the client got %d bytes and a screen %v, and not the end: %v", len(out), screen, err)
				}
				switch m.Type {
				case MsgPTYFrame:
					var p PTYFramePayload
					if err := m.ParsePayload(&p); err != nil {
						t.Fatal(err)
					}
					screen = awayScreenContains(t, p.State, "BEFORE-THE-PICTURE")
					out = nil
				case MsgPTYOutput:
					_, data, err := ParseBinaryPTYMessage(m.Payload)
					if err != nil {
						t.Fatal(err)
					}
					out = append(out, data...)
				}
			}
			if !screen {
				t.Fatal("the client did not get the screen from before the picture")
			}
			if !bytes.Contains(out, tc.picture) {
				t.Fatalf("the client got %d bytes after the screen, without the %d bytes of the picture", len(out), len(tc.picture))
			}
		})
	}
}
