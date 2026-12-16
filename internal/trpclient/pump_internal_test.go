package trpclient

import (
	"bytes"
	"context"
	"net"
	"sync"
	"testing"
	"time"

	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

func pumpBridge(t *testing.T) (*bridge, <-chan *tuiosession.Message) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	remote, app := net.Pipe()
	local, other := net.Pipe()
	b := &bridge{c: &Client{ctx: ctx, opts: Options{Logf: func(string, ...any) {}}}, id: 1, local: local, remote: remote, out: trplink.NewOutbox(1 << 20), panes: map[string]*paneState{}, inputs: map[string]*inputLane{}, predictors: map[string]*predictor{}}
	b.cond = sync.NewCond(&b.mu)
	got := make(chan *tuiosession.Message, 16)
	go func() {
		for {
			m, err := tuiosession.ReadMessage(app)
			if err != nil {
				close(got)
				return
			}
			got <- m
		}
	}()
	go b.pump()
	t.Cleanup(func() {
		b.end(nil)
		_ = app.Close()
		_ = other.Close()
		cancel()
	})
	return b, got
}

func queuePaneMessage(t *testing.T, b *bridge, pane string, seq uint64, m *tuiosession.Message) {
	t.Helper()
	var buf bytes.Buffer
	if err := tuiosession.WriteMessage(&buf, m); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	b.queue = append(b.queue, trplink.Message{Data: buf.Bytes(), Pane: pane, PaneSeq: seq})
	b.cond.Broadcast()
	b.mu.Unlock()
}

func setDelivered(b *bridge, pane string, at uint64) {
	b.mu.Lock()
	p := b.pane(pane)
	p.recv, p.delivered = at, at
	b.mu.Unlock()
}

func addOutput(b *bridge, pane string, data string) {
	b.mu.Lock()
	p := b.pane(pane)
	p.buf = append(p.buf, data...)
	p.recv += uint64(len(data))
	b.cond.Broadcast()
	b.mu.Unlock()
}

