package session

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// TestMailGoesOutWhenTheLinkComesBackDuringAFailedSend brings the link up
// just after a failed send found it down. The kick of the link must start a
// new delivery. If it is lost, the message waits until the link drops again.
func TestMailGoesOutWhenTheLinkComesBackDuringAFailedSend(t *testing.T) {
	d, _ := startTestDaemon(t)
	o := newHostOutbox(d)
	calls := make(chan struct{}, 8)
	kicked := false
	o.failCall = func(json.RawMessage) error {
		calls <- struct{}{}
		return errors.New("the link is down")
	}
	o.upCall = func(host string) bool {
		if !kicked {
			kicked = true
			o.kick(host)
		}
		return false
	}
	o.entries = []outboxEntry{{ID: 1, Host: "build", Session: "far", Params: json.RawMessage("{}")}}
	o.kick("build")
	for i := range 2 {
		select {
		case <-calls:
		case <-time.After(5 * time.Second):
			t.Fatalf("the message was sent %d times, want a second send after the link came back", i)
		}
	}
}
