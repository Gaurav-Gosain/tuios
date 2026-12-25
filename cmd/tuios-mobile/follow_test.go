package main

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type followRig struct {
	phone.Backend
	t *testing.T
	f *follower

	mu    sync.Mutex
	m     phone.Machine
	looks string
	off   bool
	rule  phone.LockRule
	fail  error
	calls []string
	card  livecard.Card
	held  bool
}

func (r *followRig) Snapshot() phone.Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.m
	m.State.Agents = slices.Clone(m.State.Agents)
	m.State.Items = slices.Clone(m.State.Items)
	return phone.Snapshot{Machines: []phone.Machine{m}}
}

func (r *followRig) LooksAt(_, _, window string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return window != "" && strings.Contains(r.looks, window)
}

func (r *followRig) say(call string, c livecard.Card) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls, r.card = append(r.calls, call), c
	return r.fail
}

func (r *followRig) Start(c livecard.Card) error  { return r.say("start", c) }
func (r *followRig) Update(c livecard.Card) error { return r.say("update", c) }
func (r *followRig) End(last *livecard.Card) error {
	if last == nil {
		return r.say("end", livecard.Card{})
	}
	return r.say("end with a card", *last)
}

func (r *followRig) set(fn func()) {
	r.mu.Lock()
	fn()
	r.mu.Unlock()
	r.f.sync()
}

func (r *followRig) agent(window, state, step string) {
	r.set(func() {
		i := slices.IndexFunc(r.m.State.Agents, func(a dc.Agent) bool { return a.Window == window })
		if i < 0 {
			r.m.State.Agents = append(r.m.State.Agents, dc.Agent{Session: "web", Window: window, Name: window, Harness: "claude-code", StateAt: 1})
			i = len(r.m.State.Agents) - 1
		}
		r.m.State.Agents[i].State, r.m.State.Agents[i].Message = state, step
	})
}

func (r *followRig) want(what string, calls ...string) {
	r.t.Helper()
	var got []string
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		r.mu.Lock()
		got = slices.Clone(r.calls)
		r.mu.Unlock()
		if slices.Equal(got, calls) {
			break
		}
	}
	if !slices.Equal(got, calls) {
		r.t.Fatalf("%s: calls %q, want %q", what, got, calls)
	}
	r.mu.Lock()
	r.calls = nil
	r.mu.Unlock()
}

func (r *followRig) quiet(what string) {
	r.t.Helper()
	time.Sleep(20 * time.Millisecond)
	r.want(what)
}

func (r *followRig) holds() bool {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	return r.held
}

func follows(t *testing.T) *followRig {
	t.Helper()
	r := &followRig{t: t, m: phone.Machine{Name: "studio", State: appui.State{Up: true}}}
	r.f = newFollower(r, r, r, func() bool { return !r.off }, func() phone.LockRule { return r.rule }, func(on bool) { r.held = on })
	r.f.setAway(false)
	return r
}

// TestTheCardFollowsWhatThePersonSaw: the card shows the agents that the
// person looked at while they worked, and no other. It ends with the app on
// the screen, and the link sleeps only without a card.
func TestTheCardFollowsWhatThePersonSaw(t *testing.T) {
	r := follows(t)
	r.agent("api", dc.AgentWorking, "Runs go test")
	r.agent("docs", dc.AgentWorking, "Reads")
	r.f.setAway(true)
	r.quiet("nobody looked at an agent")
	r.f.setAway(false)
	r.set(func() { r.looks = "api" })
	r.set(func() { r.looks = "" })
	r.quiet("the app is on the screen")
	r.f.setAway(true)
	r.want("the app goes away", "start")
	if !r.holds() || r.card.Title != "api is at work" || r.card.Body != "Runs go test\nweb on studio" || r.card.Short != "web on studio" {
		t.Fatalf("held %v, card %+v", r.holds(), r.card)
	}
	if k := r.f.opens(); k.Window != "api" {
		t.Fatalf("a touch opens %+v", k)
	}
	r.f.setAway(false)
	r.want("back on the screen", "end")
	if r.holds() {
		t.Fatal("the link does not sleep")
	}
}

