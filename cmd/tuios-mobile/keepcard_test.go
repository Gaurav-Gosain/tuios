package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type fakeActivity struct {
	front, running bool
	card           livecard.Card
	ends           int
	// slow is how many changes the system does not take in time.
	slow  int
	calls []string
}

func (a *fakeActivity) Adopt() (bool, error) { return a.running, nil }

func (a *fakeActivity) Start(c livecard.Card) error {
	if !a.front {
		return errors.New("target is not foreground")
	}
	a.running, a.card = true, c
	return nil
}

func (r *cardRig) asks(item string) {
	r.ask = &livecard.Ask{ID: item, Item: item, Short: "asks to run a command", Words: "Run this command?"}
	r.m.State.Items = []dc.AttentionItem{{ID: item, Kind: dc.AttentionApproval, Session: "web", Window: "api", Summary: "approve Bash: ls"}}
	r.say(dc.AgentNeedsInput)
}

func (a *fakeActivity) Update(c livecard.Card) error {
	if !a.running {
		return errors.New("no activity")
	}
	if a.slow > 0 {
		a.slow--
		return errors.New("context deadline exceeded")
	}
	a.card = c
	if c.Alert != nil {
		a.calls = append(a.calls, c.Alert.Title+": "+c.Alert.Body)
	}
	return nil
}

func (a *fakeActivity) End(last *livecard.Card) error {
	a.running = false
	a.ends++
	if last != nil {
		a.card = *last
	}
	return nil
}

type cardRig struct {
	phone.Backend
	t     *testing.T
	act   fakeActivity
	m     phone.Machine
	looks string
	off   bool
	held  bool
	awake int
	kept  []byte
	k     *keeper
	p     *presence
	clock time.Time
	later []*timer
	ask   *livecard.Ask
	moved chan struct{}
}

type timer struct {
	at   time.Time
	fn   func()
	gone bool
}

func (r *cardRig) Snapshot() phone.Snapshot {
	m := r.m
	m.State.Agents = slices.Clone(m.State.Agents)
	return phone.Snapshot{Machines: []phone.Machine{m}}
}

func (r *cardRig) LooksAt(_, _, window string) bool { return window == r.looks }

func (r *cardRig) launch() {
	r.k = newKeeper(r, r, &r.act, func() bool { return !r.off }, func() phone.LockRule { return phone.LockRule{} }, func(on bool) { r.held = on }, func(b []byte) { r.kept = b })
	r.k.gap = 0
	r.k.face.ask = func(phone.Row) *livecard.Ask { return r.ask }
	r.k.moved = func() { r.moved <- struct{}{} }
	after := func(d time.Duration, fn func()) func() {
		x := &timer{at: r.clock.Add(d), fn: fn}
		r.later = append(r.later, x)
		return func() { x.gone = true }
	}
	r.later, r.awake, r.act.front = nil, 0, true
	r.p = newPresence(func() func() { r.awake++; return func() { r.awake-- } }, func() bool { return r.held }, r.k.setAway, after)
	r.p.now = func() time.Time { return r.clock }
	r.k.begin(r.kept)
}

func (r *cardRig) wait(d time.Duration) {
	for end := r.clock.Add(d); r.clock.Before(end); {
		r.clock = r.clock.Add(100 * time.Millisecond)
		for _, x := range slices.Clone(r.later) {
			if !x.gone && !x.at.After(r.clock) {
				x.gone = true
				x.fn()
			}
		}
	}
}

func (r *cardRig) say(state string) {
	r.m.State.Up = true
	r.m.State.Agents = []dc.Agent{{Session: "web", Window: "api", Name: "api", Harness: "claude-code", State: state, StateAt: 1}}
	r.k.sync()
}

func (r *cardRig) do(event string) {
	switch event {
	case "active":
		r.act.front = true
		r.p.comes()
	case "inactive":
		r.p.leaves()
	case "background":
		r.p.leaves()
		r.act.front = false
	case "wake":
		r.p.comes()
		r.wait(300 * time.Millisecond)
		r.p.leaves()
	case "a minute":
		r.wait(time.Minute)
	case "link lost":
		r.m.State.Up = false
		r.k.sync()
	case "link back":
		r.say(dc.AgentWorking)
	case "new start":
		r.m.State = appui.State{}
		r.launch()
	}
}

func working(t *testing.T) *cardRig {
	t.Helper()
	r := &cardRig{t: t, moved: make(chan struct{}, 10000), clock: time.Unix(1e9, 0), m: phone.Machine{Name: "studio"}, looks: "api"}
	r.launch()
	r.say(dc.AgentWorking)
	r.looks = ""
	if !r.act.running || r.act.card.Title != "api is at work" {
		t.Fatalf("no activity for the agent that the person looks at: %+v", r.act)
	}
	return r
}

// TestTheActivityEndsWithTheWorkOnly: in each order of what can happen to the
// app, the activity stays while its agent works. When the machine says that the
// turn ended, the activity says so, and it ends when the person is back.
func TestTheActivityEndsWithTheWorkOnly(t *testing.T) {
	events := []string{"active", "inactive", "background", "wake", "a minute", "link lost", "link back", "new start"}
	var walk func(order []string)
	walk = func(order []string) {
		if len(order) > 0 {
			r := working(t)
			for i, e := range order {
				r.do(e)
				if !r.act.running || r.act.ends > 0 {
					t.Fatalf("the activity ended after %s", strings.Join(order[:i+1], ", "))
				}
			}
			r.do("background")
			r.say(dc.AgentWorking)
			if !r.held {
				t.Fatalf("after %s, the link of the app in the background sleeps", strings.Join(order, ", "))
			}
			r.say(dc.AgentIdle)
			if !r.act.running || r.act.card.Title != "api finished" || !r.held {
				t.Fatalf("after %s, the turn ended: held %v, %+v", strings.Join(order, ", "), r.held, r.act)
			}
			r.do("active")
			r.wait(2 * time.Second)
			if r.act.running || r.act.ends != 1 || r.awake != 0 {
				t.Fatalf("after %s, the person is back: awake %d, %+v", strings.Join(order, ", "), r.awake, r.act)
			}
		}
		if len(order) < 4 {
			for _, e := range events {
				walk(append(slices.Clone(order), e))
			}
		}
	}
	walk(nil)
}

