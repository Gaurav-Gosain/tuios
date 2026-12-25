package session

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
)

// TestDeliveryCapKeepsNewestOrderAfterRestart verifies that restarting with
// more than deliveryHistory linked messages across sessions keeps the newest
// 2048 IDs in ascending message order.
func TestDeliveryCapKeepsNewestOrderAfterRestart(t *testing.T) {
	dir := t.TempDir()
	d, _ := startTestDaemonInDir(t, dir)
	for b := range 12 {
		makeSessionWithWindow(t, d, fmt.Sprint("s", b)).persistNow()
	}
	if !d.log.savedBy(time.Now().Add(10 * time.Second)) {
		t.Fatal("setup log did not settle")
	}
	var order []deliveryKey
	for b := range 12 {
		sid := sidOf(d, fmt.Sprint("s", b))
		for i := range 200 {
			key := deliveryKey{Peer: "p", ID: fmt.Sprintf("cap-%d-%d", b, i)}
			_, ok := d.agents.send(sid, AgentMessage{
				Kind:       agentMsgNotice,
				Session:    fmt.Sprint("s", b),
				Text:       key.ID,
				Origin:     AgentOriginLink,
				OriginLink: key.Peer,
				DeliveryID: key.ID,
			})
			if !ok {
				t.Fatal("send failed")
			}
			order = append(order, key)
		}
	}
	if !d.log.savedBy(time.Now().Add(20 * time.Second)) {
		t.Fatal("log did not settle")
	}
	d.Stop()
	_ = os.Remove(filepath.Join(dir, "outbox", "received.json"))

	d2, _ := startTestDaemonInDir(t, dir)
	newest := order[len(order)-deliveryHistory:]
	s := &d2.agents.deliveries
	s.mu.Lock()
	got := append([]deliveryRecord(nil), s.records...)
	s.mu.Unlock()
	if len(got) != deliveryHistory {
		t.Fatalf("got %d records after restart, want %d", len(got), deliveryHistory)
	}
	for i := 1; i < len(got); i++ {
		if got[i].Message <= got[i-1].Message {
			t.Fatalf("records not sorted by message ID at %d: %d <= %d", i, got[i].Message, got[i-1].Message)
		}
	}
	for i, k := range newest {
		if !slices.ContainsFunc(got, func(r deliveryRecord) bool { return r.deliveryKey == k }) {
			t.Fatalf("newest ID %v (%d mails old) lost after restart", k, len(newest)-i)
		}
	}
}

// TestDropInheritedKeepsDeliveryIDs verifies that falling back from an older
// takeover image that wrote messages.log without delivery IDs keeps known IDs.
func TestDropInheritedKeepsDeliveryIDs(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "far").persistNow()
	if !d.log.savedBy(time.Now().Add(5 * time.Second)) {
		t.Fatal("setup")
	}
	params := map[string]any{"session": "far", "text": "took", "delivery_id": "took"}
	first := result(t, sendJSON(t, dialLink(t, sp), 1, params))
	if !d.log.savedBy(time.Now().Add(5 * time.Second)) {
		t.Fatal("settle")
	}
	s := newSavedMessages()
	if _, _, err := readMessageLog(d.log.path, func(r *logRow) {
		if r.Op == rowDelivered {
			return
		}
		if r.Msg != nil {
			r.Msg.DeliveryID = ""
		}
		s.apply(r)
	}); err != nil {
		t.Fatal(err)
	}
	names, _ := d.savedSessions()
	d.dropInherited()
	d.takeSaved(s, names)
	again := result(t, sendJSON(t, dialLink(t, sp), 2, params))
	if again["message_id"] != first["message_id"] {
		t.Fatalf("retry returned message_id %v, want %v", again["message_id"], first["message_id"])
	}
	if got := len(readAll(t, dialVerb(t, sp), "far")); got != 1 {
		t.Fatalf("retry stored %d copies, want 1", got)
	}
}