// TestTheCardIsNotBusy: many steps in a short time give one change. A
// question shows at once.
func TestTheCardIsNotBusy(t *testing.T) {
	r := follows(t)
	r.set(func() { r.looks = "api docs" })
	r.agent("api", dc.AgentWorking, "one")
	r.f.setAway(true)
	r.want("the app goes away", "start")
	for _, step := range []string{"two", "three", "four"} {
		r.agent("api", dc.AgentWorking, step)
	}
	r.quiet("steps within the gap")
	r.f.mu.Lock()
	r.f.gap = 5 * time.Millisecond
	r.f.mu.Unlock()
	r.f.sync()
	r.want("after the gap", "update")
	if !strings.HasPrefix(r.card.Body, "four\n") {
		t.Fatalf("the card has an old step: %+v", r.card)
	}
	r.f.mu.Lock()
	r.f.gap = time.Hour
	r.f.mu.Unlock()
	r.agent("api", dc.AgentNeedsInput, "")
	r.want("a question", "update")
	if !r.card.Urgent || r.card.Title != "api needs you" || r.card.Chip != "Asks" {
		t.Fatalf("card %+v", r.card)
	}
}

// TestTheCardEndsWithTheWork: a short rest between two turns does not end the
// card. After it the card says who finished, and the link sleeps.
func TestTheCardEndsWithTheWork(t *testing.T) {
	r := follows(t)
	r.set(func() { r.looks = "api" })
	r.agent("api", dc.AgentWorking, "")
	r.f.setAway(true)
	r.want("the app goes away", "start")
	r.agent("api", dc.AgentIdle, "")
	r.want("a rest", "update")
	r.agent("api", dc.AgentWorking, "")
	r.want("the next turn", "update")
	r.f.mu.Lock()
	r.f.grace = 5 * time.Millisecond
	r.f.mu.Unlock()
	r.agent("api", dc.AgentIdle, "")
	r.want("the end", "update", "end with a card")
	if r.holds() || r.card.Title != "api finished" {
		t.Fatalf("held %v, card %+v", r.holds(), r.card)
	}
}

// TestAQuietAgentKeepsTheCard: an agent without output is at work until it says
// that it ended. After an hour without news the card ends and says so.
func TestAQuietAgentKeepsTheCard(t *testing.T) {
	r := follows(t)
	r.set(func() { r.looks = "api" })
	r.agent("api", dc.AgentWorking, "")
	r.f.setAway(true)
	r.want("the app goes away", "start")
	r.f.mu.Lock()
	r.f.gap, r.f.grace = 0, 5*time.Millisecond
	r.f.mu.Unlock()
	quiet := func(d time.Duration) {
		r.set(func() { r.m.State.Agents[0].QuietSince = time.Now().Add(-d).UnixNano() })
	}
	quiet(2 * time.Minute)
	r.want("a long build", "update")
	time.Sleep(20 * time.Millisecond)
	r.f.sync()
	r.quiet("the build goes on")
	if !r.holds() || r.card.Title != "api is at work" || r.card.Chip != "Quiet" {
		t.Fatalf("held %v, card %+v", r.holds(), r.card)
	}
	quiet(appui.QuietMost - 30*time.Millisecond)
	r.want("no news for an hour", "update", "end with a card")
	if r.holds() || r.card.Chip == "Done" {
		t.Fatalf("held %v, card %+v", r.holds(), r.card)
	}
}

// TestALostMachineEndsTheCard: the card says that the machine is away, and it
// does not keep the device awake without an end.
func TestALostMachineEndsTheCard(t *testing.T) {
	r := follows(t)
	r.set(func() { r.looks = "api" })
	r.agent("api", dc.AgentWorking, "")
	r.f.setAway(true)
	r.want("the app goes away", "start")
	r.f.mu.Lock()
	r.f.gap = 0
	r.f.mu.Unlock()
	r.set(func() { r.m.State.Up = false })
	r.want("the link is lost", "update")
	if want := "web on studio\nstudio is not connected. This is what it said last."; r.card.Body != want {
		t.Fatalf("body %q, want %q", r.card.Body, want)
	}
	r.f.mu.Lock()
	r.f.lost = 5 * time.Millisecond
	r.f.mu.Unlock()
	r.f.sync()
	r.want("lost for long", "end with a card")
	if r.holds() {
		t.Fatal("the link does not sleep")
	}
}

