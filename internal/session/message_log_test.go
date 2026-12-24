package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestMessageLogCutAtEachByte cuts the log at each of its bytes, as a kill in
// a write can. Each whole line before the cut is read, and a cut is not damage.
func TestMessageLogCutAtEachByte(t *testing.T) {
	var data []byte
	var ends []int
	for i := range 4 {
		data = encodeLogRow(data, &logRow{Op: rowMail, Session: "work", Msg: &AgentMessage{ID: uint64(i + 1), Kind: agentMsgDirect, Text: "line\nand line"}})
		ends = append(ends, len(data))
	}
	path := filepath.Join(t.TempDir(), "messages.log")
	for n := range len(data) + 1 {
		if err := os.WriteFile(path, data[:n], 0o600); err != nil {
			t.Fatal(err)
		}
		s := newSavedMessages()
		good, damaged, err := readMessageLog(path, s.apply)
		want := 0
		for want < len(ends) && ends[want] <= n {
			want++
		}
		got := len(s.bus.box("work").msgs)
		if err != nil || damaged || got != want || want > 0 && int(good) != ends[want-1] {
			t.Fatalf("cut at %d: read %d messages, want %d (good %d, damaged %v, %v)", n, got, want, good, damaged, err)
		}
	}
	for at := range ends[2] {
		bad := slices.Clone(data)
		bad[at] ^= 1
		if err := os.WriteFile(path, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		s := newSavedMessages()
		if _, damaged, _ := readMessageLog(path, s.apply); !damaged {
			t.Fatalf("a changed bit at %d is not seen as damage", at)
		}
	}
}

// TestMessageLogKeepsEachRowWhileItIsWrittenNew adds and removes rows from
// four goroutines while the log is written new again and again. What the log
// holds at the end is what the store holds.
func TestMessageLogKeepsEachRowWhileItIsWrittenNew(t *testing.T) {
	l := &messageLog{}
	var mu sync.Mutex
	live := map[string]bool{}
	path := filepath.Join(t.TempDir(), "messages", "messages.log")
	l.open(path, 0, func(bool) ([]*logRow, int64) {
		mu.Lock()
		defer mu.Unlock()
		var rows []*logRow
		for name := range live {
			rows = append(rows, &logRow{Op: rowHold, Hold: &handoffHold{Name: name}})
		}
		return rows, 0
	})
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			for i := range 400 {
				name := fmt.Sprintf("h-%d-%d", g, i)
				mu.Lock()
				live[name] = true
				l.add(&logRow{Op: rowHold, Hold: &handoffHold{Name: name}})
				mu.Unlock()
				if i%3 == 0 {
					mu.Lock()
					delete(live, name)
					l.add(&logRow{Op: rowUnhold, Name: name})
					mu.Unlock()
				}
				if i%50 == 0 {
					l.renew()
				}
				if i%20 == 0 && !l.writtenBy(time.Now().Add(10*time.Second)) {
					t.Errorf("the log did not write %s", name)
				}
			}
		})
	}
	wg.Wait()
	if !l.writtenBy(time.Now().Add(10*time.Second)) || !l.savedBy(time.Now().Add(10*time.Second)) {
		t.Fatal("the log did not write its rows")
	}
	l.freeze(time.Now().Add(10 * time.Second))
	s := newSavedMessages()
	if _, damaged, err := readMessageLog(path, s.apply); damaged || err != nil {
		t.Fatalf("damaged %v, %v", damaged, err)
	}
	for name := range live {
		if _, ok := s.holds[name]; !ok {
			t.Errorf("%s is not in the log", name)
		}
	}
	if len(s.holds) != len(live) {
		t.Errorf("the log holds %d, the store %d", len(s.holds), len(live))
	}
}

