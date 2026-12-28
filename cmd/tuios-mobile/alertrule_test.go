package main

import (
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (r *alertRig) with(set *phone.Settings) {
	r.n.on = set.Notifies
	r.n.wants = func(machine string, it *dc.AttentionItem) bool { return set.AlertsFor(machine, it) }
	r.n.muted = func(row phone.Row) {
		set.Muted = map[string]string{row.Machine + "\x00" + row.Window(): row.Name()}
		r.n.sync()
	}
	// Start in the background. setFront would read the mutable rules asynchronously.
	r.n.front = false
}

func about(id, kind, summary string) dc.AttentionItem {
	return dc.AttentionItem{ID: id, Kind: kind, Session: "web", Window: "w" + id, Name: "a" + id, Harness: "claude-code", Summary: summary}
}

// TestOnlyWhatWaitsForThePersonNotifies: a message that waits in a queue, mail, a
// finished turn, a stopped agent and a child that asks its lead send nothing. A
// tuios from before the notices sends the waiting message as a question, and it is
// as quiet. An approval notifies one time.
func TestOnlyWhatWaitsForThePersonNotifies(t *testing.T) {
	r := alerts(t)
	r.with(&phone.Settings{Notifications: true})
	child := approvalItem("9", "make")
	child.WithParentUntil = time.Now().Add(time.Minute).UnixNano()
	quiet := []dc.AttentionItem{
		about("1", dc.AttentionQuestion, "your draft is in the prompt box"),
		about("2", dc.AttentionQuestion, "Your queued message waits: tuios cannot see the prompt box."),
		about("3", dc.AttentionQuestion, "Your queued message was typed, but a3 did not take it. Look at the pane."),
		about("4", dc.AttentionNotice, "your draft is in the prompt box"),
		about("5", dc.AttentionMail, "The build is done"), about("6", dc.AttentionFinished, "Done"),
		about("7", dc.AttentionErrored, "No credit"), {ID: "8", Kind: dc.AttentionErrored, Name: "Low memory", Summary: "Memory is low."}, child,
	}
	r.items(quiet...)
	for _, it := range quiet {
		r.n.fromPush("studio", pushPayload{Type: "open", ID: "p" + it.ID, Kind: it.Kind, Session: it.Session, Window: it.Window, Name: it.Name, Summary: it.Summary})
		if it.ID == "8" {
			break
		}
	}
	time.Sleep(20 * time.Millisecond)
	r.want("nothing waits for the person")
	r.items(append(quiet, approvalItem("a", "ls"))...)
	r.want("an approval", "a|aa: Run this command?|ls|Allow once"+reject)
	child.WithParentUntil = 0
	r.items(approvalItem("a", "ls"), child)
	r.want("the lead gave no answer", "9|a9: Run this command?|make|Allow once"+reject, "a|aa: Run this command?|ls|Allow once"+reject)
	r.n.sync()
	if r.loud != 2 {
		t.Fatalf("%d sounds for two approvals", r.loud)
	}
	r.items()
	r.want("both are answered")
}

// TestEachGroupHasItsSwitch: a finished turn that the person asked for and a stopped
// agent notify only with their switch on, without the level of a question. A
// switch that goes on says nothing about what is there already.
func TestEachGroupHasItsSwitch(t *testing.T) {
	r := alerts(t)
	set := phone.Settings{Notifications: true}
	r.with(&set)
	mine, other := about("1", dc.AttentionFinished, "The tests pass"), about("2", dc.AttentionFinished, "Done")
	mine.Talked = true
	broke := about("3", dc.AttentionErrored, "No credit")
	r.items(mine, other, broke)
	time.Sleep(20 * time.Millisecond)
	r.want("only questions")
	set.NotifyFinished, set.NotifyProblems = true, true
	r.items(mine, other, broke)
	time.Sleep(20 * time.Millisecond)
	r.want("the switches go on")
	r.items()
	r.items(mine, other, broke)
	r.want("the next ones", "1|a1 finished|The tests pass|Mute this agent", "3|a3 stopped with an error|No credit|Mute this agent")
	if r.loud != 0 {
		t.Fatal("news has the level of a question")
	}
	set.Notifications = false
	r.items(mine, broke, approvalItem("4", "ls"))
	time.Sleep(20 * time.Millisecond)
	r.want("questions are off", "1|a1 finished|The tests pass|Mute this agent", "3|a3 stopped with an error|No credit|Mute this agent")
}

// TestAMutedAgentIsQuiet: the button on a notification takes it away and answers
// nothing. The agent sends no more, and another one does.
func TestAMutedAgentIsQuiet(t *testing.T) {
	r := alerts(t)
	r.prompt = dc.Prompt{Found: true, PromptID: "p", Message: "Which port?", Actions: []string{"text"}}
	set := phone.Settings{Notifications: true}
	r.with(&set)
	r.items(questionItem("1"))
	r.want("a question", "1|a1 asks|Which port?|Answer|Mute this agent")
	r.n.action("tuios:studio:1", phone.AlertMute, "")
	r.want("muted")
	again := approvalItem("7", "ls")
	again.Window = "w1"
	r.items(questionItem("1"), again, questionItem("2"))
	r.want("the other agent", "2|a2 asks|Which port?|Answer|Mute this agent")
	if len(r.sent) != 0 {
		t.Fatalf("mute sends an answer: %q", r.sent)
	}
	calls := cardCalls{told: map[string]bool{}, hush: func(k phone.AgentKey) bool { return set.Mutes(k.Machine, k.Window) }}
	card := livecard.Card{Agents: []livecard.Agent{{State: livecard.Needs, Ask: &livecard.Ask{ID: "q", Item: "tuios:studio:1 "}}}}
	if call, _ := calls.call(phone.LiveCard{Keys: []phone.AgentKey{{Machine: "studio", Session: "web", Window: "w1"}}}, card, nil); call != nil {
		t.Fatal("the live card calls for a muted agent")
	}
}

type twoMachines struct {
	*alertRig
	far phone.Machine
}

func (r *twoMachines) Snapshot() phone.Snapshot {
	s := r.alertRig.Snapshot()
	r.mu.Lock()
	defer r.mu.Unlock()
	far := r.far
	far.State.Items = slices.Clone(far.State.Items)
	s.Machines = append(s.Machines, far)
	return s
}

// TestOneQuestionFromTwoMachines: a machine also lists the questions of the machines
// that it is linked to. The phone is paired with both, and the question notifies one
// time and goes everywhere when it is answered.
func TestOneQuestionFromTwoMachines(t *testing.T) {
	r := alerts(t)
	two := &twoMachines{r, phone.Machine{Name: "office", State: r.m.State}}
	r.n.b = two
	r.with(&phone.Settings{Notifications: true})
	own := approvalItem("1", "ls")
	copied := own
	copied.ID, copied.Host = "studio-lan:1", "studio-lan"
	set := func(near, far []dc.AttentionItem) {
		r.mu.Lock()
		two.far.State.Items = far
		r.mu.Unlock()
		r.items(near...)
	}
	set(nil, []dc.AttentionItem{copied})
	if r.until(func() bool { return len(r.shown()) == 1 }); r.loud != 1 {
		t.Fatalf("%d sounds for the copy", r.loud)
	}
	set([]dc.AttentionItem{own}, []dc.AttentionItem{copied})
	r.want("the machine itself", "1|a1: Run this command?|ls|Allow once"+reject)
	set(nil, []dc.AttentionItem{copied})
	time.Sleep(20 * time.Millisecond)
	r.want("answered, and the copy is late")
	set(nil, nil)
	if r.loud != 1 {
		t.Fatalf("%d sounds for one question", r.loud)
	}
}

func (r *alertRig) until(ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			r.t.Fatalf("not within 5 s: %q", r.shown())
		}
	}
}