// TestWhenNoCardShows: the setting, a person who hides the card, and a system
// that refuses it. After a refusal the app asks again only when the person did
// something.
func TestWhenNoCardShows(t *testing.T) {
	r := follows(t)
	r.set(func() { r.looks = "api" })
	r.agent("api", dc.AgentWorking, "")
	r.fail = errors.New("not allowed")
	r.f.setAway(true)
	r.want("the system refuses", "start")
	if r.holds() {
		t.Fatal("the link stays awake without a card")
	}
	r.agent("api", dc.AgentWorking, "next")
	r.quiet("the app asks again on its own")
	r.fail = nil
	r.f.answered(phone.Row{Machine: "studio", Item: &dc.AttentionItem{Session: "web", Window: "api"}})
	r.want("after an answer from a notification", "start")
	r.f.hide()
	r.want("hidden", "end")
	r.agent("api", dc.AgentWorking, "more")
	r.quiet("hidden, and the agent works")
	r.f.setAway(false)
	r.off = true
	r.f.setAway(true)
	r.quiet("off in the settings")
}

// TestTheCardOnALockedScreen: the short form has no step of an agent.
func TestTheCardOnALockedScreen(t *testing.T) {
	c := phone.LiveCard{Title: "api is at work", Body: "Runs make deploy", Short: "web on studio"}
	for show, want := range map[phone.LockShow][2]string{phone.LockKind: {"web on studio", ""}, phone.LockFull: {"Runs make deploy", ""}, phone.LockNothing: {"web on studio", "hidden"}} {
		got := c.Card(livecard.Task, phone.LockRule{Show: show}, false)
		if got.Short != want[0] || got.Hidden != (want[1] != "") {
			t.Errorf("rule %d gives %+v", show, got)
		}
	}
}

// TestTheCardHoldsTheQuestion: while the card shows an agent, it calls the person
// one time for each question, and says that it has the question. A question that
// the person had on the screen does not call.
func TestTheCardHoldsTheQuestion(t *testing.T) {
	r := follows(t)
	r.f.gap = 0
	r.f.face.ask = func(row phone.Row) *livecard.Ask {
		if row.Item == nil {
			return nil
		}
		return &livecard.Ask{ID: row.Item.ID, Item: askItem(row.Machine, row.Item), Short: "asks to run a command", Words: "Run this command?"}
	}
	moved := make(chan struct{}, 100)
	r.f.moved = func() { moved <- struct{}{} }
	asks := func(id string) {
		r.set(func() {
			r.m.State.Agents[0].State = dc.AgentNeedsInput
			r.m.State.Items = []dc.AttentionItem{{ID: id, Kind: dc.AttentionApproval, Session: "web", Window: "api", Summary: "approve Bash: ls"}}
		})
	}
	calls := func() bool { return r.card.Alert != nil }
	key := phone.AgentKey{Machine: "studio", Session: "web", Window: "api"}
	r.looks = "api docs"
	r.agent("api", dc.AgentWorking, "one")
	r.agent("docs", dc.AgentWorking, "one")
	asks("1")
	r.looks = ""
	if r.f.cardCalls.holds(key) {
		t.Fatal("there is no card, and it holds a question")
	}
	r.f.setAway(true)
	r.want("the app goes away", "start")
	if calls() || !r.f.cardCalls.holds(key) {
		t.Fatalf("a question that the person saw calls: %+v", r.card.Alert)
	}
	<-moved
	asks("2")
	r.want("a new question", "update")
	if !calls() || r.card.Alert.Title != "api" || r.card.Alert.Body != "asks to run a command" {
		t.Fatalf("a new question: %+v", r.card.Alert)
	}
	r.agent("docs", dc.AgentWorking, "two")
	r.want("news of another agent", "update")
	if calls() {
		t.Fatal("one question calls two times")
	}
	r.f.hide()
	r.want("the person takes the card away", "end")
	if r.f.cardCalls.holds(key) {
		t.Fatal("a card that is gone still holds the question")
	}
	<-moved
}
