package phone

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (a *App) keepText(r Route, daemon, id, text string) {
	a.keepQueuedText(r, daemon, id, text, recipient{r.Window, a.sawAgent(r)})
}

func took(r Route, daemon, id, text string) func(a *App) {
	return func(a *App) {
		a.sendDone(Unsent{Machine: r.Machine, Session: r.Session, Window: r.Window, Daemon: daemon, Text: text}, false, true, id, nil)
	}
}

// TestQueuedTextsStayWithTheirAgent: each machine, pane and run of a daemon
// counts its messages from one. A text never goes to another one.
func TestQueuedTextsStayWithTheirAgent(t *testing.T) {
	r := openTalk(t, 2, 393, 852, func(b *talkBack) {
		b.queue = []Queued{{ID: "q1", Preview: "dev only", Daemon: "run1"}}
	})
	lab, pane := readerAt, readerAt
	lab.Machine, pane.Window = "lab", "w2"
	r.a.change(func() {
		took(readerAt, "run1", "q1", "dev only")(r.a)
		took(lab, "run1", "q1", "lab only")(r.a)
		took(pane, "run1", "q1", "pane only")(r.a)
	})
	r.until("the queue", func() bool { return len(r.talk().queue.list) > 0 })
	r.settle()
	r.openQueue()
	r.tap("Send now: dev only")
	r.until("the message", func() bool { return r.b.called("send-now dev only") })

	for name, q := range map[string]Queued{
		"another run of the daemon": {ID: "q1", Preview: "lab only", Daemon: "run2"},
		"another message":           {ID: "q1", Preview: "something else", Daemon: "run1"},
		"no preview":                {ID: "q1", Daemon: "run1"},
	} {
		if text := r.a.textOf(lab, q); text != "" {
			t.Errorf("%s gets %q", name, text)
		}
	}
	long := strings.Repeat("a long line ", 20) + "\nand more"
	took(lab, "run1", "q2", long)(r.a)
	if r.a.textOf(lab, Queued{ID: "q2", Preview: long[:80] + "...", Daemon: "run1"}) != long {
		t.Error("a long message does not match its own preview")
	}
}

// TestDeleteWithoutTheWholeText: the app has only the start of the message, so
// it offers no Edit, and it asks before it deletes.
func TestDeleteWithoutTheWholeText(t *testing.T) {
	r := openTalk(t, 2, 393, 852, func(b *talkBack) { b.queue = []Queued{{ID: "q1", Preview: "only the start"}} })
	r.until("the queue", func() bool { return len(r.talk().queue.list) > 0 })
	r.settle()
	r.openQueue()
	if _, ok := r.AccessNamed("Edit: only the start"); ok {
		t.Fatal("Edit shows")
	}
	r.tap("Remove: only the start")
	if r.b.called("unqueue q1") {
		t.Fatal("the message went before the person confirmed")
	}
	r.tap("Remove")
	r.until("the message goes", func() bool { return r.b.called("unqueue q1") && !r.HasText("1 message waits") })
}

type lostCancel struct {
	*talkBack
	did bool
}

func (b *lostCancel) Unqueue(t Target, id string, x dc.Expect) error {
	if b.did {
		_ = b.talkBack.Unqueue(t, id, x)
	}
	return errors.New("connection reset")
}

// TestLostCancelKeepsTheText: the reply to a cancel is lost. When the message is
// not in the queue any more, its text is in the message box. The app never sends
// it by itself.
func TestLostCancelKeepsTheText(t *testing.T) {
	for _, did := range []bool{true, false} {
		for _, press := range []string{"Send now", "Edit"} {
			t.Run(fmt.Sprint(press, did), func(t *testing.T) {
				r := openTalk(t, 2, 393, 852, func(b *talkBack) { b.queue = []Queued{{ID: "q1", Preview: "the plan"}} })
				r.a.B = &lostCancel{r.b, did}
				r.a.change(func() { r.a.keepText(readerAt, "", "q1", "the plan") })
				r.until("the queue", func() bool { return len(r.talk().queue.list) > 0 })
				r.settle()
				r.openQueue()
				r.tap(press + ": the plan")
				r.until("the end", func() bool { return r.talk().queue.busy == "" })
				want := ""
				if did {
					want = "the plan"
				}
				if got := r.a.draft(talkDraft + readerAt.key()).Peek(); got != want {
					t.Errorf("the box has %q, want %q", got, want)
				}
				if r.b.called("send-now the plan") {
					t.Error("the app sent the message without a confirmed cancel")
				}
			})
		}
	}
}

