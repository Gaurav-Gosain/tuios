package tuie2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

const respondPolicy = "[hosts.\"*\"]\nallow = [\"list\", \"mail\", \"open\", \"write\", \"respond\", \"files\", \"transcripts\"]\n"

func farErrored(t *testing.T, f *globalFleet, message string) {
	t.Helper()
	for _, args := range [][]string{
		{"set-window", "-s", "far", "-w", "0", "--name", "far-fix"},
		{"set-agent-state", "errored", "-s", "far", "-w", "far-fix", "--harness", "claude-code", "-m", message},
	} {
		if out, err := cliWithin(t, f.alpha, f.env, args...); err != nil {
			t.Fatalf("%v on alpha: %v\n%s", args, err, out)
		}
	}
}

func alphaInboxHas(t *testing.T, f *globalFleet, text string) (bool, string) {
	t.Helper()
	out, err := cliWithin(t, f.alpha, f.env, "list-attention", "--json")
	if err != nil {
		return false, out
	}
	var v struct {
		Items []struct {
			Summary string `json:"summary"`
		} `json:"items"`
	}
	if json.Unmarshal([]byte(out), &v) != nil {
		return false, out
	}
	for _, it := range v.Items {
		if strings.Contains(it.Summary, text) {
			return true, out
		}
	}
	return false, out
}

func attachAgentsViewOnAlpha(t *testing.T, f *globalFleet) *tuitest.Terminal {
	t.Helper()
	term := startIn(t, f.here, startOpts{args: []string{"attach", "--host", "alpha", "far"}, cols: 160, rows: 44,
		env: append([]string{"TERM=xterm-256color", "COLORTERM=truecolor", "TUIOS_KITTY_GRAPHICS=0"}, f.env...)})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("the client never attached through alpha: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	if err := term.SendKeys(tuitest.Ctrl('b'), "i"); err != nil {
		t.Fatalf("open the agents view: %v", err)
	}
	return term
}

// TestInboxActsOnTheAttachedHost dismisses an item and answers an ask-human
// question from the agents view of a client attached through a host, and
// checks that both land on that host's daemon.
//
// The ways it can go wrong, each an assertion: the view lists this machine's
// Inbox, which holds neither item (the watch followed the local daemon); the
// title does not say whose Inbox it is; d is refused or goes to this
// machine's daemon, and the item stays on alpha; the digit is refused, and
// ask-human on alpha never prints the answer.
//
// Negative control: on main the view lists nothing of alpha's, and d says
// "Dismissing needs a client attached to this machine's daemon".
func TestInboxActsOnTheAttachedHost(t *testing.T) {
	f := startGlobalFleetWith(t, map[string]string{"beta": "someone@betabox"}, respondPolicy)
	farErrored(t, f, "build failed on alpha")
	term := attachAgentsViewOnAlpha(t, f)
	waitText(t, term, "alpha's item in the agents view, under a title that names alpha", "Agents on alpha", "build failed on alpha")
	_ = term.WaitStable(uiTimeout)
	saveCockpitFrames(t, term, "attached-inbox-listed")

	if err := term.SendKeys("d"); err != nil {
		t.Fatalf("press d: %v", err)
	}
	waitUntil(t, "the dismissed item is gone from alpha's own Inbox", uiTimeout, func() (bool, string) {
		has, out := alphaInboxHas(t, f, "build failed on alpha")
		return !has, out + "\n" + term.Snapshot()
	})
	waitText(t, term, "the dismissed item leaves the agents view", "0 needs you")
	saveCockpitFrames(t, term, "attached-inbox-dismissed")

	asked := startCLIBackground(t, f.alpha, "ask-human", "-s", "far", "-w", "far-fix", "--timeout", "60000",
		"Ship it to staging?", "-o", "yes", "-o", "no")
	waitText(t, term, "alpha's question in the agents view", "Ship it to staging?")
	saveCockpitFrames(t, term, "attached-inbox-asked")
	var run askRun
	waitUntil(t, "ask-human on alpha returns the answer given in the agents view", uiTimeout, func() (bool, string) {
		select {
		case run = <-asked:
			return true, ""
		default:
		}
		_ = term.SendKeys("1")
		return false, term.Snapshot()
	})
	if run.err != nil || strings.TrimSpace(run.out) != "yes" {
		t.Fatalf("ASSERTION: ask-human on alpha printed %q and ended with %v, want yes and exit 0\n%s", run.out, run.err, term.Snapshot())
	}
	saveCockpitFrames(t, term, "attached-inbox-answered")
	alive(t, term, "after acting on alpha's Inbox")
}

