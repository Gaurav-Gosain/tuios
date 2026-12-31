package session

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

type holdReply struct{ bytes.Buffer }

func (r *holdReply) Close() error { return nil }

func (r *holdReply) client(message string) *hostFiles {
	replies := fmt.Sprintf("{\"error\":{\"code\":\"invalid_params\",\"message\":%q}}\n{\"result\":{\"path\":\"/fallback\"}}\n", message)
	return &hostFiles{rw: r, br: bufio.NewReader(strings.NewReader(replies))}
}

func TestHostFilesNeverDropsANamedHold(t *testing.T) {
	for _, verb := range []string{"file-stat", "open-file-stream", "file-mkdir", "file-commit", "file-remove"} {
		r := new(holdReply)
		c := r.client("verb " + verb + " has no parameter hold")
		_, err := c.call(t.Context(), verb, map[string]any{"path": "/out", "hold": "request-01"}, time.Second)
		if err == nil || c.id != 1 {
			t.Errorf("%s proceeded without its hold: %s", verb, r.String())
		}
	}
}

func TestHostFilesRetriesOnlyAnUnsupportedEmptyHold(t *testing.T) {
	for _, message := range []string{"verb file-stat has no parameter hold", "verb file-stat has no parameter path", "verb file-remove has no parameter hold"} {
		r := new(holdReply)
		c := r.client(message)
		params := map[string]any{"path": "/out", "hold": ""}
		_, err := c.call(t.Context(), "file-stat", params, time.Second)
		if message == "verb file-stat has no parameter hold" {
			if err != nil || c.id != 2 || strings.Count(r.String(), `"hold"`) != 1 || params["hold"] != "" {
				t.Errorf("empty hold: %v, %s", err, r.String())
			}
		} else if err == nil || c.id != 1 {
			t.Errorf("unexpected retry: %s", r.String())
		}
	}
}

func TestReceiveDirDoesNotRetryAnInvalidHold(t *testing.T) {
	d := new(Daemon)
	calls := 0
	d.dialFiles = func(context.Context, string, bool) (*hostFiles, error) {
		calls++
		return new(holdReply).client("invalid hold"), nil
	}
	_, err := (fileEnd{d: d, host: "build", hold: "request-01"}).receiveDir(t.Context())
	if err == nil || calls != 1 {
		t.Errorf("invalid hold: got %d calls, %v", calls, err)
	}
}
