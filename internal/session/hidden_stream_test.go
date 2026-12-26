package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"tuios.dev/vt"
)

func TestHiddenStreamLastFrame(t *testing.T) {
	for _, tc := range []struct {
		name       string
		exit, show bool
	}{
		{"show", false, true},
		{"exit", true, false},
		{"show after exit", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, client := net.Pipe()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			p := &PTY{ID: "hidden0001", ctx: ctx, cancel: cancel, terminal: vt.NewWithScrollback(60, 8, 200), width: 60, height: 8}
			ps := &paneStream{
				d: &Daemon{ctx: t.Context()}, cs: &connState{conn: server}, pty: p,
				subID: "viewer", cols: 60, rows: 8, quit: make(chan struct{}),
				shownWake: make(chan struct{}, 1), rightsCh: make(chan struct{}),
			}
			ps.setSub(p.subscribeSub(ps.subID, 0, true))
			if err := ps.show([]byte{PaneHidden}); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				ps.run(bufio.NewReader(server))
			}()
			defer func() {
				_ = client.Close()
				_ = server.Close()
				<-done
				_ = p.terminal.Close()
			}()
			deadline := time.Now().Add(6 * time.Second)
			if err := client.SetDeadline(deadline); err != nil {
				t.Fatal(err)
			}
			for p.subscriberFor(ps.subID) != nil {
				if time.Now().After(deadline) {
					t.Fatal("The hidden stream did not pause.")
				}
				time.Sleep(time.Millisecond)
			}
			if err := p.Resize(40, 6); err != nil {
				t.Fatal(err)
			}
			data := strings.Repeat("bulk output\r\n", 500) + "final screen"
			p.readOutputLoop(nil, strings.NewReader(data).Read)
			if tc.exit {
				p.noteExit(7)
				if err := p.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if tc.show {
				if _, err := client.Write([]byte{PaneFrameShown, 0, 0, 0, 1, PaneVisible}); err != nil {
					t.Fatal(err)
				}
			}
			read := func(want byte) []byte {
				t.Helper()
				var head [5]byte
				if _, err := io.ReadFull(client, head[:]); err != nil {
					t.Fatal(err)
				}
				body := make([]byte, binary.BigEndian.Uint32(head[1:]))
				if _, err := io.ReadFull(client, body); err != nil {
					t.Fatal(err)
				}
				if head[0] != want {
					t.Fatalf("received %c %q, want %c", head[0], body, want)
				}
				return body
			}
			snap := read(PaneFrameSnapshot)
			if len(snap) < 12 || binary.BigEndian.Uint64(snap) != uint64(len(data)) || binary.BigEndian.Uint16(snap[8:]) != 40 || binary.BigEndian.Uint16(snap[10:]) != 6 || !bytes.Contains(snap[12:], []byte("final screen")) {
				t.Fatal("The snapshot lost the last screen or the resize.")
			}
			if tc.exit {
				if got := string(read(PaneFrameEnd)); got != "exited 7" {
					t.Fatalf("exit frame = %q", got)
				}
			}
		})
	}
}