// TestUpgradeWritesCompatReceiptsWithoutSync verifies that a delivery refused
// while syncing is paused for an upgrade still writes received.json without an
// fsync so stepping back to an older daemon does not duplicate the message.
func TestUpgradeWritesCompatReceiptsWithoutSync(t *testing.T) {
	dir := t.TempDir()
	d1, sp1 := startTestDaemonInDir(t, dir)
	makeSessionWithWindow(t, d1, "far").persistNow()
	if !d1.waitSaves() {
		t.Fatal("setup")
	}
	d1.log.stopSyncing()
	var syncs atomic.Int32
	undo := atomicfile.BeforeSync(func() { syncs.Add(1) })
	params := map[string]any{"session": "far", "text": "in-flight-x", "delivery_id": "x-busy"}
	resp := sendJSON(t, dialLink(t, sp1), 1, params)
	undo()
	if resp["error"] == nil {
		t.Fatalf("expected busy while syncing paused, got %v", resp)
	}
	if got := syncs.Load(); got != 0 {
		t.Fatalf("compat write during paused sync ran %d fsyncs, want 0", got)
	}
	receiptPath := d1.agents.deliveries.path
	logPath := d1.log.path
	data, err := os.ReadFile(receiptPath)
	if err != nil || !strings.Contains(string(data), "x-busy") {
		t.Fatalf("received.json missing x-busy during upgrade: %q %v", data, err)
	}
	d1.Stop()

	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var stripped bytes.Buffer
	for _, line := range bytes.Split(logData, []byte("\n")) {
		if len(line) == 0 || bytes.Contains(line, []byte(`"op":"delivered"`)) {
			continue
		}
		row := decodeLogRow(line)
		if row == nil {
			continue
		}
		if row.Msg != nil {
			row.Msg.DeliveryID = ""
		}
		stripped.Write(encodeLogRow(nil, row))
	}
	if err := os.WriteFile(logPath, stripped.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	_, sp2 := startTestDaemonInDir(t, dir)
	ok := result(t, sendJSON(t, dialLink(t, sp2), 2, params))
	if ok["type"] != "agent_message_sent" {
		t.Fatalf("retry after step-back failed: %v", ok)
	}
	if got := len(readAll(t, dialVerb(t, sp2), "far")); got != 1 {
		t.Fatalf("step-back after in-flight upgrade stored %d copies, want 1", got)
	}
}

// TestHandoffStateLargeMailboxStaysFast verifies that handoffState with 15,360
// live messages and 2,048 delivery records stays linear instead of quadratic.
func TestHandoffStateLargeMailboxStaysFast(t *testing.T) {
	b := newAgentBus()
	const boxes = 60
	var seq uint64
	for i := range deliveryHistory / 2 {
		seq++
		b.deliveries.records = append(b.deliveries.records, deliveryRecord{
			deliveryKey: deliveryKey{Peer: "p", ID: fmt.Sprintf("evicted-%d", i)},
			Message:     seq,
			Thread:      seq,
			SentAt:      int64(seq),
		})
	}
	for bi := range boxes {
		sid := fmt.Sprintf("sid-%d", bi)
		name := fmt.Sprintf("s%d", bi)
		mb := newMailbox(sid, name)
		for i := range agentMailboxMaxMessages {
			seq++
			m := &AgentMessage{
				ID:         seq,
				Kind:       agentMsgNotice,
				Session:    name,
				Text:       "msg",
				Origin:     AgentOriginLink,
				OriginLink: "p",
				DeliveryID: fmt.Sprintf("id-%d-%d", bi, i),
				SentAt:     int64(seq),
			}
			mb.msgs = append(mb.msgs, m)
			if len(b.deliveries.records) < deliveryHistory && bi >= boxes-4 {
				b.deliveries.records = append(b.deliveries.records, deliveryRecord{
					deliveryKey: deliveryKey{Peer: "p", ID: m.DeliveryID},
					Message:     m.ID,
					Thread:      m.ID,
					SentAt:      m.SentAt,
				})
			}
		}
		b.boxes[sid] = mb
	}
	b.nextID = seq
	best := time.Hour
	var got handoffMail
	for range 5 {
		t0 := time.Now()
		got = b.handoffState()
		best = min(best, time.Since(t0))
	}
	if len(got.Deliveries) != deliveryHistory/2 {
		t.Fatalf("got %d archived deliveries, want %d", len(got.Deliveries), deliveryHistory/2)
	}
	t.Logf("handoffState with %d live messages and %d IDs (%d archived): %v", boxes*agentMailboxMaxMessages, len(b.deliveries.records), len(got.Deliveries), best)
	if best > 50*time.Millisecond {
		t.Fatalf("handoffState took %v with %d messages and %d IDs, want <= 50ms", best, boxes*agentMailboxMaxMessages, len(b.deliveries.records))
	}
}