func frameMessage(t *testing.T, pane string) *tuiosession.Message {
	t.Helper()
	m, err := tuiosession.NewMessage(tuiosession.MsgPTYFrame, &tuiosession.PTYFramePayload{PTYID: pane, State: &tuiosession.TerminalState{Width: 2, Height: 1}})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func nextMessage(t *testing.T, got <-chan *tuiosession.Message) *tuiosession.Message {
	t.Helper()
	select {
	case m := <-got:
		if m == nil {
			t.Fatal("the app connection closed")
		}
		return m
	case <-time.After(2 * time.Second):
		t.Fatal("the pump wrote nothing to the app")
	}
	return nil
}

// TestPumpOrdersPaneMessagesByOutputOffset: a frame comes on the attach
// stream and the output after it on a stream of its own, so the frame can
// reach the client after output past its offset. That frame is older than
// the screen the app already drew, and must not reach the app. A frame at the
// offset the app has reached applies, and a frame ahead of it waits for the
// output before it.
func TestPumpOrdersPaneMessagesByOutputOffset(t *testing.T) {
	const pane = "p"
	t.Run("past the offset", func(t *testing.T) {
		b, got := pumpBridge(t)
		setDelivered(b, pane, 105)
		queuePaneMessage(t, b, pane, 100, frameMessage(t, pane))
		marker, err := tuiosession.NewMessage(tuiosession.MsgPong, nil)
		if err != nil {
			t.Fatal(err)
		}
		queuePaneMessage(t, b, "", 0, marker)
		if m := nextMessage(t, got); m.Type != tuiosession.MsgPong {
			t.Fatalf("the app got message type %d before the marker: a frame older than the output it drew", m.Type)
		}
	})
	t.Run("at the offset", func(t *testing.T) {
		b, got := pumpBridge(t)
		setDelivered(b, pane, 100)
		queuePaneMessage(t, b, pane, 100, frameMessage(t, pane))
		if m := nextMessage(t, got); m.Type != tuiosession.MsgPTYFrame {
			t.Fatalf("the app got message type %d, want the frame at its offset", m.Type)
		}
	})
	t.Run("ahead of the offset", func(t *testing.T) {
		b, got := pumpBridge(t)
		setDelivered(b, pane, 95)
		queuePaneMessage(t, b, pane, 100, frameMessage(t, pane))
		addOutput(b, pane, "abcdeFGHIJ")
		want := []struct {
			typ  tuiosession.MessageType
			data string
		}{{tuiosession.MsgPTYOutput, "abcde"}, {tuiosession.MsgPTYFrame, ""}, {tuiosession.MsgPTYOutput, "FGHIJ"}}
		for _, w := range want {
			m := nextMessage(t, got)
			if m.Type != w.typ {
				t.Fatalf("the app got message type %d, want %d", m.Type, w.typ)
			}
			if w.typ == tuiosession.MsgPTYOutput {
				_, data, err := tuiosession.ParseBinaryPTYMessage(m.Payload)
				if err != nil || string(data) != w.data {
					t.Fatalf("the app got output %q (%v), want %q", data, err, w.data)
				}
			}
		}
	})
}

func addMark(b *bridge, pane string, seq uint64) {
	b.mu.Lock()
	b.addMarkLocked(pane, b.pane(pane), seq)
	b.mu.Unlock()
}

func wantOutput(t *testing.T, got <-chan *tuiosession.Message, want string) {
	t.Helper()
	m := nextMessage(t, got)
	if m.Type != tuiosession.MsgPTYOutput {
		t.Fatalf("the app got message type %d, want output %q", m.Type, want)
	}
	if _, data, err := tuiosession.ParseBinaryPTYMessage(m.Payload); err != nil || string(data) != want {
		t.Fatalf("the app got output %q (%v), want %q", data, err, want)
	}
}

func wantNothing(t *testing.T, got <-chan *tuiosession.Message) {
	t.Helper()
	select {
	case m := <-got:
		t.Fatalf("the app got message type %d while the output waits at a mark", m.Type)
	case <-time.After(200 * time.Millisecond):
	}
}

func setMarkWait(t *testing.T, d time.Duration) {
	old := markWait
	markWait = d
	t.Cleanup(func() { markWait = old })
}

// TestPumpHoldsOutputAtAMark: a mark on the output stream says a screen
// message at that offset is on the attach stream. The output after the mark
// waits for it, so a late frame still lands before the output it precedes.
func TestPumpHoldsOutputAtAMark(t *testing.T) {
	const pane = "p"
	t.Run("hole", func(t *testing.T) {
		setMarkWait(t, time.Minute)
		b, got := pumpBridge(t)
		setDelivered(b, pane, 95)
		addOutput(b, pane, "abcde")
		addMark(b, pane, 100)
		addOutput(b, pane, "FGHIJ")
		wantOutput(t, got, "abcde")
		wantNothing(t, got)
		queuePaneMessage(t, b, pane, 100, frameMessage(t, pane))
		if m := nextMessage(t, got); m.Type != tuiosession.MsgPTYFrame {
			t.Fatalf("the app got message type %d, want the frame at the mark", m.Type)
		}
		wantOutput(t, got, "FGHIJ")
	})
	t.Run("two marks at one offset", func(t *testing.T) {
		setMarkWait(t, time.Minute)
		b, got := pumpBridge(t)
		setDelivered(b, pane, 100)
		addMark(b, pane, 100)
		addMark(b, pane, 100)
		addOutput(b, pane, "xyz")
		queuePaneMessage(t, b, pane, 100, frameMessage(t, pane))
		if m := nextMessage(t, got); m.Type != tuiosession.MsgPTYFrame {
			t.Fatalf("the app got message type %d, want the first frame", m.Type)
		}
		wantNothing(t, got)
		queuePaneMessage(t, b, pane, 100, frameMessage(t, pane))
		if m := nextMessage(t, got); m.Type != tuiosession.MsgPTYFrame {
			t.Fatalf("the app got message type %d, want the second frame", m.Type)
		}
		wantOutput(t, got, "xyz")
	})
	t.Run("message before its mark", func(t *testing.T) {
		setMarkWait(t, time.Minute)
		b, got := pumpBridge(t)
		setDelivered(b, pane, 100)
		queuePaneMessage(t, b, pane, 100, frameMessage(t, pane))
		if m := nextMessage(t, got); m.Type != tuiosession.MsgPTYFrame {
			t.Fatalf("the app got message type %d, want the frame", m.Type)
		}
		addMark(b, pane, 100)
		addOutput(b, pane, "xyz")
		wantOutput(t, got, "xyz")
	})
	t.Run("timeout", func(t *testing.T) {
		setMarkWait(t, 50*time.Millisecond)
		b, got := pumpBridge(t)
		setDelivered(b, pane, 100)
		addMark(b, pane, 100)
		addOutput(b, pane, "FGHIJ")
		wantOutput(t, got, "FGHIJ")
		for deadline := time.Now().Add(2 * time.Second); b.out.Pending() == 0; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the client did not ask for a frame after the mark timed out")
			}
		}
		queuePaneMessage(t, b, pane, 100, frameMessage(t, pane))
		marker, err := tuiosession.NewMessage(tuiosession.MsgPong, nil)
		if err != nil {
			t.Fatal(err)
		}
		queuePaneMessage(t, b, "", 0, marker)
		if m := nextMessage(t, got); m.Type != tuiosession.MsgPong {
			t.Fatalf("the app got message type %d: the late frame reached the app", m.Type)
		}
	})
}
