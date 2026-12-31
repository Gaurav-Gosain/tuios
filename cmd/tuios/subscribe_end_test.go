package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestSubscriptionEndHost(t *testing.T) {
	c, server := net.Pipe()
	defer c.Close()
	target := verbTarget{host: "west", client: daemonclient.New(c, bufio.NewReader(c))}
	go func() {
		defer server.Close()
		fmt.Fprintln(server, `{"type":"subscription-ended","reason":"access_changed","body":"The stream ended."}`)
	}()
	var out bytes.Buffer
	err := target.readSubscription(subscribeOptions{timeout: 5000}, &out, nil)
	if err == nil || err.Error() != "The stream ended." {
		t.Fatalf("Expected the end message. Got %v.", err)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["host"] != "west" || got["untrusted"] != true || got["reason"] != "access_changed" {
		t.Fatalf("Unexpected event %s", out.Bytes())
	}
}
