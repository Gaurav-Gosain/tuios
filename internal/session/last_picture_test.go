package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"tuios.dev/vt"
)

func TestFinalHiddenPictureAndText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pixel")
	if err := os.WriteFile(path, []byte{255, 0, 0, 255}, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := &PTY{ID: "testphoto", ctx: ctx, cancel: cancel, terminal: vt.NewWithScrollback(40, 6, 100), width: 40, height: 6, emit: func(SessionEvent) {}}
	s := &Session{}
	p.home.Store(s)
	s.setUpPaneTerminal(p, p.terminal)
	t.Cleanup(p.kittyReplay.close)
	server, client := net.Pipe()
	ps := &paneStream{
		d:   &Daemon{ctx: t.Context(), manager: NewManager()},
		cs:  &connState{conn: server, done: make(chan struct{})},
		pty: p, subID: "picture", images: true, cols: 40, rows: 6,
		quit: make(chan struct{}), shownWake: make(chan struct{}, 1), rightsCh: make(chan struct{}),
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
	deadline := time.Now().Add(8 * time.Second)
	if err := client.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	for p.subscriberFor(ps.subID) != nil {
		if time.Now().After(deadline) {
			t.Fatal("The stream did not pause.")
		}
		time.Sleep(time.Millisecond)
	}
	data := append(fileCommand("s=1,v=1,f=32", path), []byte("\r\nending")...)
	p.readOutputLoop(nil, bytes.NewReader(data).Read)
	if err := p.flushVT(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.noteExit(7)
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writeRawPaneFrame(client, PaneFrameShown, []byte{PaneVisible}); err != nil {
		t.Fatal(err)
	}
	haveText, havePicture := false, false
	for {
		var h [5]byte
		if _, err := io.ReadFull(client, h[:]); err != nil {
			t.Fatal(err)
		}
		body := make([]byte, binary.BigEndian.Uint32(h[1:]))
		if _, err := io.ReadFull(client, body); err != nil {
			t.Fatal(err)
		}
		switch h[0] {
		case PaneFrameSnapshot:
			haveText = bytes.Contains(body, []byte("ending"))
		case PaneFrameGraphics:
			var g daemonclient.PaneGraphics
			if err := json.Unmarshal(body, &g); err != nil {
				t.Fatal(err)
			}
			havePicture = havePicture || len(g.Kitty) > 0
		case PaneFrameEnd:
			if !haveText || !havePicture || string(body) != "exited 7" {
				t.Fatalf("text %t, picture %t, end %q", haveText, havePicture, body)
			}
			return
		}
	}
}