// TestReadMailLeavesTheDisk gives the log unread mail, mail read an hour ago
// and mail read two days ago. The last one is not written again.
func TestReadMailLeavesTheDisk(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) int64 { return now.Add(-d).UnixNano() }
	mail := handoffMail{Boxes: map[string]handoffMailbox{"work": {Msgs: []*AgentMessage{
		{ID: 1, Kind: agentMsgDirect, SentAt: ago(72 * time.Hour)},
		{ID: 2, Kind: agentMsgDirect, SentAt: ago(72 * time.Hour), ReadAt: ago(time.Hour)},
		{ID: 3, Kind: agentMsgDirect, SentAt: ago(72 * time.Hour), ReadAt: ago(48 * time.Hour)},
		{ID: 4, Kind: agentMsgNotice, SentAt: ago(48 * time.Hour)},
	}}}}
	rows, oldest := mailRows(&mail, nil, now)
	var ids []uint64
	for _, r := range rows {
		ids = append(ids, r.Msg.ID)
	}
	if !slices.Equal(ids, []uint64{1, 2}) || oldest != ago(time.Hour) {
		t.Errorf("the log keeps %v, oldest read %d, want 1 and 2", ids, oldest)
	}
}

func startWithLog(t *testing.T, rows func(window, other string) []*logRow) (*Daemon, string) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))
	d := NewDaemon(&DaemonConfig{Version: "test"})
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	_, a, b := twoWindowSession(t, d, "work")
	d.Stop()
	var data []byte
	for _, r := range rows(a, b) {
		data = encodeLogRow(data, r)
	}
	if err := os.WriteFile(messageLogPath(), data, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	d = NewDaemon(&DaemonConfig{Version: "test"})
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Stop)
	return d, a
}

func queuedAsks(d *Daemon) (out []AttentionItem) {
	items, _, _ := d.attention.list(attentionQuery{})
	for _, it := range items {
		if it.Queued != "" {
			out = append(out, it)
		}
	}
	return out
}

