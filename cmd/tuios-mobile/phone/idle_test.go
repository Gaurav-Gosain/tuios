package phone

import (
	"testing"
	"testing/synctest"
	"time"
)

// TestAnIdleConversationReadsNothingAgain: a queue that did not change makes no
// new snapshot and no new Inbox.
func TestAnIdleConversationReadsNothingAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := openTalk(t, 2, 393, 852)
		for range 20 {
			r.Advance(500 * time.Millisecond)
			synctest.Wait()
		}
		reads, ver := r.a.reads, r.a.ver.Peek()
		for range 60 {
			r.Advance(500 * time.Millisecond)
			synctest.Wait()
		}
		if n := r.a.reads - reads; n > 0 {
			t.Errorf("30 seconds with nothing new read the backend %d times", n)
		}
		if n := r.a.ver.Peek() - ver; n > 0 {
			t.Errorf("30 seconds with nothing new changed the app %d times", n)
		}
		r.b.mu.Lock()
		r.b.queue = []Queued{{ID: "q1", Preview: "next", State: "waiting"}}
		r.b.mu.Unlock()
		r.until("a new message of the queue shows", func() bool { return len(r.talk().queue.list) == 1 })
	})
}

// TestUndoOfTheNoticeUnderTheFinger: an Undo that is held while a newer notice
// comes does not undo the newer action.
func TestUndoOfTheNoticeUnderTheFinger(t *testing.T) {
	r := openTalk(t, 2, 393, 852)
	got := make(chan string, 2)
	offer := func(what string) { r.a.say("Started "+what, func() error { got <- what; return nil }) }
	offer("one")
	r.settle()
	x, ok := r.AccessNamed("Undo")
	if !ok {
		t.Fatal(r.Texts())
	}
	at := centre(x)
	r.Press(at, 0)
	r.Frame()
	offer("two")
	r.Advance(40 * time.Millisecond)
	r.Release(at)
	r.settle()
	r.a.runUndo(r.a.noteN - 1)
	r.settle()
	if len(got) > 0 {
		t.Fatalf("the finger on Undo of one ran Undo of %s", <-got)
	}
	x, ok = r.AccessNamed("Undo")
	if !ok {
		t.Fatal("the newer notice lost its Undo")
	}
	r.Press(centre(x), 0)
	r.Release(centre(x))
	if what := <-got; what != "two" {
		t.Errorf("Undo ran %s", what)
	}
}
