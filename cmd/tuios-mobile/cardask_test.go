package main

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func cardAsks(t *testing.T, rule phone.LockRule, it ...dc.AttentionItem) *alertRig {
	t.Helper()
	r := alerts(t)
	r.n.lock = func() phone.LockRule { return rule }
	r.m.State.Daemon = "run1"
	r.n.setFront(false)
	r.items(it...)
	return r
}

func (r *alertRig) ask() *livecard.Ask {
	s := r.Snapshot().Machines[0]
	row := phone.Row{Machine: "studio", Daemon: s.State.Daemon, Agent: &dc.Agent{Session: "web", Window: "w1"}}
	for i := range s.State.Items {
		if s.State.Items[i].Window == "w1" {
			row.Item = &s.State.Items[i]
		}
	}
	return r.n.askOf(row)
}

func (r *alertRig) notes(what, want string) {
	r.t.Helper()
	got := ""
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if a := r.ask(); a != nil {
			got = a.Note
		}
		if got == want {
			return
		}
	}
	r.t.Fatalf("%s: the card says %q, want %q", what, got, want)
}

var everything = phone.LockRule{Show: phone.LockFull}

// TestTheCardAnswersOnce: a press sends one answer to the run of the daemon
// that asked. The card says Allowed only after the machine took it.
func TestTheCardAnswersOnce(t *testing.T) {
	r := cardAsks(t, everything, approvalItem("1", "git push"))
	r.want("the notification", "1|a1: Run this command?|git push|Allow once"+reject)
	a := r.ask()
	if a.Command != "git push" || !a.Shell || !slices.Equal(a.May, []string{livecard.Allow, livecard.Deny}) {
		t.Fatalf("the question: %+v", a)
	}
	gate, handled := make(chan struct{}), make(chan string, 4)
	r.hold = gate
	r.n.handled = func(id string) { handled <- id }
	r.n.cardAnswer(a.ID, livecard.Allow)
	r.n.cardAnswer(a.ID, livecard.Deny)
	r.notes("while it goes", "Sending")
	if got := r.ask(); got.May != nil {
		t.Fatalf("the buttons stay after a press: %+v", got)
	}
	if len(handled) != 0 {
		t.Fatal("the press counts as done while it is on its way")
	}
	close(gate)
	r.notes("after the machine took it", "Allowed")
	if id := <-handled; id != a.ID || len(handled) != 0 {
		t.Fatalf("the press %q is done, %d more", id, len(handled))
	}
	r.want("the notification goes")
	if !slices.Equal(r.sent, []string{"r1 once "}) || r.run != "run1" {
		t.Fatalf("sent %q to %q", r.sent, r.run)
	}
	r.items()
	r.notes("when the question is gone", "Allowed")
}

// TestTheCardAnswersOnlyWhatItShowed: another question, another run of the
// daemon, a closed question and a stricter setting each get no answer.
func TestTheCardAnswersOnlyWhatItShowed(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*alertRig)
		says   string
	}{
		"another command": {func(r *alertRig) { r.items(approvalItem("1", "rm -rf build")) }, "The question is closed. Nothing was sent."},
		"another run": {func(r *alertRig) {
			r.mu.Lock()
			r.m.State.Daemon = "run2"
			r.mu.Unlock()
			r.n.sync()
		}, "The question is closed. Nothing was sent."},
		"closed":     {func(r *alertRig) { r.items() }, "The question is closed. Nothing was sent."},
		"a new risk": {func(r *alertRig) { r.items(approvalItem("1", "git push", "push")) }, "The question is closed. Nothing was sent."},
		"who asks":   {func(r *alertRig) { r.n.lock = func() phone.LockRule { return phone.LockRule{} } }, "Open tuios to answer."},
	} {
		r := cardAsks(t, everything, approvalItem("1", "git push"))
		id, handled := r.ask().ID, 0
		tc.change(r)
		r.n.handled = func(string) { handled++ }
		r.n.cardAnswer(id, livecard.Allow)
		time.Sleep(10 * time.Millisecond)
		if len(r.sent) != 0 || handled != 1 {
			t.Errorf("%s: sent %q, done %d times", name, r.sent, handled)
		}
		if got := r.n.replies[phone.AgentKey{Machine: "studio", Session: "web", Window: "w1"}].words; got != tc.says {
			t.Errorf("%s: the card says %q", name, got)
		}
	}
}

// TestTheButtonsOfTheCard: Allow is there only for a whole command without a
// risk, on a lock screen that shows everything.
func TestTheButtonsOfTheCard(t *testing.T) {
	both, deny := []string{livecard.Allow, livecard.Deny}, []string{livecard.Deny}
	for name, tc := range map[string]struct {
		rule phone.LockRule
		it   dc.AttentionItem
		want []string
	}{
		"all":            {everything, approvalItem("1", "ls"), both},
		"who asks":       {phone.LockRule{}, approvalItem("1", "ls"), nil},
		"nothing":        {phone.LockRule{Show: phone.LockNothing}, approvalItem("1", "ls"), nil},
		"a risk":         {everything, approvalItem("1", "ls", "delete"), deny},
		"two lines":      {everything, approvalItem("1", "ls\nrm x"), deny},
		"a long command": {everything, approvalItem("1", "echo aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"), deny},
		"a question":     {everything, questionItem("1"), nil},
	} {
		r := cardAsks(t, tc.rule, tc.it)
		if got := r.ask().May; !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// TestAQuestionHasOnePlace: while the card shows the agent, its question gets no
// notification. When the card goes, the notification takes over without a sound.
// Another agent and a person in the app have the notification as before.
func TestAQuestionHasOnePlace(t *testing.T) {
	r := cardAsks(t, everything)
	var card atomic.Bool
	card.Store(true)
	r.n.holds = func(key phone.AgentKey) bool { return card.Load() && key.Window == "w1" }
	r.items(approvalItem("1", "git push"))
	time.Sleep(20 * time.Millisecond)
	r.want("the card has it")
	if a := r.ask(); !slices.Equal(a.May, []string{livecard.Allow, livecard.Deny}) || a.Item == "" {
		t.Fatalf("the card has no buttons: %+v", a)
	}
	loud := r.loud
	card.Store(false)
	r.n.sync()
	r.want("the card is gone", "1|a1: Run this command?|git push|Allow once"+reject)
	if r.loud != loud {
		t.Fatal("the person hears of one question two times")
	}
	card.Store(true)
	r.n.sync()
	r.want("the card is back")
}

// TestTheCardAnswersWithoutNotifications: the person has notifications off and the
// card on. The card has its buttons, no notification comes, and the answer goes.
func TestTheCardAnswersWithoutNotifications(t *testing.T) {
	r := cardAsks(t, everything)
	r.n.mu.Lock()
	r.n.on, r.n.cards = func() bool { return false }, func() bool { return true }
	r.n.mu.Unlock()
	r.items(approvalItem("1", "git push"))
	a := r.ask()
	if !slices.Equal(a.May, []string{livecard.Allow, livecard.Deny}) {
		t.Fatalf("the question: %+v", a)
	}
	r.n.cardAnswer(a.ID, livecard.Deny)
	r.notes("after the machine took it", "Rejected")
	r.want("no notification")
	if !slices.Equal(r.sent, []string{"r1 deny "}) {
		t.Fatalf("sent %q", r.sent)
	}
	r.n.mu.Lock()
	r.n.cards = func() bool { return false }
	r.n.mu.Unlock()
	r.items(approvalItem("2", "ls"))
	if a := r.ask(); a.May != nil {
		t.Fatalf("both are off, and the card answers: %+v", a)
	}
}
