package agentproto

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
)

type queueCancelReporter struct {
	*fakeReporter
	stop context.CancelFunc
}

func (r *queueCancelReporter) Report(ctx context.Context, state, kind, msg, cond string) error {
	if state == "working" && r.stop != nil {
		r.stop()
	}
	return r.fakeReporter.Report(ctx, state, kind, msg, cond)
}

func (r *queueCancelReporter) ReportActivity(context.Context, Activity) error { return nil }

type queueCancelWriter struct {
	bytes.Buffer
	stop context.CancelFunc
}

func (w *queueCancelWriter) Write(data []byte) (int, error) {
	if w.stop != nil {
		w.stop()
	}
	return w.Buffer.Write(data)
}

func TestQueueCancelAtLaunch(t *testing.T) {
	for _, phase := range []string{"working", "inside write"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r := &queueCancelReporter{fakeReporter: newFakeReporter()}
			w := &queueCancelWriter{}
			want := 0
			if phase == "working" {
				r.stop = cancel
			} else {
				w.stop = cancel
				want = 1
			}
			input, out := io.Pipe()
			defer out.Close()
			c := NewCodex(input, w, "1", func(Event) {})
			c.thread = "thread"
			s := &Session{Agent: c, Reporter: r, Out: io.Discard, r: newRenderer(), ready: true, conversation: c.thread}
			turns := make(chan turnResult, 1)
			var parser keyParser
			ticket, stage := QueueInput("one")
			for _, k := range parser.feed(stage) {
				s.onKey(ctx, k, turns)
			}
			s.feed = &feed{act: r, wake: make(chan struct{}, 1)}
			commit := QueueSubmit(ticket, false)
			for _, k := range parser.feed(commit) {
				s.onKey(ctx, k, turns)
			}
			if rep := r.next(t); rep.state != "working" {
				t.Fatal(rep)
			}
			result := <-turns
			if !result.unconfirmed || !errors.Is(result.err, context.Canceled) {
				t.Fatalf("result %+v", result)
			}
			s.endTurn(result)
			for _, k := range parser.feed(commit) {
				s.onKey(t.Context(), k, turns)
			}
			if starts := bytes.Count(w.Bytes(), []byte("turn/start")); starts != want || len(s.feed.acts) != 0 || s.draft != nil || s.work != workNone {
				t.Fatalf("turn/start=%d, want %d, receipts=%d, work=%v", starts, want, len(s.feed.acts), s.work)
			}
		})
	}
}