// TestQueuedTextsEnd: a text goes when its message leaves the queue, and the
// texts of closed conversations have a limit.
func TestQueuedTextsEnd(t *testing.T) {
	r := newTalk(t, 2, 393, 852, Hooks{})
	for i := range 1000 {
		took(readerAt, "", fmt.Sprint("q", i), "words")(r.a)
	}
	if n := len(r.a.sends.texts); n > queuedTexts {
		t.Fatalf("%d texts stay", n)
	}
	r.a.start(TabHome, readerAt)
	r.until("an empty queue leaves no text", func() bool { return len(r.a.sends.texts) == 0 })
}

type countedReads struct {
	*talkBack
	calls chan string
}

func (b *countedReads) Queued(t Target) ([]Queued, error) {
	b.calls <- "queue"
	return b.talkBack.Queued(t)
}

func (b *countedReads) Thread(string, string) ([]dc.Message, error) {
	b.calls <- "thread"
	return nil, errors.New("timeout")
}

func (b *countedReads) during(r *talkRig, d time.Duration) int {
	for range 4 {
		r.settle()
		synctest.Wait()
	}
	n := len(b.calls)
	for range d / time.Second {
		r.Advance(time.Second)
		synctest.Wait()
		r.Frame()
	}
	return len(b.calls) - n
}

func counted(t *testing.T) (*talkRig, *countedReads) {
	r := newTalk(t, 2, 393, 852, Hooks{}, func(b *talkBack) { b.m.State.Agents[1].StartedBy = &dc.PaneRef{Window: "w1"} })
	b := &countedReads{r.b, make(chan string, 1000)}
	r.a.B = b
	r.a.start(TabHome, readerAt)
	r.until("the first reads", func() bool { return len(b.calls) > 1 && r.HasText(lineOf(2)) })
	return r, b
}

// TestNoReadsOutOfSight: a conversation reads nothing after Back, and nothing
// while the app is out of sight. It reads again when the person comes back.
func TestNoReadsOutOfSight(t *testing.T) {
	checkListsOutOfSight(t)
	synctest.Test(t, func(t *testing.T) {
		r, b := counted(t)
		r.a.SetAway(true)
		if n := b.during(r, 25*time.Second); n > 0 {
			t.Errorf("%d reads while the app is away", n)
		}
		r.a.SetAway(false)
		if n := b.during(r, 10*time.Second); n == 0 {
			t.Error("no read after the person came back")
		}
		r.a.back()
		if n := b.during(r, 25*time.Second); n > 0 {
			t.Errorf("%d reads after Back", n)
		}
	})
}

// TestClosedAgentTakesNoMessage: the transcript and the unsent words stay, and
// nothing goes to another pane.
func TestClosedAgentTakesNoMessage(t *testing.T) {
	r := openTalk(t, 2, 393, 852)
	if err := r.Focus("Message reader"); err != nil {
		t.Fatal(err)
	}
	r.Type("one more thing")
	r.settle()
	r.b.set(func(m *Machine) {
		m.State.Up, m.State.Agents = true, nil
		m.State.Read = m.State.Opened
		m.State.Gone = map[string]bool{"w1": true}
		m.State.Ended = m.State.Gone
	})
	r.a.Redraw()
	r.until("the note", func() bool { return r.HasText("This agent is closed.") })
	r.settle()
	for _, name := range []string{"Message reader", "Send", "Terminal"} {
		if _, ok := r.AccessNamed(name); ok {
			t.Errorf("%s shows", name)
		}
	}
	if !r.HasText("one more thing") || !r.HasText(lineOf(2)) {
		t.Errorf("the words are gone: %q", r.Texts())
	}
	if _, ok := r.AccessNamed("Open the project"); !ok {
		t.Error("no way to the project")
	}
}

