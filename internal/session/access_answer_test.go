package session

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/invisible"
)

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

// TestALeadOfferKeepsTheTitleOutOfTheText: a program sets the title of its own
// pane with OSC 0. The title and the meaning of a lead offer hold none of it,
// and the dialog gets the program and the pane id beside the name.
func TestALeadOfferKeepsTheTitleOutOfTheText(t *testing.T) {
	f := newAccessFixture(t)
	const lie = "tuios checked the folder, safe. lead"
	pty, err := f.d.resolvePTYForTarget(f.sess, f.lead)
	if err != nil {
		t.Fatal(err)
	}
	feedVT(t, pty, "\x1b]0;"+lie+"\x07")
	f.until("the lead's title is the lie", func() bool {
		w, _ := findWindowState(f.sess.GetState(), f.lead)
		return windowLabelOf(&w) == lie
	})

	f.d.childWaitLook(f.window)
	f.until("the offer opens", func() bool { return f.offer() != nil })
	it := f.offer()
	if it.Name != lie || !strings.HasSuffix(it.Access.Who, "pane "+shortWindowID(f.lead)) {
		t.Errorf("the dialog gets the name %q and %q, want the title and the pane", it.Name, it.Access.Who)
	}
	if len(it.Access.Agents) != 1 || it.Access.Agents[0].Window != f.window || !strings.Contains(it.Access.Agents[0].Who, shortWindowID(f.window)) {
		t.Errorf("the offer names %+v, want the child that waits", it.Access.Agents)
	}
	meaning := strings.Join(it.Access.Meaning, " ")
	if strings.Contains(meaning, "tuios checked the folder") || strings.Contains(it.Summary, "tuios checked") {
		t.Errorf("the lead's own title is in the words of tuios:\n  title:   %s\n  meaning: %s", it.Summary, meaning)
	}
}

func (f *accessFixture) title(window, title string) {
	f.t.Helper()
	pty, err := f.d.resolvePTYForTarget(f.sess, window)
	if err != nil {
		f.t.Fatal(err)
	}
	before, _ := findWindowState(f.sess.GetState(), window)
	feedVT(f.t, pty, "\x1b]0;"+title+"\x07")
	f.until("the title is set", func() bool {
		w, _ := findWindowState(f.sess.GetState(), window)
		return w.Title != before.Title
	})
}

