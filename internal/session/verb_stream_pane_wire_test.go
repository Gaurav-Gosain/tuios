package session

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync/atomic"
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

// TestHiddenPaneStreamSuppressesOutputAndResyncsOnShowOrInput verifies that:
//  1. Sending PaneFrameShown=0 (hidden) stops all PTY output frames (0 bytes).
//  2. Sending PaneFrameShown=1 (visible) resyncs with a fresh snapshot frame
//     carrying the new screen content and resumes live output frames.
//  3. Live input (PaneFrameInput) while hidden also wakes and resyncs the stream
//     so an interactive pane never shows an old screen.
func TestHiddenPaneStreamSuppressesOutputAndResyncsOnShowOrInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		wake func(c net.Conn) error
	}{
		{
			name: "PaneFrameShown visible",
			wake: func(c net.Conn) error { return writeRawPaneFrame(c, dc.PaneFrameShown, []byte{dc.PaneVisible}) },
		},
		{
			name: "live PaneFrameInput while hidden",
			wake: func(c net.Conn) error { return writeRawPaneFrame(c, dc.PaneFrameInput, []byte(" ")) },
		},
	} {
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

			raw, err := net.DialTimeout("unix", sp, 3*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = raw.Close() }()
			var rxBytes atomic.Int64
			mc := &awayMeterConn{Conn: raw, rBytes: &rxBytes}
			vc := &verbConn{conn: mc, r: bufio.NewReaderSize(mc, 64<<10)}
			_ = vc.call(t, fmt.Sprintf(`{"id":1,"verb":"stream-pane","params":{"session":"work","window":%q}}`, w.ID))

			snapCh := make(chan []byte, 8)
			outCh := make(chan []byte, 64)
			go func() {
				var hdr [5]byte
				for {
					if _, err := io.ReadFull(vc.r, hdr[:]); err != nil {
						return
					}
					n := binary.BigEndian.Uint32(hdr[1:5])
					body := make([]byte, n)
					if _, err := io.ReadFull(vc.r, body); err != nil {
						return
					}
					switch hdr[0] {
					case dc.PaneFrameSnapshot:
						select {
						case snapCh <- body:
						default:
						}
					case dc.PaneFrameOutput:
						select {
						case outCh <- body:
						default:
						}
					}
				}
			}()

			// Drain initial snapshot.
			select {
			case <-snapCh:
			case <-time.After(3 * time.Second):
				t.Fatal("missing initial snapshot frame")
			}
			time.Sleep(80 * time.Millisecond)

			// Mark stream hidden.
			if err := writeRawPaneFrame(mc, dc.PaneFrameShown, []byte{dc.PaneHidden}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond)

			rx0 := rxBytes.Load()
			// Feed 200 KiB of PTY output + fresh marker into VT & ring while hidden.
			chunk := bytes.Repeat([]byte("B"), 200)
			for range 1000 {
				pty.feedReads(chunk)
			}
			feedPTYWithVT(pty, []byte("\x1b[HHIDDEN_RESYNC_OK"))
			time.Sleep(200 * time.Millisecond)

			if got := rxBytes.Load() - rx0; got != 0 {
				t.Fatalf("hidden stream-pane received %d bytes while hidden, want 0", got)
			}

			// Wake stream via shown=1 or live input.
			if err := tc.wake(mc); err != nil {
				t.Fatal(err)
			}
			select {
			case snap := <-snapCh:
				if !bytes.Contains(snap, []byte("HIDDEN_RESYNC_OK")) {
					t.Fatalf("resync snapshot frame missing HIDDEN_RESYNC_OK (len=%d)", len(snap))
				}
			case <-time.After(3 * time.Second):
				t.Fatal("woken stream-pane did not receive resync snapshot frame")
			}

			// Live output resumes normally after wake.
			pty.feedReads([]byte("LIVE_STREAM_AFTER_SHOW"))
			deadline := time.After(3 * time.Second)
			for {
				select {
				case body := <-outCh:
					if bytes.Contains(body, []byte("LIVE_STREAM_AFTER_SHOW")) {
						return
					}
				case <-deadline:
					t.Fatal("live output did not resume on stream-pane after wake")
				}
			}
		})
	}
}
