package session

import (
	"slices"
	"sync"
	"testing"
	"time"
)

// TestMailArchiveOffKeepsPendingPrompts stops after the first log is saved,
// before the replacement without mail can hide a missing append.
func TestMailArchiveOffKeepsPendingPrompts(t *testing.T) {
	t.Cleanup(useResurrectionDir(t.TempDir()))
	d, s, _, _, _ := protocolQueueFixture(t)
	w := s.GetState().Windows[0]
	w.AgentState = AgentStateWorking
	path := messageLogPath()
	started, first, replacement := make(chan struct{}), make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(first) })
	deadline := func() time.Time { return time.Now().Add(5 * time.Second) }
	d.log.open(path, 0, func(mail bool) ([]*logRow, int64) {
		rows, oldest := d.messageRows(mail)
		if mail {
			close(started)
			<-first
		} else {
			<-replacement
		}
		return rows, oldest
	})
	stop := sync.OnceFunc(func() {
		release()
		d.log.freeze(deadline())
		close(replacement)
		if !d.log.syncDoneBy(deadline()) {
			t.Fatal("log did not stop")
		}
		if d.log.f != nil {
			_ = d.log.f.Close()
		}
	})
	defer stop()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first snapshot did not start")
	}
	queue := func(text string) string {
		t.Helper()
		res, err := d.queuePrompt(s, &w, &queueEntry{text: text, by: queueByHuman, origin: queueOrigin{kind: queueByHuman}})
		if err != nil {
			t.Fatal(err)
		}
		return res.ID
	}
	before := queue("before")
	d.log.add(&logRow{Op: rowMail, Session: s.ID, Msg: &AgentMessage{ID: 1, Text: "private"}})
	d.SetMailArchive(false)
	after := queue("after")
	release()
	if !d.log.syncedBy(deadline()) {
		t.Fatal("log did not confirm the save")
	}
	stop()
	saved := newSavedMessages()
	if _, damaged, err := readMessageLog(path, saved.apply); damaged || err != nil {
		t.Fatalf("damaged %v, read error %v", damaged, err)
	}
	if len(saved.bus.box(s.ID).msgs) != 0 {
		t.Fatal("pending mail reached the log")
	}
	next, session, _, _, _ := protocolQueueFixture(t)
	next.takeSaved(saved, map[string]string{s.ID: session.Name()})
	next.wakeMessages(session, true)
	var got []string
	for _, p := range next.queue.handoffState().Panes {
		for _, entry := range p.Entries {
			got = append(got, entry.ID)
		}
	}
	if !slices.Equal(got, []string{before, after}) {
		t.Fatalf("restored %v, want prompts %s then %s", got, before, after)
	}
}
