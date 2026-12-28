package session

import (
	"bytes"
	"compress/flate"
	"fmt"
	"strings"
	"testing"
	"time"

	"tuios.dev/vt"
)

func TestEarlySnapshotsKeepHistory(t *testing.T) {
	em := vt.NewEmulator(80, 24)
	defer func() { _ = em.Close() }()
	for i := range 1100 {
		if _, err := fmt.Fprintf(em, "line-%04d\r\n", i); err != nil {
			t.Fatal(err)
		}
	}
	p := &PTY{ID: "pane", terminal: em}
	s := &Session{ptys: map[string]*PTY{p.ID: p}, state: &SessionState{Windows: []WindowState{{PTYID: p.ID}}}}
	msg, err := NewMessage(MsgTerminalState, s.visibleScreens(true))
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan *Message, 1)
	ch <- msg
	c := NewTUIClient()
	c.EarlyHistory = true
	c.earlyScreens = map[string]chan *Message{VisibleWorkspaceScreens: ch}
	early := c.TakeEarlyScreens(time.Second)[p.ID]
	if early == nil {
		t.Fatal("missing pane")
	}
	ordinary := p.GetTerminalStatePacked(0, 0)
	if early.ScrollbackLen <= DefaultStateScrollback || early.ScrollbackLen != ordinary.ScrollbackLen ||
		!bytes.Equal(early.PackedScrollback, ordinary.PackedScrollback) || !bytes.Equal(early.PackedScreen, ordinary.PackedScreen) {
		t.Fatal("early snapshot differs from a normal request")
	}
}

func TestEarlySnapshotsRejectPreviewOrOversize(t *testing.T) {
	var buf bytes.Buffer
	w, _ := flate.NewWriter(&buf, flate.BestSpeed)
	_, _ = w.Write(make([]byte, screenBatchRawLimit+1))
	_ = w.Close()
	for _, b := range []visibleScreenBatch{{Screens: [][]byte{{1}}}, {Deflated: []byte{2}}, {Deflated: buf.Bytes()}} {
		if b.snapshots() != nil {
			t.Fatal("expected a normal pane request")
		}
	}
}

func TestEmptyAttachDropsEarlyHistory(t *testing.T) {
	c := NewTUIClient()
	c.EarlyHistory = true
	ch := make(chan *Message, 1)
	c.earlyScreens = map[string]chan *Message{VisibleWorkspaceScreens: ch}
	c.pendingByID[7] = &pendingReply{ch: ch}
	c.pendingByID[8] = &pendingReply{ch: make(chan *Message, 1)}
	if _, err := c.takeAttachReply(&Message{attached: &AttachedPayload{State: &SessionState{}}}); err != nil {
		t.Fatal(err)
	}
	if c.EarlyHistory || c.earlyScreens != nil || c.pendingByID[7] != nil || c.pendingByID[8] == nil {
		t.Fatal("wrong pending requests after an empty attach")
	}
	if c.routeReply(&Message{Type: MsgTerminalState, ReqID: 7}) != replyStale {
		t.Fatal("accepted a stale batch")
	}
}

func TestDenseVisibleScreens(t *testing.T) {
	s := &Session{state: &SessionState{}, ptys: map[string]*PTY{}}
	for i := range 26 {
		em := vt.NewEmulator(80, 24)
		defer em.Close()
		id := fmt.Sprintf("pane-%02d", i)
		_, _ = em.WriteString(strings.Repeat(strings.Repeat("abcdefghij", 7)+"\r\n", 1100) + id)
		s.ptys[id] = &PTY{ID: id, terminal: em}
		s.state.Windows = append(s.state.Windows, WindowState{PTYID: id})
	}
	msg, err := NewMessage(MsgTerminalState, s.visibleScreens(true))
	if err != nil {
		t.Fatal(err)
	}
	screens := msg.VisibleScreens(true)
	if len(msg.Payload) > screenBatchLimit || len(screens) != 26 {
		t.Fatalf("%d bytes, %d panes", len(msg.Payload), len(screens))
	}
	for id, pty := range s.ptys {
		st := screens[id]
		want := pty.GetTerminalStatePacked(0, 0)
		if st == nil || !bytes.Equal(st.PackedScreen, want.PackedScreen) || !bytes.Equal(st.PackedScrollback, want.PackedScrollback) {
			t.Fatalf("wrong screen or history for %s", id)
		}
	}
}
