package appui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type stubDaemon struct {
	mu       sync.Mutex
	calls    map[string]int
	subConns []net.Conn
}

func newStubDaemon() *stubDaemon {
	return &stubDaemon{calls: map[string]int{}}
}

func (s *stubDaemon) count(verb string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[verb]
}

func (s *stubDaemon) resetCounts() {
	s.mu.Lock()
	clear(s.calls)
	s.mu.Unlock()
}

func (s *stubDaemon) emit(ev string) {
	s.mu.Lock()
	conns := append([]net.Conn(nil), s.subConns...)
	s.mu.Unlock()
	for _, c := range conns {
		_, _ = c.Write([]byte(ev + "\n"))
	}
}

func (s *stubDaemon) Open(_ context.Context, _ dc.OpenOptions) (net.Conn, error) {
	client, server := net.Pipe()
	go s.serve(server)
	return client, nil
}

func (s *stubDaemon) Status() dc.TransportStatus {
	return dc.TransportStatus{Name: "stub", State: dc.TransportUp}
}
func (s *stubDaemon) Caps() dc.Caps { return 0 }
func (s *stubDaemon) Close() error  { return nil }

func (s *stubDaemon) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	br := bufio.NewReader(c)
	for {
		line, err := br.ReadBytes('\n')
		if err != nil {
			return
		}
		var req struct {
			ID   json.RawMessage `json:"id"`
			Verb string          `json:"verb"`
		}
		if json.Unmarshal(line, &req) != nil {
			return
		}
		s.mu.Lock()
		s.calls[req.Verb]++
		s.mu.Unlock()

		var res string
		switch req.Verb {
		case "hello":
			res = `{"version":"test","protocol":1}`
		case "list-agents":
			res = `{"agents":[{"window_id":"w1","session":"s0","name":"agent1","state":"working"}]}`
		case "list-attention":
			res = `{"items":[]}`
		case "list-sessions":
			res = `{"sessions":[{"name":"s0","window_count":1}]}`
		case "list-hosts":
			res = `{"hosts":[]}`
		case "subscribe":
			_, _ = fmt.Fprintf(c, `{"id":%s,"result":{"type":"subscribed"}}`+"\n", req.ID)
			s.mu.Lock()
			s.subConns = append(s.subConns, c)
			s.mu.Unlock()
			// Hold open until peer closes.
			_, _ = br.ReadByte()
			return
		default:
			res = `{}`
		}
		_, _ = fmt.Fprintf(c, `{"id":%s,"result":%s}`+"\n", req.ID, res)
	}
}

func TestModelWatchCoalescesAndScopesRefreshes(t *testing.T) {
	stub := newStubDaemon()
	r := dc.NewRemote(stub, "test")
	var changes atomic.Int64
	m := NewModel(r, func() { changes.Add(1) })
	m.settle = 80 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.Watch(ctx)
	}()

	// Wait for WatchUp immediate full refresh.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if m.State().Fresh() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !m.State().Fresh() {
		t.Fatal("Model never became Fresh after WatchUp")
	}
	if stub.count("list-agents") != 1 || stub.count("list-sessions") != 1 || stub.count("list-attention") != 1 || stub.count("list-hosts") != 1 {
		t.Fatalf("WatchUp calls = agents:%d sessions:%d attention:%d hosts:%d, want 1 each",
			stub.count("list-agents"), stub.count("list-sessions"), stub.count("list-attention"), stub.count("list-hosts"))
	}

	// 1. Burst of 20 rapid window-retitled + agent-state events over 40ms must coalesce into 1 scoped refresh (agents + sessions ONLY).
	stub.resetCounts()
	for i := range 20 {
		if i%2 == 0 {
			stub.emit(fmt.Sprintf(`{"seq":%d,"type":"window-retitled","session":"s0","window":"w1","title":"step %d"}`, i+1, i))
		} else {
			stub.emit(fmt.Sprintf(`{"seq":%d,"type":"agent-state","session":"s0","window":"w1","state":"working"}`, i+1))
		}
		time.Sleep(2 * time.Millisecond)
	}
	time.Sleep(250 * time.Millisecond)

	if got := stub.count("list-agents"); got != 1 {
		t.Fatalf("20-event burst called list-agents %d times, want 1", got)
	}
	if got := stub.count("list-sessions"); got != 1 {
		t.Fatalf("20-event burst called list-sessions %d times, want 1", got)
	}
	if got := stub.count("list-attention"); got != 0 {
		t.Fatalf("20-event burst called list-attention %d times, want 0", got)
	}
	if got := stub.count("list-hosts"); got != 0 {
		t.Fatalf("20-event burst called list-hosts %d times, want 0", got)
	}

	// 2. host-changed must refresh ONLY list-hosts.
	stub.resetCounts()
	stub.emit(`{"seq":30,"type":"host-changed","host":"mac"}`)
	time.Sleep(200 * time.Millisecond)

	if got := stub.count("list-hosts"); got != 1 {
		t.Fatalf("host-changed called list-hosts %d times, want 1", got)
	}
	if stub.count("list-agents") != 0 || stub.count("list-sessions") != 0 || stub.count("list-attention") != 0 {
		t.Fatalf("host-changed called extra verbs: agents=%d sessions=%d attention=%d",
			stub.count("list-agents"), stub.count("list-sessions"), stub.count("list-attention"))
	}

	// 3. session-labelled must refresh ONLY list-sessions.
	stub.resetCounts()
	stub.emit(`{"seq":31,"type":"session-labelled","session":"s0"}`)
	time.Sleep(200 * time.Millisecond)

	if got := stub.count("list-sessions"); got != 1 {
		t.Fatalf("session-labelled called list-sessions %d times, want 1", got)
	}
	if stub.count("list-agents") != 0 || stub.count("list-hosts") != 0 || stub.count("list-attention") != 0 {
		t.Fatalf("session-labelled called extra verbs: agents=%d hosts=%d attention=%d",
			stub.count("list-agents"), stub.count("list-hosts"), stub.count("list-attention"))
	}

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Model.Watch did not exit after ctx cancel")
	}
}