// TestTheActivityIsForThePerson: the person takes it away or turns it off. It
// comes back for the next turn that they look at, not for the same one.
func TestTheActivityIsForThePerson(t *testing.T) {
	r := working(t)
	r.act.running = false
	r.k.hide()
	r.looks = "api"
	r.say(dc.AgentWorking)
	r.do("inactive")
	r.do("active")
	r.wait(2 * time.Second)
	if r.act.running {
		t.Fatal("the activity comes back for the turn that the person took it away from")
	}
	r.say(dc.AgentIdle)
	r.say(dc.AgentWorking)
	if !r.act.running {
		t.Fatal("no activity for the next turn")
	}
	r.off = true
	r.k.sync()
	if r.act.running || r.act.ends != 1 {
		t.Fatalf("the person turned it off: %+v", r.act)
	}
}

// TestTheActivityWaitsBetweenTurns: an agent that starts its next turn goes on
// in the same activity. Without a next turn the activity ends after the grace.
func TestTheActivityWaitsBetweenTurns(t *testing.T) {
	r := working(t)
	r.do("background")
	r.say(dc.AgentIdle)
	r.say(dc.AgentWorking)
	if !r.act.running || r.act.ends != 0 || r.act.card.Title != "api is at work" {
		t.Fatalf("the next turn: %+v", r.act)
	}
	r.k.grace = 0
	r.say(dc.AgentIdle)
	if r.act.running || r.act.card.Title != "api finished" {
		t.Fatalf("after the grace: %+v", r.act)
	}
}

// TestAMissedChangeGoesAgain: the system did not take a change in time, and no
// other change follows it.
func TestAMissedChangeGoesAgain(t *testing.T) {
	for slow, want := range map[int]string{2: "api needs you", 100: "api is at work"} {
		r := working(t)
		r.do("background")
		r.k.mu.Lock()
		r.act.slow = slow
		r.k.mu.Unlock()
		r.say(dc.AgentNeedsInput)
		got, missed := "", -1
		for end := time.Now().Add(5 * time.Second); missed != 0 && time.Now().Before(end); time.Sleep(time.Millisecond) {
			r.k.mu.Lock()
			got, missed = r.act.card.Title, r.k.missed
			r.k.mu.Unlock()
		}
		if got != want || missed != 0 {
			t.Errorf("%d changes in a row were too slow: the card says %q, %d missed", slow, got, missed)
		}
	}
}

// TestAQuestionThatChangesItsNameCallsOnce: the machine lists a question first
// without its request, and the app can miss it for a moment. It is the same question
// all the time. Another request of the same agent is a new one.
func TestAQuestionThatChangesItsNameCallsOnce(t *testing.T) {
	name := func(request string) string {
		return askItem("studio", &dc.AttentionItem{ID: "1", RequestID: request})
	}
	r := working(t)
	r.do("background")
	for _, item := range []string{name(""), name("r1"), "", name("r1"), name(""), name("r1")} {
		r.asks(item)
		r.wait(2 * time.Second)
	}
	if len(r.act.calls) != 1 {
		t.Fatalf("one question calls %d times", len(r.act.calls))
	}
	r.asks(name("r2"))
	if len(r.act.calls) != 2 {
		t.Fatalf("after the next question the card called %d times", len(r.act.calls))
	}
	r.m.State.Items, r.ask = nil, nil
	r.say(dc.AgentWorking)
	r.asks(name(""))
	if len(r.act.calls) != 3 {
		t.Fatalf("a question after more work: %d calls", len(r.act.calls))
	}
}

// TestTheCardCallsOncePerQuestion: a question on the card calls the person one
// time, also after more news of the agent. The next question calls again. A
// question that the person looks at does not call.
func TestTheCardCallsOncePerQuestion(t *testing.T) {
	key := phone.AgentKey{Machine: "studio", Session: "web", Window: "api"}
	r := working(t)
	if !r.k.holds(key) || r.k.holds(phone.AgentKey{Machine: "studio", Session: "web", Window: "docs"}) {
		t.Fatal("the card does not say which agents it shows")
	}
	r.do("background")
	r.asks("1")
	r.asks("1")
	r.m.State.Agents[0].Message = "news"
	r.k.sync()
	if want := []string{"api: asks to run a command"}; !slices.Equal(r.act.calls, want) {
		t.Fatalf("the first question calls %q", r.act.calls)
	}
	r.asks("2")
	if len(r.act.calls) != 2 {
		t.Fatalf("the second question: %q", r.act.calls)
	}
	r.do("active")
	r.wait(2 * time.Second)
	r.looks = "api"
	r.asks("3")
	r.looks = ""
	r.do("background")
	r.k.sync()
	if len(r.act.calls) != 2 {
		t.Fatalf("a question that the person saw calls: %q", r.act.calls)
	}
	r.act.running = false
	r.k.hide()
	if r.k.holds(key) {
		t.Fatal("a card that is gone still holds the question")
	}
}
