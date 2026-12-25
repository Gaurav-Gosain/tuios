package session

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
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
	mail := handoffMail{Boxes: map[string]handoffMailbox{"work": {SID: "id", Msgs: []*AgentMessage{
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

func startWithLog(t *testing.T, rows func(window, sid string) []*logRow) (*Daemon, string) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))
	d := NewDaemon(&DaemonConfig{Version: "test"})
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	sess, a, _ := twoWindowSession(t, d, "work")
	d.Stop()
	var data []byte
	for _, r := range rows(a, sess.ID) {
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
	d, a := startWithLog(t, func(window, sid string) []*logRow {
		entry := func(id, text string) *handoffQueueEntry {
			return &handoffQueueEntry{
				ID: id, Text: []byte(text), By: "gone-pane-id", At: at.UnixNano(), Size: len(text), Sender: "builder",
				Origin: handoffQueueOrigin{Kind: "pane", Window: "gone-pane-id", Session: "work"},
			}
		}
		return []*logRow{
			{Op: rowQueue, Session: sid, Window: window, Entry: entry("q1-aaaaaa", "run the tests")},
			{Op: rowQueue, Session: sid, Window: window, Entry: entry("q2-aaaaaa", "then push")},
		}
	})
	asks := queuedAsks(d)
	if len(asks) != 1 {
		t.Fatalf("the Inbox asks %v, want one question", asks)
	}
	for _, want := range []string{"2 messages", "gone", "builder (gone-pan)", "then push", at.Format("15:04"), "run the tests"} {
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
	d, a := startWithLog(t, func(window, sid string) []*logRow {
		return []*logRow{
			{Op: rowMail, Session: sid, Msg: &AgentMessage{ID: 7, Kind: agentMsgDirect, To: window, Text: "look", ThreadID: 7, SentAt: time.Now().UnixNano()}},
			{Op: rowWake, Session: sid, Window: window, Sender: &handoffWakeSender{ID: 7, Kind: queueByShell}},
			{Op: rowTyping, Window: window, Name: "q1-aaaaaa", Mail: true},
		}
	})
	sum, mark := d.agents.unannounced(sidOf(d, "work"), a)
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
	d, a := startWithLog(t, func(window, sid string) []*logRow {
		return []*logRow{
			{Op: rowQueue, Session: sid, Window: window, Entry: &handoffQueueEntry{
				ID: "q1-aaaaaa", Text: []byte("run the tests"), By: queueByShell, At: time.Now().UnixNano(), Origin: handoffQueueOrigin{Kind: queueByShell},
			}},
			{Op: rowMail, Session: sid, Msg: &AgentMessage{ID: 7, Kind: agentMsgDirect, To: window, Text: "look", ThreadID: 7, SentAt: time.Now().UnixNano()}},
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
	if _, mark := d.agents.unannounced(sidOf(d, "work"), a); mark != 7 {
		t.Errorf("the mail is announced up to %d, want 7", mark)
	}
	if rows := d.holdRows(); len(rows) != 0 {
		t.Errorf("the holds are back: %v", rows)
	}
}

// TestMailIsNotWrittenWithTheArchiveOff turns the archive off. The text of the
// mail leaves the disk at once, and new mail is not written.
func TestMailIsNotWrittenWithTheArchiveOff(t *testing.T) {
	d, a := startWithLog(t, func(window, sid string) []*logRow {
		return []*logRow{{Op: rowMail, Session: sid, Msg: &AgentMessage{ID: 7, Kind: agentMsgDirect, To: window, Text: "secret-old", ThreadID: 7, SentAt: time.Now().UnixNano()}}}
	})
	d.SetMailArchive(false)
	mustMail(t, d.agents, sidOf(d, "work"), AgentMessage{Kind: agentMsgDirect, To: a, Text: "secret-new"})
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

func queuedBy(id, by, text string) *handoffQueueEntry {
	return &handoffQueueEntry{
		ID: id, Text: []byte(text), By: by, At: time.Now().UnixNano(), Size: len(text), Sender: "agent-" + by,
		Origin: handoffQueueOrigin{Kind: "pane", Window: by, Session: "work"},
	}
}

func queuedStates(d *Daemon, window string) map[string]string {
	d.queue.mu.Lock()
	defer d.queue.mu.Unlock()
	out := map[string]string{}
	if pq := d.queue.panes[window]; pq != nil {
		for _, e := range pq.entries {
			out[e.text] = e.state + " " + e.origin.kind
		}
	}
	return out
}

// TestAYesIsForTheSenderOfTheQuestion starts a daemon with prompts of two panes
// that are gone. Each sender has a question of its own with the whole text, and
// a Yes to one gives nothing to the other.
func TestAYesIsForTheSenderOfTheQuestion(t *testing.T) {
	d, a := startWithLog(t, func(window, sid string) []*logRow {
		return []*logRow{
			{Op: rowQueue, Session: sid, Window: window, Entry: queuedBy("q1-aaaaaa", "gone-one", "run the tests")},
			{Op: rowQueue, Session: sid, Window: window, Entry: queuedBy("q2-aaaaaa", "gone-two", "delete the repo\nand the backup")},
			{Op: rowQueue, Session: sid, Window: window, Entry: queuedBy("q3-aaaaaa", "gone-one", "then push")},
		}
	})
	asks := queuedAsks(d)
	if len(asks) != 2 {
		t.Fatalf("the Inbox asks %v, want one question for each sender", asks)
	}
	one, two := asks[0], asks[1]
	if strings.Contains(one.Summary, "gone-two") {
		one, two = two, one
	}
	if !strings.Contains(one.Summary, "agent-gone-one") || !strings.Contains(one.Summary, `"run the tests"`) || !strings.Contains(one.Summary, `"then push"`) || strings.Contains(one.Summary, "delete") {
		t.Errorf("the question about the first sender is %q", one.Summary)
	}
	if !strings.Contains(two.Summary, "agent-gone-two") || !strings.Contains(two.Summary, `"delete the repo\nand the backup"`) {
		t.Errorf("the question about the second sender is %q", two.Summary)
	}
	if _, _, applied, _, err := d.attention.answerAsk(one.RequestID, one.Options[0], "test", ""); err != nil || !applied {
		t.Fatalf("answer: %v, %v", applied, err)
	}
	want := map[string]string{"run the tests": "waiting human", "then push": "waiting human", "delete the repo\nand the backup": "asks pane"}
	eventually(t, "the prompts of the first sender wait and the other one asks", 5*time.Second, func() bool {
		return fmt.Sprint(queuedStates(d, a)) == fmt.Sprint(want)
	})
	if asks = queuedAsks(d); len(asks) != 1 || asks[0].RequestID != two.RequestID {
		t.Errorf("after the first answer the Inbox asks %v", asks)
	}
}

// TestALaterPromptIsAQuestionOfItsOwn asks about one prompt, and then a second
// one of the same sender comes to ask. The Yes to the first question does not
// type the second one.
func TestALaterPromptIsAQuestionOfItsOwn(t *testing.T) {
	d, a := startWithLog(t, func(window, sid string) []*logRow {
		return []*logRow{
			{Op: rowQueue, Session: sid, Window: window, Entry: queuedBy("q1-aaaaaa", "gone-one", "run the tests")},
			{Op: rowQueue, Session: sid, Window: window, Entry: queuedBy("q2-aaaaaa", "gone-one", "came later")},
		}
	})
	d.queue.mu.Lock()
	late := d.queue.panes[a].entries[1]
	late.state = queueWaiting
	d.queue.mu.Unlock()
	d.askQueued(a)
	first := queuedAsks(d)
	if len(first) != 1 || strings.Contains(first[0].Summary, "came later") {
		t.Fatalf("the Inbox asks %v, want a question about the first prompt only", first)
	}
	d.queue.mu.Lock()
	late.state = queueAsks
	d.queue.mu.Unlock()
	d.askQueued(a)
	if n := len(queuedAsks(d)); n != 2 {
		t.Fatalf("the Inbox asks %d questions, want a new one for the later prompt", n)
	}
	if _, _, applied, _, err := d.attention.answerAsk(first[0].RequestID, first[0].Options[0], "test", ""); err != nil || !applied {
		t.Fatalf("answer: %v, %v", applied, err)
	}
	want := map[string]string{"run the tests": "waiting human", "came later": "asks pane"}
	eventually(t, "only the first prompt is let go", 5*time.Second, func() bool {
		return fmt.Sprint(queuedStates(d, a)) == fmt.Sprint(want)
	})
}

// TestAPromptThatIsNotShownWholeIsNotTypedForTheSender gives a gone pane a
// prompt that is too long for a question, and one that holds a secret. The
// question says that it is cut, and it offers no Yes.
func TestAPromptThatIsNotShownWholeIsNotTypedForTheSender(t *testing.T) {
	d, _ := startWithLog(t, func(window, sid string) []*logRow {
		return []*logRow{
			{Op: rowQueue, Session: sid, Window: window, Entry: queuedBy("q1-aaaaaa", "gone-one", strings.Repeat("work ", 800)+"delete the repo")},
			{Op: rowQueue, Session: sid, Window: window, Entry: queuedBy("q2-aaaaaa", "gone-two", "use password: hunter22 now")},
		}
	})
	asks := queuedAsks(d)
	if len(asks) != 2 {
		t.Fatalf("the Inbox asks %v", asks)
	}
	for _, it := range asks {
		if len(it.Options) != 1 || it.Options[0] != "Drop it" || !strings.Contains(it.Summary, "not the whole text") || strings.Contains(it.Summary, "hunter22") {
			t.Errorf("the question is %q with %q", it.Summary, it.Options)
		}
	}
}

// TestAStartRemovesTheFilesOfAKilledWrite leaves a half-made log and the copy of
// a damaged one, both with mail text. The start removes the first one, and the
// second one too when the archive is off.
func TestAStartRemovesTheFilesOfAKilledWrite(t *testing.T) {
	d, _ := startWithLog(t, func(string, string) []*logRow { return nil })
	d.Stop()
	tmp := filepath.Join(filepath.Dir(messageLogPath()), ".messages.log.123.tmp")
	other := filepath.Join(filepath.Dir(messageLogPath()), "notes.tmp")
	copied := filepath.Join(ResurrectionArchiveDir(), "messages.log.123.bak")
	if err := os.MkdirAll(ResurrectionArchiveDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{tmp, other, copied} {
		if err := os.WriteFile(path, []byte("secret-old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d = NewDaemon(&DaemonConfig{Version: "test"})
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Stop)
	there := func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	}
	if there(tmp) || !there(other) || !there(copied) {
		t.Errorf("after the start: half-made log %v, a file of somebody else %v, copy %v", there(tmp), there(other), there(copied))
	}
	d.SetMailArchive(false)
	if there(copied) {
		t.Error("the copy of a damaged log is there with the archive off")
	}
}

// TestAHoldRightAfterAnOlderTuiosSurvivesAKill lets an older tuios save the
// session, starts the newer one and takes a hold. The files of that moment are
// what a kill leaves, and the next start has the hold.
func TestAHoldRightAfterAnOlderTuiosSurvivesAKill(t *testing.T) {
	d, _ := startWithLog(t, func(string, string) []*logRow { return nil })
	d.Stop()
	dir := getResurrectionDir()
	saved := filepath.Join(dir, "work.json")
	data, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}
	older := bytes.Replace(data, []byte(`"message_log": true`), []byte(`"message_log": false`), 1)
	if bytes.Equal(older, data) {
		t.Fatal("the saved session has no stamp")
	}
	if err := os.WriteFile(saved, older, 0o600); err != nil {
		t.Fatal(err)
	}
	d = NewDaemon(&DaemonConfig{Version: "test"})
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	result(t, dialVerb(t, d.manager.SocketPath()).call(t, `{"id":1,"verb":"take-hold","params":{"name":"quiet","reason":"test","ttl":3600000}}`))
	crash := filepath.Join(t.TempDir(), "crash")
	for _, name := range []string{"work.json", filepath.Join("messages", "messages.log")} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(crash, name)
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d.Stop()
	t.Cleanup(useResurrectionDir(crash))
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	next := NewDaemon(&DaemonConfig{Version: "test"})
	if err := next.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(next.Stop)
	if rows := next.holdRows(); len(rows) != 1 {
		t.Errorf("after the kill the holds are %v, want the one hold", rows)
	}
}

// TestMailBelongsToASessionAndNotToItsName gives the log mail of a session that
// is gone, whose name a new session has now, and whose forget row is damaged.
// The new session gets none of it. The mail of a renamed session stays with it.
func TestMailBelongsToASessionAndNotToItsName(t *testing.T) {
	d, _ := startWithLog(t, func(string, string) []*logRow { return nil })
	sess := d.manager.GetSession("work")
	mustMail(t, d.agents, sidOf(d, "work"), AgentMessage{Kind: agentMsgDirect, To: AgentInboxHuman, Text: "mine"})
	if _, err := d.manager.RenameSession("work", "play"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.manager.CreateSession("work", &SessionConfig{}, 80, 24); err != nil {
		t.Fatal(err)
	}
	d.Stop()
	data, err := os.ReadFile(messageLogPath())
	if err != nil {
		t.Fatal(err)
	}
	data = encodeLogRow(data, &logRow{Op: rowMail, Session: "a-closed-session", Msg: &AgentMessage{ID: 90, Kind: agentMsgDirect, Session: "work", To: AgentInboxHuman, Text: "for the closed session", ThreadID: 90, SentAt: time.Now().UnixNano()}})
	at := len(data)
	data = encodeLogRow(data, &logRow{Op: rowForget, Session: "a-closed-session"})
	data[at+12] ^= 1
	if err := os.WriteFile(messageLogPath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	d = NewDaemon(&DaemonConfig{Version: "test"})
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Stop)
	if other := d.manager.GetSession("work"); other != nil && len(d.agents.unreadFor(other.ID, AgentInboxHuman)) != 0 {
		t.Error("the new session has the mail of another one")
	}
	if n := len(d.agents.unreadFor("a-closed-session", AgentInboxHuman)); n != 0 {
		t.Errorf("a mailbox of a closed session is back with %d messages", n)
	}
	mail := d.agents.unreadFor(sidOf(d, "play"), AgentInboxHuman)
	if len(mail) != 1 || mail[0].Text != "mine" || mail[0].Session != "play" || d.manager.GetSession("play").ID != sess.ID {
		t.Errorf("the renamed session has %v, want its own mail", mail)
	}
}

// TestDamageNeverMakesAnotherPrompt damages a log at random in 2000 ways. No
// prompt and no mail that is still read has another text, pane, sender or
// session.
func TestDamageNeverMakesAnotherPrompt(t *testing.T) {
	var data []byte
	want := map[string]string{}
	for i, w := range []string{"pane-a", "pane-b", "pane-c"} {
		id := fmt.Sprintf("q%d-aaaaaa", i)
		data = encodeLogRow(data, &logRow{Op: rowQueue, Session: "s-" + w, Window: w, Entry: queuedBy(id, "by-"+w, "prompt for "+w)})
		data = encodeLogRow(data, &logRow{Op: rowMail, Session: "s-" + w, Msg: &AgentMessage{ID: uint64(i + 1), Kind: agentMsgDirect, To: w, Text: "mail for " + w}})
		want[id] = w
	}
	path := filepath.Join(t.TempDir(), "messages.log")
	r := rand.New(rand.NewSource(1))
	for range 2000 {
		bad := bytes.Clone(data)
		a := r.Intn(len(bad))
		switch r.Intn(4) {
		case 0:
			bad[a] ^= byte(1 << r.Intn(8))
		case 1:
			bad = append(bad[:a:a], bad[min(len(bad), a+1+r.Intn(200)):]...)
		case 2:
			clear(bad[a:min(len(bad), a+r.Intn(300))])
		case 3:
			b := r.Intn(len(bad))
			copy(bad[a:], data[b:min(len(data), b+r.Intn(200))])
		}
		if err := os.WriteFile(path, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		s := newSavedMessages()
		_, _, _ = readMessageLog(path, s.apply)
		for w, p := range s.panes {
			for _, e := range p.Entries {
				if want[e.ID] != w || string(e.Text) != "prompt for "+w || p.SID != "s-"+w || e.Origin.Window != "by-"+w {
					t.Fatalf("damage made %q for %s", e.Text, w)
				}
			}
		}
		for sid, mb := range s.bus.boxes {
			for _, m := range mb.msgs {
				if sid != "s-"+m.To || m.Text != "mail for "+m.To {
					t.Fatalf("damage made mail %q for %s in %s", m.Text, m.To, sid)
				}
			}
		}
	}
}

// TestTheLogComesBackAfterAWriteFailed gives the log a file that takes no
// writes in a folder that takes no new file. It does not say written. With the
// folder good again it holds every row.
func TestTheLogComesBackAfterAWriteFailed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write each folder")
	}
	l := &messageLog{}
	dir := filepath.Join(t.TempDir(), "messages")
	path := filepath.Join(dir, "messages.log")
	var mu sync.Mutex
	var live []*logRow
	add := func(name string) {
		row := &logRow{Op: rowHold, Hold: &handoffHold{Name: name}}
		mu.Lock()
		defer mu.Unlock()
		live = append(live, row)
		l.add(row)
	}
	l.open(path, 0, func(bool) ([]*logRow, int64) {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(live), 0
	})
	in := func() time.Time { return time.Now().Add(3 * time.Second) }
	add("one")
	if !l.writtenBy(in()) || !l.syncDoneBy(in()) {
		t.Fatal("the log does not write")
	}
	closed, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	l.mu.Lock()
	l.f = closed
	l.mu.Unlock()
	add("two")
	if l.writtenBy(in()) {
		t.Error("the log says written, and it cannot write")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	add("three")
	if !l.writtenBy(in()) || !l.syncedBy(in()) {
		t.Error("the log does not write after the folder is good again")
	}
	l.freeze(in())
	s := newSavedMessages()
	if _, damaged, err := readMessageLog(path, s.apply); damaged || err != nil || len(s.holds) != 3 {
		t.Errorf("the log has %d of 3 rows, damaged %v, %v", len(s.holds), damaged, err)
	}
}

// TestThePromptsOfAPaneKeepTheirOrder reads three prompts back in the order of
// the log.
func TestThePromptsOfAPaneKeepTheirOrder(t *testing.T) {
	d, a := startWithLog(t, func(window, sid string) []*logRow {
		var rows []*logRow
		for _, n := range []string{"3", "1", "2"} {
			rows = append(rows, &logRow{Op: rowQueue, Session: sid, Window: window, Entry: &handoffQueueEntry{ID: "q" + n + "-aaaaaa", Text: []byte("p" + n), By: queueByShell, Origin: handoffQueueOrigin{Kind: queueByShell}}})
		}
		return rows
	})
	d.queue.mu.Lock()
	defer d.queue.mu.Unlock()
	var got []string
	for _, e := range d.queue.panes[a].entries {
		got = append(got, e.text)
	}
	if !slices.Equal(got, []string{"p3", "p1", "p2"}) {
		t.Errorf("the order is %v", got)
	}
}

func syncGate(t *testing.T) (waits chan struct{}, open func()) {
	t.Helper()
	waits, gate := make(chan struct{}, 64), make(chan struct{})
	undo := atomicfile.BeforeSync(func() {
		select {
		case waits <- struct{}{}:
		default:
		}
		<-gate
	})
	open = sync.OnceFunc(func() { close(gate) })
	t.Cleanup(func() {
		open()
		undo()
	})
	return waits, open
}

// TestANewLogIsOnTheDiskBeforeItReplacesTheOldOne opens a log from memory
// beside an old one, as after a live upgrade from an older tuios. While the sync
// of the new file waits, the old file keeps its name.
func TestANewLogIsOnTheDiskBeforeItReplacesTheOldOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages", "messages.log")
	mail := func(text string) *logRow {
		return &logRow{Op: rowMail, Session: "s", Msg: &AgentMessage{ID: 1, Text: text}}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, encodeLogRow(nil, mail("old file")), 0o600); err != nil {
		t.Fatal(err)
	}
	waits, open := syncGate(t)
	l := &messageLog{}
	l.open(path, 0, func(bool) ([]*logRow, int64) { return []*logRow{mail("new file")}, 0 })
	select {
	case <-waits:
	case <-time.After(5 * time.Second):
		t.Fatal("the new file is never synced")
	}
	time.Sleep(200 * time.Millisecond)
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "old file") {
		t.Fatalf("the new file has the name before its sync ended: %q, %v", data, err)
	}
	open()
	if !l.savedBy(time.Now().Add(5 * time.Second)) {
		t.Fatal("the new file is not saved")
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "new file") {
		t.Errorf("the log is %q", data)
	}
	l.freeze(time.Now().Add(time.Second))
}

// TestASyncedRowIsSyncedInTheNewLogToo writes the log new while a row comes and
// is synced in the old file. The new file does not take the name before that
// row is synced in it.
func TestASyncedRowIsSyncedInTheNewLogToo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages", "messages.log")
	soon := func() time.Time { return time.Now().Add(5 * time.Second) }
	hold := make(chan struct{})
	close(hold)
	var mu sync.Mutex
	l := &messageLog{}
	l.open(path, 0, func(bool) ([]*logRow, int64) {
		mu.Lock()
		h := hold
		mu.Unlock()
		<-h
		return []*logRow{{Op: rowNext, N: 1}}, 0
	})
	if !l.savedBy(soon()) || !l.syncDoneBy(soon()) {
		t.Fatal("the log is not saved")
	}
	old, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	hold = make(chan struct{})
	mu.Unlock()
	l.renew()
	l.add(&logRow{Op: rowTyping, Window: "w", Name: "p1"})
	if !l.syncedBy(soon()) {
		t.Fatal("the mark is not synced")
	}
	var syncs []bool
	undo := atomicfile.BeforeSync(func() {
		now, err := os.Stat(path)
		mu.Lock()
		syncs = append(syncs, err == nil && os.SameFile(now, old))
		mu.Unlock()
	})
	defer undo()
	close(hold)
	if !l.savedBy(soon()) || !l.syncDoneBy(soon()) {
		t.Fatal("the new log is not saved")
	}
	mu.Lock()
	defer mu.Unlock()
	before := 0
	for _, old := range syncs {
		if old {
			before++
		}
	}
	if before < 2 {
		t.Errorf("%d syncs ended before the new file took the name, want one for its rows and one for the mark that was synced", before)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), rowTyping) {
		t.Errorf("the new log lost the mark: %q", data)
	}
	l.freeze(soon())
}

// TestASaveWaitsForTheRowsOnTheirWay asks for the save of a row that is not
// written yet. The answer waits for it and does not say no at once.
func TestASaveWaitsForTheRowsOnTheirWay(t *testing.T) {
	l := &messageLog{}
	l.open(filepath.Join(t.TempDir(), "messages", "messages.log"), 0, func(bool) ([]*logRow, int64) { return nil, 0 })
	soon := func() time.Time { return time.Now().Add(5 * time.Second) }
	for _, noSync := range []bool{false, true} {
		if noSync {
			l.stopSyncing()
		}
		for i := range 200 {
			l.add(&logRow{Op: rowUnhold, Name: fmt.Sprint(i)})
			if !l.savedBy(soon()) {
				t.Fatalf("row %d: not saved, with no sync %v", i, noSync)
			}
		}
	}
	l.freeze(soon())
}

// TestRowsAfterAHandoverAreSure reads a log where an older tuios ran after the
// first prompt, and a newer one queued the second. Only the first one asks.
func TestRowsAfterAHandoverAreSure(t *testing.T) {
	var data []byte
	for _, r := range []*logRow{
		{Op: rowQueue, Session: "s", Window: "w", Entry: queuedBy("q1-aaaaaa", "one", "before")},
		{Op: rowHold, Hold: &handoffHold{Name: "old"}},
		{Op: rowHandOver},
		{Op: rowQueue, Session: "s", Window: "w", Entry: queuedBy("q2-aaaaaa", "one", "after")},
		{Op: rowHold, Hold: &handoffHold{Name: "new"}},
	} {
		data = encodeLogRow(data, r)
	}
	path := filepath.Join(t.TempDir(), "messages.log")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	s := newSavedMessages()
	if _, damaged, err := readMessageLog(path, s.apply); damaged || err != nil {
		t.Fatal(damaged, err)
	}
	entries := s.panes["w"].Entries
	if len(entries) != 2 || entries[0].Asks != asksTyped || entries[1].Asks != "" {
		t.Errorf("the prompts are %+v", entries)
	}
	if _, old := s.holds["old"]; old || len(s.holds) != 1 {
		t.Errorf("the holds are %v, want the new one", s.holds)
	}
}

// TestAFullInboxAsksLater has no room in the Inbox when a prompt must ask. The
// next time that tuios looks at the queue, with room, the question is there.
func TestAFullInboxAsksLater(t *testing.T) {
	d, a := startWithLog(t, func(window, sid string) []*logRow {
		return []*logRow{{Op: rowQueue, Session: sid, Window: window, Entry: &handoffQueueEntry{
			ID: "q1-aaaaaa", Text: []byte("run the tests"), By: queueByShell, At: time.Now().UnixNano(), Origin: handoffQueueOrigin{Kind: queueByShell},
		}}}
	})
	var last *askHold
	for i := range attentionMaxItems {
		h, err := d.attention.openAsk(AttentionItem{Session: "work", Window: fmt.Sprint("w", i), Summary: "?", Options: []string{"Yes"}}, false)
		if err != nil {
			break
		}
		last = h
	}
	d.queue.mu.Lock()
	e := d.queue.panes[a].entries[0]
	e.state, e.asks = queueAsks, asksTyped
	d.queue.mu.Unlock()
	d.askQueued(a)
	if asks := queuedAsks(d); len(asks) != 0 {
		t.Fatalf("the Inbox had room, so this proves nothing: %v", asks)
	}
	d.attention.closeItem(last.itemID)
	d.publishQueued(a)
	if asks := queuedAsks(d); len(asks) != 1 {
		t.Errorf("with room again the Inbox asks %v, want the question", asks)
	}
}

// TestAQueuedPromptFollowsAPaneThatMoves moves a pane with a queued prompt to
// another session and closes the first one. The next daemon restores no session
// by itself. When the person restores the second one, the prompt is there.
func TestAQueuedPromptFollowsAPaneThatMoves(t *testing.T) {
	d, a := startWithLog(t, func(window, sid string) []*logRow {
		return []*logRow{{Op: rowQueue, Session: sid, Window: window, Entry: &handoffQueueEntry{
			ID: "q1-aaaaaa", Text: []byte("run the tests"), By: queueByShell, At: time.Now().UnixNano(), Origin: handoffQueueOrigin{Kind: queueByShell},
		}}}
	})
	target := makeSessionWithWindow(t, d, "target")
	if _, err := d.moveWindowToSession(d.manager.GetSession("work"), target, a, 1, false); err != nil {
		t.Fatal(err)
	}
	if err := d.manager.DeleteSession("work"); err != nil {
		t.Fatal(err)
	}
	d.Stop()
	d = NewDaemon(&DaemonConfig{Version: "test", DisableAutoRestore: true})
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Stop)
	state, err := d.loadSavedSession("target")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.restoreSession(state); err != nil {
		t.Fatal(err)
	}
	if got := queuedStates(d, a); got["run the tests"] != "waiting shell" {
		t.Errorf("the queue of the moved pane is %v, want the prompt", got)
	}
}

func busWith(sessions ...string) *agentBus {
	b := newAgentBus()
	for _, name := range sessions {
		b.openBox(name, name, func(string) bool { return false })
	}
	return b
}

func sidOf(d *Daemon, name string) string {
	return d.manager.GetSession(name).ID
}

func mustMail(t *testing.T, b *agentBus, session string, m AgentMessage) AgentMessage {
	t.Helper()
	stored, sent := b.send(session, m)
	if !sent {
		t.Fatalf("the message for session %q was not sent", session)
	}
	return stored
}

// TestMessageLogGroupCommitsConcurrentWaiters verifies that concurrent writers
// arriving during an in-flight sync share a single subsequent fsync and every
// syncedBy waiter returns only after its row is synced.
func TestMessageLogGroupCommitsConcurrentWaiters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages", "messages.log")
	l := &messageLog{}
	l.open(path, 0, func(bool) ([]*logRow, int64) { return nil, 0 })
	soon := func() time.Time { return time.Now().Add(5 * time.Second) }
	if !l.savedBy(soon()) {
		t.Fatal("initial log not saved")
	}
	var syncs int
	var mu sync.Mutex
	gate := make(chan struct{})
	firstEntered := make(chan struct{}, 1)
	undo := atomicfile.BeforeSync(func() {
		mu.Lock()
		syncs++
		n := syncs
		mu.Unlock()
		if n == 1 {
			firstEntered <- struct{}{}
			<-gate
		}
	})
	defer undo()

	l.add(&logRow{Op: rowUnhold, Name: "first"})
	<-firstEntered

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			l.add(&logRow{Op: rowUnhold, Name: fmt.Sprint(i)})
			if !l.syncedBy(soon()) {
				t.Errorf("row %d not synced", i)
			}
		})
	}
	time.Sleep(50 * time.Millisecond)
	close(gate)
	wg.Wait()

	mu.Lock()
	got := syncs
	mu.Unlock()
	if got > 3 {
		t.Fatalf("20 concurrent waiters triggered %d fsyncs, want <= 3 via group commit", got)
	}
	l.freeze(soon())
}

