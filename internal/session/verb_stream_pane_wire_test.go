package session

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func writeRawPaneFrame(c net.Conn, kind byte, payload []byte) error {
	buf := make([]byte, 5+len(payload))
	buf[0] = kind
	binary.BigEndian.PutUint32(buf[1:5], uint32(len(payload)))
	copy(buf[5:], payload)
	_, err := c.Write(buf)
	return err
}

func releaseInputAtEnqueue(t *testing.T, p *PTY, release func(), vc *verbConn) {
	t.Helper()
	p.subscribersMu.RLock()
	defer p.subscribersMu.RUnlock()
	if len(p.subscribers) != 1 {
		t.Fatalf("The wake snapshot has %d subscribers. Want one.", len(p.subscribers))
	}
	for _, sub := range p.subscribers {
		beforeQueue := func(_ string, _ []byte) bool {
			sub.directSend.Store(nil)
			canPass := p.streamMu.TryLock()
			if canPass {
				p.streamMu.Unlock()
			}
			release()
			if canPass {
				if _, err := vc.r.Peek(1); err != nil {
					t.Fatalf("The input echo did not arrive before the live output. Got %v.", err)
				}
			}
			return false
		}
		sub.directSend.Store(&beforeQueue)
	}
}

// TestHiddenPaneStreamSuppressesOutputAndResyncsOnShowOrInput holds the wake
// key until the live marker has a sequence number but is not yet queued.
// If the PTY reader can enter the stream then, let its echo go first.
// Both the marker and the echo must reach the wire in sequence order.
func TestHiddenPaneStreamSuppressesOutputAndResyncsOnShowOrInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind byte
		data []byte
	}{
		{"PaneFrameShown visible", dc.PaneFrameShown, []byte{dc.PaneVisible}},
		{"live PaneFrameInput while hidden", dc.PaneFrameInput, []byte(" ")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, sp := startTestDaemon(t)
			sess, err := d.manager.CreateSession("work", &SessionConfig{}, 120, 40)
			if err != nil {
				t.Fatal(err)
			}
			stopSessionSaver(sess)
			w, err := sess.AddDaemonWindowWith(NewWindowOptions{Title: "p0", Command: []string{"cat"}, Focus: true}, nil)
			if err != nil {
				t.Fatal(err)
			}
			pty := sess.GetPTY(w.PTYID)
			vc := dialVerb(t, sp)
			client := dc.New(vc.conn, vc.r)
			if err := client.Hello("test"); err != nil {
				t.Fatal(err)
			}
			stream, _, err := client.OpenPaneStream(map[string]any{"session": "work", "window": w.ID})
			if err != nil {
				t.Fatal(err)
			}
			read := func(want byte) []byte {
				t.Helper()
				kind, body, err := stream.ReadFrame()
				if err != nil {
					t.Fatalf("Could not read frame %c. Got %v.", want, err)
				}
				if kind != want || len(body) < 8 {
					t.Fatalf("Received frame %c with %d bytes. Want frame %c with a sequence number.", kind, len(body), want)
				}
				return body
			}

			_ = vc.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
			read(dc.PaneFrameSnapshot)
			if err := stream.Shown(dc.PaneHidden); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the hidden stream to unsubscribe", func() bool { return pty.subscriberCount.Load() == 0 })

			chunk := bytes.Repeat([]byte("B"), 200)
			for range 1000 {
				pty.injectStream(chunk)
			}
			pty.injectStream([]byte("\x1b[HHIDDEN_RESYNC_OK"))
			_ = vc.conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			if _, err := vc.r.Peek(1); !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatalf("Expected no bytes while hidden. Read error = %v", err)
			}

			var release func()
			if tc.kind == dc.PaneFrameInput {
				pty.inputMu.Lock()
				release = sync.OnceFunc(pty.inputMu.Unlock)
				defer release()
			}
			if err := stream.WriteFrame(tc.kind, tc.data); err != nil {
				t.Fatal(err)
			}
			_ = vc.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
			snap := read(dc.PaneFrameSnapshot)
			if len(snap) < 12 || !bytes.Contains(snap[12:], []byte("HIDDEN_RESYNC_OK")) {
				t.Fatal("The wake snapshot lacks HIDDEN_RESYNC_OK.")
			}

			const live = "LIVE_STREAM_AFTER_SHOW"
			want := live
			_ = vc.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
			if release != nil {
				releaseInputAtEnqueue(t, pty, release, vc)
				want += string(tc.data)
			}
			pty.injectStream([]byte(live))
			seq := binary.BigEndian.Uint64(snap)
			var got []byte
			for len(got) < len(want) {
				body := read(dc.PaneFrameOutput)
				got = append(got, body[8:]...)
				if end := binary.BigEndian.Uint64(body); end != seq+uint64(len(got)) {
					t.Fatalf("After snapshot %d, output %q ends at %d. Want %d.", seq, got, end, seq+uint64(len(got)))
				}
			}
			if string(got) != want {
				t.Fatalf("Live output = %q. Want %q.", got, want)
			}
		})
	}
}
