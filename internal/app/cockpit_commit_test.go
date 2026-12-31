package app

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"
)

func TestCockpitCommitChecksPreview(t *testing.T) {
	for _, staged := range []bool{true, false} {
		sh := &ckShip{}
		sends := 0
		status := `{}`
		call := func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
			if verb == "ship-status" {
				return json.RawMessage(status), nil
			}
			sends++
			if verb != "ship-commit" || p["staged"] != staged || p["expected_tree"] != "abc" {
				t.Fatal(verb, p)
			}
			return nil, nil
		}
		run := func() ckShipMsg { return cockpitCommit(call, sh, "s", "w") }
		if run().err == nil || sends != 0 {
			t.Fatal("old daemon")
		}
		status = `{"supports_staged":true,"preview":{"tree":"abc","files":[{"path":"a","added":2}],"staged":` + strconv.FormatBool(staged) + `}}`
		msg := run()
		if msg.preview == nil || sends != 0 || msg.lines[1] != "a (+2 -0)" {
			t.Fatal(msg)
		}
		sh.preview = msg.preview
		if msg := run(); msg.err != nil || sends != 1 {
			t.Fatal(msg)
		}
		status = `{"supports_staged":true,"preview":{"tree":"changed"}}`
		if run().err == nil || sends != 1 {
			t.Fatal("committed after the preview changed")
		}
	}
}