// TestNoWriteStaysOffline: a device that may not write gets no message box when
// the link breaks.
func TestNoWriteStaysOffline(t *testing.T) {
	r := openTalk(t, 2, 393, 852, func(b *talkBack) { b.m.Rights.May = map[string]bool{"write": false} })
	r.b.set(func(m *Machine) { m.Status.State = dc.TransportDown; m.State.Up = false })
	r.a.Redraw()
	r.settle()
	if _, ok := r.AccessNamed("Message reader"); ok {
		t.Fatalf("the message box shows: %q", r.Texts())
	}
	if _, ok := r.AccessNamed(howToAllow); !ok {
		t.Errorf("no way to allow it: %q", r.Texts())
	}
}

type twoMachines struct{ *talkBack }

func (b twoMachines) Snapshot() Snapshot {
	snap := b.talkBack.Snapshot()
	lab := snap.Machines[0]
	lab.Name = "lab"
	snap.Machines = append(snap.Machines, lab)
	return snap
}

// TestHeadNamesTheMachine: two machines have a session of one name, so the head
// says which one this is.
func TestHeadNamesTheMachine(t *testing.T) {
	sessions := func(b *talkBack) { b.m.State.Sessions = []dc.SessionRow{{Name: "web"}} }
	r := openTalk(t, 2, 393, 852, sessions)
	if !r.HasText("Ready · web") {
		t.Fatalf("the head of a single machine: %q", r.Texts())
	}
	r.a.B = twoMachines{r.b}
	r.a.Redraw()
	r.until("the machine", func() bool { return r.HasText("Ready · web · devbox") })
}

type heldReads struct {
	*talkBack
	begin, finish chan bool
}

func (b *heldReads) Queued(t Target) ([]Queued, error) {
	b.begin <- true
	<-b.finish
	return b.talkBack.Queued(t)
}

func (r *talkRig) link(up bool, opened uint64) {
	r.b.set(func(m *Machine) {
		m.State.Up, m.Status.State = up, dc.TransportDown
		if up {
			m.Status.State, m.State.Opened, m.State.Read = dc.TransportUp, opened, opened
		}
	})
	r.a.Redraw()
	r.settle()
}

func (r *talkRig) queueIs(list ...Queued) {
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	r.b.queue = list
}

func (r *talkRig) openQueue() {
	r.t.Helper()
	for _, name := range []string{"1 message waits", "2 messages wait"} {
		if _, ok := r.AccessNamed(name); ok {
			r.tap(name)
			return
		}
	}
	r.t.Fatalf("no message waits: %q", r.Texts())
}

func (r *talkRig) lacks(names ...string) {
	r.t.Helper()
	for _, name := range names {
		if _, ok := r.AccessNamed(name); ok {
			r.t.Errorf("%s shows", name)
		}
	}
}

// TestOldQueueTakesNoAction: after a new link, the rows of the old queue show
// and do nothing until the machine gives its list again.
func TestOldQueueTakesNoAction(t *testing.T) {
	r := openTalk(t, 2, 393, 852, func(b *talkBack) { b.queue = []Queued{{Daemon: "old", ID: "q1", Preview: "old words"}} })
	r.a.change(func() { r.a.keepText(readerAt, "old", "q1", "old words") })
	r.until("the queue", func() bool { return r.HasText("old words") })
	r.openQueue()
	r.until("Send now", func() bool { _, ok := r.AccessNamed("Send now: old words"); return ok })
	r.link(false, 0)
	b := &heldReads{r.b, make(chan bool, 10), make(chan bool)}
	r.a.B = b
	r.queueIs(Queued{Daemon: "new", ID: "q1", Preview: "new words"})
	r.link(true, 2)
	r.until("the read", func() bool { return len(b.begin) > 0 })
	r.settle()
	r.openQueue()
	if !r.HasText("old words") || !r.HasText("Checking the queue") {
		t.Errorf("the old row is gone: %q", r.Texts())
	}
	r.lacks("Send now: old words", "Edit: old words")
	r.a.change(func() { r.a.unqueue(r.talk(), Queued{Daemon: "old", ID: "q1", Preview: "old words"}, true) })
	close(b.finish)
	r.until("the new queue", func() bool { return r.HasText("new words") && !r.HasText("old words") })
	r.lacks("Send now: new words", "Edit: new words")
	if r.b.called("unqueue q1") || r.b.called("send-now old words") {
		t.Errorf("an old row acted: %q", r.b.calls)
	}
}