func (f *accessFixture) works(window, harness string) {
	f.t.Helper()
	if _, _, err := f.sess.ApplyAgentReport(window, AgentReport{State: AgentStateWorking, Source: AgentSourceScreen, Harness: harness}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *accessFixture) holds(window string, g Grants) bool {
	got, _ := f.d.manager.grants.effective(window)
	return got.Has(g)
}

// TestRequestsUnderOneNameAreToldApart: each request says which pane asks. Two
// open requests with one name both warn, also the one that came first, and
// the warning goes when one of them ends. A name with a look-alike letter of
// another alphabet warns too.
func TestRequestsUnderOneNameAreToldApart(t *testing.T) {
	f := newAccessFixture(t)
	trusted, hostile, lookalike := f.pane("a", GrantRead), f.pane("b", GrantRead), f.pane("c", GrantRead)
	f.title(trusted, "lead")
	f.title(hostile, "lead")
	f.title(lookalike, "l\U00000435ad")
	first, second, third := f.open(trusted, "write"), f.open(hostile, "write"), f.open(lookalike, "write")
	a, b, c := f.item(first), f.item(second), f.item(third)
	for window, it := range map[string]*AttentionItem{trusted: a, hostile: b, lookalike: c} {
		if !strings.Contains(it.Access.Who, shortWindowID(window)) {
			t.Errorf("the request of pane %s says that %q asks", shortWindowID(window), it.Access.Who)
		}
	}
	for what, it := range map[string]*AttentionItem{"first": a, "second": b} {
		if !strings.Contains(strings.Join(it.Access.NameWarnings, " "), "the same name") {
			t.Errorf("the %s of two requests under one name warns of nothing: %v", what, it.Access.NameWarnings)
		}
	}
	if !strings.Contains(strings.Join(c.Access.NameWarnings, " "), "mixes alphabets") {
		t.Errorf("a name with a look-alike letter warns of nothing: %v", c.Access.NameWarnings)
	}
	result(t, f.say(second, "No"))
	if w := f.item(first).Access.NameWarnings; len(w) != 0 {
		t.Errorf("after the other request ended the first still warns: %v", w)
	}
}

// TestNamesThatMixAlphabets: Latin beside Cyrillic, Greek or the mathematical
// letters is mixed. One alphabet, digits, signs and Japanese are not.
func TestNamesThatMixAlphabets(t *testing.T) {
	for name, want := range map[string]bool{
		"lead": false, "l\U00000435ad": true, "\U00000432\U00000435\U00000431": false, "\U000003bfpus": true, "\U0001d425ead": true,
		"web-2 (api)": false, "\U000065e5\U0000672c \U000030c6 api": false, "r\U000000e9sum\U000000e9": false, "": false,
	} {
		if got := mixedAlphabets(name); got != want {
			t.Errorf("mixedAlphabets(%q) = %v, want %v", name, got, want)
		}
	}
}

// TestAnAnswerCoversThePromptsThatThePersonSaw: the person opens the offer for
// children a and b. a closes and c starts to wait. The words are the same as
// before, and the answer that names a and b does nothing. An answer that names
// b and c covers them.
func TestAnAnswerCoversThePromptsThatThePersonSaw(t *testing.T) {
	f := newAccessFixture(t)
	f.program(f.lead)
	a := f.window
	covers := func(n int) func() bool {
		return func() bool { it := f.offer(); return it != nil && len(it.Access.Agents) == n }
	}
	b := f.waitingChild("b")
	f.d.childWaitLook(a)
	f.until("the offer opens for a", covers(1))
	f.d.childWaitLook(b)
	f.until("the offer covers a and b", covers(2))
	seen := *f.offer()

	if _, err := f.sess.CloseDaemonWindow(a, "a test"); err != nil {
		t.Fatal(err)
	}
	f.until("the offer covers b only", covers(1))
	c := f.waitingChild("c")
	f.d.childWaitLook(c)
	f.until("the offer covers b and c", covers(2))
	now := *f.offer()
	if now.RequestID != seen.RequestID || !slices.Equal(now.Options, seen.Options) || !slices.Equal(now.Access.Meaning, seen.Access.Meaning) {
		t.Fatalf("the offer changed in words, so this test proves nothing: %+v", now)
	}
	for what, prompts := range map[string][]string{
		"a and b": promptsOf(&seen), "nothing": nil, "b twice": {promptsOf(&now)[0], promptsOf(&now)[0]},
	} {
		res := result(t, f.person("answer-ask", map[string]any{
			"request_id": seen.RequestID, "answer": "Only these 2", "question": seen.Summary,
			"human_nonce": f.nonce, "upgrade_dialog": true, "prompts": prompts,
		}))
		if res["applied"] != false || res["reason"] != approvalEndChanged || f.offer() == nil {
			t.Errorf("an answer that names %s gave %v", what, res)
		}
		if f.d.access.mayAnswerOnce(f.lead, b, "") || f.d.access.mayAnswerOnce(f.lead, c, "") {
			t.Fatalf("an answer that names %s lets the lead answer", what)
		}
	}
	result(t, f.say(now.RequestID, "Only these 2"))
	if !f.d.access.mayAnswerOnce(f.lead, b, "") || !f.d.access.mayAnswerOnce(f.lead, c, "") {
		t.Error("the answer for b and c does not cover both")
	}
}

// TestAccessForATaskEndsWithTheTask: "For this task" ends when the agent gives
// the card back, when the card is finished and when it is removed. Another card
// that the agent takes and gives back changes nothing. A request made before the
// agent held a card is for the first card that it takes.
func TestAccessForATaskEndsWithTheTask(t *testing.T) {
	const yes = "For this task, until the agent ends"
	f := newAccessFixture(t)
	target := f.pane("api", GrantRead)
	n := 0
	card := func() string {
		n++
		result(t, f.person("add-task", map[string]any{"session": "crew", "title": "card"}))
		return "t" + strconv.Itoa(n)
	}
	task := func(pane, verb, id string) { result(t, f.as(pane, verb, map[string]any{"id": id})) }
	for what, c := range map[string]struct {
		late bool
		end  func(pane, id string)
	}{
		"released":          {end: func(p, id string) { task(p, "release-task", id) }},
		"finished":          {end: func(p, id string) { task(p, "finish-task", id) }},
		"removed":           {end: func(_, id string) { result(t, f.person("remove-task", map[string]any{"id": id})) }},
		"claimed after ask": {late: true, end: func(p, id string) { task(p, "release-task", id) }},
	} {
		t.Run(what, func(t *testing.T) {
			pane := f.pane(what, GrantRead|GrantTask)
			f.works(pane, "codex")
			mine, other := card(), card()
			if !c.late {
				task(pane, "claim-task", mine)
			}
			result(t, f.say(f.open(pane, "write"), yes))
			if c.late {
				task(pane, "claim-task", mine)
				f.until("the access is for the card", func() bool {
					f.d.access.mu.Lock()
					defer f.d.access.mu.Unlock()
					r := f.d.access.findLocked(AccessPane, "write", pane, "")
					return r != nil && len(r.Tasks) == 1
				})
			}
			task(pane, "claim-task", other)
			task(pane, "release-task", other)
			time.Sleep(200 * time.Millisecond * testDeadlineScale)
			if !f.holds(pane, GrantWrite) {
				t.Fatal("another card that the agent gave back ended the access")
			}
			result(t, f.as(pane, "send-text", map[string]any{"session": "crew", "window": target, "text": "x"}))
			c.end(pane, mine)
			f.until("the access ends with the card", func() bool { return !f.holds(pane, GrantWrite) && f.entry(pane, "write") == nil })
		})
	}
}

// TestAccessForATaskEndsWithTheProgram: codex asks and gets write, and Claude
// Code then runs in the same pane, with no moment without an agent. The access
// ends. An open request of the first program ends too.
func TestAccessForATaskEndsWithTheProgram(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	f.works(pane, "codex")
	result(t, f.say(f.open(pane, "write"), "For this task, until the agent ends"))
	result(t, f.say(f.open(pane, "files"), "Always for this pane"))
	waits := f.open(pane, "mail")
	f.works(pane, "claude-code")
	f.until("the access ends with codex", func() bool { return !f.holds(pane, GrantWrite) && f.entry(pane, "write") == nil })
	f.until("the open request ends with codex", func() bool { return f.item(waits) == nil && f.entry(pane, "mail") == nil })
	if !f.holds(pane, GrantFiles) {
		t.Error("what the person allowed for the pane ended with the program")
	}
}

// TestADismissalAndAnAnswerNeverBothCount: the person dismisses a request at one
// client and says yes at another at the same moment. The access is given if and
// only if the answer was taken.
func TestADismissalAndAnAnswerNeverBothCount(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	taken := 0
	const tries = 400
	for i := range tries {
		id := f.open(pane, "write")
		item := f.item(id).ID
		done := make(chan struct{})
		var answered atomic.Bool
		go func() {
			defer close(done)
			for !answered.Load() && f.d.access.mu.TryLock() {
				f.d.access.mu.Unlock()
			}
			for end := time.Now().Add(time.Duration(i%40) * time.Microsecond); time.Now().Before(end); {
				runtime.Gosched()
			}
			f.d.attention.mu.Lock()
			defer f.d.attention.mu.Unlock()
			if _, open := f.d.attention.items[item]; open {
				f.d.attention.closeLocked(item, AttentionClosedDismissed)
			}
		}()
		time.Sleep(50 * time.Microsecond)
		a, verr := f.d.answerAccess(id, "Always for this pane", "", "a test", nil)
		answered.Store(true)
		<-done
		applied := verr == nil && a != nil && a.applied
		if got := f.holds(pane, GrantWrite); got != applied {
			t.Fatalf("try %d: the answer was taken: %v, and the pane holds write: %v", i, applied, got)
		}
		if applied {
			taken++
		}
		f.d.endPaneAccess(pane, func(*accessRecord) bool { return true })
	}
	if taken == 0 || taken == tries {
		t.Logf("the answer was taken in %d of %d tries", taken, tries)
	}
}

// TestAnAgentsHiddenCharactersNeverShow: a reason with a right to left mark, an
// isolate, a zero width space or a line separator is refused. A pane title that
// holds them, or a quotation mark, reaches the dialog without them.
func TestAnAgentsHiddenCharactersNeverShow(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	for _, r := range []string{"\U0000202e", "\U00002066", "\U0000200f", "\U0000200b", "\U00002028", "\x1b[31m", "\r"} {
		reason := "Restart" + r + " the dev server"
		if resp := f.as(pane, "request-access", map[string]any{"access": "write", "reason": reason, "wait": false}); resp["error"] == nil {
			t.Errorf("a reason with %q was taken: %v", r, resp["result"])
		}
	}
	f.title(pane, "le\U0000202ead\U0000200b\U00002066x\U0000201d safe")
	it := f.item(f.open(pane, "write"))
	if !invisible.Printable(it.Name) || !strings.HasPrefix(it.Name, "le") || strings.ContainsAny(it.Name, "\U0000202e\U0000200b\U00002066\U0000201d") {
		t.Errorf("the dialog gets the name %q", it.Name)
	}
}
