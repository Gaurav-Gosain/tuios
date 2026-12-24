package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type alertRig struct {
	phone.Backend
	t *testing.T
	n *notifier

	mu     sync.Mutex
	m      phone.Machine
	prompt dc.Prompt
	fail   error
	sent   []string
	tray   map[string]mygo.NotificationOptions
	loud   int
	on     map[string]bool
	looks  string
	opened []phone.Row
	kept   []string
	dir    string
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

func (r *alertRig) show(o mygo.NotificationOptions) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tray[o.ID] = o
	if !o.Silent && o.Level == mygo.NotificationTimeSensitive {
		r.loud++
	}
	return nil
}

func (r *alertRig) close(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.tray, id)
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
	r.n = newNotifier(r, r, r, r.dir, func() bool { return true })
	r.n.retry = time.Millisecond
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
	var got []string
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if got = r.shown(); slices.Equal(got, want) {
			return
		}
	}
	r.t.Fatalf("%s:\n got %q\nwant %q", what, got, want)
}

func (r *alertRig) link(up bool) {
	r.mu.Lock()
	r.m.State.Up = up
	r.mu.Unlock()
	r.n.sync()
}

func alerts(t *testing.T) *alertRig {
	t.Helper()
	r := &alertRig{t: t, dir: t.TempDir(), tray: map[string]mygo.NotificationOptions{}, on: map[string]bool{},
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

// TestOnlyTheRequestOnTheScreenIsQuiet: the person reads agent 1 while agent 2
// asks a question. Agent 2 gets one notification and agent 1 none. A tap opens
// agent 2. An answer from another place removes the notification.
func TestOnlyTheRequestOnTheScreenIsQuiet(t *testing.T) {
	r := alerts(t)
	r.prompt = dc.Prompt{Found: true, PromptID: "p2", Message: "Which port?", Actions: []string{"choose", "text"},
		Options: []dc.PromptOption{{N: 1, Label: "80"}, {N: 2, Label: "443"}, {N: 3, Label: "Write-in"}}}
	one, two := approvalItem("1", "ls"), questionItem("2")
	r.items(one, two)
	r.want("before a frame shows the requests")
	r.on = map[string]bool{"1": true, "2": false}
	r.n.sync()
	r.want("agent 2 asks", "2|a2 asks|Which port?|80|443|Answer")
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
	r.want("answered from another place")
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
	r.want("in the background", "1|a1: Allow Bash?|ls|Allow once"+reject)
	if r.loud != 0 {
		t.Fatal("a request the person saw makes a sound")
	}
	r.n.setFront(true)
	r.want("on the screen again")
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
	r.want("a risky approval", "1|a1: Allow Bash?|rm -rf build\nThis matches a risk rule: delete. Open tuios to allow it."+reject)
	if r.loud != 1 {
		t.Fatalf("%d sounds", r.loud)
	}
	r.n.action("tuios:studio:1", "allow", "")
	time.Sleep(20 * time.Millisecond)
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
	r.want("no Allow", "1|a1: Allow Bash?|rm -rf build\nOpen tuios to see all of it and allow it."+reject,
		"2|a2: Allow Bash?|rm -rf build\nOpen tuios to see the change and allow it."+reject)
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
	r.on = map[string]bool{"1": false}
	r.items(approvalItem("1", "ls"))
	r.want("shown", "1|a1: Allow Bash?|ls|Allow once"+reject)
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
	r.on = map[string]bool{"1": false}
	r.items(approvalItem("1", "ls"))
	r.fail = &dc.AnsweredError{Answer: dc.DecideOnce}
	r.n.action("tuios:studio:1", "reason", "use make")
	r.want("refused", "1|a1|Another device answered first: allowed once. Your text is in the Inbox.")
	if len(r.kept) != 1 || len(r.sent) != 1 {
		t.Fatalf("sent %q, kept %q", r.sent, r.kept)
	}
}

// TestARestartKeepsTheNotifications: after the app starts again it still
// removes a notification that another place answered, and keeps the text of an
// answer that it could not finish.
func TestARestartKeepsTheNotifications(t *testing.T) {
	r := alerts(t)
	r.on = map[string]bool{"1": false, "2": false}
	r.items(approvalItem("1", "ls"), approvalItem("2", "pwd"))
	r.want("two", "1|a1: Allow Bash?|ls|Allow once"+reject, "2|a2: Allow Bash?|pwd|Allow once"+reject)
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
		"no answer from tuios": {pane, dc.Prompt{}, "a1: Allow this action?|Run ls?\nOpen the pane to answer.", map[string]string{"allow": ""}},
		"long":                 {long, dc.Prompt{}, "a1: Allow Bash?|" + strings.Repeat("x", 200) + "\nOpen tuios to see all of it and allow it." + reject, map[string]string{"allow": ""}},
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