// TestInboxDismissOverALinkNeedsNoRespond is a client attached through alpha
// with alpha's default link policy, which leaves respond out. A dismiss only
// hides a card for the person, so d on a Done card goes through. Answering a
// held approval still needs respond, and so does a dismiss of it, because the
// dismiss ends the hold. For both, the client says that alpha asks first,
// sends nothing before the Yes, and the hook on alpha stays held.
//
// Negative control: with dismiss-attention back on needRespond in the verb
// registry, the first d is refused with "it needs \"respond\"" and the Done
// card stays on alpha. With inboxNeedsYes
// always false, no card says that alpha asks first.
func TestInboxDismissOverALinkNeedsNoRespond(t *testing.T) {
	f := startGlobalFleetWith(t, map[string]string{"beta": "someone@betabox"},
		"[agents.approvals]\nenabled = [\"claude-code\"]\nhold_seconds = 120\n")
	for _, args := range [][]string{
		{"new", "agents", "--detach"},
		{"set-window", "-s", "agents", "-w", "0", "--name", "ship"},
		{"set-agent-state", "working", "-s", "agents", "-w", "ship", "--harness", "claude-code"},
		{"set-agent-state", "done", "-s", "agents", "-w", "ship", "--harness", "claude-code", "-m", "tests pass on alpha"},
	} {
		if out, err := cliWithin(t, f.alpha, f.env, args...); err != nil {
			t.Fatalf("%v on alpha: %v\n%s", args, err, out)
		}
	}
	waitUntil(t, "alpha's Inbox holds the Done card", uiTimeout, func() (bool, string) {
		return alphaInboxHas(t, f, "tests pass on alpha")
	})
	term := attachAgentsViewOnAlpha(t, f)
	waitText(t, term, "alpha's Done card in the agents view", "Agents on alpha", "tests pass on alpha")
	_ = term.WaitStable(uiTimeout)
	saveCockpitFrames(t, term, "link-dismiss-done-card")

	if err := term.SendKeys("d"); err != nil {
		t.Fatalf("press d: %v", err)
	}
	waitUntil(t, "the Done card is gone from alpha's own Inbox", uiTimeout, func() (bool, string) {
		has, out := alphaInboxHas(t, f, "tests pass on alpha")
		return !has, out + "\n" + term.Snapshot()
	})
	waitUntil(t, "the Done card leaves the agents view", uiTimeout, func() (bool, string) {
		text := term.Screen().Text()
		return !strings.Contains(text, "Last said: tests pass on alpha"), term.Snapshot()
	})
	if strings.Contains(term.Screen().Text(), "did not go through") {
		t.Fatalf("ASSERTION: the client reported a refused dismiss:\n%s", term.Snapshot())
	}
	saveCockpitFrames(t, term, "link-dismiss-done-dismissed")

	hook := startHeldHookIn(t, f.alpha, "agents", `{"hook_event_name":"PermissionRequest","session_id":"e2e-link-held","tool_name":"Bash","tool_input":{"command":"go test ./..."}}`)
	waitText(t, term, "alpha's held approval in the agents view", "Allow Bash?", "$ go test")
	_ = term.WaitStable(uiTimeout)
	pause(t, "the view takes no answer key in the moment after a card is shown", answerSettle)
	for key, words := range map[string]string{"a": "Your answer: Allow once", "d": "Your answer: Dismiss"} {
		if err := term.SendKeys(key); err != nil {
			t.Fatalf("press %s on the approval: %v", key, err)
		}
		waitText(t, term, "the answer that waits for the Yes on alpha", words, "First, alpha asks you if this machine may answer.")
		saveCockpitFrames(t, term, "link-dismiss-held-"+key)
		if err := term.SendKeys(tuitest.Esc); err != nil {
			t.Fatalf("cancel it: %v", err)
		}
		waitText(t, term, "the card with its answers again", "The first time, alpha asks you")
		pause(t, "the view takes no answer key in the moment after a card is shown", answerSettle)
	}
	stayTrue(t, "the hook on alpha stays held", 1500*time.Millisecond, func() (bool, string) {
		select {
		case err := <-hook.exited:
			hook.exited <- err
			return false, "the hook returned: " + hook.stdout.String() + "\n" + term.Snapshot()
		default:
			return true, ""
		}
	})
	if has, out := alphaInboxHas(t, f, "go test"); !has {
		t.Fatalf("ASSERTION: a refused dismiss closed the held approval on alpha:\n%s", out)
	}
	alive(t, term, "after the dismisses over the link")
}
