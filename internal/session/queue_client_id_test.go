package session

import (
	"strconv"
	"testing"
	"time"
)

type dedupRig struct {
	t   *testing.T
	q   queueDedup
	now time.Time
	n   int
}

func (r *dedupRig) send(peer, id string) (string, bool) {
	r.t.Helper()
	r.now = r.now.Add(time.Second)
	key := newQueueDedupKey(queueOrigin{kind: "human", peer: peer}, "w1", id)
	res, repeat, verr := r.q.once(key, "", r.now, func() (queuedResult, *verbError) {
		r.n++
		return queuedResult{ID: "q" + strconv.Itoa(r.n)}, nil
	})
	if verr != nil {
		r.t.Fatal(verr)
	}
	return res.ID, repeat
}

// TestOneSenderKeepsItsClientIDs: a device that did not hear the reply asks
// again, and gets the first answer however many prompts other senders queued.
func TestOneSenderKeepsItsClientIDs(t *testing.T) {
	r := &dedupRig{t: t, now: time.Unix(1000, 0)}
	first, _ := r.send("tablet", "a")
	for i := range 2 * queueDedupKeep {
		r.send("phone", strconv.Itoa(i))
	}
	if got, repeat := r.send("tablet", "a"); !repeat || got != first {
		t.Fatalf("the tablet sends its prompt again and gets %q, repeat %v, want %q again", got, repeat, first)
	}
	if _, repeat := r.send("phone", "0"); repeat {
		t.Errorf("the phone keeps more than %d ids", queueDedupKeep)
	}
	var saved []*logClient
	for _, row := range r.q.savedRows(r.now) {
		saved = append(saved, row.Client)
	}
	back := &dedupRig{t: t, now: r.now, n: r.n}
	back.q.restore(saved)
	if got, repeat := back.send("tablet", "a"); !repeat || got != first {
		t.Fatalf("after a restart the tablet gets %q, repeat %v, want %q again", got, repeat, first)
	}
}

// TestManySendersFillNoMemory: the ids of all senders together have a limit, and
// a sender with few of them keeps its own. An id that is too old goes.
func TestManySendersFillNoMemory(t *testing.T) {
	r := &dedupRig{t: t, now: time.Unix(1000, 0)}
	first, _ := r.send("tablet", "a")
	for peer := range 20 {
		for i := range queueDedupKeep {
			r.send("peer"+strconv.Itoa(peer), strconv.Itoa(i))
		}
	}
	if len(r.q.order) != queueDedupMost || len(r.q.seen) != queueDedupMost {
		t.Fatalf("%d and %d ids, want %d", len(r.q.order), len(r.q.seen), queueDedupMost)
	}
	if got, repeat := r.send("tablet", "a"); !repeat || got != first {
		t.Fatalf("the tablet gets %q, repeat %v, want %q again", got, repeat, first)
	}
	r.now = r.now.Add(queueDedupAge)
	r.send("tablet", "b")
	if len(r.q.order) != 1 || len(r.q.seen) != 1 {
		t.Errorf("%d and %d ids stay after their time", len(r.q.order), len(r.q.seen))
	}
}

func TestRetryKeepsFirstQueueReply(t *testing.T) {
	d, _, _, c, _, pane := queueFixture(t)
	d.queue.rest = time.Hour
	setAgentState(t, c, "work", pane, "idle", "", "")
	params := map[string]any{"session": "work", "window": pane, "client_id": "retry", "parts": []queuePart{{Kind: queuePartText, Text: "build"}}}
	first := result(t, callP(c, t, "queue-prompt", params))
	if first["delivering"] != true || first["parts"] != float64(1) {
		t.Fatalf("Expected the first delivery with one part. Got %v", first)
	}
	delete(params, "parts")
	params["text"] = "build"
	retry := result(t, callP(c, t, "queue-prompt", params))
	if retry["duplicate"] != true || retry["id"] != first["id"] || retry["parts"] != first["parts"] {
		t.Errorf("The retry changed the first reply. Got %v", retry)
	}
	if !d.log.writtenBy(time.Now().Add(5 * time.Second)) {
		t.Fatal("The queue entry did not reach the log")
	}
	saved := newSavedMessages()
	if _, damaged, err := readMessageLog(messageLogPath(), saved.apply); err != nil || damaged {
		t.Fatalf("Could not read the log. Got %v, damaged %t", err, damaged)
	}
	compacted := newSavedMessages()
	for _, row := range d.queueDedup.savedRows(time.Now()) {
		compacted.apply(decodeLogRow(encodeLogRow(nil, row)))
	}
	for _, log := range []*savedMessages{saved, compacted} {
		var back queueDedup
		back.restore(log.clients)
		key := newQueueDedupKey(queueOrigin{kind: queueByShell}, pane, "retry")
		got, duplicate, err := back.once(key, "", time.Now(), func() (queuedResult, *verbError) {
			t.Fatal("The retry queued another prompt")
			return queuedResult{}, nil
		})
		if err != nil || !duplicate || got.ID != first["id"] || !got.Delivering || got.Parts != 1 {
			t.Errorf("The saved reply changed. Got %+v and %v", got, err)
		}
	}
}
