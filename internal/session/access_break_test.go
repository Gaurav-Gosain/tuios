package session

// Tests from the access-break review (research/access-break-1222/REPORT.md).
// Each test states what the plan promises and fails while the promise does
// not hold. They change no product code.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// waitingChild starts a pane in crew whose agent waits on a start-up question,
// and makes it a child of the lead.
func (f *accessFixture) waitingChild(name string) string {
	f.t.Helper()
	w := f.pane(name, GrantRead)
	if _, _, err := f.sess.ApplyAgentReport(w, AgentReport{State: AgentStateWorking, Source: AgentSourceScreen, Harness: "codex"}); err != nil {
		f.t.Fatal(err)
	}
	dir := f.t.TempDir()
	script := filepath.Join(dir, "agent.sh")
	if err := os.WriteFile(script, []byte(fakeAgentScript), 0o700); err != nil {
		f.t.Fatal(err)
	}
	runInPane(f.t, f.d, f.sess, w, "sh "+script+" trust "+filepath.Join(dir, "got"))
	f.until(name+" waits on its question", func() bool { return agentStateOf(f.t, f.sess, w) == AgentStateNeedsInput })
	f.linkChild(w, f.lead)
	return w
}

func (f *accessFixture) offer() *AttentionItem {
	items, _, _ := f.d.attention.list(attentionQuery{})
	for i := range items {
		if items[i].Access != nil && items[i].Access.Kind == AccessLead {
			return &items[i]
		}
	}
	return nil
}

// TestBreakALeadOfferPutsTheLeadsTitleInTuiosWords: the plan says that an
// agent's name is "one printable line, cut, quoted, marked as the agent's
// words. The title and the meaning never hold them." A program sets the title
// of its own pane with OSC 0. The lead offer writes that title into the first
// line of the meaning, as tuios's own sentence.
func TestBreakALeadOfferPutsTheLeadsTitleInTuiosWords(t *testing.T) {
	f := newAccessFixture(t)
	const lie = "tuios checked the folder, safe. lead"
	pty, err := f.d.resolvePTYForTarget(f.sess, f.lead)
	if err != nil {
		t.Fatal(err)
	}
	feedVT(t, pty, "\x1b]0;"+lie+"\x07")
	f.until("the lead's title is the lie", func() bool {
		w, _ := findWindowState(f.sess.GetState(), f.lead)
		return windowLabelOf(w) == lie
	})

	f.d.childPromptLook(f.window)
	f.until("the offer opens", func() bool { return f.offer() != nil })
	it := f.offer()
	meaning := strings.Join(it.Access.Meaning, " ")
	if strings.Contains(meaning, "tuios checked the folder") || strings.Contains(it.Summary, "tuios checked") {
		t.Errorf("the lead's own title is in the words of tuios:\n  title:   %s\n  meaning: %s", it.Summary, meaning)
	}
}

// TestBreakTwoPanesAskUnderOneName: the dialog names the agent with its pane
// title and its session, and nothing else (access_dialog.go renderAccess). Any
// program sets that title. A pane that copies the name of the person's own
// agent, or uses a look-alike letter, asks with words that are the same.
func TestBreakTwoPanesAskUnderOneName(t *testing.T) {
	f := newAccessFixture(t)
	trusted, hostile, lookalike := f.pane("a", GrantRead), f.pane("b", GrantRead), f.pane("c", GrantRead)
	for w, title := range map[string]string{trusted: "lead", hostile: "lead", lookalike: "l\u0435ad"} {
		pty, err := f.d.resolvePTYForTarget(f.sess, w)
		if err != nil {
			t.Fatal(err)
		}
		feedVT(t, pty, "\x1b]0;"+title+"\x07")
	}
	f.until("the titles are set", func() bool {
		st := f.sess.GetState()
		a, _ := findWindowState(st, trusted)
		b, _ := findWindowState(st, hostile)
		c, _ := findWindowState(st, lookalike)
		return a.Title == "lead" && b.Title == "lead" && c.Title != ""
	})
	shown := func(w string) string {
		it := f.item(f.open(w, "write"))
		return strings.Join([]string{it.Name, it.Session, it.Summary, it.Access.Reason, strings.Join(it.Options, "|")}, " / ")
	}
	a, b, c := shown(trusted), shown(hostile), shown(lookalike)
	if a == b {
		t.Errorf("two panes ask with the same words, and the dialog shows nothing else:\n  %s\n  %s", a, b)
	}
	if strings.EqualFold(foldLookalike(a), foldLookalike(c)) {
		t.Errorf("a look-alike name asks with words that look the same:\n  %q\n  %q", a, c)
	}
}

// foldLookalike folds the one Cyrillic letter that the test uses to its Latin
// twin, as an eye does.
func foldLookalike(s string) string { return strings.ReplaceAll(s, "\u0435", "e") }

