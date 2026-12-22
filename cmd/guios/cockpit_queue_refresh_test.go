package main

import (
	"testing"
	"time"
)

func TestQueueRefreshUntilDelivered(t *testing.T) {
	var r ckReply
	now := time.Now()
	if fetch, wait := r.checkQueue("a", now); !fetch || wait != 0 {
		t.Fatal("first view must read the queue once")
	}
	r.queued = map[string][]ckQueued{"a": {{ID: "q1"}}}
	if fetch, wait := r.checkQueue("a", now.Add(queueRefresh/2)); fetch || wait != queueRefresh/2 {
		t.Fatal("a visible reply must schedule a check without fetching every frame")
	}
	if fetch, wait := r.checkQueue("a", now.Add(queueRefresh)); !fetch || wait != queueRefresh {
		t.Fatal("delivery can finish without a new agent state")
	}
	delete(r.queued, "a")
	if fetch, wait := r.checkQueue("a", now.Add(3*queueRefresh)); fetch || wait != 0 {
		t.Fatal("an empty queue must stop polling")
	}
}
