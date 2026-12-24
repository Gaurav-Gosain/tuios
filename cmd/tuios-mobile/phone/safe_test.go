//go:build mygo0

package phone

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type answered struct {
	Kind, Request, Decision, Message, Value string
}

type safeBackend struct {
	talkBackend
	run      string
	queued   []string
	images   [][][]byte
	got      map[string]bool
	sends    int
	dropAck  bool
	answers  []answered
	prompt   dc.Prompt
	approval dc.Approval
	err      error
	changes  func(verb string, params map[string]any, out any) error
}

func (b *safeBackend) Call(_, verb string, params map[string]any, out any) error {
	b.mu.Lock()
	fn := b.changes
	b.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(verb, params, out)
}

func lostReply(t *testing.T) error {
	t.Helper()
	d := &lostTransport{}
	_, err := dc.NewRemote(d, "test").Answer("s", "w", dc.PromptAnswer{Action: "approve"})
	if !dc.VerbReplyLost(err) {
		t.Fatalf("the test cannot make a lost reply: %v", err)
	}
	return err
}

func (b *safeBackend) Queue(_ string, q dc.QueuedPrompt) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if q.Instance != "" && q.Instance != b.run {
		return "", dc.ErrOtherDaemon
	}
	if err := q.Sending(b.run); err != nil {
		return "", err
	}
	b.sends++
	if k := b.run + q.ID; !b.got[k] {
		b.got[k] = true
		b.queued = append(b.queued, q.Text)
		b.images = append(b.images, q.Images)
	}
	if b.dropAck {
		b.dropAck = false
		return "", b.err
	}
	return "id-" + q.ID, nil
}

func (b *safeBackend) Decide(_ string, it dc.AttentionItem, r dc.ApprovalReply) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.answers = append(b.answers, answered{Kind: "decide", Request: it.RequestID, Decision: r.Decision, Message: r.Message})
	return b.err
}

func (b *safeBackend) Prompt(string, string, string) (dc.Prompt, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.prompt, nil
}

func (b *safeBackend) Approval(string, string) (dc.Approval, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.approval, nil
}

func (b *safeBackend) Answer(_, _, _ string, a dc.PromptAnswer) (dc.PromptResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.answers = append(b.answers, answered{Kind: a.Action, Request: a.PromptID, Value: a.Value})
	return dc.PromptResult{SettledBy: "state"}, b.err
}

func (b *safeBackend) sentAnswers() []answered {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]answered(nil), b.answers...)
}

func (b *safeBackend) read(fn func() bool) func() bool {
	return func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return fn()
	}
}

type disk struct {
	mu    sync.Mutex
	files map[string][]byte
	full  bool
}

func (d *disk) hooks() Hooks {
	return Hooks{Keep: func(name string, data []byte) error {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.full {
			return fmt.Errorf("no space left")
		}
		d.files[name] = append([]byte(nil), data...)
		return nil
	}, Kept: func(name string) []byte {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.files[name]
	}}
}

type safeRig struct {
	b    *safeBackend
	disk *disk
	now  time.Time
	a    *App
	tt   *ui.Tester
	w, h int
}

func (r *safeRig) start() {
	r.a = New(r.b, r.disk.hooks(), Settings{})
	r.a.Now = func() time.Time { return r.now }
	r.a.SetTab(TabAgents)
	r.tt = ui.NewTesterWith(r.a.View, r.w, r.h, ui.TesterOptions{Dark: true, Now: r.now})
	frames(r.tt)
}

func (r *safeRig) pass(d time.Duration) {
	r.now = r.now.Add(d)
	r.tt.Advance(d)
	frames(r.tt)
}

func safeApp(t *testing.T, w, h int, items ...dc.AttentionItem) *safeRig {
	t.Helper()
	b := &safeBackend{run: "run-1", got: map[string]bool{}, err: lostReply(t)}
	b.machine = Machine{Name: "devbox", Status: dc.TransportStatus{State: dc.TransportUp}, State: appui.State{Up: true, Opened: 1, Read: 1,
		Agents: []dc.Agent{{Window: "w1", Session: "web", Name: "reader", Harness: "claude-code", State: dc.AgentIdle}}}}
	b.items(items...)
	b.grow(3)
	r := &safeRig{b: b, disk: &disk{files: map[string][]byte{}}, now: time.Date(2026, 12, 6, 9, 41, 0, 0, time.UTC), w: w, h: h}
	r.start()
	return r
}

