package session

import (
	"testing"
	"time"
)

func TestLateSenderCannotHideANewerWake(t *testing.T) {
	p := pendingWake(t)
	first := mustMail(t, p.d.agents, p.sess.ID, AgentMessage{Kind: agentMsgDirect, From: p.lead, To: p.window, Text: "old"})
	if _, fresh, _ := p.d.agents.takeNotice(p.sess.ID, p.window, false, false); !fresh {
		t.Fatal("missing first notice")
	}
	p.mail("new")
	p.d.noteMailSent(p.sess.ID, p.window, first.ID, queueOrigin{kind: queueByShell})
	p.fireWake(t)
	p.queuedWake(t)
}

func TestStalledWakeKeepsItsSenderUntilCompletion(t *testing.T) {
	p := pendingWake(t)
	p.mail("first")
	p.fireWake(t)
	e := p.queuedWake(t)
	if _, _, ok := e.recheck(); !ok {
		t.Fatal("missing claim")
	}
	p.readNewest(t, p.mail("second"))
	q := &p.d.queue
	q.mu.Lock()
	e.state = queueStalled
	q.mu.Unlock()
	e.done(PromptStalled)
	p.fireWake(t)
	p.endAgent()
	if _, fresh, _ := p.d.agents.takeNotice(p.sess.ID, p.window, false, false); !fresh {
		t.Error("the stalled wake covered a message it never submitted")
	}
}

func (p *mailPane) removeWake(e *queueEntry) {
	q := &p.d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	q.removeLocked(p.window, q.panes[p.window], func(x *queueEntry) bool { return x == e })
}

func TestWakeOwnsItsClaimUntilCompletion(t *testing.T) {
	p := pendingWake(t)
	first := p.mail("first")
	p.fireWake(t)
	e := p.queuedWake(t)
	if _, _, ok := e.recheck(); !ok {
		t.Fatal("missing claim")
	}
	second := p.mail("second")
	p.removeWake(e)
	p.fireWake(t)
	if n := p.d.queue.count(p.window); n != 0 {
		t.Errorf("%d wakes queued before the first callback finished", n)
	}
	e.done(PromptSent)
	p.readNewest(t, second)
	p.endAgent()
	sum, mark := p.d.agents.unannounced(p.sess.ID, p.window)
	if sum.unread != 1 || mark != first {
		t.Fatalf("announced through %d, want %d with the first message still unread", mark, first)
	}
}

func TestWakeTimerRespectsTheLastDelivery(t *testing.T) {
	p := pendingWake(t)
	p.mail("first")
	p.fireWake(t)
	e := p.queuedWake(t)
	p.mail("second")
	if _, _, ok := e.recheck(); !ok {
		t.Fatal("missing claim")
	}
	p.removeWake(e)
	e.done(PromptSent)
	p.mail("third")
	p.fireWake(t)
	if n := p.d.queue.count(p.window); n != 0 {
		t.Fatalf("%d wakes queued inside the gap", n)
	}
	w := &p.d.mailWake
	w.mu.Lock()
	w.recent[p.window] = time.Now().Add(-w.gap)
	w.mu.Unlock()
	p.fireWake(t)
	p.queuedWake(t)
}

func TestDisabledWakeCannotClaimAfterReenable(t *testing.T) {
	p := pendingWake(t)
	p.mail("first")
	p.fireWake(t)
	e := p.queuedWake(t)
	p.d.SetMailWake(false)
	p.d.SetMailWake(true)
	p.mail("second")
	if _, _, ok := e.recheck(); ok {
		t.Fatal("a disabled wake took the new mail")
	}
	e.done(queueRefused)
	if p.d.queue.count(p.window) != 0 {
		t.Error("the disabled wake remained in the queue")
	}
	p.fireWake(t)
	p.queuedWake(t)
}

func TestFullQueueRetriesMailWhenSpaceReturns(t *testing.T) {
	p := pendingWake(t)
	p.d.SetQueueMax(1)
	target, ok := findWindowState(p.sess.GetState(), p.window)
	if !ok {
		t.Fatal("missing target")
	}
	e := &queueEntry{text: "held", origin: queueOrigin{kind: queueByShell}}
	if _, err := p.d.queuePrompt(p.sess, &target, e); err != nil {
		t.Fatal(err)
	}
	p.mail("first")
	p.fireWake(t)
	p.removeWake(e)
	p.fireWake(t)
	p.queuedWake(t)
}

func TestLateSendersCannotEvictTheNewestMail(t *testing.T) {
	p := pendingWake(t)
	b := p.d.agents
	var delayed []uint64
	for range mailWakeMaxSenders {
		m := mustMail(t, b, p.sess.ID, AgentMessage{Kind: agentMsgDirect, From: p.lead, To: p.window, Text: "old"})
		delayed = append(delayed, m.ID)
	}
	if _, fresh, _ := b.takeNotice(p.sess.ID, p.window, false, false); !fresh {
		t.Fatal("missing hook notice")
	}
	p.mail("new")
	for _, id := range delayed {
		p.d.noteMailSent(p.sess.ID, p.window, id, queueOrigin{kind: queueByShell})
	}
	p.fireWake(t)
	if got := p.d.queue.count(p.window); got != 1 {
		t.Fatalf("got %d wakes, want one for the newest message", got)
	}
}
