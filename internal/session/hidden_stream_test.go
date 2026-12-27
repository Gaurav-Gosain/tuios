package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"tuios.dev/vt"
)

func openHiddenStream(t *testing.T, p *PTY, id string, images bool, cs *connState) (net.Conn, <-chan struct{}) {
	t.Helper()
	server, client := net.Pipe()
	cs.conn, cs.done = server, make(chan struct{})
	ps := &paneStream{
		d: &Daemon{ctx: t.Context(), manager: NewManager()}, cs: cs, images: images, pty: p,
		subID: id, cols: p.width, rows: p.height, quit: make(chan struct{}),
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
	t.Cleanup(func() {
		_ = client.Close()
		_ = server.Close()
		<-done
	})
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
	return client, done
}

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
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			p := &PTY{ID: "hidden0001", ctx: ctx, cancel: cancel, terminal: vt.NewWithScrollback(60, 8, 200), width: 60, height: 8}
			t.Cleanup(func() { _ = p.terminal.Close() })
			client, _ := openHiddenStream(t, p, "viewer", false, &connState{})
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

func TestExitedPaneKeepsQueuedOutput(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := &PTY{ID: "hidden0002", ctx: ctx, cancel: cancel, terminal: vt.NewWithScrollback(40, 6, 200), width: 40, height: 6, emit: func(SessionEvent) {}}
	s := &Session{}
	p.home.Store(s)
	s.setUpPaneTerminal(p, p.terminal)
	t.Cleanup(p.kittyReplay.close)
	first, left := openHiddenStream(t, p, "first", false, &connState{})
	last, _ := openHiddenStream(t, p, "last", false, &connState{})
	const data = "\x1b_Ga=T,f=32,s=1,v=1,t=d,i=7,c=2,r=2,C=1,q=2;AAAA\x1b\\\r\nfinal screen"
	p.terminalMu.Lock()
	p.readOutputLoop(nil, strings.NewReader(data).Read)
	p.noteExit(7)
	err := p.Close()
	p.terminalMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	_ = first.Close()
	select {
	case <-left:
	case <-time.After(time.Second):
		t.Fatal("The first viewer did not disconnect.")
	}
	if err := p.flushVT(t.Context()); err != nil {
		t.Fatal(err)
	}
	replayOpen := func() bool {
		kittyReplayLogs.mu.Lock()
		defer kittyReplayLogs.mu.Unlock()
		_, registered := kittyReplayLogs.logs[&p.kittyReplay]
		return registered
	}
	if !replayOpen() {
		t.Fatal("The picture is missing before the last viewer resumes.")
	}
	if err := writeRawPaneFrame(last, PaneFrameShown, []byte{PaneVisible}); err != nil {
		t.Fatal(err)
	}
	var head [5]byte
	if _, err := io.ReadFull(last, head[:]); err != nil {
		t.Fatal(err)
	}
	if head[0] != PaneFrameSnapshot {
		t.Fatalf("received %c, want S", head[0])
	}
	if _, err := p.terminal.Write([]byte("x")); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("write after close = %v, want a closed pipe", err)
	}
	if replayOpen() {
		t.Fatal("The slow viewer kept the replay log open.")
	}
	body := make([]byte, binary.BigEndian.Uint32(head[1:]))
	if _, err := io.ReadFull(last, body); err != nil {
		t.Fatal(err)
	}
	if len(body) < 12 || binary.BigEndian.Uint64(body) != uint64(len(data)) || !bytes.Contains(body[12:], []byte("final screen")) {
		t.Fatal("The last viewer lost the queued output.")
	}
}

func TestHiddenExitFilePicture(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"available", ""},
		{"missing", daemonclient.PictureGone},
		{"restricted", daemonclient.PictureNoRight},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pixel")
			pixel := []byte{1, 2, 3, 255}
			if tc.want != daemonclient.PictureGone {
				if err := os.WriteFile(path, pixel, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			p := &PTY{ID: "hidden0003", ctx: ctx, cancel: cancel, terminal: vt.NewWithScrollback(40, 6, 200), width: 40, height: 6, emit: func(SessionEvent) {}}
			s := &Session{}
			p.home.Store(s)
			s.setUpPaneTerminal(p, p.terminal)
			t.Cleanup(p.kittyReplay.close)
			cs := &connState{}
			if tc.want == daemonclient.PictureNoRight {
				cs.tokenBound.Store(&tokenAuthority{})
			}
			client, _ := openHiddenStream(t, p, "viewer", true, cs)
			data := fileCommand("f=32,s=1,v=1", path)
			p.readOutputLoop(nil, bytes.NewReader(data).Read)
			p.noteExit(7)
			if err := p.Close(); err != nil {
				t.Fatal(err)
			}
			if err := writeRawPaneFrame(client, PaneFrameShown, []byte{PaneVisible}); err != nil {
				t.Fatal(err)
			}
			c := &verbConn{conn: client, r: bufio.NewReader(client)}
			read := func(want byte) []byte {
				t.Helper()
				kind, body := streamFrameOf(t, c)
				if kind != want {
					t.Fatalf("received %c, want %c", kind, want)
				}
				return body
			}
			read(PaneFrameSnapshot)
			read(PaneFrameGraphics)
			var g daemonclient.PaneGraphics
			if err := json.Unmarshal(read(PaneFrameGraphics), &g); err != nil {
				t.Fatal(err)
			}
			encoded := []byte(base64.StdEncoding.EncodeToString(pixel))
			if g.Refused != tc.want || bytes.Contains(g.Kitty, encoded) != (tc.want == "") || bytes.Contains(g.Kitty, []byte(base64.StdEncoding.EncodeToString([]byte(path)))) {
				t.Fatalf("picture = %q, refusal = %q, want %q", g.Kitty, g.Refused, tc.want)
			}
			if got := string(read(PaneFrameEnd)); got != "exited 7" {
				t.Fatalf("exit frame = %q", got)
			}
		})
	}
}