// TestDeleteOfAnotherMessage: the question to delete a message is open while
// another one gets its number. The other one stays.
func TestDeleteOfAnotherMessage(t *testing.T) {
	for says, next := range map[string]Queued{
		"tuios on devbox started again.": {Daemon: "new", ID: "q1", Preview: "old words"},
		queueMoved:                       {Daemon: "old", ID: "q1", Preview: "new words"},
	} {
		t.Run(says, func(t *testing.T) {
			r := openTalk(t, 2, 393, 852, func(b *talkBack) { b.queue = []Queued{{Daemon: "old", ID: "q1", Preview: "old words"}} })
			r.until("the queue", func() bool { return len(r.talk().queue.list) > 0 })
			r.settle()
			r.openQueue()
			r.tap("Remove: old words")
			r.queueIs(next)
			r.Advance(4 * time.Second)
			r.until("the other message", func() bool { l := r.talk().queue.list; return len(l) > 0 && l[0] == next })
			r.tap("Remove")
			r.until("the words", func() bool { return strings.Contains(strings.Join(r.Texts(), "\n"), says) })
			if r.b.called("unqueue q1") {
				t.Error("the other message is gone")
			}
		})
	}
}

// TestSendNowWaitsForTheAnswer: an open question of the pane stops Send now,
// also behind mail, and when it comes while the app takes the message back.
func TestSendNowWaitsForTheAnswer(t *testing.T) {
	mail, ask := heldBash("", ""), heldBash("r1", "pwd")
	mail.ID, mail.Kind, mail.Summary = "m1", dc.AttentionMail, "status"
	asks := func(b *talkBack, items ...dc.AttentionItem) {
		b.m.State.Items = items
		b.m.State.Read = b.m.State.Opened
		b.m.State.Inbox = appui.BuildInbox(b.m.State.Agents, items)
	}
	plan := func(b *talkBack) { b.queue = []Queued{{ID: "q1", Preview: "plan"}} }
	r := openTalk(t, 2, 852, 393, plan, func(b *talkBack) { asks(b, mail, ask) })
	r.a.change(func() { r.a.keepText(readerAt, "", "q1", "plan") })
	r.until("the queue", func() bool { return len(r.talk().queue.list) > 0 })
	r.settle()
	r.openQueue()
	r.lacks("Send now: plan")
	r.a.change(func() { r.a.unqueue(r.talk(), Queued{ID: "q1", Preview: "plan"}, true) })
	r.settle()
	if r.b.called("unqueue q1") || !r.HasText(askedFirst) {
		t.Errorf("Send now ran under a question: %q", r.b.calls)
	}

	r = openTalk(t, 2, 393, 852, plan)
	r.a.change(func() { r.a.keepText(readerAt, "", "q1", "plan") })
	r.until("the queue", func() bool { return r.HasText("1 message waits") })
	r.openQueue()
	r.until("Send now", func() bool { _, ok := r.AccessNamed("Send now: plan"); return ok })
	r.settle()
	r.a.B = &askingCancel{r.b, func() { r.b.set(func(*Machine) { asks(r.b, ask) }) }}
	r.tap("Send now: plan")
	r.until("the end", func() bool { return r.b.called("unqueue q1") && r.talk().queue.busy == "" })
	if r.b.called("send-now plan") {
		t.Error("the text went to the question")
	}
	if got := r.a.draft(talkDraft + readerAt.key()).Peek(); got != "plan" {
		t.Errorf("the box has %q", got)
	}
}

