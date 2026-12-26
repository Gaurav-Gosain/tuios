package session

import (
	"bufio"
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRemoteInputRefusalIsNotActivity(t *testing.T) {
	sess := newTestSession(t)
	rp := &remotePane{br: bufio.NewReader(strings.NewReader("")), link: remotePaneLinkReconnecting}
	p := &PTY{ID: "11111111-2222-3333-4444-555555555555", pty: rp, windowID: "one"}
	sess.ptysMu.Lock()
	sess.ptys[p.ID] = p
	sess.ptysMu.Unlock()
	defer func() {
		sess.ptysMu.Lock()
		delete(sess.ptys, p.ID)
		sess.ptysMu.Unlock()
	}()
	d := &Daemon{manager: &Manager{byID: map[string]*Session{sess.ID: sess}}}
	updates := 0
	rp.onLinkChange = func() {
		_ = rp.lostKeys()
		updates++
	}
	send := func(client, key string) {
		t.Helper()
		cs := &connState{clientID: client, sessionID: sess.ID, conn: &captureConn{}, viaLink: true}
		var buf bytes.Buffer
		if err := WritePTYInput(&buf, p.ID, []byte(key)); err != nil {
			t.Fatal(err)
		}
		msg, err := ReadMessage(&buf)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.handleInput(cs, msg); err != nil {
			t.Fatal(err)
		}
		if cs.lastInput.Load() != 0 {
			t.Error("The daemon counted refused input as activity.")
		}
	}
	if _, err := rp.Write([]byte("reply")); !errors.Is(err, errPaneReconnecting) {
		t.Fatalf("The automatic reply returned %v", err)
	}
	send("first", "\x1b[I")
	if rp.lostKeys() != 0 {
		t.Error("An automatic reply triggered a warning.")
	}
	send("first", "x")
	send("first", "y")
	if got := rp.lostKeys(); got != 1 || updates != 1 {
		t.Errorf("Got %d warnings and %d updates, want one of each", got, updates)
	}
	send("second", "z")
	if got := rp.lostKeys(); got != 2 || updates != 2 {
		t.Errorf("The second client missed its warning. Got %d warnings and %d updates", got, updates)
	}
	rp.setLink("", time.Time{})
	rp.setLink(remotePaneLinkReconnecting, time.Time{})
	send("first", "a")
	if got := rp.lostKeys(); got != 3 || len(rp.out) != 0 {
		t.Errorf("Got %d warnings and %d queued writes, want 3 and 0", got, len(rp.out))
	}
}
