package main

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

type liveTray struct {
	mu    sync.Mutex
	notes map[string]note
	loud  int
	card  *livecard.Card
}

func (r *liveTray) show(o note) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notes[o.ID] = o
	if !o.Silent && len(o.Actions) > 0 {
		r.loud++
	}
	return nil
}

func (r *liveTray) close(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.notes, id)
}

func (r *liveTray) Start(c livecard.Card) error { return r.Update(c) }
func (r *liveTray) Update(c livecard.Card) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.card = &c
	return nil
}
func (r *liveTray) End(last *livecard.Card) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.card = last
	return nil
}

func (r *liveTray) with(text string) (o note, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o = range r.notes {
		if len(o.Actions) > 0 && strings.Contains(o.Title+"\n"+o.Body, text) {
			return o, true
		}
	}
	return note{}, false
}

func (r *liveTray) count() (notes, loud int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.notes), r.loud
}

func (r *liveTray) mood() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.card == nil {
		return ""
	}
	return string(r.card.Mood)
}

// TestLiveNotices: while the app is away, each question of an agent on a real
// daemon is one notification. Its button answers the agent, an answer on another
// device takes it away, and the live card says how the agent is. While the person
// looks at the terminal of the agent, the device stays quiet.
func TestLiveNotices(t *testing.T) {
	l := startLive(t, 393, 852)
	ws, err := l.b.Windows(l.machine, liveSession)
	if err != nil || len(ws) == 0 {
		t.Fatalf("no pane: %v", err)
	}
	w := ws[0].ID
	tr := &liveTray{notes: map[string]note{}}
	always := func() bool { return true }
	n := newNotifier(l.b, l.app, tr, t.TempDir(), always)
	f := newFollower(l.b, l.app, tr, always, func() phone.LockRule { return phone.LockRule{} }, l.b.Hold)
	n.answered = f.answered
	var updates sync.RWMutex
	tell := func() {
		updates.RLock()
		defer updates.RUnlock()
		if l.heard.Load() != nil {
			n.sync()
			f.sync()
		}
	}
	l.heard.Store(&tell)
	t.Cleanup(func() {
		l.heard.Store(nil)
		updates.Lock()
		defer updates.Unlock()
		n.work.Wait()
	})
	away := func(on bool) {
		n.setFront(!on)
		l.b.SetAway(on)
		l.app.SetAway(on)
		f.setAway(on)
	}
	hook := func(event string) {
		t.Helper()
		if err := <-l.asks(`{"hook_event_name":"`+event+`","session_id":"s1","tool_name":"Bash","tool_input":{"command":"make"}}`, "agent-hook", "claude-code", "-s", liveSession, "-w", w).done; err != nil {
			t.Fatal(err)
		}
	}
	comes := func(text string) note {
		t.Helper()
		start := time.Now()
		l.until("the notification: "+text, func() bool { _, ok := tr.with(text); return ok })
		t.Logf("%q notifies after %d ms", text, time.Since(start).Milliseconds())
		o, _ := tr.with(text)
		return o
	}
	quiet := func(text string) {
		t.Helper()
		l.until("the notification goes: "+text, func() bool { notes, _ := tr.count(); return notes == 0 })
	}

	away(true)
	h := l.wantsToRun(w, "ls docs")
	o := comes("ls docs")
	if a := o.Actions[0]; a.Title != "Allow once" {
		t.Fatalf("the buttons are %+v", o.Actions)
	}
	n.action(o.ID, o.Actions[0].ID, "")
	l.got(h, `"behavior":"allow"`)
	quiet("ls docs")

	hook("PreToolUse")
	l.until("the live card shows the agent at work", func() bool { return tr.mood() == "works" })
	h = l.asks("", "ask-human", "-s", liveSession, "-w", w, "--timeout", "60000", "Deploy to staging?", "-o", "yes", "-o", "no")
	comes("Deploy to staging?")
	l.until("the live card says that the agent waits", func() bool { return tr.mood() == "needs" })
	if err := l.b.AnswerAsk(l.machine, l.state().Items[0], "no"); err != nil {
		t.Fatal(err)
	}
	l.got(h, "no")
	quiet("Deploy to staging?")

	away(false)
	l.tapped("Terminal")
	l.rest()
	_, before := tr.count()
	h = l.wantsToRun(w, "make over")
	l.reads("make over")
	l.rest()
	if notes, loud := tr.count(); notes != 0 || loud != before {
		t.Fatalf("%d notifications while the person looks at the terminal", notes)
	}
	l.tapped("Allow once")
	l.got(h, `"behavior":"allow"`)

	h = l.wantsToRun(w, "make last")
	l.reads("make last")
	l.rest()
	away(true)
	l.rest()
	if notes, _ := tr.count(); notes != 0 {
		t.Logf("a question that the person saw is a notification again: %d", notes)
	}
	away(false)
	l.tapped("Allow once")
	l.got(h, `"behavior":"allow"`)
	if _, loud := tr.count(); loud != before {
		t.Fatalf("a question that the person saw makes a sound: %d", loud-before)
	}
}
