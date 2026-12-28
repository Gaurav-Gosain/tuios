package session

import (
	"fmt"
	"testing"
	"time"
)

func TestQueueHistorySaturation(t *testing.T) {
	const n = 256
	h := newCodexQueueTest(t)
	h.connect()
	panes := []*codexQueueTest{h}
	for i := 1; i <= n; i++ {
		panes = append(panes, historyPane(h, i))
	}
	var calls []historyCall
	var stops []<-chan struct{}
	for i, p := range panes[:n] {
		calls = append(calls, historyStart(p, fmt.Sprintf("held-%03d", i)))
	}
	for i, p := range panes[:n] {
		stops = append(stops, historyStall(p, calls[i]))
	}
	for _, c := range calls {
		if historyLookup(h, c) != PromptAnswerUnknown {
			t.Fatalf("pending ID missing: %s", c.id)
		}
	}
	if len(h.d.queue.sent.snapshot()) != n {
		t.Fatal("wrong history before overflow")
	}
	t.Log("scheduler holds 256 submitted heads in 256 panes")
	var deviations []string
	measure := func(name string) {
		if !historyWindow(h, name, calls, n) {
			deviations = append(deviations, name)
		}
	}
	latest := panes[n]
	add := func(text string) {
		c := historyStart(latest, text)
		calls = append(calls, c)
		latest.accept(c.req, c.id)
		historyFinish(latest, c)
		eventually(t, "newest delivery complete", time.Second, func() bool { return h.d.queue.count(c.window) == 0 })
	}
	add("one more")
	measure("saturated")
	for i, p := range panes[:n] {
		c := calls[i]
		p.accept(c.req, c.id)
		nextCodexEvent(t, stops[i])
		historyFinish(p, c)
		p.requireSingleHistoryTurn(c)
		if p.d.queue.count(c.window) != 0 {
			t.Fatal("pending head did not retire")
		}
	}
	measure("all-completed")
	add("after release")
	measure("trimmed")
	var want []codexStart
	for i, c := range calls {
		want = append(want, codexStart{min(i, n), 3 + max(0, i-n), c.body, c.id})
	}
	for _, p := range panes[1:] {
		p.shutdown()
	}
	if err := matchCodexStarts(shutdownStarts(t, panes...), want...); err != nil {
		t.Fatal(err)
	}
	for _, p := range panes {
		if len(p.wire) != 0 {
			t.Fatal("extra frame")
		}
	}
	t.Logf("heads=%d later=2 exact_starts=%d exact_answers=%d replay=0 deviations=%v", n, len(want), len(want), deviations)
	if len(deviations) > 0 {
		t.Errorf("the last 256 public IDs differ at %v", deviations)
	}
}
