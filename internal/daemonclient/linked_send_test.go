package daemonclient

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

func TestOldLinkedSender(t *testing.T) {
	for verb, field := range map[string]string{"queue-prompt": "client_id", "send-agent-message": "delivery_id"} {
		for _, drop := range []bool{false, true} {
			t.Run(fmt.Sprint(verb, "/", drop), func(t *testing.T) {
				local, far := net.Pipe()
				defer local.Close()
				defer far.Close()
				c := New(local, nil)
				c.SetHost("build")
				redials := 0
				c.SetRedial(func() (*VerbClient, error) { redials++; return nil, fmt.Errorf("unexpected redial") })
				requests := make(chan map[string]any, 2)
				go func() {
					defer far.Close()
					scan := bufio.NewScanner(far)
					for n := 1; n <= 2 && scan.Scan(); n++ {
						var r struct {
							Params map[string]any `json:"params"`
						}
						if json.Unmarshal(scan.Bytes(), &r) != nil {
							return
						}
						requests <- r.Params
						if n == 1 {
							fmt.Fprintf(far, "{\"id\":1,\"error\":{\"code\":\"invalid_params\",\"message\":\"verb %s has no parameter %s\"}}\n", verb, field)
						} else if !drop {
							fmt.Fprintln(far, `{"id":2,"result":{"ok":true}}`)
						}
					}
				}()
				p := map[string]any{"text": "work"}
				raw, err := c.CallWithTimeout(verb, p, time.Second)
				if (drop && !VerbReplyLost(err)) || (!drop && (err != nil || string(raw) != `{"ok":true}`)) || redials != 0 || len(requests) != 2 {
					t.Fatalf("reply %s error %v redials %d requests %d", raw, err, redials, len(requests))
				}
				first, next := <-requests, <-requests
				if first[field] == nil || next[field] != nil || p[field] != nil || next["text"] != "work" {
					t.Fatalf("first %v, next %v, caller %v", first, next, p)
				}
			})
		}
	}
}

func TestLinkedSendLeavesAnEditUntagged(t *testing.T) {
	edit := map[string]any{"replace_id": "q1", "original": "old", "text": "new"}
	_, err := LinkedSend("queue-prompt", edit, func(p map[string]any) (json.RawMessage, error) {
		if p["client_id"] != nil {
			t.Errorf("the edit carries client_id %v, and the daemon refuses it", p["client_id"])
		}
		return nil, nil
	}, func(error) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
}

func TestLinkedSendNeverDowngradesAfterLoss(t *testing.T) {
	for _, lost := range []bool{true, false} {
		n := 0
		_, err := LinkedSend("queue-prompt", map[string]any{"client_id": "once"}, func(p map[string]any) (json.RawMessage, error) {
			n++
			if p["client_id"] != "once" {
				t.Fatal("The retry lost its ID")
			}
			if lost && n == 1 {
				return nil, io.EOF
			}
			name := "expect"
			if lost {
				name = "client_id"
			}
			return nil, &VerbCallError{Code: "invalid_params", Message: "verb queue-prompt has no parameter " + name}
		}, func(error) bool { return true })
		if err == nil || lost && n != 2 || !lost && n != 1 {
			t.Fatalf("lost %v, calls %d, error %v", lost, n, err)
		}
	}
}
