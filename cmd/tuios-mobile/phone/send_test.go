package phone

import (
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type sendBack struct {
	Backend
	mu    sync.Mutex
	m     Machine
	calls int
	queue func(q dc.QueuedPrompt) (string, error)
	call  func(verb string, out any) error
}

func (b *sendBack) Snapshot() Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return Snapshot{Machines: []Machine{b.m}}
}

func (b *sendBack) Queue(_ string, q dc.QueuedPrompt) (string, error) {
	b.mu.Lock()
	b.calls++
	b.mu.Unlock()
	return b.queue(q)
}

func (b *sendBack) CallAs(t Target, verb string, params map[string]any, out any) error {
	return b.Call(t.Machine, verb, params, out)
}

func (b *sendBack) Call(_, verb string, _ map[string]any, out any) error { return b.call(verb, out) }

func (b *sendBack) Refresh() {}

func (b *sendBack) set(fn func(m *Machine)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fn(&b.m)
}

func (b *sendBack) tries() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls
}

type sendRig struct {
	t    *testing.T
	a    *App
	b    *sendBack
	kept []byte
	now  time.Time
}

var sendTo = Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh", Harness: "claude-code"}

func newSendRig(t *testing.T, queue func(q dc.QueuedPrompt) (string, error)) *sendRig {
	r := &sendRig{t: t, now: time.Unix(1000, 0), b: &sendBack{queue: queue, m: Machine{Name: "devbox", Status: dc.TransportStatus{State: dc.TransportUp}}}}
	r.b.m.State = appui.State{Up: true, Agents: []dc.Agent{{Session: "web", Window: "w1", Harness: "claude-code"}}}
	r.a = New(r.b, Hooks{Keep: func(name string, data []byte) error {
		if name == keptUnsent {
			r.kept = data
		}
		return nil
	}, Kept: func(string) []byte { return r.kept }}, Settings{})
	r.a.Now = func() time.Time { return r.now }
	r.a.after = func(time.Duration, func()) func() { return func() {} }
	return r
}

func (r *sendRig) add(text string) string {
	r.t.Helper()
	id, err := r.a.send(sendTo, message{Text: text})
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *sendRig) until(what string, ok func() bool) {
	r.t.Helper()
	for steps := 0; !ok(); steps++ {
		runtime.Gosched()
		if steps == 10000 {
			r.t.Fatalf("not reached: %s, unsent %+v", what, r.a.out.all())
		}
		r.a.step()
	}
}

func (r *sendRig) state(id string) sendState {
	for _, u := range r.a.out.all() {
		if u.ID == id {
			return u.State
		}
	}
	return ""
}

func TestSendInOrder(t *testing.T) {
	var got []string
	r := newSendRig(t, func(q dc.QueuedPrompt) (string, error) {
		got = append(got, q.Text)
		return "q" + q.Text, q.Sending("run1")
	})
	r.b.set(func(m *Machine) { m.Status.State = dc.TransportDown })
	r.add("one")
	last := r.add("two")
	r.a.step()
	if r.b.tries() != 0 || r.a.unsentWhy(r.a.out.all()[0], true) != "Waits until devbox connects" {
		t.Fatalf("a message went out without a connection: %q", got)
	}
	r.b.set(func(m *Machine) { m.Status.State = dc.TransportUp })
	r.until("both sent", func() bool { return r.state(last) == "" })
	if !slices.Equal(got, []string{"one", "two"}) {
		t.Errorf("sent %q", got)
	}
	r.until("the words of the queue", func() bool { return r.a.textOf(sendTo, Queued{ID: "qtwo", Preview: "two", Daemon: "run1"}) == "two" })
}

