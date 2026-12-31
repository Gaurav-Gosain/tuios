package session

import (
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type leadFixture struct {
	*blockedAgent
	t    *testing.T
	peer atomic.Pointer[string]
	lead string
}

func newLeadFixture(t *testing.T, harnessID, mode string, setup ...func(*Daemon)) *leadFixture {
	t.Helper()
	d, sp := startTestDaemon(t)
	for _, set := range setup {
		set(d)
	}
	f := &leadFixture{t: t}
	d.setApprovalPeer(func(*connState) (bool, string) {
		if w := f.peer.Load(); w != nil {
			return true, *w
		}
		return false, ""
	})
	f.blockedAgent = startBlockedAgent(t, d, sp, "crew", harnessID, mode)
	f.lead = f.other
	all := GrantAdmin | GrantRespond
	d.manager.grants.set(f.lead, &all)
	f.linkChild(f.window, f.lead)
	return f
}

func (f *leadFixture) linkChild(child, parent string) {
	ref := PaneRef{Session: "crew", Window: parent}
	f.sess.setAgentParent(child, &agentParent{ref: ref, link: AgentLink{Root: ref, Depth: 1}})
}

func (f *leadFixture) as(window, verb string, params map[string]any) map[string]any {
	f.t.Helper()
	f.peer.Store(&window)
	defer f.peer.Store(nil)
	return callVerb(f.t, dialVerb(f.t, f.sp), verb, params)
}

func (f *leadFixture) person(verb string, params map[string]any) map[string]any {
	f.t.Helper()
	f.peer.Store(nil)
	return callVerb(f.t, dialVerb(f.t, f.sp), verb, params)
}

func (f *leadFixture) let(kinds ...string) {
	f.t.Helper()
	result(f.t, f.person("set-lead-answers", map[string]any{"session": "crew", "window": f.lead, "allow": kinds}))
}

func (f *leadFixture) leadIs(state AgentState) {
	f.t.Helper()
	r := AgentReport{State: state, Source: AgentSourceReport, Harness: "claude-code"}
	if state == AgentStateNeedsInput {
		r.Kind, r.Message = "approval", "Bash: ls"
	}
	if _, _, err := f.sess.ApplyAgentReport(f.lead, r); err != nil {
		f.t.Fatal(err)
	}
	eventually(f.t, "the lead has its state", 5*time.Second*testDeadlineScale, func() bool {
		w, _ := f.d.windowOf(f.lead)
		return w.AgentState == state
	})
}

func (f *leadFixture) promptID() string {
	f.t.Helper()
	id, _ := result(f.t, f.person("peek-prompt", map[string]any{"session": "crew", "window": f.window}))["prompt_id"].(string)
	if id == "" {
		f.t.Fatal("the child's prompt has no prompt_id")
	}
	return id
}

func (f *leadFixture) answer(caller, action, id string) map[string]any {
	f.t.Helper()
	p := map[string]any{"session": "crew", "window": f.window, "action": action}
	if id != "" {
		p["prompt_id"] = id
	}
	return f.as(caller, "respond", p)
}

func (f *leadFixture) refused(what string, resp map[string]any, code string, says ...string) {
	f.t.Helper()
	if got := errCode(f.t, resp); got != code {
		f.t.Errorf("%s answered %s, want %s: %v", what, got, code, resp)
		return
	}
	text := jsonParams(resp)
	for _, s := range says {
		if !strings.Contains(text, s) {
			f.t.Errorf("%s does not say %q: %s", what, s, text)
		}
	}
	if got := f.received(); got != "" {
		f.t.Fatalf("%s was refused, and the child still read %q", what, got)
	}
}

// TestOnlyThePersonLetsALeadAnswer: the setting is off, and a pane with every
// grant sets it neither for itself nor for another pane, by any verb.
//
// Negative control: with the callerIsPerson check removed from
// verbSetLeadAnswers, the lead gives itself the setting and this fails.
func TestOnlyThePersonLetsALeadAnswer(t *testing.T) {
	f := newLeadFixture(t, "codex", "trust")
	id := f.promptID()
	for _, g := range []Grants{GrantRead | GrantWrite, GrantAdmin, GrantAdmin | GrantRespond} {
		f.d.manager.grants.set(f.lead, &g)
		f.refused("an answer with the setting off and "+g.String(), f.answer(f.lead, "approve", id), ErrVerbForbidden,
			"child agent", "tuios set-lead-answers -s crew -w "+shortWindowID(f.lead)+" --allow startup")
	}

	for what, window := range map[string]string{"itself": f.lead, "its child": f.window} {
		f.refused("a pane that sets it for "+what, f.as(f.lead, "set-lead-answers", map[string]any{"session": "crew", "window": window, "allow": []string{"startup"}}), ErrVerbForbidden)
	}
	f.refused("a pane that sets it for the session", f.as(f.lead, "set-lead-answers", map[string]any{"session": "crew", "allow": []string{"startup"}}), ErrVerbForbidden)

	f.let("startup")
	f.refused("a lead that widens itself", f.as(f.lead, "set-lead-answers", map[string]any{"session": "crew", "window": f.lead, "allow": []string{"tools"}, "add": true}), ErrVerbForbidden)

	push := f.sess.GetState()
	for i := range push.Windows {
		push.Windows[i].LeadAnswers = []string{"startup", "tools"}
	}
	f.sess.UpdateState(push)
	for _, w := range f.sess.GetState().Windows {
		want := map[string][]string{f.lead: {"startup"}}[w.ID]
		if !slices.Equal(w.LeadAnswers, want) || !slices.Equal(f.d.manager.grants.leadOf(w.ID).names(), append([]string{}, want...)) {
			t.Errorf("after a client push window %s may answer %v, want %v", shortWindowID(w.ID), w.LeadAnswers, want)
		}
	}

	f.let("none")
	f.refused("an answer after the person took it back", f.answer(f.lead, "approve", id), ErrVerbForbidden, "child agent")
}

// TestALeadAnswersOnlyForItsOwnChildren: a sibling and a grandparent that hold
// the setting are refused, and so is a child about its parent and itself.
//
// Negative control: with isOwnChild reduced to "has a parent", the sibling's
// answer reaches the child.
func TestALeadAnswersOnlyForItsOwnChildren(t *testing.T) {
	f := newLeadFixture(t, "codex", "trust")
	all := GrantAdmin | GrantRespond
	add := func(name string) string {
		w, err := f.sess.AddDaemonWindow(name, nil)
		if err != nil {
			t.Fatal(err)
		}
		f.d.manager.grants.set(w.ID, &all)
		return w.ID
	}
	sibling, top := add("sibling"), add("top")
	f.linkChild(sibling, f.lead)
	f.linkChild(f.lead, top)
	f.d.manager.grants.set(f.window, &all)
	f.let("startup", "tools")
	id := f.promptID()

	if got := f.d.manager.grants.leadOf(f.window); got != 0 {
		t.Errorf("the child holds %v, and only the lead was given it", got.names())
	}
	for _, w := range []string{sibling, top} {
		result(t, f.person("set-lead-answers", map[string]any{"session": "crew", "window": w, "allow": []string{"startup", "tools"}}))
	}
	f.refused("a sibling", f.answer(sibling, "approve", id), ErrVerbForbidden, "child agent")
	f.refused("a grandparent", f.answer(top, "approve", id), ErrVerbForbidden, "child agent")

	result(t, f.person("set-lead-answers", map[string]any{"session": "crew", "window": f.window, "allow": []string{"startup", "tools"}}))
	pa := &paneAuth{window: f.window, session: "crew", grants: all, via: "pid"}
	for what, target := range map[string]string{"itself": f.window, "its parent": f.lead} {
		w, _ := findWindowStatePtr(f.sess.GetState(), target)
		if got := f.d.leadKindsFor(pa, w); got != 0 {
			t.Errorf("a child may answer %v for %s", got.names(), what)
		}
	}
}

// TestStartupDoesNotCoverToolCalls: the two kinds are two choices, and an
// answer that covers later calls stays the person's under both.
//
// Negative control: with the held&kind check removed from leadRefusal, the
// first answer reaches the child.
func TestStartupDoesNotCoverToolCalls(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	id := f.promptID()
	f.let("startup")
	f.refused("a tool call under startup", f.answer(f.lead, "approve", id), ErrVerbForbidden,
		"tool call", "tuios set-lead-answers -s crew -w "+shortWindowID(f.lead)+" --allow startup,tools")

	f.let("tools")
	f.refused("approve_always under tools", f.answer(f.lead, "approve_always", id), ErrVerbForbidden, "once")
	f.refused("the option of approve_always under tools", f.as(f.lead, "respond", map[string]any{
		"session": "crew", "window": f.window, "action": "choose", "value": "2", "prompt_id": id,
	}), ErrVerbForbidden, "once")
	result(t, f.answer(f.lead, "approve", id))
	if got := f.received(); got != "1" {
		t.Errorf("the child read %q, want 1", got)
	}
}

// TestALeadAnswersOnlyAPromptItHasRead: an answer needs the id of the prompt
// on the screen, and keys are never an answer. Then the right id goes through
// for a lead with no respond grant, and the answer is recorded for the person.
//
// Negative control: with the promptID check removed from leadRefusal, the
// answer without an id reaches the child.
func TestALeadAnswersOnlyAPromptItHasRead(t *testing.T) {
	f := newLeadFixture(t, "codex", "trust")
	f.let("startup")
	id := f.promptID()
	f.refused("no prompt id", f.answer(f.lead, "approve", ""), ErrVerbInvalidParams, "peek-prompt")
	f.refused("another prompt's id", f.answer(f.lead, "approve", id+"0"), ErrVerbPromptChanged)
	for verb, p := range map[string]map[string]any{"send-keys": {"keys": "1 Enter"}, "send-text": {"text": "1", "submit": true}} {
		p["session"], p["window"], p["allow_blocked"] = "crew", f.window, true
		f.refused(verb, f.as(f.lead, verb, p), ErrVerbForbidden, "tuios respond")
	}

	few := GrantRead | GrantWrite
	f.d.manager.grants.set(f.lead, &few)
	res := result(t, f.answer(f.lead, "approve", id))
	if res["by_pane"] != f.lead {
		t.Errorf("by_pane is %v, want the lead", res["by_pane"])
	}
	if got := f.received(); got != "1\r" {
		t.Errorf("the child read %q, want 1 and enter", got)
	}

	log := jsonParams(result(t, f.person("agent-activity", map[string]any{"session": "crew", "window": f.window})))
	for _, s := range []string{`"answer"`, "Trust this folder?", "approve (1. Trust and continue)", shortWindowID(f.lead)} {
		if !strings.Contains(log, s) {
			t.Errorf("the agent log does not hold %q: %s", s, log)
		}
	}
	inbox := jsonParams(result(t, f.person("list-attention", nil)))
	if !strings.Contains(inbox, "Answered") || !strings.Contains(inbox, "Trust and continue") {
		t.Errorf("the Inbox does not say what was answered: %s", inbox)
	}
}

// TestTheInboxOffersTheLeadForAStartupPrompt: the item of a child's start-up
// prompt names the lead until the person lets it, and a tool call offers
// nothing.
func TestTheInboxOffersTheLeadForAStartupPrompt(t *testing.T) {
	offer := func(f *leadFixture) string {
		items, _, _ := f.d.attention.list(attentionQuery{})
		for _, it := range items {
			if it.Window == f.window && it.Kind == AttentionApproval {
				return it.LeadOffer
			}
		}
		return ""
	}
	f := newLeadFixture(t, "codex", "trust")
	f.d.childWaitLook(f.window)
	w, _ := findWindowState(f.sess.GetState(), f.lead)
	if got := offer(f); got == "" || got != windowNameOrID(w) {
		t.Fatalf("the item offers %q, want the lead's name", got)
	}
	f.let("startup")
	for end := time.Now().Add(5 * time.Second * testDeadlineScale); offer(f) != ""; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the item still offers the lead after the person let it")
		}
	}

	g := newLeadFixture(t, "claude-code", "tool")
	g.d.childWaitLook(g.window)
	if got := offer(g); got != "" {
		t.Errorf("a tool call offers %q", got)
	}
}