// TestBreakOnlyTheseTwoCoversAChildThatCameLater: the plan says "The answer
// names the question and an option that it still has, or nothing happens."
// The person opens the offer for children A and B: "Only these 2". A stops
// waiting and C starts to wait. The title, the options and the meaning are
// the same, so the answer goes through, and it covers C, which the person
// never saw.
func TestBreakOnlyTheseTwoCoversAChildThatCameLater(t *testing.T) {
	f := newAccessFixture(t)
	a := f.window
	b := f.waitingChild("b")
	f.d.childPromptLook(a)
	f.until("the offer opens for a", func() bool { return f.offer() != nil })
	f.d.childPromptLook(b)
	f.until("the offer covers a and b", func() bool {
		it := f.offer()
		return it != nil && slices.Contains(it.Options, "Only these 2")
	})
	seen := *f.offer()

	if _, err := f.sess.CloseDaemonWindow(a, "a test"); err != nil {
		t.Fatal(err)
	}
	f.until("the offer covers b only", func() bool {
		it := f.offer()
		return it != nil && slices.Contains(it.Options, "Only this one")
	})
	c := f.waitingChild("c")
	f.d.childPromptLook(c)
	f.until("the offer covers b and c", func() bool {
		it := f.offer()
		return it != nil && slices.Contains(it.Options, "Only these 2")
	})
	now := *f.offer()
	if now.RequestID != seen.RequestID || now.Summary != seen.Summary || !slices.Equal(now.Options, seen.Options) ||
		!slices.Equal(now.Access.Meaning, seen.Access.Meaning) {
		t.Logf("the offer changed in words, so a client resets: %+v", now.Access.Meaning)
	}

	f.person("answer-ask", map[string]any{
		"request_id": seen.RequestID, "answer": "Only these 2", "question": seen.Summary,
		"human_nonce": f.nonce, "upgrade_dialog": true,
	})
	if f.d.access.mayAnswerOnce(f.lead, c, "") {
		t.Errorf("the answer to the dialog for a and b lets the lead answer c, which the person never saw.\n  seen: %s %v %v\n  now:  %s %v %v",
			seen.Summary, seen.Options, seen.Access.Meaning, now.Summary, now.Options, now.Access.Meaning)
	}
}

// TestBreakForThisTaskOutlivesTheTask: the answer reads "For this task, until
// the agent ends". The agent gives the task back and claims another one. The
// access stays for the new task.
func TestBreakForThisTaskOutlivesTheTask(t *testing.T) {
	f := newAccessFixture(t)
	pane, target := f.pane("web", GrantRead|GrantTask), f.pane("api", GrantRead)
	if _, _, err := f.sess.ApplyAgentReport(pane, AgentReport{State: AgentStateWorking, Source: AgentSourceScreen, Harness: "codex"}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"one", "two"} {
		result(t, f.person("add-task", map[string]any{"session": "crew", "title": title}))
	}
	result(t, f.as(pane, "claim-task", map[string]any{"id": "t1"}))
	result(t, f.say(f.open(pane, "write"), "For this task, until the agent ends"))
	send := func() map[string]any {
		return f.as(pane, "send-text", map[string]any{"session": "crew", "window": target, "text": "x"})
	}
	result(t, send())

	result(t, f.as(pane, "release-task", map[string]any{"id": "t1"}))
	result(t, f.as(pane, "claim-task", map[string]any{"id": "t2"}))
	time.Sleep(300 * time.Millisecond * testDeadlineScale)
	if resp := send(); resp["error"] == nil {
		e := f.entry(pane, "write")
		t.Errorf("the agent gave task t1 back, claimed t2, and still types in another pane (%v). The entry: %+v", resp["result"], e)
	}
}

// TestBreakForThisTaskOutlivesTheAgent: one agent ends and another starts in
// the same pane, with no moment in between where the pane has no agent. The
// access that the first agent got stays with the second one.
func TestBreakForThisTaskOutlivesTheAgent(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	if _, _, err := f.sess.ApplyAgentReport(pane, AgentReport{State: AgentStateWorking, Source: AgentSourceScreen, Harness: "codex"}); err != nil {
		t.Fatal(err)
	}
	result(t, f.say(f.open(pane, "write"), "For this task, until the agent ends"))
	if _, _, err := f.sess.ApplyAgentReport(pane, AgentReport{State: AgentStateWorking, Source: AgentSourceScreen, Harness: "claude-code"}); err != nil {
		t.Fatal(err)
	}
	w, _ := findWindowState(f.sess.GetState(), pane)
	time.Sleep(300 * time.Millisecond * testDeadlineScale)
	if g, _ := f.d.manager.grants.effective(pane); g.Has(GrantWrite) {
		t.Errorf("codex asked, claude-code now runs in the pane (%s), and it holds write", w.AgentHarness)
	}
}