func TestSendAfterLostReplyAsksTheSameDaemon(t *testing.T) {
	var asked []string
	r := newSendRig(t, func(q dc.QueuedPrompt) (string, error) {
		asked = append(asked, q.Instance)
		if err := q.Sending("run1"); err != nil {
			return "", err
		}
		if len(asked) == 1 {
			return "", errors.New("connection reset")
		}
		return "q1", nil
	})
	id := r.add("one")
	r.until("not sure", func() bool { return r.state(id) == sendUnsure })
	r.a.step()
	if r.b.tries() != 1 {
		t.Fatal("tried again at once")
	}
	r.now = r.now.Add(sendAgain)
	r.until("sent", func() bool { return r.state(id) == "" })
	if !slices.Equal(asked, []string{"", "run1"}) {
		t.Errorf("asked the runs %q", asked)
	}
}

func TestSendAsksAfterAnotherDaemon(t *testing.T) {
	r := newSendRig(t, func(q dc.QueuedPrompt) (string, error) { return "", dc.ErrOtherDaemon })
	id := r.add("one")
	r.until("asks", func() bool { return r.state(id) == sendAsks })
	if why := r.a.unsentWhy(r.a.out.all()[0], true); !strings.Contains(why, "Check before you send it again.") {
		t.Errorf("says %q", why)
	}
	r.a.step()
	if r.b.tries() != 1 {
		t.Fatal("sent again without the person")
	}
	r.b.queue = func(dc.QueuedPrompt) (string, error) { return "q1", nil }
	r.a.sendOnce(id)
	r.until("sent", func() bool { return r.state(id) == "" })
}

func TestSendRefusedDoesNotBlockTheNext(t *testing.T) {
	r := newSendRig(t, func(q dc.QueuedPrompt) (string, error) {
		if q.Text == "one" {
			return "", &dc.VerbCallError{Code: "queue_full"}
		}
		return "q2", nil
	})
	first, next := r.add("one"), r.add("two")
	r.until("the second", func() bool { return r.state(next) == "" })
	if r.state(first) != sendRefused || !strings.Contains(r.a.unsentWhy(r.a.out.all()[0], true), "Too many messages") {
		t.Errorf("the first is %+v", r.a.out.all())
	}
}

func TestFirstMessageWaitsForTheAgent(t *testing.T) {
	r := newSendRig(t, func(dc.QueuedPrompt) (string, error) { return "q1", nil })
	r.b.set(func(m *Machine) { m.State.Agents = nil })
	id, err := r.a.send(sendTo, message{Text: "one", Starts: true})
	if err != nil {
		t.Fatal(err)
	}
	r.a.step()
	if r.b.tries() != 0 {
		t.Fatal("sent before the agent is there")
	}
	if why := r.a.unsentWhy(r.a.out.all()[0], true); why != "Waits until auth-refresh has started" {
		t.Errorf("says %q", why)
	}
	r.b.set(func(m *Machine) {
		m.State = appui.State{Up: true, Agents: []dc.Agent{{Session: "web", Window: "w1", Harness: "claude-code"}}}
	})
	r.until("sent", func() bool { return r.state(id) == "" })
}

func TestPicturesAreCheckedFirst(t *testing.T) {
	r := newSendRig(t, func(q dc.QueuedPrompt) (string, error) { return "q1", nil })
	takes := false
	r.b.call = func(verb string, out any) error {
		if verb != "queue-prompt" {
			t.Errorf("called %s", verb)
		}
		if !takes {
			return &dc.VerbCallError{Code: "invalid", Hint: &dc.VerbHint{Param: "parts"}}
		}
		out.(*struct{ Images bool }).Images = true
		return nil
	}
	id, err := r.a.send(sendTo, message{Images: [][]byte{{1}}})
	if err != nil {
		t.Fatal(err)
	}
	r.until("refused", func() bool { return r.state(id) == sendRefused })
	if r.b.tries() != 0 {
		t.Error("the picture went out unchecked")
	}
	if len(r.a.out.all()[0].Images) != 1 {
		t.Error("the picture is lost")
	}
	takes = true
	r.a.sendOnce(id)
	r.until("sent", func() bool { return r.state(id) == "" })
}

