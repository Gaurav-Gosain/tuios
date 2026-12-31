package daemonclient

import (
	"bufio"
	"errors"
	"testing"
)

func TestReadStateDrainsReplies(t *testing.T) {
	client, server := bufferedPair(t)
	c := New(client, nil)
	go func() {
		r := bufio.NewReader(server)
		for range 2 {
			if _, err := r.ReadBytes('\n'); err != nil {
				return
			}
		}
		_, _ = server.Write([]byte("{\"id\":1,\"error\":{\"code\":\"gone\"}}\n{\"id\":2,\"result\":2}\n"))
		if _, err := r.ReadBytes('\n'); err == nil {
			_, _ = server.Write([]byte("{\"id\":3,\"result\":3}\n"))
		}
	}()
	reads := []*StateRead{{Verb: "list-windows"}, {Verb: "session-info"}}
	if err := c.ReadState(reads); err != nil || VerbErrCode(reads[0].Err) != "gone" || string(reads[1].Result) != "2" {
		t.Fatalf("unexpected replies: %v, %v, %s", err, reads[0].Err, reads[1].Result)
	}
	if raw, err := c.Call("list-sessions", nil); err != nil || string(raw) != "3" {
		t.Fatalf("the next call received %s, %v", raw, err)
	}
}

func TestReadStateStopsAtMismatchedID(t *testing.T) {
	client, server := bufferedPair(t)
	c := New(client, nil)
	go func() {
		if _, err := bufio.NewReader(server).ReadBytes('\n'); err == nil {
			_, _ = server.Write([]byte("{\"id\":9,\"result\":0}\n"))
		}
	}()
	if err := c.ReadState([]*StateRead{{Verb: "list-windows"}, {Verb: "session-info"}}); !errors.Is(err, ErrVerbClientBroken) {
		t.Fatalf("accepted a reply for another request: %v", err)
	}
	if _, err := c.Call("list-sessions", nil); !errors.Is(err, ErrVerbClientBroken) {
		t.Fatalf("reused the connection: %v", err)
	}
}