// TestLeadAnswersSurviveARestore: a restored lead may answer what it could.
func TestLeadAnswersSurviveARestore(t *testing.T) {
	d, _ := startTestDaemon(t)
	saved := savedAgentSession("relead")
	saved.Windows[3].LeadAnswers = []string{"startup", "unknown-later"}
	restored, err := d.restoreSession(saved)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range restored.GetState().Windows {
		want := leadKinds(0)
		if w.ID == saved.Windows[3].ID {
			want = leadStartup
		}
		if got := d.manager.grants.leadOf(w.ID); got != want {
			t.Errorf("%s may answer %v, want %v", w.ID, got.names(), want.names())
		}
	}
}

// TestOneRuleSaysWhoTheParentIs: a caller that tuios knows only by its
// environment, by a token or as a hosted pane is not the parent of an agent.
// That holds for a question that the parent may answer, and for an approval
// that a lead may answer.
//
// Negative control: with parentMayRespond reading only the window, each of the
// three answers the question.
func TestOneRuleSaysWhoTheParentIs(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	f.let("tools")
	approval, _ := f.d.windowOf(f.window)
	question := *approval
	question.AgentKind = "question"
	if agentBlockedBy(question) != "question" {
		t.Fatalf("the child waits on %q", agentBlockedBy(question))
	}
	for what, tc := range map[string]struct {
		pa  *paneAuth
		may bool
	}{
		"its process":     {&paneAuth{window: f.lead, session: "crew", via: "pid"}, true},
		"its environment": {&paneAuth{window: f.lead, session: "crew", via: "env"}, false},
		"an agent token":  {&paneAuth{window: f.lead, session: "crew", via: viaToken}, false},
		"a hosted pane":   {&paneAuth{window: f.lead, session: "crew", via: "pid", hosted: true}, false},
		"another pane":    {&paneAuth{window: f.window, session: "crew", via: "pid"}, false},
		"no pane":         {nil, false},
	} {
		if got := parentMayRespond(tc.pa, question); got != tc.may {
			t.Errorf("a parent known by %s may answer a question: %v", what, got)
		}
		if got := f.d.leadKindsFor(tc.pa, approval) != 0; got != tc.may {
			t.Errorf("a lead known by %s may answer an approval: %v", what, got)
		}
	}
}