func mailQuestionDaemon(t *testing.T) (*Daemon, *Session, string) {
	t.Helper()
	d, a := startWithLog(t, func(window, sid string) []*logRow {
		return []*logRow{
			{Op: rowMail, Session: sid, Msg: &AgentMessage{ID: 7, Kind: agentMsgDirect, To: window, Text: "look", ThreadID: 7, SentAt: time.Now().UnixNano()}},
			{Op: rowHandOver},
		}
	})
	if asks := queuedAsks(d); len(asks) != 1 || asks[0].Queued != "mail" {
		t.Fatalf("the Inbox asks %v, want the question about the mail", asks)
	}
	return d, d.manager.GetSession("work"), a
}

// TestTheMailQuestionClosesWhenTheAgentReadsTheMail: a restart asks whether a
// mail was typed. A look at the mail that leaves it unread keeps the question.
// A read closes it, and tuios does not type the mail again.
func TestTheMailQuestionClosesWhenTheAgentReadsTheMail(t *testing.T) {
	d, sess, a := mailQuestionDaemon(t)
	read := func(peek bool) {
		t.Helper()
		raw, _ := jsonx.Marshal(map[string]any{"session": sess.Name(), "to": a, "peek": peek})
		if _, verr := d.verbReadAgentMessages(nil, raw); verr != nil {
			t.Fatal(verr)
		}
	}
	read(true)
	if len(queuedAsks(d)) != 1 {
		t.Fatal("a look at the mail closed the question")
	}
	read(false)
	if asks := queuedAsks(d); len(asks) != 0 {
		t.Errorf("after the read the Inbox still asks %v", asks)
	}
	if d.queue.mailMayBeTyped(a) {
		t.Error("the next start asks about the same mail again")
	}
}

