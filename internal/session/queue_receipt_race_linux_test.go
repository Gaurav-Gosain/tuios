package session

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func TestCodexQueueReceiptRace(t *testing.T) {
	for _, selector := range []string{"single", "bulk"} {
		for _, order := range []string{"cancel first", "together", "receipt first"} {
			t.Run(selector+"/"+order, func(t *testing.T) {
				runReceiptRace(t, selector, order)
			})
		}
	}
}

func runReceiptRace(t *testing.T, selector, order string) {
	const body = "original head"
	h := newCodexQueueTest(t)
	h.d.promptStallOverride = 0
	arrived, gate, reporting := make(chan struct{}), make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	defer release()
	h.beforeActivity = func(a agentproto.Activity) {
		if a.Event == agentproto.ActivityPrompt && a.Turn != nil && a.Turn.QueueDraft == "" && a.Turn.Question == body {
			close(arrived)
			<-gate
			close(reporting)
		}
	}
	h.connect()
	id := h.queueShell(body)
	human := h.enqueue("human follower")
	shell := h.queueShell("shell follower")
	commit := h.pendingSubmit(id)
	h.d.queue.shut(time.Second)
	m := newsManifest(t, h.d, h.s)
	h.successor(func(next *codexQueueTest) {
		next.d.unmarkProtocolPane("pane")
		next.d.queue.restore(m.Daemon.Queue)
		next.d.restoreWindowRecords(m.Daemon)
		next.s.adoptState(m.Sessions[0].State, m.Sessions[0])
	})
	h.d.resumeQueues()
	removed := h.heldReceipt(id)
	h.requireIDs(id, human, shell)
	h.feed(commit)
	h.accept(h.request("turn/start", body), id)
	nextCodexEvent(t, arrived)
	args := map[string]any{"session": h.s.Name(), "window": "pane"}
	bulk := selector == "bulk"
	if bulk {
		args["all"] = true
	} else {
		args["id"] = id
	}
	params := mustJSON(args)
	type response struct {
		out any
		err *verbError
	}
	call := func() response {
		r, err := h.d.verbCancelQueued(nil, params)
		return response{r, err}
	}
	q := &h.d.queue
	var result response
	switch order {
	case "cancel first":
		result = call()
		if bulk {
			h.requireIDs(id, human)
		} else {
			h.requireIDs(id, human, shell)
		}
		release()
	case "receipt first":
		release()
		nextCodexEvent(t, removed)
		result = call()
	case "together":
		cancelling := make(chan struct{})
		results := make(chan response, 1)
		q.mu.Lock()
		go func() {
			<-gate
			close(cancelling)
			results <- call()
		}()
		release()
		<-reporting
		<-cancelling
		q.mu.Unlock()
		result = nextCodexEvent(t, results)
	}
	nextCodexEvent(t, removed)
	if bulk {
		if result.err != nil {
			t.Fatal(result.err)
		}
		r := result.out.(map[string]any)
		n := r["queued"].(int)
		if !slices.Equal(r["cancelled"].([]string), []string{shell}) || n < 1 || n > 2 || order == "receipt first" && n != 1 || order == "cancel first" && n != 2 {
			t.Fatalf("incorrect bulk cancellation: %+v", r)
		}
		h.requireIDs(human)
	} else {
		err := result.err
		if result.out != nil || err == nil || (err.Code != ErrVerbForbidden && err.Code != ErrVerbInvalidParams) || order == "cancel first" && err.Code != ErrVerbForbidden || order == "receipt first" && err.Code != ErrVerbInvalidParams {
			t.Fatalf("incorrect single cancellation: %v %v", result.out, err)
		}
		h.requireIDs(human, shell)
	}
	t.Logf("head=%s human=%s shell=%s response=%v error=%v", id, human, shell, result.out, result.err)
	h.finish(id, "answer "+id)
	ids := []string{id, human}
	texts := []string{body, "human follower"}
	if !bulk {
		ids = append(ids, shell)
		texts = append(texts, "shell follower")
	}
	var starts []codexStart
	for i, key := range ids {
		if i != 0 {
			req, _ := h.start(key, texts[i])
			h.accept(req, key)
			eventually(t, "the matching follower settles", 3*time.Second, func() bool {
				p, _ := q.sent.get(key)
				return p.Took && !p.Pinned
			})
			h.finish(key, "answer "+key)
		}
		p, ok := q.sent.get(key)
		got := h.d.promptAnswer(h.s, key, "")
		if !ok || !p.Took || p.Dropped != "" || p.Pinned || p.Position.Ticket == "" || !got.Prompt.Taken || len(got.Turns) != 1 || got.Turns[0].Key != p.Position.Ticket || got.Turns[0].End != transcriptview.EndAnswered || got.Turns[0].Answer != "answer "+key {
			t.Fatalf("lost receipt for %s: %+v %+v", key, p, got)
		}
		t.Logf("closed id=%s ticket=%s answer=%q", key, p.Position.Ticket, got.Turns[0].Answer)
		starts = append(starts, codexStart{0, i + 3, texts[i], key})
	}
	h.requireIDs()
	turns, _ := h.d.protoTurns.read("pane")
	if len(turns) != len(ids) || len(h.wire) != 0 {
		t.Fatal("unexpected history or extra input")
	}
	if err := matchCodexStarts(shutdownStarts(t, h), starts...); err != nil {
		t.Fatal(err)
	}
}
