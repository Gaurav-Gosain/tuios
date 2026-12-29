package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCopyInitialResultJSON(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		var out bytes.Buffer
		f := newFollower(nil, outJSON, false)
		f.stdout, f.stderr, f.status = &out, &out, nil
		r := &copyRow{ID: "c1", State: "done", ConflictsLeft: 1}
		f.add(r)
		if duplicate {
			f.update(r)
		}
		close(f.events)
		f.run(nil)
		code := f.summary()
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		var last struct {
			Event string
			Exit  int
		}
		if code != exitCopyPartial || len(lines) != 2 || json.Unmarshal([]byte(lines[1]), &last) != nil || last.Event != "done" || last.Exit != code {
			t.Errorf("duplicate %t, exit %d, expected one final event with that exit, got %q", duplicate, code, out.String())
		}
	}
}
