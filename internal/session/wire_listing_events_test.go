package session

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"
)

// TestReadOnlyVerbsDoNotWakeListingNotifier verifies that idle heartbeats and
// read-only listing verbs (hello, list-sessions, list-agents, list-hosts,
// list-attention) do not wake listingNotifier, while mutating verbs still do.
func TestReadOnlyVerbsDoNotWakeListingNotifier(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, err := d.manager.CreateSession("s0", &SessionConfig{}, 120, 40)
	if err != nil {
		t.Fatal(err)
	}
	stopSessionSaver(sess)

	// Attach one TUI client with ListingPush so listingNotifier has a reader.
	c, err := net.DialTimeout("unix", sp, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	br := bufio.NewReader(c)
	m, _ := NewMessage(MsgHello, &HelloPayload{Version: "test", Protocol: ProtocolVersion, ListingPush: true})
	_ = WriteMessage(c, m)
	_, _ = ReadMessage(br)
	m, _ = NewMessage(MsgAttach, &AttachPayload{SessionName: "s0", Width: 120, Height: 40})
	_ = WriteMessage(c, m)
	_, _ = ReadMessage(br)

	waitIdleSettled(t, []idleCounters{{"listing", &d.wakes.listingTicks}}, 2*listingPushGap, 15*time.Second)

	vc := dialVerb(t, sp)
	ticks0 := d.wakes.listingTicks.Load()
	for i, verb := range []string{"hello", "list-sessions", "list-agents", "list-hosts", "list-attention"} {
		_ = vc.call(t, fmt.Sprintf(`{"id":%d,"verb":%q,"params":{}}`, i+1, verb))
	}
	time.Sleep(400 * time.Millisecond)
	if got := d.wakes.listingTicks.Load() - ticks0; got != 0 {
		t.Fatalf("read-only verbs woke listingNotifier %d times, want 0", got)
	}

	// A mutating verb must still wake listingNotifier.
	_ = vc.call(t, `{"id":99,"verb":"new-session","params":{"name":"s1"}}`)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if d.wakes.listingTicks.Load() > ticks0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("mutating verb new-session did not wake listingNotifier")
}

// TestEventHubSharesEncodedJSONAcrossSubscribers checks that multiple
// subscribers receive identical valid JSON lines when eventHub pre-encodes a
// multi-subscriber event once, and that EventOutput skips scanning when no
// subscriber admits output.
func TestEventHubSharesEncodedJSONAcrossSubscribers(t *testing.T) {
	d, sp := startTestDaemon(t)
	var conns []*verbConn
	for i := range 4 {
		vc := dialVerb(t, sp)
		_ = vc.call(t, fmt.Sprintf(`{"id":%d,"verb":"subscribe","params":{"types":["agent-state"]}}`, i+1))
		conns = append(conns, vc)
	}

	// Publish EventOutput with 0 output subscribers: seq advances, subscribers receive nothing.
	seq0 := d.events.currentSeq()
	d.events.publish(streamEvent{Type: EventOutput, Session: "s0", Window: "w1", Bytes: 128})
	if got := d.events.currentSeq(); got != seq0+1 {
		t.Fatalf("EventOutput seq = %d, want %d", got, seq0+1)
	}

	const nEvents = 50
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for idx, vc := range conns {
		wg.Add(1)
		go func(i int, c *verbConn) {
			defer wg.Done()
			for k := range nEvents {
				_ = c.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
				line, err := c.r.ReadBytes('\n')
				if err != nil {
					errs <- fmt.Errorf("sub %d ev %d read: %w", i, k, err)
					return
				}
				var got map[string]any
				if err := json.Unmarshal(line, &got); err != nil {
					errs <- fmt.Errorf("sub %d ev %d bad JSON %q: %w", i, k, string(line), err)
					return
				}
				if got["type"] != EventAgentState || got["body"] != fmt.Sprintf("step %d", k) {
					errs <- fmt.Errorf("sub %d ev %d mismatch: %v", i, k, got)
					return
				}
			}
		}(idx, vc)
	}
	for k := range nEvents {
		d.events.publish(streamEvent{
			Type:    EventAgentState,
			Session: "s0",
			Window:  "w1",
			State:   "working",
			Body:    fmt.Sprintf("step %d", k),
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