// TestTheMailQuestionClosesAfterATurn: the end of the turn that ran when tuios
// asked keeps the question. The next whole turn closes it, and the mail stays
// unread.
func TestTheMailQuestionClosesAfterATurn(t *testing.T) {
	d, sess, a := mailQuestionDaemon(t)
	d.mailAsks.mu.Lock()
	d.mailAsks.open[a].state = AgentStateWorking.Name()
	d.mailAsks.mu.Unlock()
	report := func(states ...AgentState) {
		t.Helper()
		for _, s := range states {
			if _, _, err := sess.ApplyAgentReport(a, AgentReport{State: s, Source: AgentSourceReport, Harness: "codex"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	report(AgentStateWorking, AgentStateNeedsInput, AgentStateWorking, AgentStateIdle)
	if len(queuedAsks(d)) != 1 {
		t.Fatal("the end of the turn that ran before the question closed it")
	}
	report(AgentStateWorking)
	if len(queuedAsks(d)) != 1 {
		t.Fatal("the start of a turn closed the question")
	}
	report(AgentStateIdle)
	eventually(t, "the turn after the question closes it", 5*time.Second, func() bool { return len(queuedAsks(d)) == 0 })
	if got := d.agents.unreadFor(sess.ID, a); len(got) != 1 {
		t.Errorf("%d mails are unread, want the one that the question was about", len(got))
	}
}