func (b *safeBackend) items(items ...dc.AttentionItem) {
	b.set(func(m *Machine) {
		m.State.Items = items
		m.State.Agents[0].State = dc.AgentIdle
		if len(items) > 0 {
			m.State.Agents[0].State = dc.AgentNeedsInput
		}
		m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	})
}

func (r *safeRig) openReader(t *testing.T) *string {
	t.Helper()
	r.a.OpenAgent("devbox", "web", "w1")
	until(t, r.tt, "the conversation does not open", func() bool { return r.tt.HasText(lineOf(3)) })
	frames(r.tt)
	return r.a.draft("thread-" + Route{Machine: "devbox", Session: "web", Window: "w1"}.key())
}

func (r *safeRig) write(t *testing.T, d *string, text string) {
	t.Helper()
	*d = text
	frames(r.tt)
	click(t, r.tt, "Send")
}

func (r *safeRig) link(up bool) {
	r.b.set(func(m *Machine) {
		m.Status.State = dc.TransportDown
		if up {
			m.Status.State = dc.TransportUp
		}
	})
	frames(r.tt)
}

// TestOfflinePromptsArriveOnce: two prompts written offline survive a restart
// of the app, one is canceled, and the other reaches the agent once although
// the machine's first confirmation is lost.
func TestOfflinePromptsArriveOnce(t *testing.T) {
	r := safeApp(t, 393, 852)
	d := r.openReader(t)
	r.link(false)
	r.write(t, d, "first prompt")
	r.write(t, d, "second prompt")
	if *d != "" || !r.tt.HasText("Waits until devbox connects") {
		t.Fatalf("draft %q: %q", *d, r.tt.Texts())
	}
	r.pass(30 * time.Second)
	r.start()
	d = r.openAgain(t)
	if !r.tt.HasText("first prompt") || !r.tt.HasText("second prompt") {
		t.Fatalf("a restart lost a prompt: %q", r.tt.Texts())
	}
	click(t, r.tt, "Cancel: first prompt")
	r.b.dropAck = true
	r.link(true)
	until(t, r.tt, "nothing was sent", r.b.read(func() bool { return r.b.sends == 1 }))
	until(t, r.tt, "the app does not say that it checks", func() bool { return r.tt.HasText("Checking that devbox has this message") })
	r.pass(sendAgain + time.Second)
	until(t, r.tt, "the app does not check with the same id", func() bool { return len(r.a.out.all()) == 0 })
	if r.b.sends != 2 || len(r.b.queued) != 1 || r.b.queued[0] != "second prompt" || *d != "" {
		t.Fatalf("%d sends brought %q", r.b.sends, r.b.queued)
	}
}

func (r *safeRig) openAgain(t *testing.T) *string {
	t.Helper()
	r.a.OpenAgent("devbox", "web", "w1")
	frames(r.tt)
	return r.a.draft("thread-" + Route{Machine: "devbox", Session: "web", Window: "w1"}.key())
}

// TestANewDaemonAsksFirst: a daemon that started again cannot tell whether it
// had the message, so the app asks and sends nothing by itself.
func TestANewDaemonAsksFirst(t *testing.T) {
	r := safeApp(t, 393, 852)
	d := r.openReader(t)
	r.b.dropAck = true
	r.write(t, d, "deploy it")
	until(t, r.tt, "nothing was sent", func() bool { return r.tt.HasText("Checking that devbox has this message") })
	r.b.mu.Lock()
	r.b.run = "run-2"
	r.b.mu.Unlock()
	r.pass(sendAgain + time.Second)
	until(t, r.tt, "the app does not ask", func() bool { _, ok := r.tt.Access("Send again: deploy it"); return ok })
	for range 5 {
		r.pass(time.Minute)
	}
	if r.b.sends != 1 {
		t.Fatalf("the app sent %d times without a word from the person", r.b.sends)
	}
	click(t, r.tt, "Send again: deploy it")
	until(t, r.tt, "Send again does not send", r.b.read(func() bool { return r.b.sends == 2 }))
}

