package session

import (
	"bufio"
	"encoding/json"
	"net"
	"testing"
	"time"
)

// TestEventHubDropsWhenQueueFull verifies the slow-subscriber policy: once the
// bounded queue is full, further events are dropped and counted rather than
// blocking the publisher, and the surviving events are the earliest ones.
func TestEventHubDropsWhenQueueFull(t *testing.T) {
	h := newEventHub()
	sub := h.subscribe(eventFilter{}, 4)

	for range 10 {
		h.publish(streamEvent{Type: EventOutput})
	}

	if got := sub.dropped.Load(); got != 6 {
		t.Fatalf("dropped = %d, want 6", got)
	}
	first := <-sub.ch
	if first.Seq != 1 {
		t.Fatalf("first surviving event seq = %d, want 1 (earliest kept)", first.Seq)
	}
}

// TestStreamEventsEmitsGapMarker verifies the streamer surfaces dropped events as
// a gap marker written just before the next surviving event. Events are published
// before the streamer starts (modeling an infinitely slow reader during the
// burst) so drops accumulate deterministically through the real hub.
func TestStreamEventsEmitsGapMarker(t *testing.T) {
	d := NewDaemon(&DaemonConfig{})
	server, client := net.Pipe()
	t.Cleanup(func() { _ = server.Close(); _ = client.Close() })

	cs := &connState{
		conn:             client,
		clientID:         "gap-client",
		done:             make(chan struct{}),
		ptySubscriptions: make(map[string]*ptySubscriber),
	}

	sub := d.events.subscribe(eventFilter{}, 2)
	for range 5 {
		d.events.publish(streamEvent{Type: EventOutput})
	}
	if got := sub.dropped.Load(); got != 3 {
		t.Fatalf("dropped = %d, want 3", got)
	}

	go d.streamEvents(cs, sub)
	t.Cleanup(func() { close(cs.done) })

	r := bufio.NewReader(server)
	read := func() streamEvent {
		t.Helper()
		_ = server.SetReadDeadline(time.Now().Add(3 * time.Second))
		line, err := r.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		var ev streamEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			t.Fatalf("decode %q: %v", string(line), err)
		}
		return ev
	}

	if gap := read(); gap.Type != EventGap || gap.Dropped != 3 {
		t.Fatalf("first line = %+v, want gap with dropped=3", gap)
	}
	if e1 := read(); e1.Seq != 1 {
		t.Fatalf("second line seq = %d, want 1", e1.Seq)
	}
	if e2 := read(); e2.Seq != 2 {
		t.Fatalf("third line seq = %d, want 2", e2.Seq)
	}
}

func TestAppendOutputEventLineMatchesJSON(t *testing.T) {
	cases := []streamEvent{
		{Seq: 42, Type: EventOutput, Session: "s0", Window: "win-1", PTYID: "pty-1", Bytes: 180, BootID: "0123456789abcdef", Time: 1700000000123456789},
		{Type: EventOutput, Session: "work", Bytes: 1},
		{Seq: 9, Type: EventOutput, Session: "s\"<>&", Window: "w\x7f", PTYID: "p", Bytes: 7, BootID: "b", Time: 1},
		{Seq: 3, Type: EventOutput, Session: "s0", Host: "mac", Bytes: 5},
	}
	for i := range cases {
		got, err := appendEventLine(nil, &cases[i])
		if err != nil {
			t.Fatalf("appendEventLine: %v", err)
		}
		raw, err := json.Marshal(cases[i])
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		want := append(escapeC1(raw), '\n')
		if string(got) != string(want) {
			t.Fatalf("appendEventLine(%+v) = %q, want %q", cases[i], got, want)
		}
	}
}

func TestEventHubSubscribeMemoryBounded(t *testing.T) {
	h := newEventHub()
	res := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			s := h.subscribe(eventFilter{}, defaultEventQueue)
			h.unsubscribe(s)
		}
	})
	const maxBytesPerSub = 16 << 10
	if got := res.AllocedBytesPerOp(); got > maxBytesPerSub {
		t.Fatalf("subscribe allocated %d B/op, want <= %d B/op", got, maxBytesPerSub)
	}
}

func TestEventHubRetainedPayloadAfterWrap(t *testing.T) {
	h := newEventHubSize(2)
	a := h.subscribe(eventFilter{}, 8)
	b := h.subscribe(eventFilter{}, 8)
	defer h.unsubscribe(a)
	defer h.unsubscribe(b)
	ev := streamEvent{Type: EventAgentState, State: "working"}
	h.publish(ev)
	ev.State = "done"
	for range 4 {
		h.publish(ev)
	}
	x, y := <-a.ch, <-b.ch
	if x.Seq != 1 || y.Seq != 1 || x.State != "working" || y.State != "working" {
		t.Fatal("a queued event changed after eviction")
	}
	if len(x.encoded) == 0 || len(h.ring[0].encoded) != 0 {
		t.Fatal("unexpected encoding lifetime")
	}
}