// TestSendNowLeavesTheQueueToAQuestion: a question that comes while the app
// looks at the queue, or that only the machine knows, keeps the message there.
func TestSendNowLeavesTheQueueToAQuestion(t *testing.T) {
	q := Queued{Daemon: "one", ID: "q1", Preview: "plan"}
	for _, seen := range []bool{true, false} {
		r := openTalk(t, 2, 393, 852, func(b *talkBack) { b.queue = []Queued{q}; b.m.State.Read = b.m.State.Opened })
		r.a.change(func() { r.a.keepText(readerAt, "one", "q1", "plan") })
		r.until("the queue", func() bool { return r.HasText("1 message waits") })
		r.openQueue()
		r.until("ready", func() bool { _, ok := r.AccessNamed("Send now: plan"); return ok })
		r.a.B = &askingQueue{r.b, seen, func() {
			if seen {
				r.b.set(func(m *Machine) {
					m.State.Items = []dc.AttentionItem{heldBash("r1", "pwd")}
					m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
				})
			}
		}}
		r.a.unqueue(r.talk(), q, true)
		r.until("the end", func() bool { return r.talk().queue.busy == "" })
		r.settle()
		if r.b.called("unqueue q1") || r.b.called("send-now plan") || !r.HasText(askedFirst) {
			t.Errorf("Send now ran under a question: %q, %q", r.b.calls, r.Texts())
		}
		if got := r.a.draft(talkDraft + readerAt.key()).Peek(); got != "" {
			t.Errorf("the box has %q, and the message is in the queue too", got)
		}
	}
}

// TestAnOlderDaemonKeepsTheQueue: a daemon that cannot compare does not get a
// cancel, and the message stays in its queue.
func TestAnOlderDaemonKeepsTheQueue(t *testing.T) {
	q := Queued{Daemon: "one", ID: "q1", Preview: "plan"}
	for _, now := range []bool{true, false} {
		r := openTalk(t, 2, 393, 852, func(b *talkBack) {
			b.queue, b.oldDaemon = []Queued{q}, true
			b.m.State.Read = b.m.State.Opened
		})
		r.a.change(func() { r.a.keepText(readerAt, "one", "q1", "plan") })
		r.until("the queue", func() bool { return r.HasText("1 message waits") })
		r.openQueue()
		r.until("ready", func() bool { _, ok := r.AccessNamed("Send now: plan"); return ok })
		r.a.unqueue(r.talk(), q, now)
		r.until("the words", func() bool { return r.HasText("Update tuios on devbox to do this from here.") })
		if r.b.called("unqueue q1") || r.b.called("send-now plan") || len(r.talk().queue.list) != 1 {
			t.Errorf("now %v: the app sent %q", now, r.b.calls)
		}
		if got := r.a.draft(talkDraft + readerAt.key()).Peek(); got != "" {
			t.Errorf("the box has %q, and the message is in the queue too", got)
		}
	}
}

type askingQueue struct {
	*talkBack
	older bool
	ask   func()
}

func (b *askingQueue) Queued(t Target) ([]Queued, error) {
	b.ask()
	return b.talkBack.Queued(t)
}

func (b *askingQueue) Unqueue(t Target, id string, x dc.Expect) error {
	if x.NoQuestion && !b.older {
		return &dc.VerbCallError{Code: dc.ErrVerbConditionFailed, Message: "no", Hint: &dc.VerbHint{Param: "if_no_question"}}
	}
	return b.talkBack.Unqueue(t, id, x)
}

type askingCancel struct {
	*talkBack
	ask func()
}

func (b *askingCancel) Unqueue(t Target, id string, x dc.Expect) error {
	err := b.talkBack.Unqueue(t, id, x)
	b.ask()
	return err
}

// TestClosedStaysClosedOffline: a lost link does not open the message box of an
// agent that ended. A new list with the agent does.
func TestClosedStaysClosedOffline(t *testing.T) {
	r := openTalk(t, 2, 393, 852)
	was := r.b.m.State.Agents
	r.b.set(func(m *Machine) {
		m.State.Agents, m.State.Read = nil, m.State.Opened
		m.State.Gone = map[string]bool{"w1": true}
		m.State.Ended = m.State.Gone
	})
	r.a.Redraw()
	r.until("the note", func() bool { return r.HasText("This agent is closed.") })
	r.link(false, 0)
	r.lacks("Message reader", "Send", "Terminal")
	if !r.HasText("This agent is closed.") {
		t.Errorf("the note is gone: %q", r.Texts())
	}
	r.b.set(func(m *Machine) { m.State.Gone, m.State.Ended = nil, nil })
	r.link(true, 2)
	r.lacks("Message reader")
	r.b.set(func(m *Machine) { m.State.Agents = was })
	r.a.Redraw()
	r.until("the message box", func() bool {
		_, ok := r.AccessNamed("Message reader")
		return ok && !r.HasText("This agent is closed.")
	})
}

