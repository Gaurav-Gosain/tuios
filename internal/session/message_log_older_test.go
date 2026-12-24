package session

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func promptOfAShell(id, text string) *handoffQueueEntry {
	return &handoffQueueEntry{ID: id, Text: []byte(text), By: queueByShell, At: time.Now().UnixNano(), Size: len(text), Origin: handoffQueueOrigin{Kind: queueByShell}}
}

func crashAndStart(t *testing.T, d *Daemon, change func(dir string), cfg *DaemonConfig) *Daemon {
	t.Helper()
	time.Sleep(700 * time.Millisecond)
	dir := getResurrectionDir()
	crash := filepath.Join(t.TempDir(), "crash")
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	files = append(files, filepath.Join(dir, "messages", "messages.log"))
	for _, f := range files {
		rel, _ := filepath.Rel(dir, f)
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		_ = os.MkdirAll(filepath.Dir(filepath.Join(crash, rel)), 0o700)
		if err := os.WriteFile(filepath.Join(crash, rel), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d.Stop()
	if change != nil {
		change(crash)
	}
	t.Cleanup(useResurrectionDir(crash))
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	d = NewDaemon(cfg)
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Stop)
	return d
}

func olderSaved(t *testing.T, name string) func(string) {
	return func(dir string) {
		t.Helper()
		f := filepath.Join(dir, name+".json")
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		cut := bytes.Replace(data, []byte("\"message_log\": true"), []byte("\"message_log\": false"), 1)
		if bytes.Equal(cut, data) {
			t.Fatal("no stamp")
		}
		if err := os.WriteFile(f, cut, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func handedOver(t *testing.T) func(string) {
	return func(dir string) {
		if err := appendToFile(filepath.Join(dir, "messages", "messages.log"), encodeLogRow(nil, &logRow{Op: rowHandOver}), false); err != nil {
			t.Fatal(err)
		}
	}
}

func addSure(t *testing.T, d *Daemon, a, id, text, hold string) {
	t.Helper()
	d.queue.mu.Lock()
	sess := d.manager.GetSession("work")
	d.queue.restorePaneLocked(&handoffQueuePane{Window: a, Session: "work", SID: sess.ID, Entries: func() []handoffQueueEntry {
		var all []handoffQueueEntry
		if pq := d.queue.panes[a]; pq != nil {
			for _, e := range pq.entries {
				h := *promptOfAShell(e.id, e.text)
				if e.state == queueAsks {
					h.Asks = e.asks
				}
				all = append(all, h)
			}
		}
		return append(all, *promptOfAShell(id, text))
	}()})
	d.queue.mu.Unlock()
	d.log.add(&logRow{Op: rowQueue, Session: sess.ID, Window: a, Entry: promptOfAShell(id, text)})
	result(t, dialVerb(t, d.manager.SocketPath()).call(t, fmt.Sprintf(`{"id":1,"verb":"take-hold","params":{"name":%q,"reason":"test","ttl":3600000}}`, hold)))
}

func holdsOf(d *Daemon) string { return fmt.Sprint(d.holdRows()) }

// TestOlderAndNewerInEachOrder lets an older tuios run in between in three
// ways. What was there before it asks, and what came after it is sure, also
// after two more crashes.
func TestOlderAndNewerInEachOrder(t *testing.T) {
	for name, change := range map[string]func(t *testing.T) func(string){
		"crash, older ran, crash":               func(t *testing.T) func(string) { return olderSaved(t, "work") },
		"upgrade to an older one, it is killed": func(t *testing.T) func(string) { return handedOver(t) },
		"upgrade to an older one, it saved, killed": func(t *testing.T) func(string) {
			return func(dir string) { handedOver(t)(dir); olderSaved(t, "work")(dir) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, a := startWithLog(t, func(w, sid string) []*logRow {
				return []*logRow{{Op: rowQueue, Session: sid, Window: w, Entry: promptOfAShell("q1-aaaaaa", "first")}, {Op: rowHold, Hold: &handoffHold{Name: "old", Reason: "x", Expires: time.Now().Add(time.Hour).UnixNano()}}}
			})
			cfg := &DaemonConfig{Version: "test"}
			d = crashAndStart(t, d, change(t), cfg)
			if got := queuedStates(d, a); !strings.HasPrefix(got["first"], "asks") {
				t.Errorf("after the older one: %v", got)
			}
			addSure(t, d, a, "q2-aaaaaa", "second", "new")
			for i := range 2 {
				d = crashAndStart(t, d, nil, cfg)
				got := queuedStates(d, a)
				if len(got) != 2 || !strings.HasPrefix(got["first"], "asks") || !strings.HasPrefix(got["second"], "waiting") || !strings.Contains(holdsOf(d), "new") {
					t.Errorf("crash %d: %v, holds %s", i+1, got, holdsOf(d))
				}
			}
		})
	}
}

// TestASleepingSessionOfAnOlderTuios has a session that sleeps and that was saved last by an older tuios. The daemon that runs
// now is stopped by a crash twice. The hold and the prompts of now are sure.
func TestASleepingSessionOfAnOlderTuios(t *testing.T) {
	for _, old := range []bool{false, true} {
		t.Run(fmt.Sprint("older saved the sleeping one ", old), func(t *testing.T) {
			d, a := startWithLog(t, func(w, sid string) []*logRow { return nil })
			sleeper := makeSessionWithWindow(t, d, "sleeper")
			sleeper.mustSave.Add(1)
			d.saveReportedBy(time.Now().Add(5 * time.Second))
			eventually(t, "the sleeper is saved", 20*time.Second, func() bool {
				_, err := os.Stat(filepath.Join(getResurrectionDir(), "sleeper.json"))
				return err == nil
			})
			cfg := &DaemonConfig{Version: "test", DisableAutoRestore: true}
			var change func(string)
			if old {
				change = olderSaved(t, "sleeper")
			}
			d = crashAndStart(t, d, change, cfg)
			for i := range 2 {
				state, err := d.loadSavedSession("work")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.restoreSession(state); err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					addSure(t, d, a, "q2-aaaaaa", "second", "new")
				}
				d = crashAndStart(t, d, nil, cfg)
				if !strings.Contains(holdsOf(d), "new") {
					t.Errorf("crash %d: the hold is lost: %s", i+1, holdsOf(d))
				}
			}
			state, err := d.loadSavedSession("work")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.restoreSession(state); err != nil {
				t.Fatal(err)
			}
			if got := queuedStates(d, a); !strings.HasPrefix(got["second"], "waiting") {
				t.Errorf("the prompt of now asks: %v", got)
			}
		})
	}
}

// TestThePreviousImageAdoptsAfterTheNewOneTyped has a new image that typed a
// prompt, took mail and died before it let the keeper go. The previous image adopts the manifest, which knows nothing of that.
func TestThePreviousImageAdoptsAfterTheNewOneTyped(t *testing.T) {
	d, a := startWithLog(t, func(w, sid string) []*logRow { return nil })
	sess := d.manager.GetSession("work")
	time.Sleep(300 * time.Millisecond)
	var data []byte
	for _, r := range []*logRow{
		{Op: rowQueue, Session: sess.ID, Window: a, Entry: promptOfAShell("q1-aaaaaa", "first")},
		{Op: rowTyping, Window: a, Name: "q1-aaaaaa"},
		{Op: rowMail, Session: sess.ID, Msg: &AgentMessage{ID: 7, Kind: agentMsgDirect, Session: "work", To: AgentInboxHuman, Text: "taken by the new image", ThreadID: 7, SentAt: time.Now().UnixNano()}},
	} {
		data = encodeLogRow(data, r)
	}
	if err := os.WriteFile(messageLogPath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	d.log.freeze(time.Now().Add(time.Second))
	d.log = messageLog{}
	d.queue.restore(handoffQueue{Panes: []handoffQueuePane{{Window: a, Session: "work", SID: sess.ID, Entries: []handoffQueueEntry{*promptOfAShell("q1-aaaaaa", "first")}}}})
	d.loadMessages(&handoffDaemon{MessageLog: true})
	if got := queuedStates(d, a); !strings.HasPrefix(got["first"], "asks") {
		t.Errorf("the prompt is typed again: %v", got)
	}
	if n := len(d.agents.unreadFor("work", AgentInboxHuman)); n != 1 {
		t.Errorf("%d messages, want the one that the new image took", n)
	}
}

// TestFirstMailAfterThePreviousImageTakesOver lets the previous image take over
// from the log. A session with no mail in the log gets its first mail then, and
// a crash follows. The mail is there after it.
func TestFirstMailAfterThePreviousImageTakesOver(t *testing.T) {
	d, _ := startWithLog(t, func(window, sid string) []*logRow {
		return []*logRow{{Op: rowQueue, Session: sid, Window: window, Entry: promptOfAShell("q1-aaaaaa", "one")}}
	})
	if !d.log.writtenBy(time.Now().Add(5 * time.Second)) {
		t.Fatal("the log was not written")
	}
	d.loadMessages(&handoffDaemon{MessageLog: true})
	result(t, dialVerb(t, d.manager.SocketPath()).call(t, `{"id":1,"verb":"send-agent-message","params":{"session":"work","to":"human","text":"first-mail"}}`))
	d = crashAndStart(t, d, nil, &DaemonConfig{Version: "test"})
	if n := len(d.agents.unreadFor("work", AgentInboxHuman)); n != 1 {
		t.Errorf("%d messages after the crash, want 1", n)
	}
}

// TestNoMailboxWithoutASessionID takes the mailbox away from a live session.
// Reads do not make a new one, and a message is refused, not answered as sent.
func TestNoMailboxWithoutASessionID(t *testing.T) {
	d, _ := startWithLog(t, func(string, string) []*logRow { return nil })
	d.agents.mu.Lock()
	clear(d.agents.boxes)
	d.agents.mu.Unlock()
	d.agents.openBox("work", "")
	c := dialVerb(t, d.manager.SocketPath())
	result(t, c.call(t, `{"id":1,"verb":"read-agent-messages","params":{"session":"work"}}`))
	resp := c.call(t, `{"id":2,"verb":"send-agent-message","params":{"session":"work","to":"human","text":"lost"}}`)
	if resp["error"] == nil {
		t.Errorf("a message with no mailbox to keep it was answered as sent: %v", resp)
	}
	if n := len(d.agents.boxes); n != 0 {
		t.Errorf("%d mailboxes were made without a session id", n)
	}
}

// TestMailboxGoesWithTheSessionID renames a session onto a name that has an old
// mailbox, ends a session whose name is in use again, and restores a manifest
// from before mailboxes had ids. Each session keeps its own mail.
func TestMailboxGoesWithTheSessionID(t *testing.T) {
	b := busWith("a", "b")
	mustMail(t, b, "a", AgentMessage{Kind: agentMsgDirect, To: "x", Text: "of a"})
	b.rename("a", "b")
	if got := b.unreadFor("b", "x"); len(got) != 1 || b.box("b").sid != "id-a" {
		t.Errorf("after the rename the mailbox has id %q and mail %v, want id-a and one message", b.box("b").sid, got)
	}
	b.forget("b", "id-old")
	if len(b.unreadFor("b", "x")) != 1 {
		t.Error("the end of an old session took the mailbox of the new one with its name")
	}

	m := b.handoffState()
	box := m.Boxes["b"]
	box.SID = ""
	m.Boxes = map[string]handoffMailbox{"b": box, "gone": box}
	next := newAgentBus()
	next.restore(m, map[string]string{"b": "id-a"})
	if len(next.boxes) != 1 || next.box("b").sid != "id-a" || len(next.unreadFor("b", "x")) != 1 {
		t.Errorf("the old manifest gave the mailboxes %v, want one with id-a", next.boxes)
	}
}