func TestSendStopsBadMessages(t *testing.T) {
	r := newSendRig(t, nil)
	if _, err := r.a.send(sendTo, message{Text: "  "}); err != errNoText {
		t.Errorf("empty: %v", err)
	}
	if _, err := r.a.send(sendTo, message{Text: strings.Repeat("x", maxMessage+1)}); err != errTooLong {
		t.Errorf("long: %v", err)
	}
	r.a.Hooks.Keep = nil
	r.a.out.keep = func([]byte) error { return errors.New("disk full") }
	if _, err := r.a.send(sendTo, message{Text: "x"}); err != errNotSaved || len(r.a.out.all()) != 0 {
		t.Errorf("full: %v", err)
	}
}

func TestUnsentSurvivesARestart(t *testing.T) {
	r := newSendRig(t, func(q dc.QueuedPrompt) (string, error) { return "", dc.ErrOtherDaemon })
	r.b.set(func(m *Machine) { m.Status.State = dc.TransportDown })
	id := r.add("one")
	_ = r.a.out.change(id, func(u *Unsent) { u.State = sendGoing })
	again := New(r.b, r.a.Hooks, Settings{})
	if list := again.unsentFor(sendTo); len(list) != 1 || list[0].State != sendUnsure || list[0].Text != "one" {
		t.Errorf("after a restart: %+v", list)
	}
}

// TestViewsFollowTheMessages has a view that lists the unsent messages of an
// agent, as its conversation does.
func TestViewsFollowTheMessages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		r := newSendRig(t, func(dc.QueuedPrompt) (string, error) { <-release; return "q1", nil })
		tt := ui.NewTester(func() {
			post := ui.Current().Post
			r.a.post.Store(&post)
			ui.Text(func() string {
				r.a.on()
				var out []string
				for i, u := range r.a.unsentFor(sendTo) {
					out = append(out, u.Text+": "+r.a.unsentWhy(u, i == 0))
				}
				return strings.Join(out, ", ")
			})
		}, 400, 400)
		defer tt.Close()
		r.add("one")
		wait := func(want string, gone bool) {
			t.Helper()
			for end := tt.Now().Add(5 * time.Second); tt.HasText(want) == gone; {
				synctest.Wait()
				if !tt.Now().Before(end) {
					t.Fatalf("shows %q", tt.Texts())
				}
				tt.Frame()
			}
		}
		wait("one: Sending", false)
		close(release)
		wait("one: Sending", true)
	})
}

func TestUndoSaysWhatStays(t *testing.T) {
	r := newSendRig(t, nil)
	for say, err := range map[string]error{"Undone.": nil, "The copy stays.": undone("The copy stays."), "The app could not undo the change. Check the result and try again.": errors.New("no")} {
		r.a.say("Started", func() error { return err })
		r.a.runUndo(r.a.noteN)
		r.until(say, func() bool { return r.a.note.Peek().text == say })
	}
}

func TestRetryWhileSendingInBackground(t *testing.T) {
	release := make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	r := newSendRig(t, func(q dc.QueuedPrompt) (string, error) {
		if err := q.Sending("run1"); err != nil {
			return "", err
		}
		<-release
		return "q1", nil
	})
	id := r.add("one")
	r.a.out.settle(id, func(u *Unsent) { u.State = sendRefused })
	r.a.sendOnce(id)
	r.until("sending", func() bool { return r.a.out.all()[0].Daemon == "run1" })
	r.a.SetAway(true)
	r.a.step()
	r.a.dropUnsent(id)
	if r.state(id) != sendGoing {
		t.Fatal("deleted a message during delivery")
	}
	r.a.sendOnce(id)
	if r.state(id) != sendGoing || r.a.out.all()[0].Daemon != "run1" {
		t.Fatal("a second retry reset an active send")
	}
	r.a.step()
	finish()
	r.until("sent", func() bool { return r.a.sends.gen == 1 })
	r.a.SetAway(false)
	r.a.step()
	if r.b.tries() != 1 || r.state(id) != "" {
		t.Fatalf("after return, %d attempts and state %q", r.b.tries(), r.state(id))
	}
}
