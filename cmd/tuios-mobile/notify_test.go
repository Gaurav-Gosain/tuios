package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type alertRig struct {
	phone.Backend
	t *testing.T
	n *notifier

	mu      sync.Mutex
	m       phone.Machine
	prompt  dc.Prompt
	fail    error
	sending func()
	sent    []string
	tray    map[string]mygo.NotificationOptions
	single  map[string]string
	locks   map[string]mygo.NotificationOptions
	loud    int
	on      map[string]bool
	looks   string
	opened  []phone.Row
	kept    []string
	dir     string
	run     string
}

func (r *alertRig) Snapshot() phone.Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.m
	m.State.Items = slices.Clone(m.State.Items)
	return phone.Snapshot{Machines: []phone.Machine{m}}
}

func (r *alertRig) send(s string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, s)
	return r.fail
}

func (r *alertRig) Decide(_ string, it dc.AttentionItem, d dc.ApprovalReply) error {
	r.mu.Lock()
	r.run = d.Instance
	r.mu.Unlock()
	if r.sending != nil {
		r.sending()
	}
	return r.send(it.RequestID + " " + d.Decision + " " + d.Message)
}

func (r *alertRig) AnswerAsk(_ string, it dc.AttentionItem, s string) error {
	return r.send(it.RequestID + " " + s)
}

func (r *alertRig) Prompt(string, string, string) (dc.Prompt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.prompt, nil
}

func (r *alertRig) Answer(_, _, w string, a dc.PromptAnswer) (dc.PromptResult, error) {
	return dc.PromptResult{SettledBy: "state"}, r.send(w + " " + a.PromptID + " " + a.Action + " " + a.Value)
}

func (r *alertRig) show(o note) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tray[o.ID] = o.NotificationOptions
	delete(r.locks, o.ID)
	delete(r.single, o.ID)
	if one, ok := o.single(); ok {
		words := one.Title + "|" + one.Body
		for _, a := range one.Actions {
			words += "|" + a.Title
			if a.Authenticate {
				words += "*"
			}
		}
		r.single[o.ID] = words
	}
	if o.lock != nil {
		r.locks[o.ID] = *o.lock
	}
	if !o.Silent && o.Level == mygo.NotificationTimeSensitive {
		r.loud++
	}
	return nil
}

func (r *alertRig) close(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.tray, id)
	delete(r.locks, id)
}

func (r *alertRig) OnScreen(_, id string) (on, known bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	on, known = r.on[id]
	return on, known
}

func (r *alertRig) LooksAt(_, _, window string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return window != "" && r.looks == window
}

func (r *alertRig) OpenAlert(row phone.Row) { r.opened = append(r.opened, row) }

func (r *alertRig) KeepUnsent(_ phone.Row, text, why string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kept = append(r.kept, text+": "+why)
	return nil
}

func (r *alertRig) start() {
	if r.n != nil {
		r.n.work.Wait()
	}
	r.n = newNotifier(r, r, r, r.dir, func() bool { return true })
	r.n.retry = time.Millisecond
	r.t.Cleanup(r.n.work.Wait)
}

func (r *alertRig) items(items ...dc.AttentionItem) {
	r.mu.Lock()
	r.m.State.Items = items
	r.mu.Unlock()
	r.n.sync()
}

