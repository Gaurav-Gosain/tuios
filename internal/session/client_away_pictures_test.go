package session

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestAwayClientGetsAPicturePrintedWhileAway prints a picture larger than the
// catch-up ring while the client is away, after text that the client skipped.
// The client gets the screen from before the picture and then every byte of
// the picture. An engine without pane frames never stops the output, so there
// the client gets every byte of the text and of the picture.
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
			waitFor(t, "the away mark", func() bool {
				away := sub.away.Load()
				return away != nil && away.Load() && sub.isAwayPaused() == awayStopsOutput()
			})
			_ = cc.SetReadDeadline(time.Now().Add(20 * time.Second))
			msgs := make(chan *Message, 4096)
			go func() {
				defer close(msgs)
				for {
					m, err := ReadMessage(br)
					if err != nil {
						return
					}
					msgs <- m
				}
			}()

			text := bytes.Repeat([]byte("A"), 200_000)
			for line := range slices.Chunk(text, 200) {
				pty.injectStream(line)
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
			for !bytes.Contains(out, []byte("AFTER-THE-PICTURE")) {
				m, ok := <-msgs
				if !ok {
					t.Fatalf("the client got %d bytes and a screen %v, and not the end", len(out), screen)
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
			if screen != awayStopsOutput() {
				t.Fatalf("the client got the screen from before the picture: %v, want %v", screen, awayStopsOutput())
			}
			if !awayStopsOutput() && !bytes.Contains(out, text) {
				t.Fatalf("the client got %d bytes, without the %d bytes of text before the picture", len(out), len(text))
			}
			if !bytes.Contains(out, tc.picture) {
				t.Fatalf("the client got %d bytes after the screen, without the %d bytes of the picture", len(out), len(tc.picture))
			}
		})
	}
}