// TestAParentWithFewGrantsAnswersAQuestion: a started agent holds no respond
// grant. It still answers a question of the agent that it started, as the mail
// about that question tells it to. No other pane with these grants does, and
// neither does the parent when questions go to the person.
//
// Negative control: with question false in leadRespondParams, the parent is
// refused.
func TestAParentWithFewGrantsAnswersAQuestion(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "question")
	few := agentChildGrants
	f.d.manager.grants.set(f.lead, &few)
	w, err := f.sess.AddDaemonWindow("sibling", nil)
	if err != nil {
		t.Fatal(err)
	}
	f.d.manager.grants.set(w.ID, &few)
	f.linkChild(w.ID, f.lead)
	ask := func(caller string) map[string]any {
		return f.as(caller, "respond", map[string]any{"session": "crew", "window": f.window, "action": "choose", "value": "1"})
	}
	f.refused("a sibling", ask(w.ID), ErrVerbForbidden, "respond grant")
	f.d.attention.parentFirst.Store(false)
	f.refused("a parent when the person answers", ask(f.lead), ErrVerbForbidden)
	f.d.attention.parentFirst.Store(true)
	result(t, ask(f.lead))
	eventually(t, "the child reads the answer", 5*time.Second*testDeadlineScale, func() bool { return f.received() == "1" })
}

func TestLeadSkipsAntigravityRating(t *testing.T) {
	f := newLeadFixture(t, "antigravity", "rating")
	f.d.manager.grants.set(f.lead, new(agentChildGrants))
	f.d.attention.parentFirst.Store(true)
	result(t, f.answer(f.lead, "skip", f.promptID()))
	eventually(t, "the child reads only the skip key", 5*time.Second*testDeadlineScale, func() bool { return f.received() == "0" })
}
