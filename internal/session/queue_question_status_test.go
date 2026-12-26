package session

import "testing"

func restoredQueue(t *testing.T, q *agentQueues, path string) *agentQueues {
	t.Helper()
	next := new(agentQueues)
	if path == "handoff" {
		var wire handoffQueue
		roundTripJSON(t, q.handoffState(), &wire)
		next.restore(wire)
		return next
	}
	saved := newSavedMessages()
	for _, row := range q.savedRows(false) {
		r := decodeLogRow(encodeLogRow(nil, row))
		if r == nil {
			t.Fatal("cannot read the queue row")
		}
		saved.apply(r)
	}
	for _, p := range saved.panes {
		next.restorePaneLocked(p)
	}
	return next
}

func TestExpectQueueSubmissionStatus(t *testing.T) {
	for _, path := range []string{"handoff", "log"} {
		for _, step := range []string{queueWaiting, queueStalled, asksChat, asksSender, asksTyped} {
			for _, status := range []string{"unsent", "submitted", "unknown"} {
				t.Run(path+"/"+step+"/"+status, func(t *testing.T) {
					e := &queueEntry{id: "q1", by: queueByHuman, state: step, submissionUnknown: status == "unknown"}
					if status == "submitted" {
						e.submitted = 123
					}
					if step != queueWaiting && step != queueStalled {
						e.state, e.asks = queueAsks, step
					}
					q := &agentQueues{panes: map[string]*paneQueue{"w": {sid: "sid", session: "work", entries: []*queueEntry{e, {id: "q2", by: queueByHuman, state: queueWaiting}}}}}
					for _, hop := range []string{path, "handoff", "log"} {
						q = restoredQueue(t, q, hop)
						head := q.panes["w"].entries[0]
						if head.submitted != e.submitted || head.submissionUnknown != e.submissionUnknown {
							t.Fatalf("after %s: submitted=%d unknown=%v", hop, head.submitted, head.submissionUnknown)
						}
						if e.asks != "" && head.asks != e.asks {
							t.Fatalf("after %s: question changed to %q", hop, head.asks)
						}
						if status != "unsent" && head.state == queueWaiting {
							t.Fatalf("after %s: the queue can repeat a paste", hop)
						}
					}
					_, _, notices := q.dropWindow("w")
					want := 1
					if status == "unsent" {
						want = 2
					}
					if len(notices) != want || notices[want-1].Queued != "q2" {
						t.Fatalf("got %d notices, want %d ending with q2", len(notices), want)
					}
				})
			}
		}
	}
}

func TestExpectQueueLogMarks(t *testing.T) {
	for _, reason := range []string{asksChat, asksSender} {
		t.Run(reason, func(t *testing.T) {
			q := &agentQueues{log: &messageLog{path: "test", failing: true}}
			e := &queueEntry{id: "q1", state: queueAsks, asks: reason, submissionUnknown: true, marked: true}
			q.unmarkLocked("w", e)
			s := newSavedMessages()
			s.apply(&logRow{Op: rowQueue, Window: "w", Entry: &handoffQueueEntry{ID: "q1"}})
			for _, row := range q.log.pending {
				s.apply(decodeLogRow(encodeLogRow(nil, row)))
			}
			next := new(agentQueues)
			next.restorePaneLocked(s.panes["w"])
			got := next.panes["w"].entries[0]
			if got.asks != reason || !got.submissionUnknown {
				t.Errorf("question=%q unknown=%v", got.asks, got.submissionUnknown)
			}
		})
	}
	for _, op := range []string{rowTyping, rowUntyped, rowHandOver} {
		t.Run(op, func(t *testing.T) {
			s := newSavedMessages()
			s.apply(&logRow{Op: rowQueue, Window: "w", Entry: &handoffQueueEntry{ID: "q1", Submitted: new(int64)}})
			if op == rowUntyped {
				s.apply(&logRow{Op: rowTyping, Window: "w", Name: "q1"})
			}
			s.apply(&logRow{Op: op, Window: "w", Name: "q1"})
			q := new(agentQueues)
			q.restorePaneLocked(s.panes["w"])
			q = restoredQueue(t, q, "log")
			e := q.panes["w"].entries[0]
			if unknown := op != rowUntyped; e.submissionUnknown != unknown || (e.asks == asksTyped) != unknown {
				t.Errorf("unknown=%v asks=%q", e.submissionUnknown, e.asks)
			}
		})
	}
}

func TestExpectInFlightSubmission(t *testing.T) {
	for _, path := range []string{"handoff", "log"} {
		for _, status := range []string{"typing", "submitted", "unknown"} {
			t.Run(path+"/"+status, func(t *testing.T) {
				e := &queueEntry{id: "q1", state: queueDelivering, submissionUnknown: status == "unknown"}
				if status == "submitted" {
					e.submitted = 123
				}
				q := &agentQueues{panes: map[string]*paneQueue{"w": {sid: "sid", session: "work", delivering: true, entries: []*queueEntry{e, {id: "q2", by: queueByHuman, state: queueWaiting}}}}}
				next := restoredQueue(t, q, path)
				if path == "handoff" && status == "submitted" {
					if next.typed["w"].at != 123 || len(next.panes["w"].entries) != 1 {
						t.Fatal("the submitted entry stayed in the queue")
					}
				} else if first := next.panes["w"].entries[0]; first.state == queueWaiting || !first.mayHaveSubmitted() {
					t.Errorf("restored an in-flight message as %s", first.state)
				}
				_, _, notices := next.dropWindow("w")
				if len(notices) != 1 || notices[0].Queued != "q2" {
					t.Fatalf("got %d failures, want only q2", len(notices))
				}
			})
		}
	}
}

func TestExpectLegacyQuestionHistory(t *testing.T) {
	for _, why := range []string{asksChat, asksSender} {
		for _, record := range []string{"waiting", "stalled", "missing"} {
			t.Run(why+"/"+record, func(t *testing.T) {
				wire := stalledQueueRecord(t, "legacy", true)
				wire.Panes[0].Entries[0].Asks = why
				switch record {
				case "waiting":
					wire.Sent[0].At, wire.Sent[0].Stalled = 0, false
				case "missing":
					wire.Sent = nil
				}
				q := new(agentQueues)
				q.restore(wire)
				q = restoredQueue(t, q, "log")
				e := q.panes["w"].entries[0]
				if e.asks != why || e.submissionUnknown != (record != "waiting") {
					t.Errorf("question=%q unknown=%v", e.asks, e.submissionUnknown)
				}
			})
		}
	}
}
