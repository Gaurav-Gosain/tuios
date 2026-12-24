package phone

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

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
// it offers no Take back, and it asks before it deletes.
func TestDeleteWithoutTheWholeText(t *testing.T) {
	r := openTalk(t, 2, 393, 852, func(b *talkBack) { b.queue = []Queued{{ID: "q1", Preview: "only the start"}} })
	r.until("the queue", func() bool { return len(r.talk().queue.list) > 0 })
	r.settle()
	if _, ok := r.AccessNamed("Take back: only the start"); ok {
		t.Fatal("Take back shows")
	}
	r.tap("Delete from queue: only the start")
	if r.b.called("unqueue q1") {
		t.Fatal("the message went before the person confirmed")
	}
	r.tap("Delete")
	r.until("the message goes", func() bool { return r.b.called("unqueue q1") && !r.HasText("1 message waits") })
}

type lostCancel struct {
	*talkBack
	did bool
}

func (b *lostCancel) Unqueue(m, s, w, id string) error {
	if b.did {
		_ = b.talkBack.Unqueue(m, s, w, id)
	}
	return errors.New("connection reset")
}

// TestLostCancelKeepsTheText: the reply to a cancel is lost. When the message is
// not in the queue any more, its text is in the message box. The app never sends
// it by itself.
func TestLostCancelKeepsTheText(t *testing.T) {
	for _, did := range []bool{true, false} {
		for _, press := range []string{"Send now", "Take back"} {
			t.Run(fmt.Sprint(press, did), func(t *testing.T) {
				r := openTalk(t, 2, 393, 852, func(b *talkBack) { b.queue = []Queued{{ID: "q1", Preview: "the plan"}} })
				r.a.B = &lostCancel{r.b, did}
				r.a.change(func() { r.a.keepText(readerAt, "", "q1", "the plan") })
				r.until("the queue", func() bool { return len(r.talk().queue.list) > 0 })
				r.settle()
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

func (b *countedReads) Queued(m, s, w string) ([]Queued, error) {
	b.calls <- "queue"
	return b.talkBack.Queued(m, s, w)
}

func (b *countedReads) Thread(string, string) ([]dc.Message, error) {
	b.calls <- "thread"
	return nil, errors.New("timeout")
}

func (b *countedReads) during(r *talkRig, d time.Duration) int {
	for range 4 {
		r.settle()
		time.Sleep(2 * time.Millisecond)
	}
	n := len(b.calls)
	for range d / time.Second {
		r.Advance(time.Second)
		time.Sleep(2 * time.Millisecond)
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
