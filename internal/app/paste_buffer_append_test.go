package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestNewestBufferNeedsARead(t *testing.T) {
	for _, tc := range []struct {
		name   string
		data   string
		err    error
		create bool
	}{
		{"timeout", "", context.DeadlineExceeded, false},
		{"unavailable", "", errors.New("unavailable"), false},
		{"invalid JSON", "{", nil, false},
		{"missing name", `{"data_b64":"YQ=="}`, nil, false},
		{"missing text", `{"name":"buffer0"}`, nil, false},
		{"bad base64", `{"name":"buffer0","data_b64":"!"}`, nil, false},
		{"empty", "", &session.VerbCallError{Code: session.ErrVerbNoBuffer, Message: "no buffer"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m OS
			m.IsDaemonSession = true
			calls := 0
			m.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
				calls++
				if calls == 1 && verb == "show-buffer" && len(p) == 1 && p["encoding"] == "base64" {
					return json.RawMessage(tc.data), tc.err
				}
				if tc.create && calls == 2 && verb == "set-buffer" && len(p) == 1 && p["data"] == "tail" {
					return json.RawMessage(`{"name":"buffer0","stored":true}`), nil
				}
				t.Fatalf("unexpected request %s %v", verb, p)
				return nil, nil
			}, nil)
			got := m.AppendToNewestBuffer("tail", false)().(PasteBufferAppendedMsg)
			if tc.create {
				if calls != 2 || got.Err != nil || got.Name != "buffer0" || got.Data != "tail" || got.Added != 4 {
					t.Fatalf("create: %+v, %d calls", got, calls)
				}
				return
			}
			if calls != 1 || got.Err == nil || tc.err != nil && !errors.Is(got.Err, tc.err) || got.Name != "" || got.Data != "" || got.Added != 0 {
				t.Fatalf("read failure: %+v, %d calls", got, calls)
			}
		})
	}
}
