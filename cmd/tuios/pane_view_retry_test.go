package main

import (
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestTMLPaneKeepsALostReplyAfterSendingInput(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	client, server := net.Pipe()
	c := &tmlPaneConn{client: daemonclient.New(client, nil)}
	defer c.close()
	got := make(chan string, 1)
	go func() {
		defer server.Close()
		var req struct {
			Verb string `json:"verb"`
		}
		if err := json.NewDecoder(server).Decode(&req); err != nil {
			got <- err.Error()
			return
		}
		got <- req.Verb
	}()
	_, err := c.call("tml-input", map[string]any{"surface": "s1", "events": []map[string]string{{"name": "hello"}}}, time.Second)
	if verb := <-got; verb != "tml-input" {
		t.Fatalf("The server got %q.", verb)
	}
	if !daemonclient.VerbReplyLost(err) || c.client != nil {
		t.Fatalf("The viewer retried a delivered request or kept its connection. Error %v.", err)
	}
}
