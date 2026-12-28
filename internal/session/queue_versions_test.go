package session

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestQueueLegacyReceiptHistory(t *testing.T) {
	for _, shortened := range []bool{false, true} {
		t.Run(fmt.Sprintf("shortened=%t", shortened), func(t *testing.T) {
			var raw strings.Builder
			raw.WriteString(`{"seq":257,"sent":[`)
			for n := 2; n <= 257; n++ {
				if shortened && n == 2 {
					continue
				}
				fmt.Fprintf(&raw, `{"id":"q%d","pinned":%t},`, n, !shortened)
			}
			raw.WriteString(`{"window":"w","id":"q1","pinned":true,"position":{"ticket":"qs.one","thread":"thread","pid":18}}],"panes":[{"window":"w","entries":[{"id":"q1","stalled":true,"submitted":123}]}]}`)
			var dr handoffDaemon
			if err := json.Unmarshal([]byte(raw.String()), &dr.Queue); err != nil {
				t.Fatal(err)
			}
			dr.ProtocolPanes = map[string]string{"w": "codex"}
			if notices := dr.prepareLegacyQueue(); !strings.Contains(notices["w"], "prompt IDs") {
				t.Fatal(notices)
			}
			var q agentQueues
			q.restore(dr.Queue)
			count, first := 256, "q2"
			if shortened {
				count, first = 255, "q3"
			}
			for range 2 {
				public := q.sent.snapshot()
				if len(public) != count || public[0].ID != first || public[count-1].ID != "q257" {
					t.Fatalf("wrong public history: %d", len(public))
				}
				p, ok := q.sent.byTicket("qs.one")
				if !ok || !p.Expired || !p.Pinned || q.panes["w"].entries[0].delivery == nil {
					t.Fatalf("lost private receipt: %+v", p)
				}
				wire, err := json.Marshal(q.handoffState())
				if err != nil {
					t.Fatal(err)
				}
				var next handoffDaemon
				if err := json.Unmarshal(wire, &next.Queue); err != nil {
					t.Fatal(err)
				}
				if !next.Queue.Receipts || next.prepareLegacyQueue() != nil {
					t.Fatal("new snapshot treated as legacy")
				}
				var old HandoffAccepts
				if err := json.Unmarshal([]byte(`{"handoff":[2,5],"agent_news":true}`), &old); err != nil {
					t.Fatal(err)
				}
				if old.QueueReceipts || !next.needsQueueReceipts() || !LocalHandoffAccepts("").QueueReceipts {
					t.Fatal("legacy reader could receive pinned history")
				}
				q = agentQueues{}
				q.restore(next.Queue)
			}
		})
	}
}

func TestQueueLegacySubmission(t *testing.T) {
	var dr handoffDaemon
	if err := json.Unmarshal([]byte(`{"protocol_panes":{"a":"codex","b":"codex","c":"acp"},"queue":{"typed":[{"window":"a","at":1},{"window":"c","at":2}],"panes":[{"window":"b","entries":[{"id":"q1","stalled":true,"submitted":123}]}]}}`), &dr); err != nil {
		t.Fatal(err)
	}
	notices := dr.prepareLegacyQueue()
	if len(notices) != 1 || !strings.Contains(notices["a"], "Check the conversation") {
		t.Fatal(notices)
	}
	var q agentQueues
	q.restore(dr.Queue)
	if q.count("a") != 0 || q.count("b") != 1 || q.panes["b"].entries[0].asks != asksTyped {
		t.Fatal("a legacy submission could replay or disappear")
	}
}

func TestQueueReceiptPreflight(t *testing.T) {
	var d Daemon
	q := &d.queue
	check := func(want bool) {
		t.Helper()
		record := handoffDaemon{Queue: q.handoffState(), ProtocolPanes: stringSyncMap(&d.protocolPanes)}
		if d.needsQueueReceipts() != want || record.needsQueueReceipts() != want {
			t.Fatalf("preflight and manifest must both require receipts=%t", want)
		}
	}
	q.panes = map[string]*paneQueue{"w": {entries: []*queueEntry{{id: "q1", state: queueWaiting}}}}
	check(false)
	d.markProtocolPane("w", "codex")
	check(true)
	q.panes["w"].entries[0].mailWake = true
	check(false)
	delete(q.panes, "w")
	q.sent.add(sentPrompt{ID: "q1", Window: "w", Position: promptPosition{Ticket: "qs.one"}, Took: true})
	check(true)
	q.sent.forget("q1")
	check(false)
}
