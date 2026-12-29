package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"tuios.dev/progstatus"
)

func TestCopyProgressLost(t *testing.T) {
	const running = `"result":{"transfers":[{"id":"c1","name":"sample","state":"running","size":8,"done":4}]}`
	for _, tc := range []struct {
		name, reply string
		want        progstatus.State
		code        int
	}{
		{"confirmed", `"result":{"transfers":[{"id":"c1","name":"sample","state":"done"}]}`, progstatus.Done, 0},
		{"lost", `"error":{"code":"no_transfer","message":"gone"}`, progstatus.Error, 1},
		{"stopped", "", progstatus.Error, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			f := newFollower(listAnswers(t, running, tc.reply), outQuiet, false)
			f.stdout, f.stderr = io.Discard, io.Discard
			f.dial = nil
			f.status = &transferStatus{w: &buf}
			f.add(&copyRow{ID: "c1", State: "queued"})
			stop := make(chan struct{})
			if tc.reply == "" {
				close(stop)
			} else {
				close(f.events)
			}
			f.run(stop)
			code := f.summary()
			body := strings.TrimSuffix(strings.TrimPrefix(buf.String(), "\x1b]7501;"), "\x1b\\")
			rep, ok := progstatus.Parse([]byte(body), buf.Len())
			if !ok || code != tc.code || rep.State != tc.want || rep.Progress != progstatus.NoProgress {
				t.Errorf("exit %d, final status %q at %d, want exit %d and %q", code, rep.State, rep.Progress, tc.code, tc.want)
			}
		})
	}
}
