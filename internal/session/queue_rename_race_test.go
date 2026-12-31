package session

import "testing"

// TestRenameDuringAStallNotice renames the session of a sender while the daemon
// checks the sender and tells it that its prompt stalled. It is for -race.
func TestRenameDuringAStallNotice(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess, lead, window := twoWindowSession(t, d, "old")
	target, _ := findWindowStatePtr(sess.GetState(), window)
	e := &queueEntry{id: "q1", state: queueStalled, origin: queueOrigin{kind: "pane", window: lead, session: "old"}}
	q := &d.queue
	q.mu.Lock()
	if q.panes == nil {
		q.panes = map[string]*paneQueue{}
	}
	q.panes[window] = &paneQueue{session: "old", sid: sess.ID, entries: []*queueEntry{e}}
	q.total.Add(1)
	q.mu.Unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 {
			d.renameQueuedSession("old", "new")
			d.renameQueuedSession("new", "old")
		}
	}()
	for range 20 {
		d.tellQueueStalled(sess, target, e)
		_ = d.queueOriginRefusal(e, sess, target)
	}
	<-done
}
