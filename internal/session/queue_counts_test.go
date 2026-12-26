package session

import (
	"strconv"
	"testing"
	"time"
)

func TestClientIDChanges(t *testing.T) {
	r := &dedupRig{t: t, now: time.Unix(1000, 0)}
	for i := range 60 {
		r.send(strconv.Itoa(i), "first")
	}
	k := newQueueDedupKey(queueOrigin{kind: "human", peer: "0"}, "w1", "second")
	if n := testing.AllocsPerRun(50, func() {
		r.q.keepLocked(k, queueDedupEntry{at: r.now})
		r.q.dropLocked(len(r.q.order) - 1)
	}); n > 0 {
		t.Errorf("insertion and removal allocated %.0f times", n)
	}
}

func TestClientIDReplacementOnHandoff(t *testing.T) {
	r := &dedupRig{t: t, now: time.Unix(1000, 0)}
	first, _ := r.send("tablet", "old")
	saved := newSavedMessages()
	for _, row := range r.q.savedRows(r.now) {
		saved.apply(row)
	}
	r.now = r.now.Add(queueDedupAge)
	next, repeat := r.send("tablet", "old")
	if repeat || next == first || len(r.q.order) != 1 {
		t.Fatal("the expired id was not replaced once")
	}
	for _, row := range r.q.savedRows(r.now) {
		saved.apply(row)
	}
	saved.apply(&logRow{Op: rowHandOver})
	back := &dedupRig{t: t, now: r.now, n: r.n}
	back.q.restore(saved.clients)
	back.q.restore(saved.clients)
	if got, repeat := back.send("tablet", "old"); !repeat || got != next {
		t.Fatalf("after handoff got %q, repeat %v, want %q", got, repeat, next)
	}
	for i := range queueDedupKeep - 1 {
		back.send("tablet", strconv.Itoa(i))
	}
	if got, repeat := back.send("tablet", "old"); !repeat || got != next {
		t.Error("replacement used more than one slot")
	}
	back.send("tablet", "more")
	if _, repeat := back.send("tablet", "old"); repeat {
		t.Error("the oldest entry was not removed")
	}
}