// TestAFullDiskKeepsTheDraft: text leaves the message box only after the
// device has saved it.
func TestAFullDiskKeepsTheDraft(t *testing.T) {
	r := safeApp(t, 393, 852)
	d := r.openReader(t)
	r.disk.full = true
	r.write(t, d, "keep me")
	if *d != "keep me" || r.b.sends != 0 {
		t.Fatalf("draft %q after %d sends", *d, r.b.sends)
	}
}

// TestDraftsSurviveARestart: half a message is there after the app starts
// again.
func TestDraftsSurviveARestart(t *testing.T) {
	r := safeApp(t, 393, 852)
	*r.openReader(t) = "half a thought"
	frames(r.tt)
	r.pass(time.Second)
	r.start()
	if got := *r.openAgain(t); got != "half a thought" {
		t.Fatalf("the draft is %q", got)
	}
}

func heldBash(id, cmd string) dc.AttentionItem {
	return dc.AttentionItem{ID: "a1", Kind: dc.AttentionApproval, Session: "web", Window: "w1", Name: "reader", Summary: "approve Bash: " + cmd, RequestID: id, Options: []string{"once", "always", "deny"}}
}

func question(id string) dc.AttentionItem {
	return dc.AttentionItem{ID: id, Kind: dc.AttentionQuestion, Session: "web", Window: "w1", Name: "reader", Summary: "Which name?"}
}

// TestTextFromBeforeAQuestionIsNoAnswer: words begun before the agent asked go
// to the queue, unless the person says that they are the answer. Words begun
// for one question do not answer the next.
func TestTextFromBeforeAQuestionIsNoAnswer(t *testing.T) {
	r := safeApp(t, 393, 852)
	d := r.openReader(t)
	*d = "also run the linter"
	frames(r.tt)
	r.b.mu.Lock()
	r.b.prompt = dc.Prompt{Found: true, PromptID: "p1", Message: "Which name?", Actions: []string{"text"}}
	r.b.mu.Unlock()
	r.b.items(question("q1"))
	until(t, r.tt, "the choice does not show", func() bool { return r.tt.HasText("This text goes to the queue.") })
	click(t, r.tt, "Send")
	until(t, r.tt, "the text did not go to the queue", r.b.read(func() bool { return len(r.b.queued) == 1 }))
	if got := r.b.sentAnswers(); len(got) != 0 {
		t.Fatalf("the text answered the question: %+v", got)
	}
	frames(r.tt)
	*d = "old"
	frames(r.tt)
	r.b.mu.Lock()
	r.b.prompt.PromptID = "p2"
	r.b.mu.Unlock()
	r.pass(askEvery + time.Second)
	until(t, r.tt, "an answer to the question before still counts", func() bool { return r.tt.HasText("This text goes to the queue.") })
	click(t, r.tt, "Use as the answer")
	click(t, r.tt, "Send")
	until(t, r.tt, "no answer went out", func() bool { return len(r.b.sentAnswers()) == 1 })
	if got := r.b.sentAnswers()[0]; got.Request != "p2" || got.Value != "old" {
		t.Fatalf("the answer is %+v", got)
	}
	until(t, r.tt, "a lost reply lost the words", func() bool { return *d == "old" })
	r.pass(time.Minute)
	if n := len(r.b.sentAnswers()); n != 1 {
		t.Fatalf("%d answers went out", n)
	}
	if !r.tt.HasText("devbox did not confirm the answer. Look at the terminal before you answer again.") {
		t.Fatalf("the card does not say what happened: %q", r.tt.Texts())
	}
}

// TestThePaneMenuOpensTheConversation: the menu of an agent's pane has the
// way to its conversation.
func TestThePaneMenuOpensTheConversation(t *testing.T) {
	r := safeApp(t, 393, 852)
	r.a.openPane("devbox", "web", "w1", "reader", "claude-code")
	frames(r.tt)
	click(t, r.tt, "Pane menu")
	frames(r.tt)
	click(t, r.tt, "Conversation")
	until(t, r.tt, "the conversation does not open", func() bool { return r.tt.HasText(lineOf(3)) })
}

func TestMachineFilterTarget(t *testing.T) {
	r := safeApp(t, 390, 844)
	for _, tab := range []Tab{TabInbox, TabAgents} {
		r.a.SetTab(tab)
		frames(r.tt)
		if f, ok := r.tt.Access("Machine: devbox"); !ok || f.Bounds.H < 48 {
			t.Fatalf("filter on %d: %+v", tab, f.Bounds)
		}
	}
}