func (r *alertRig) shown() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for id, o := range r.tray {
		s := strings.TrimPrefix(id, "tuios:studio:") + "|" + o.Title + "|" + o.Body
		for _, a := range o.Actions {
			s += "|" + a.Title
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func (r *alertRig) want(what string, want ...string) {
	r.t.Helper()
	r.n.work.Wait()
	if got := r.shown(); !slices.Equal(got, want) {
		r.t.Fatalf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func (r *alertRig) link(up bool) {
	r.mu.Lock()
	r.m.State.Up = up
	r.mu.Unlock()
	r.n.sync()
}

func alerts(t *testing.T) *alertRig {
	t.Helper()
	r := &alertRig{t: t, dir: t.TempDir(), tray: map[string]mygo.NotificationOptions{}, single: map[string]string{}, locks: map[string]mygo.NotificationOptions{}, on: map[string]bool{},
		m: phone.Machine{Name: "studio", State: appui.State{Up: true}}}
	r.start()
	r.n.front, r.n.seen = true, true
	return r
}

func approvalItem(id, cmd string, risk ...string) dc.AttentionItem {
	return dc.AttentionItem{ID: id, Kind: dc.AttentionApproval, RequestID: "r" + id, Session: "web", Window: "w" + id, Name: "a" + id, Harness: "claude-code",
		Summary: "approve Bash: " + cmd, Risk: risk, Options: []string{"once", "deny"}}
}

func questionItem(id string) dc.AttentionItem {
	return dc.AttentionItem{ID: id, Kind: dc.AttentionQuestion, Session: "web", Window: "w" + id, Name: "a" + id, Harness: "claude-code", Summary: "Which port?"}
}

const reject = "|Reject|Reject with reason"

// TestNoNotificationWithTheAppInFront: the app itself shows the questions while the
// person uses it. When the person goes away they are in the list without a sound. A
// question that comes then makes one. A tap opens it, and an answer from another place
// removes it.
func TestNoNotificationWithTheAppInFront(t *testing.T) {
	r := alerts(t)
	r.prompt = dc.Prompt{Found: true, PromptID: "p2", Message: "Which port?", Actions: []string{"choose", "text"},
		Options: []dc.PromptOption{{N: 1, Label: "80"}, {N: 2, Label: "443"}, {N: 3, Label: "Write-in"}}}
	one, two := approvalItem("1", "ls"), questionItem("2")
	const first, second = "1|a1: Run this command?|ls|Allow once" + reject, "2|a2 asks|Which port?|80|443|Answer"
	r.on = map[string]bool{"1": false}
	r.items(one)
	r.want("the app is in front")
	r.n.setFront(false)
	r.want("the person goes away", first)
	if r.loud != 0 {
		t.Fatal("a question from the time in front makes a sound")
	}
	r.items(one, two)
	r.want("agent 2 asks", first, second)
	for range 3 {
		r.n.sync()
	}
	if r.loud != 1 {
		t.Fatalf("%d sounds for one question", r.loud)
	}
	r.n.tapped("tuios:studio:2")
	if len(r.opened) != 1 || r.opened[0].Item == nil || r.opened[0].Item.ID != "2" {
		t.Fatalf("the tap opens %+v", r.opened)
	}
	r.items(one)
	r.want("answered from another place", first)
	r.n.setFront(true)
	r.want("the person is back")
}

// TestARestartKeepsThePrompt: a restart while the notifier reads a question
// waits for the notifier to save the prompt.
func TestARestartKeepsThePrompt(t *testing.T) {
	r := alerts(t)
	r.n.front = false
	r.prompt = dc.Prompt{Found: true, PromptID: "p1", Message: "Which port?", Actions: []string{"text"}}
	r.items(questionItem("1"))
	r.start()
	a := r.n.kept.Alerts["tuios:studio:1"]
	if a == nil || a.Prompt == nil || a.Prompt.PromptID != "p1" {
		t.Fatalf("the notifier lost the prompt on restart: %+v", a)
	}
}

// TestTurningOnIsQuiet: iOS puts the app behind its own question about
// notifications. After Allow the questions that are open already send nothing, and
// the next one does.
func TestTurningOnIsQuiet(t *testing.T) {
	r := alerts(t)
	var on atomic.Bool
	r.n.on = on.Load
	r.items(approvalItem("1", "ls"))
	r.n.setFront(false)
	r.n.sync()
	r.want("notifications are off")
	on.Store(true)
	r.n.sync()
	r.want("turned on")
	r.items(approvalItem("1", "ls"), approvalItem("2", "pwd"))
	r.want("a new one", "2|a2: Run this command?|pwd|Allow once"+reject)
	if r.loud != 1 {
		t.Fatalf("%d sounds for a new question", r.loud)
	}
}

// TestTheAppGoesAway: a request that the person saw and left open stays in the
// list of notifications without a sound, and goes when it is on the screen
// again.
func TestTheAppGoesAway(t *testing.T) {
	r := alerts(t)
	r.on = map[string]bool{"1": true}
	r.items(approvalItem("1", "ls"))
	r.want("on the screen")
	r.n.setFront(false)
	r.want("in the background", "1|a1: Run this command?|ls|Allow once"+reject)
	if r.loud != 0 {
		t.Fatal("a request the person saw makes a sound")
	}
	r.n.setFront(true)
	r.want("on the screen again")
}

// TestATouchBringsNoOther: a touch on a notification opens the app. The same
// request gets no other notification while its page opens, and a silent one
// after the person leaves without an answer.
func TestATouchBringsNoOther(t *testing.T) {
	for name, kept := range map[string]bool{"kept": true, "from the system": false} {
		t.Run(name, func(t *testing.T) {
			r := alerts(t)
			if kept {
				r.n.front = false
				r.items(approvalItem("1", "ls"))
				r.want("closed", "1|a1: Run this command?|ls|Allow once"+reject)
				r.m.State.Items = nil
			}
			r.m.State.Opened, r.m.State.Read = 2, 1
			r.start()
			r.n.tapped("tuios:studio:1")
			delete(r.tray, "tuios:studio:1")
			r.loud = 0
			quiet := func(when string) {
				t.Helper()
				r.n.sync()
				r.n.work.Wait()
				if got := r.shown(); len(got) > 0 {
					t.Fatalf("%s: %q", when, got)
				}
			}
			quiet("before the app is active")
			r.n.setFront(true)
			quiet("before the link")
			r.n.fromPush("studio", push("1", ""))
			quiet("a push")
			r.m.State.Read = 2
			r.on = map[string]bool{"1": false}
			r.items(approvalItem("1", "ls"))
			quiet("before the page")
			r.on = map[string]bool{"1": true}
			quiet("on the page")
			r.on = map[string]bool{"1": false}
			quiet("on another page")
			r.n.setFront(false)
			r.want("after the app", "1|a1: Run this command?|ls|Allow once"+reject)
			if r.loud != 0 {
				t.Fatal("it makes a sound again")
			}
		})
	}
}

func push(id, risk string) pushPayload {
	p := pushPayload{V: 1, Type: "open", ID: id, Kind: dc.AttentionApproval, Session: "web", Window: "w" + id, Name: "a" + id, Summary: "approve Bash: rm -rf build",
		RequestID: "r" + id, Options: []string{"once", "deny"}}
	if risk != "" {
		p.Risk = []string{risk}
	}
	return p
}

// TestARiskyPushTwice: with the app closed, a risky approval that comes twice
// is one notification without Allow, and its close removes it.
func TestARiskyPushTwice(t *testing.T) {
	r := alerts(t)
	r.n.seen = false
	r.m.State.Up = false
	r.n.fromPush("studio", push("1", "delete"))
	r.n.fromPush("studio", push("1", "delete"))
	r.want("a risky approval", "1|a1: Run this command?|rm -rf build\nThis matches a risk rule: delete. Open tuios to allow it."+reject)
	if r.loud != 1 {
		t.Fatalf("%d sounds", r.loud)
	}
	r.n.action("tuios:studio:1", "allow", "")
	r.n.work.Wait()
	if len(r.sent) != 0 {
		t.Fatalf("a risky approval was allowed from its notification: %q", r.sent)
	}
	r.n.fromPush("studio", pushPayload{V: 1, Type: "close", ID: "1"})
	r.want("closed")
}

// TestAShortenedPushHasNoAllow: a push that was cut to fit has no risk rules,
// and an edit needs its change on the screen.
func TestAShortenedPushHasNoAllow(t *testing.T) {
	r := alerts(t)
	r.n.seen = false
	r.m.State.Up = false
	p := push("1", "")
	p.Truncated = true
	r.n.fromPush("studio", p)
	p = push("2", "")
	p.HeldEdit = true
	r.n.fromPush("studio", p)
	r.want("no Allow", "1|a1: Run this command?|rm -rf build\nOpen tuios to see all of it and allow it."+reject,
		"2|a2: Run this command?|rm -rf build\nOpen tuios to see the change and allow it."+reject)
}

// TestCountOnly: in the count only mode no command shows, also when the app
// has the text from its own link.
func TestCountOnly(t *testing.T) {
	r := alerts(t)
	r.n.setFront(false)
	r.link(false)
	r.n.fromPush("studio", pushPayload{V: 1, Type: "open", ID: "1", ContentFree: true, Count: 1})
	r.n.fromPush("studio", pushPayload{V: 1, Type: "open", ID: "1", ContentFree: true, Count: 1})
	r.want("one waits", "waiting|Agents need you on studio|1 request waits. Open tuios to answer.")
	r.link(true)
	r.items(approvalItem("1", "secret-command"), approvalItem("2", "other-command"))
	r.want("two wait", "waiting|Agents need you on studio|2 requests wait. Open tuios to answer.")
	r.link(false)
	r.n.fromPush("studio", pushPayload{V: 1, Type: "close", ID: "1", ContentFree: true})
	r.want("closed")
}

// TestAnAnswerGoesOnce: two presses send one answer. The text of a second one
// stays on the device.
func TestAnAnswerGoesOnce(t *testing.T) {
	r := alerts(t)
	r.n.front = false
	r.items(approvalItem("1", "ls"))
	r.want("shown", "1|a1: Run this command?|ls|Allow once"+reject)
	r.n.action("tuios:studio:1", "reason", " use make ")
	r.n.action("tuios:studio:1", "allow", "")
	r.n.action("tuios:studio:1", "reason", "again")
	r.want("answered")
	r.n.sync()
	r.want("answered, and still in the list")
	if want := []string{"r1 deny use make"}; !slices.Equal(r.sent, want) {
		t.Fatalf("sent %q, want %q", r.sent, want)
	}
	if want := []string{"again: You answered this request already."}; !slices.Equal(r.kept, want) {
		t.Fatalf("kept %q, want %q", r.kept, want)
	}
}

// TestAFailedReplyKeepsItsText: a reply that the machine refuses goes to the
// Inbox, and the notification says why.
func TestAFailedReplyKeepsItsText(t *testing.T) {
	r := alerts(t)
	r.n.front = false
	r.items(approvalItem("1", "ls"))
	r.fail = &dc.AnsweredError{Answer: dc.DecideOnce}
	r.n.action("tuios:studio:1", "reason", "use make")
	r.want("refused", "1|Your answer came too late|Another device answered first: allowed once. Your text is in the Inbox.")
	if len(r.kept) != 1 || len(r.sent) != 1 {
		t.Fatalf("sent %q, kept %q", r.sent, r.kept)
	}
}

// TestARestartKeepsTheNotifications: after the app starts again it still
// removes a notification that another place answered, and keeps the text of an
// answer that it could not finish.
func TestARestartKeepsTheNotifications(t *testing.T) {
	r := alerts(t)
	r.n.front = false
	r.items(approvalItem("1", "ls"), approvalItem("2", "pwd"))
	r.want("two", "1|a1: Run this command?|ls|Allow once"+reject, "2|a2: Run this command?|pwd|Allow once"+reject)
	r.n.mu.Lock()
	r.n.kept.Alerts["tuios:studio:2"].Text = "half sent"
	r.n.saveLocked()
	r.n.mu.Unlock()
	r.m.State.Opened, r.m.State.Read = 2, 1
	r.start()
	if len(r.kept) != 1 || !strings.HasPrefix(r.kept[0], "half sent: The app closed before studio confirmed this text.") {
		t.Fatalf("kept %q", r.kept)
	}
	r.items()
	if len(r.shown()) != 2 {
		t.Fatalf("a list from before the link opened removed notifications: %q", r.shown())
	}
	r.m.State.Read = 2
	r.n.sync()
	r.want("answered while the app was closed")
}

// TestNothingShowsBeforeTheSystemSaysIfItMay: MyGo opens the question of iOS with the
// first message. At the start the app does not know yet what iOS allows: it shows
// nothing, and it keeps the question of the last run, so that a press on the live card
// finds it.
func TestNothingShowsBeforeTheSystemSaysIfItMay(t *testing.T) {
	r := cardAsks(t, everything, approvalItem("1", "git push"))
	r.want("the last run", "1|a1: Run this command?|git push|Allow once"+reject)
	r.tray = map[string]mygo.NotificationOptions{}
	r.start()
	r.n.lock = func() phone.LockRule { return everything }
	var known, may atomic.Bool
	may.Store(true)
	r.n.known, r.n.on, r.n.cards = known.Load, may.Load, may.Load
	r.n.setFront(false)
	r.items(approvalItem("1", "git push"), approvalItem("2", "ls"))
	r.want("before the system says it")
	if a := r.ask(); a == nil || a.Command != "git push" || !slices.Contains(a.May, livecard.Allow) {
		t.Fatalf("the question of the last run: %+v", a)
	}
	may.Store(false)
	known.Store(true)
	r.n.sync()
	r.want("the system does not allow messages")
}

// TestAlertsUseTheAnswersOfTheMachine: the notification offers only what the
// machine takes, with the words of the desktop.
func TestAlertsUseTheAnswersOfTheMachine(t *testing.T) {
	pane := questionItem("1")
	pane.Kind, pane.Harness, pane.Summary = dc.AttentionApproval, "antigravity", "Run ls?"
	long := approvalItem("1", strings.Repeat("x", 200))
	ask := dc.AttentionItem{ID: "1", Kind: dc.AttentionAsk, RequestID: "r1", Name: "a1", Summary: "Deploy?", Options: []string{"yes", "no"}}
	many := ask
	many.Options = []string{"a", "b", "c", "d"}
	plan := dc.AttentionItem{ID: "1", Kind: dc.AttentionPlan, RequestID: "r1", Name: "a1", Summary: "Move the cache"}
	for name, tc := range map[string]struct {
		it   dc.AttentionItem
		p    dc.Prompt
		want string
		send map[string]string
	}{
		"antigravity": {pane, dc.Prompt{Found: true, PromptID: "p1", Harness: "antigravity", Actions: []string{"approve", "approve_always", "deny"}},
			"a1: Allow this action?|Run ls?|Allow once|Reject", map[string]string{"allow": "w1 p1 approve ", "deny": "w1 p1 deny "}},
		"no answer from tuios": {pane, dc.Prompt{}, "a1: Allow this action?|Run ls?\nOpen the terminal to answer.", map[string]string{"allow": ""}},
		"long":                 {long, dc.Prompt{}, "a1: Run this command?|" + strings.Repeat("x", 200) + "\nOpen tuios to see all of it and allow it." + reject, map[string]string{"allow": ""}},
		"ask":                  {ask, dc.Prompt{}, "a1 asks|Deploy?|yes|no", map[string]string{"ask-1": "r1 no"}},
		"many answers":         {many, dc.Prompt{}, "a1 asks|Deploy?\nOpen tuios to see the 4 answers.", nil},
		"plan": {plan, dc.Prompt{}, "a1: approve this plan?|Move the cache\nOpen tuios to approve it.|Keep planning|Keep planning with reason",
			map[string]string{"reason": "r1 deny because"}},
		"choices": {questionItem("1"), dc.Prompt{Found: true, PromptID: "p1", Actions: []string{"choose"}, Options: []dc.PromptOption{{N: 1, Label: "80"}, {N: 2, Label: "443"}}},
			"a1 asks|Which port?|80|443", map[string]string{"choose-2": "w1 p1 choose 2"}},
	} {
		r := &alertRig{t: t}
		row := phone.Row{Machine: "studio", Item: &tc.it}
		al := phone.AlertFor(row, &tc.p, false)
		got := al.Title + "|" + al.Body
		for _, a := range al.Actions {
			got += "|" + a.Label
		}
		if got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
		for id, want := range tc.send {
			r.sent = nil
			err := phone.AnswerAlert(r, row, &tc.p, false, id, "because")
			if want == "" && (!errors.Is(err, phone.ErrOpenPane) || len(r.sent) != 0) || want != "" && fmt.Sprint(r.sent) != "["+want+"]" {
				t.Errorf("%s: %s sent %q (%v), want %q", name, id, r.sent, err, want)
			}
		}
	}
}

func (r *alertRig) locked(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.locks["tuios:studio:"+id]
	if !ok {
		return ""
	}
	s := o.Title + "|" + o.Subtitle + "|" + o.Body
	for _, a := range o.Actions {
		s += "|" + a.Title
		if a.Authenticate {
			s += "*"
		}
	}
	return s
}

// TestTheLockScreen: by default a locked screen shows the agent and the kind
// of question, and nobody can allow there what the screen does not show. The
// setting shows the question, lets one touch allow it, or shows nothing. A
// star marks a button that asks for an unlock.
func TestTheLockScreen(t *testing.T) {
	full, touch := phone.LockRule{Show: phone.LockFull}, phone.LockRule{Show: phone.LockFull, Allow: true}
	short, hidden := phone.LockRule{Allow: true}, phone.LockRule{Show: phone.LockNothing}
	secret := approvalItem("1", "deploy --token hunter2")
	risk := approvalItem("1", "rm -rf /", "delete")
	edit := approvalItem("1", "x")
	edit.HeldEdit = true
	plan := dc.AttentionItem{ID: "1", Kind: dc.AttentionPlan, RequestID: "r1", Session: "web", Window: "w1", Name: "a1", Summary: "Move the secret"}
	ask := dc.AttentionItem{ID: "1", Kind: dc.AttentionAsk, RequestID: "r1", Session: "web", Window: "w1", Name: "a1", Summary: "Deploy?", Options: []string{"yes", "no"}}
	const read = "||Open it to read it and answer."
	for _, tc := range []struct {
		name   string
		it     dc.AttentionItem
		rule   phone.LockRule
		denied bool
		want   string
	}{
		{"command", secret, phone.LockRule{}, false, "a1 asks to run a command" + read + "|Reject|Open*"},
		{"allow counts only with the question", secret, short, false, "a1 asks to run a command" + read + "|Reject|Open*"},
		{"edit", edit, phone.LockRule{}, false, "a1 asks to change a file" + read + "|Reject|Open*"},
		{"plan", plan, phone.LockRule{}, false, "a1 asks you to approve a plan" + read + "|Keep planning|Open*"},
		{"question", ask, phone.LockRule{}, false, "a1 asks a question" + read + "|Open*"},
		{"full", secret, full, false, "a1: Run this command?|web on studio|deploy --token hunter2|Allow once*|Reject|Open*"},
		{"one touch", secret, touch, false, "a1: Run this command?|web on studio|deploy --token hunter2|Allow once|Reject|Open*"},
		{"one touch answers a question", ask, touch, false, "a1 asks|web on studio|Deploy?|yes|no|Open*"},
		{"risky", risk, touch, false, "a1: Run this command?|web on studio|rm -rf /\nThis matches a risk rule: delete. Open tuios to allow it.|Reject|Open*"},
		{"no right to answer", secret, phone.LockRule{}, true, "a1 asks to run a command||studio does not let this device answer agents.|Open*"},
		{"nothing", secret, hidden, false, ""},
	} {
		r := alerts(t)
		r.n.front = false
		r.n.lock = func() phone.LockRule { return tc.rule }
		if tc.denied {
			r.m.Rights.May = map[string]bool{"respond": false}
		}
		r.items(tc.it)
		if len(r.shown()) != 1 {
			t.Errorf("%s: %q in the tray", tc.name, r.shown())
		}
		if got := r.locked("1"); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}

// TestTheLockSettingCountsAtOnce: a request that shows already follows a new
// setting, without a second sound.
func TestTheLockSettingCountsAtOnce(t *testing.T) {
	r := alerts(t)
	r.n.front = false
	rule := phone.LockRule{Show: phone.LockFull}
	r.n.lock = func() phone.LockRule { return rule }
	r.items(approvalItem("1", "secret"))
	if !strings.Contains(r.locked("1"), "secret") {
		t.Fatalf("the locked screen shows %q", r.locked("1"))
	}
	rule = phone.LockRule{}
	r.n.sync()
	if got := r.locked("1"); got == "" || strings.Contains(got, "secret") {
		t.Errorf("after the change the locked screen shows %q", got)
	}
	if r.loud != 1 {
		t.Errorf("%d sounds for one request", r.loud)
	}
}

// TestALateAnswer: an answer to a request that closed sends nothing and says
// so, with the app open or closed. The locked screen does not show the text
// that the person wrote.
func TestALateAnswer(t *testing.T) {
	r := alerts(t)
	r.n.front = false
	r.n.action("tuios:studio:gone", "allow", "")
	r.want("closed before", "gone|Your answer came too late|The request is closed. Nothing was sent.")
	r.n.action("tuios:studio:gone", "reason", "my secret")
	r.want("closed before, with text", "gone|Not sent|The request is closed. Your text: my secret")
	if got := r.locked("gone"); got != "" {
		t.Errorf("the locked screen shows %q", got)
	}
	r.n.hideLocked("tuios:studio:gone")
	r.items(approvalItem("1", "ls"))
	r.fail = &dc.AnsweredError{Answer: dc.DecideDeny}
	r.n.action("tuios:studio:1", "allow", "")
	late := "Your answer came too late|Another device answered first: rejected."
	r.want("answered on another device", "1|"+late)
	if got := r.locked("1"); got != strings.Replace(late, "|", "||", 1) {
		t.Errorf("the locked screen shows %q", got)
	}
	if len(r.sent) != 1 {
		t.Errorf("sent %q", r.sent)
	}
}

// TestOpenOnTheLockScreen: Open does what a tap does, and answers nothing.
func TestOpenOnTheLockScreen(t *testing.T) {
	r := alerts(t)
	r.n.front = false
	r.items(approvalItem("1", "ls"))
	r.n.action("tuios:studio:1", phone.AlertOpen, "")
	if len(r.opened) != 1 || r.opened[0].Item == nil || r.opened[0].Item.ID != "1" || len(r.sent) != 0 {
		t.Errorf("opened %+v, sent %q", r.opened, r.sent)
	}
}

// TestOneTextForBothScreens: iOS shows the same text on a locked and on an open
// screen. The command shows only when the person asked for the full question.
func TestOneTextForBothScreens(t *testing.T) {
	const id = "tuios:studio:1"
	for _, tc := range []struct {
		name string
		rule phone.LockRule
		want string
	}{
		{"by default", phone.LockRule{}, "a1 asks to run a command|Open it to read it and answer.|Reject|Open*"},
		{"full", phone.LockRule{Show: phone.LockFull}, "a1: Run this command?|deploy --token hunter2|Allow once*|Reject|Reject with reason*"},
		{"nothing", phone.LockRule{Show: phone.LockNothing}, ""},
	} {
		r := alerts(t)
		r.n.front = false
		r.n.lock = func() phone.LockRule { return tc.rule }
		r.items(approvalItem("1", "deploy --token hunter2"))
		if got := r.single[id]; got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
		r.items()
		r.n.action(id, "allow", "")
		if got := r.single[id]; !strings.HasPrefix(got, tooLate) {
			t.Errorf("%s: a late answer says %q", tc.name, got)
		}
	}
	r := alerts(t)
	r.n.action(id, "reason", "my secret")
	if got := r.single[id]; got != "Not sent|The request is closed." {
		t.Errorf("a late text says %q", got)
	}
}

// TestAReplyOutlivesItsRequest: another device answers while the words of the
// person are on their way. The request goes, and after a restart the words are
// still there for the person.
func TestAReplyOutlivesItsRequest(t *testing.T) {
	r := alerts(t)
	r.n.front = false
	r.items(approvalItem("1", "ls"))
	r.n.mu.Lock()
	r.n.kept.Replies["tuios:studio:1 x"] = &alert{Machine: "studio", Item: approvalItem("1", "ls"), Text: "use make"}
	r.n.kept.Alerts["tuios:studio:1"].Answered = true
	r.n.saveLocked()
	r.n.mu.Unlock()
	r.items()
	r.start()
	if len(r.kept) != 1 || !strings.HasPrefix(r.kept[0], "use make: The app closed before studio confirmed this text.") {
		t.Fatalf("kept %q", r.kept)
	}
	r.start()
	if len(r.kept) != 1 {
		t.Fatalf("the words came back a second time: %q", r.kept)
	}
}

// TestAReplyIsKeptBeforeItGoes: the words are on the device before the machine
// gets them, and not after it took them.
func TestAReplyIsKeptBeforeItGoes(t *testing.T) {
	r := alerts(t)
	r.n.front = false
	r.items(approvalItem("1", "ls"))
	before := ""
	r.sending = func() {
		data, _ := os.ReadFile(r.n.path)
		before = string(data)
	}
	r.n.action("tuios:studio:1", "reason", "use make")
	r.want("answered")
	if !strings.Contains(before, "use make") {
		t.Errorf("the device had %q as the words went", before)
	}
	if data, _ := os.ReadFile(r.n.path); strings.Contains(string(data), "use make") {
		t.Error("the words stay after the machine took them")
	}
	if len(r.kept) != 0 {
		t.Errorf("kept %q", r.kept)
	}
}
