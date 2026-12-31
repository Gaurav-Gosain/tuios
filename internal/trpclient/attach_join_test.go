package trpclient

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
)

type countConn struct {
	transport.Conn
	opened atomic.Int32
}

func (c *countConn) Context() context.Context { return context.Background() }

func (c *countConn) OpenStream(context.Context) (transport.Stream, error) {
	c.opened.Add(1)
	return nil, errors.New("no stream")
}

// TestAnAttachOpensOneStreamForEachConnection: an attach that starts while the
// client connects hears of the connection twice, from the client and from its
// own wait. It must open one stream. Its own wait can also end late, with a
// connection that the client has already replaced, and must not go back to it.
func TestAnAttachOpensOneStreamForEachConnection(t *testing.T) {
	b := newTestBridge(t)
	first, second := &countConn{}, &countConn{}
	b.connected(first)
	b.join(first, false)
	b.connected(second)
	b.join(first, false)
	time.Sleep(200 * time.Millisecond)
	if n, m := first.opened.Load(), second.opened.Load(); n != 1 || m != 1 {
		t.Fatalf("the attach opened %d and %d streams, want one on each connection", n, m)
	}
	if b.conn != second {
		t.Fatal("the attach went back to the old connection")
	}
}

func TestLinkNoticeReachesEachAttach(t *testing.T) {
	a, b := newTestBridge(t), newTestBridge(t)
	c := &Client{bridges: map[uint64]*bridge{1: a, 2: b}}
	c.resumedNotice()
	for _, br := range []*bridge{a, b} {
		if len(br.queue) != 1 || br.queue[0].Pane != "" || !bytes.Contains(br.queue[0].Data, []byte("connected again")) {
			t.Errorf("notice queue = %v", br.queue)
		}
	}
}

func TestDisconnectedAttachRejectsKeys(t *testing.T) {
	b := newTestBridge(t)
	b.c.lostAt = time.Now()
	b.c.bridges = map[uint64]*bridge{1: b}
	b.inputs["pane"] = &inputLane{log: session.NewInputLog()}
	log := b.inputs["pane"].log
	if _, err := log.Add([]byte("old")); err != nil {
		t.Fatal(err)
	}
	b.c.lostInput()
	b.input("pane", []byte("late"))
	if in := log.Unacked(); len(in) != 1 || len(in[0].Data) != 0 {
		t.Fatalf("kept keys for the host: %v", in)
	}
	if len(b.queue) != 2 || !bytes.Contains(b.queue[1].Data, []byte("did not send this input")) {
		t.Fatal("missing warning")
	}
}

func TestOfflineAttachReportsPendingActions(t *testing.T) {
	b := newTestBridge(t)
	b.c.lostAt = time.Now()
	for _, kind := range []tuiosession.MessageType{tuiosession.MsgClosePTY, tuiosession.MsgUpdateState, tuiosession.MsgTypeAtPrompt} {
		if err := b.forward(&tuiosession.Message{Type: kind, ReqID: 73}); err != nil {
			t.Fatal(err)
		}
	}
	if b.out.Pending() != 2 || len(b.queue) != 3 {
		t.Fatalf("pending %d, replies %d", b.out.Pending(), len(b.queue))
	}
	for _, m := range b.queue[:2] {
		if !bytes.Contains(m.Data, []byte("reconnects")) {
			t.Fatal("missing notice")
		}
	}
	msg, err := tuiosession.ReadMessage(bytes.NewReader(b.queue[2].Data))
	if err != nil || msg.ReqID != 73 || msg.Type != tuiosession.MsgPromptTyped || !bytes.Contains(msg.Payload, []byte("offline")) {
		t.Fatalf("folder refusal %v, %v", msg, err)
	}
}

func TestLinkNoticeKeepsTheInputWarningForOneResume(t *testing.T) {
	a, b := newTestBridge(t), newTestBridge(t)
	c := &Client{bridges: map[uint64]*bridge{1: a, 2: b}}
	a.inputs["pane"] = &inputLane{log: session.NewInputLog()}
	if _, err := a.inputs["pane"].log.Add([]byte("x")); err != nil {
		t.Fatal(err)
	}
	c.lostInput()
	c.resumedNotice()
	c.resumedNotice()
	check := []byte("missing input")
	if !bytes.Contains(a.queue[1].Data, check) || bytes.Contains(b.queue[1].Data, check) || bytes.Contains(a.queue[2].Data, check) {
		t.Fatal("input warning went to the wrong attach or survived another resume")
	}
	b.input("pane", []byte("y"))
	c.resumedNotice()
	if !bytes.Contains(b.queue[len(b.queue)-1].Data, check) {
		t.Fatal("recovery hid the refused key")
	}
}

func fullLane(t *testing.T, b *bridge) *inputLane {
	t.Helper()
	b.conn = &countConn{}
	lane := &inputLane{log: session.NewInputLog(), opening: true}
	b.inputs["pane"] = lane
	for {
		if _, err := lane.log.Add([]byte("x")); errors.Is(err, session.ErrInputFull) {
			return lane
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func heldAfter(lane *inputLane, seq uint64) string {
	var held []byte
	for _, in := range lane.log.Unacked() {
		if in.Seq > seq {
			held = append(held, in.Data...)
		}
	}
	return string(held)
}

// TestKeysTypedWhileTheServerIsSlowKeepTheirOrder: the client dropped the keys
// that came while 4096 inputs waited, and took the next ones. The far shell
// then ran a command with its middle missing.
func TestKeysTypedWhileTheServerIsSlowKeepTheirOrder(t *testing.T) {
	b := newTestBridge(t)
	lane := fullLane(t, b)
	before := lane.log.Last()
	want := ""
	for i := range 300 {
		if i == 150 {
			lane.log.Ack(10)
		}
		key := strconv.Itoa(i) + " "
		want += key
		b.input("pane", []byte(key))
	}
	lane.log.Ack(before)
	for end := time.Now().Add(5 * time.Second); heldAfter(lane, before) != want; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the server gets %q, want %q", heldAfter(lane, before), want)
		}
	}
	if len(b.queue) != 0 {
		t.Fatalf("got %d notices for keys that were all sent", len(b.queue))
	}
}

func TestInputOverTheLimitWarnsOnceAndLeavesNoHole(t *testing.T) {
	b := newTestBridge(t)
	lane := fullLane(t, b)
	before := lane.log.Last()
	b.input("pane", []byte("first "))
	b.input("pane", bytes.Repeat([]byte("p"), maxWaitingInput))
	b.input("pane", []byte("late"))
	if len(b.queue) != 1 || !bytes.Contains(b.queue[0].Data, []byte("did not send")) {
		t.Fatalf("got %d notices for two rejected inputs", len(b.queue))
	}
	lane.log.Ack(before)
	idle := func() bool {
		lane.mu.Lock()
		defer lane.mu.Unlock()
		return !lane.flushing
	}
	for end := time.Now().Add(5 * time.Second); !idle(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the waiting input was never sent")
		}
	}
	b.input("pane", []byte("next"))
	if got := heldAfter(lane, before); got != "first next" {
		t.Fatalf("the server gets %q, want the input before the refused one and the input after the queue is free", got)
	}
}
