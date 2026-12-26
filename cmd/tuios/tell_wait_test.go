package main

import (
	"encoding/json"
	"testing"
)

func TestTellWaitOnLink(t *testing.T) {
	for _, tc := range []struct{ host, reply, want string }{
		{"build", `{"id":"q1","delivering":false}`, ""},
		{"build", `{"id":"q1","delivering":true}`, "taken"},
		{"build", `{"id":"q1"}`, "taken"},
		{"", `{"id":"q1","delivering":false}`, "taken"},
	} {
		if got := tellWait(tc.host, json.RawMessage(tc.reply)); got != tc.want {
			t.Errorf("%s %s: wait %q, want %q", tc.host, tc.reply, got, tc.want)
		}
	}
}
