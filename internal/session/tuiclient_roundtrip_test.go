package session

import (
	"net"
	"slices"
	"sync"
	"testing"
	"time"
)

// TestConcurrentRoundTripsGetTheirOwnReplies runs two round-trips that await
// the same response type at once. Replies carry the request id, so both go
// out together and each waiter gets its own reply, even when the daemon
// answers them in reverse order.
func TestConcurrentRoundTripsGetTheirOwnReplies(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()

	c := newTestTUIClient(client)
	c.StartReadLoop()
	defer c.Close()

	type req struct {
		typ MessageType
		id  uint64
	}
	arrived := make(chan req, 4)
	go func() {
		for {
			m, err := ReadMessage(server)
			if err != nil {
				return
			}
			arrived <- req{m.Type, m.ReqID}
		}
	}()

	type result struct {
		name, want string
		err        error
	}
	results := make(chan result, 2)
	roundTrip := func(reqType MessageType, want string) {
		msg, err := NewMessage(reqType, &KillPayload{SessionName: want})
		if err != nil {
			results <- result{err: err}
			return
		}
		resp, err := c.sendAndWaitResponse(msg, MsgSessionList, MsgError)
		if err != nil {
			results <- result{err: err}
			return
		}
		var payload SessionListPayload
		if err := resp.ParsePayload(&payload); err != nil {
			results <- result{err: err}
			return
		}
		got := ""
		if len(payload.Sessions) > 0 {
			got = payload.Sessions[0].Name
		}
		results <- result{name: got, want: want}
	}

	go roundTrip(MsgKill, "kill")
	go roundTrip(MsgList, "list")

	var reqs []req
	for range 2 {
		select {
		case r := <-arrived:
			reqs = append(reqs, r)
		case <-time.After(2 * time.Second):
			t.Fatalf("only %d of 2 round-trips reached the daemon before any reply; they ran one at a time", len(reqs))
		}
	}

	var writeMu sync.Mutex
	for _, r := range slices.Backward(reqs) {
		marker := "list"
		if r.typ == MsgKill {
			marker = "kill"
		}
		resp, _ := NewMessage(MsgSessionList, &SessionListPayload{Sessions: []SessionInfo{{Name: marker}}})
		resp.ReqID = r.id
		writeMu.Lock()
		_ = WriteMessage(server, resp)
		writeMu.Unlock()
	}

	for range 2 {
		select {
		case r := <-results:
			if r.err != nil {
				t.Fatalf("round-trip failed: %v", r.err)
			}
			if r.name != r.want {
				t.Fatalf("The %q request received the reply for %q.", r.want, r.name)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("a waiter never received its response")
		}
	}
}

func newTestTUIClient(conn net.Conn) *TUIClient {
	c := NewTUIClient()
	c.conn = conn
	return c
}