// TestAPromptWhoseSenderIsGoneAsksThePerson starts a daemon with prompts from
// a pane that did not come back. tuios asks once, with the sender, the time and
// the text. A Yes types them with the right of the person.
func TestAPromptWhoseSenderIsGoneAsksThePerson(t *testing.T) {
	at := time.Now().Add(-time.Hour)
	d, a := startWithLog(t, func(window, _ string) []*logRow {
		entry := func(id, text string) *handoffQueueEntry {
			return &handoffQueueEntry{
				ID: id, Text: []byte(text), By: "gone-pane-id", At: at.UnixNano(), Size: len(text), Sender: "builder",
				Origin: handoffQueueOrigin{Kind: "pane", Window: "gone-pane-id", Session: "work"},
			}
		}
		return []*logRow{
			{Op: rowQueue, Session: "work", Window: window, Entry: entry("q1-aaaaaa", "run the tests")},
			{Op: rowQueue, Session: "work", Window: window, Entry: entry("q2-aaaaaa", "then push")},
		}
	})
	asks := queuedAsks(d)
	if len(asks) != 1 {
		t.Fatalf("the Inbox asks %v, want one question", asks)
	}
	for _, want := range []string{"2 messages", "gone", "builder", at.Format("15:04"), "run the tests"} {
		if !strings.Contains(asks[0].Summary, want) {
			t.Errorf("the question %q does not say %q", asks[0].Summary, want)
		}
	}
	if _, _, applied, mail, err := d.attention.answerAsk(asks[0].RequestID, asks[0].Options[0], "test", ""); err != nil || !applied || mail {
		t.Fatalf("answer: applied %v, mail %v, %v", applied, mail, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		d.queue.mu.Lock()
		pq := d.queue.panes[a]
		ok := pq != nil && len(pq.entries) == 2
		for _, e := range pq.entries {
			ok = ok && e.state == queueWaiting && e.origin.kind == queueByHuman
		}
		d.queue.mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("after a Yes the prompts do not wait with the right of the person")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestMailThatMayBeTypedIsNotTypedAgain starts a daemon that stopped while it
// typed the mail of an agent. The mail stays unread, its notice counts as
// given, and the Inbox says that it is maybe typed.
func TestMailThatMayBeTypedIsNotTypedAgain(t *testing.T) {
	d, a := startWithLog(t, func(window, _ string) []*logRow {
		return []*logRow{
			{Op: rowMail, Session: "work", Msg: &AgentMessage{ID: 7, Kind: agentMsgDirect, To: window, Text: "look", ThreadID: 7, SentAt: time.Now().UnixNano()}},
			{Op: rowWake, Session: "work", Window: window, Sender: &handoffWakeSender{ID: 7, Kind: queueByShell}},
			{Op: rowTyping, Window: window, Name: "q1-aaaaaa", Mail: true},
		}
	})
	sum, mark := d.agents.unannounced("work", a)
	if sum.unread != 1 || mark != 7 {
		t.Errorf("unread %d, announced up to %d, want 1 and 7", sum.unread, mark)
	}
	asks := queuedAsks(d)
	if len(asks) != 1 || !strings.Contains(asks[0].Summary, "Maybe typed already") {
		t.Fatalf("the Inbox asks %v", asks)
	}
	if id := d.agents.highestID(); id != 7 {
		t.Errorf("the next mail follows id %d, want 7", id)
	}
}

// TestALogThatWasHandedOverTypesNothingByItself starts a daemon with a log that
// its writer handed over in a live upgrade, and that the new image never wrote
// again: an older tuios took over, and it may have typed what the log holds.
// The prompt and the mail wait for the person, and the holds are gone.
func TestALogThatWasHandedOverTypesNothingByItself(t *testing.T) {
	d, a := startWithLog(t, func(window, _ string) []*logRow {
		return []*logRow{
			{Op: rowQueue, Session: "work", Window: window, Entry: &handoffQueueEntry{
				ID: "q1-aaaaaa", Text: []byte("run the tests"), By: queueByShell, At: time.Now().UnixNano(), Origin: handoffQueueOrigin{Kind: queueByShell},
			}},
			{Op: rowMail, Session: "work", Msg: &AgentMessage{ID: 7, Kind: agentMsgDirect, To: window, Text: "look", ThreadID: 7, SentAt: time.Now().UnixNano()}},
			{Op: rowHold, Hold: &handoffHold{Name: "quiet", Reason: "test", Outside: true, TakenAt: time.Now().UnixNano()}},
			{Op: rowHandOver},
		}
	})
	asks := queuedAsks(d)
	if len(asks) != 2 {
		t.Fatalf("the Inbox asks %v, want one question for the prompt and one for the mail", asks)
	}
	for _, it := range asks {
		if !strings.Contains(it.Summary, "Maybe typed already") {
			t.Errorf("the question is %q", it.Summary)
		}
	}
	if _, mark := d.agents.unannounced("work", a); mark != 7 {
		t.Errorf("the mail is announced up to %d, want 7", mark)
	}
	if rows := d.holdRows(); len(rows) != 0 {
		t.Errorf("the holds are back: %v", rows)
	}
}

// TestMailIsNotWrittenWithTheArchiveOff turns the archive off. The text of the
// mail leaves the disk at once, and new mail is not written.
func TestMailIsNotWrittenWithTheArchiveOff(t *testing.T) {
	d, a := startWithLog(t, func(window, _ string) []*logRow {
		return []*logRow{{Op: rowMail, Session: "work", Msg: &AgentMessage{ID: 7, Kind: agentMsgDirect, To: window, Text: "secret-old", ThreadID: 7, SentAt: time.Now().UnixNano()}}}
	})
	d.SetMailArchive(false)
	d.agents.send("work", AgentMessage{Kind: agentMsgDirect, To: a, Text: "secret-new"})
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(messageLogPath())
		if err == nil && !strings.Contains(string(data), "secret") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the log still holds the mail: %v\n%s", err, data)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
