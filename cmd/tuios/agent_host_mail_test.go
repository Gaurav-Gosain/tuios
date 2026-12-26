package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestNewsHostMailWarnings(t *testing.T) {
	raw := json.RawMessage(`{"to":"123456789","message_id":7,"thread_id":2,"saved":false,"warning":"Save failed.","reply_to_missing":true}`)
	var err error
	got := captureStdout(t, func() {
		prev := os.Stderr
		os.Stderr = os.Stdout
		defer func() { os.Stderr = prev }()
		err = printHostMail("work", raw, false)
	})
	if err != nil || !strings.Contains(got, "Save failed.") || !strings.Contains(got, "dropped from the ring") || !strings.Contains(got, "in thread 2") {
		t.Errorf("missing warning or thread: %q (%v)", got, err)
	}
}