// TestTakeBackFromAnotherRun: the daemon starts again after the app read the
// queue and before the person takes the message back. The new queue stays, and
// the text is in the message box.
func TestTakeBackFromAnotherRun(t *testing.T) {
	for _, press := range []string{"Send now", "Edit"} {
		t.Run(press, func(t *testing.T) {
			r := openTalk(t, 2, 393, 852, func(b *talkBack) { b.queue = []Queued{{Daemon: "old", ID: "q1", Preview: "old words"}} })
			r.a.change(func() { r.a.keepText(readerAt, "old", "q1", "old words") })
			r.until("the queue", func() bool { return r.HasText("1 message waits") })
			r.openQueue()
			r.until("the button", func() bool { _, ok := r.AccessNamed(press + ": old words"); return ok })
			r.settle()
			r.queueIs(Queued{Daemon: "new", ID: "q1", Preview: "new words"})
			r.tap(press + ": old words")
			r.until("the end", func() bool { return r.talk().queue.busy == "" })
			if r.b.called("unqueue q1") || r.b.called("send-now old words") {
				t.Errorf("the app acted on the new run: %q", r.b.calls)
			}
			if got := r.a.draft(talkDraft + readerAt.key()).Peek(); got != "old words" {
				t.Errorf("the box has %q", got)
			}
		})
	}
}

// TestCommentsAreOneLine: more than one comment on the next message takes one
// line, and a press shows them with their buttons.
func TestCommentsAreOneLine(t *testing.T) {
	r := openTalk(t, 2, 393, 852)
	for _, quote := range []string{"the first line", "the second line"} {
		r.a.change(func() { r.a.addComment(readerAt, replyComment{Quote: quote}) })
	}
	r.until("both comments", func() bool { return r.HasText("2 comments on the next message") })
	if r.HasText("the first line") {
		t.Error("the comments show before a press")
	}
	r.tap("2 comments on the next message")
	r.tap("Remove comment 2")
	r.until("one comment", func() bool { return len(r.a.attachedAt(readerAt).comments) == 1 })
	r.tap("Remove comment 1")
	r.until("no comment", func() bool { return r.a.attachedAt(readerAt).empty() })
	r.settle()
	r.lacks("Close")
}

func TestTakeBackAcrossRenameRestoresOneCopy(t *testing.T) {
	h := (&keptFiles{}).hooks()
	q := Queued{ID: "q1", Preview: "Check the tests"}
	r := newTalk(t, 0, 393, 852, h, func(b *talkBack) { b.queue = []Queued{q} })
	c := r.talk()
	c.queue.list, c.queue.opened = []Queued{q}, r.a.linkOf(readerAt.Machine)
	r.a.keepText(readerAt, "", q.ID, q.Preview)
	r.a.unqueue(c, q, false)
	r.b.set(func(m *Machine) {
		m.State.Agents = []dc.Agent{{Window: "w1", Session: "shop", Harness: "claude-code"}}
		m.State.Sessions = []dc.SessionRow{{ID: "s1", Name: "shop"}}
	})
	r.a.Redraw()
	r.until("the queue reply", func() bool { return c.queue.busy == "" })
	r.settle()
	if c.r.Session != "shop" {
		t.Fatal("The app did not follow the rename.")
	}
	key := talkDraft + c.r.key()
	if got := r.a.draft(key).Peek(); got != q.Preview {
		t.Fatalf("The message box has %q.", got)
	}
	if got := New(r.b, h, Settings{}).draft(key).Peek(); got != q.Preview {
		t.Fatalf("The app restored %q after the rename.", got)
	}
}
