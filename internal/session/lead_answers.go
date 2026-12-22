package session

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/shquote"
	manifest "tuios.dev/harness"
)

// The prompts of its own children that a lead pane may answer, as
// set-lead-answers takes them.
const (
	// LeadAnswerStartup is what a harness asks before its first turn, such
	// as whether it may trust the folder.
	LeadAnswerStartup = "startup"
	// LeadAnswerTools is the approval of one tool call.
	LeadAnswerTools = "tools"
)

// LeadAnswerNames is every kind, in documented order.
var LeadAnswerNames = []string{LeadAnswerStartup, LeadAnswerTools}

var leadAnswerAccepted = append(slices.Clone(LeadAnswerNames), grantNone)

type leadKinds uint8

const (
	leadStartup leadKinds = 1 << iota
	leadTools
)

func (k leadKinds) names() []string {
	out := []string{}
	if k&leadStartup != 0 {
		out = append(out, LeadAnswerStartup)
	}
	if k&leadTools != 0 {
		out = append(out, LeadAnswerTools)
	}
	return out
}

func leadKindsFrom(names []string) (k leadKinds, unknown string) {
	for _, n := range names {
		switch strings.ToLower(strings.TrimSpace(n)) {
		case LeadAnswerStartup:
			k |= leadStartup
		case LeadAnswerTools:
			k |= leadTools
		default:
			unknown = n
		}
	}
	return k, unknown
}

func savedLeadKinds(names []string) leadKinds {
	k, _ := leadKindsFrom(names)
	return k
}

func leadKindOf(p harness.Prompt) leadKinds {
	switch p.Asks {
	case manifest.AsksStartup:
		return leadStartup
	case manifest.AsksTool:
		return leadTools
	}
	return 0
}

func (t *paneGrantTable) leadOf(windowID string) leadKinds {
	return t.baseLead(windowID) | t.extraOf(windowID).lead
}

func (t *paneGrantTable) baseLead(windowID string) leadKinds {
	e, _ := t.lookup(windowID)
	return e.lead
}

func (t *paneGrantTable) setLead(windowID string, k leadKinds) bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.panes[windowID]
	if !ok {
		return false
	}
	e.lead = k
	t.panes[windowID] = e
	return true
}

func isOwnChild(window string, target WindowState) bool {
	return window != "" && target.ID != window && target.AgentLink != nil && target.StartedBy != nil && target.StartedBy.Window == window
}

func (d *Daemon) leadKindsFor(pa *paneAuth, target WindowState) leadKinds {
	if !pa.inPane() || pa.hosted || pa.via == "env" || pa.via == viaToken || !isOwnChild(pa.window, target) {
		return 0
	}
	held := d.manager.grants.leadOf(pa.window)
	if d.access.mayAnswerOnce(pa.window, target.ID, "") {
		held |= leadStartup
	}
	return held
}

func (d *Daemon) leadRespondParams(pa *paneAuth, params json.RawMessage) (out json.RawMessage, verr *verbError, held bool) {
	if !pa.inPane() {
		return nil, nil, false
	}
	var m map[string]json.RawMessage
	if jsonx.Unmarshal(params, &m) != nil || m == nil {
		return nil, nil, false
	}
	var session, window string
	_ = jsonx.Unmarshal(m["session"], &session)
	_ = jsonx.Unmarshal(m["window"], &window)
	if session == "" {
		session = pa.session
	}
	sess := d.findTargetSession(nil, session)
	if sess == nil || window == "" {
		return nil, nil, false
	}
	windows := sess.GetState().Windows
	i, err := findWindowStateIndex(windows, window)
	if err != nil || !isOwnChild(pa.window, windows[i]) {
		return nil, nil, false
	}
	if d.leadKindsFor(pa, windows[i]) == 0 {
		if why := d.childApprovalRefusal(pa.window, windows[i]); why != "" {
			return nil, childApprovalForbidden(why, ""), true
		}
		return nil, nil, false
	}
	m["session"], _ = jsonx.Marshal(sess.Name())
	m["window"], _ = jsonx.Marshal(windows[i].ID)
	out, err = jsonx.Marshal(m)
	return out, nil, err == nil
}

func childPromptGated(look promptLook) bool {
	return look.prompt.Asks != "" || look.prompt.Kind == harness.PromptKindApproval || agentBlockedBy(look.window) == harness.PromptKindApproval
}

func setLeadCommand(sessionName, window string, kinds leadKinds) string {
	cmd := "tuios set-lead-answers "
	if sessionName != "" {
		cmd += "-s " + shquote.Word(sessionName) + " "
	}
	allow := grantNone
	if kinds != 0 {
		allow = strings.Join(kinds.names(), ",")
	}
	return cmd + "-w " + shortWindowID(window) + " --allow " + allow
}

const askThePerson = "Ask the person with send-agent-message -w human"

func (d *Daemon) childRefusalWay(caller string, target WindowState) string {
	if !isOwnChild(caller, target) {
		return askThePerson
	}
	kind := leadStartup | leadTools
	if sess := d.sessionHoldingWindow(target.ID); sess != nil {
		if look, verr := d.lookAtPrompt(sess, target.ID); verr == nil && look.found {
			kind = leadKindOf(look.prompt)
		}
	}
	switch held := d.manager.grants.leadOf(caller); {
	case kind == 0:
		return askThePerson
	case held&kind == kind:
		return "The person lets this pane answer it, but never with keys. Read it with tuios peek-prompt, then run tuios respond with --prompt-id"
	default:
		return askThePerson + ". " + d.letLead(caller, held|kind)
	}
}

func (d *Daemon) letLead(caller string, kinds leadKinds) string {
	ask := LeadAnswerStartup
	if (kinds&^d.manager.grants.leadOf(caller))&leadStartup == 0 {
		ask = LeadAnswerTools
	}
	return "To ask the person to let this pane answer such prompts, run " + requestAccessCommand(ask) + ". Or the person runs " + setLeadCommand(d.sessionOfWindow(caller), caller, kinds) + " in a terminal outside tuios"
}

func (d *Daemon) leadRefusal(sess *Session, look promptLook, caller string, held leadKinds, promptID, action, value string) *verbError {
	w := look.window
	who := "window " + shortWindowID(w.ID)
	kind := leadKindOf(look.prompt)
	if kind == leadStartup && d.manager.grants.leadOf(caller)&leadStartup == 0 && !d.access.mayAnswerOnce(caller, w.ID, look.id) {
		held &^= leadStartup
	}
	switch {
	case !isOwnChild(caller, w):
		return childApprovalForbidden(who+" is a child agent of another pane, and its screen shows an approval. Only the person answers it", "A lead answers only for the agents that it started itself.")
	case kind == 0:
		return childApprovalForbidden(who+" is your child agent, and its harness rule does not say whether the prompt is a start-up prompt or a tool call. Only the person answers it", "")
	case held&kind == 0:
		what := "a start-up prompt"
		if kind == leadTools {
			what = "a tool call"
		}
		return childApprovalForbidden(who+" is your child agent waiting on "+what+", and the person has not let this pane answer those", d.letLead(caller, held|kind)+".")
	case promptID == "":
		return hintedVerbError(ErrVerbInvalidParams, "prompt_id is required: a lead answers only a prompt that it has read", &VerbHint{
			Param:   "prompt_id",
			Verb:    "peek-prompt",
			Command: "tuios peek-prompt " + paneArgs(sess, w.ID),
			Detail:  "Nothing was pressed. Read the prompt with peek-prompt, and pass the prompt_id that it gives.",
		})
	case kind == leadTools && !answersOneCall(look.prompt, action, value):
		return childApprovalForbidden("a lead allows a tool call once or denies it. An answer that also covers later calls is the person's", "Answer with approve or deny.")
	}
	return nil
}

func answersOneCall(p harness.Prompt, action, value string) bool {
	reply, err := p.Resolve(action, value)
	if err != nil {
		return true
	}
	same := func(a string) bool {
		r, err := p.Resolve(a, "")
		return err == nil && r.Text == "" && reply.Text == "" && slices.Equal(r.Move, reply.Move) && slices.Equal(r.Keys, reply.Keys)
	}
	if same(harness.ActionDeny) {
		return true
	}
	return same(harness.ActionApprove) && !same(harness.ActionApproveAlways)
}

func answerWords(p harness.Prompt, action string, reply harness.Reply) string {
	digits, _, _ := strings.Cut(reply.Sent, " ")
	if n, err := strconv.Atoi(digits); err == nil {
		for _, o := range p.Options {
			if o.N == n {
				return action + " (" + strconv.Itoa(n) + ". " + printableLine(o.Label) + ")"
			}
		}
	}
	return action
}

func (d *Daemon) recordLeadAnswer(sess *Session, child WindowState, lead string, prompt harness.Prompt, promptID, action string, reply harness.Reply) {
	leadSess := d.sessionHoldingWindow(lead)
	if leadSess == nil {
		return
	}
	lw, ok := findWindowState(leadSess.GetState(), lead)
	if !ok {
		return
	}
	name, childName := windowNameOrID(lw), windowNameOrID(child)
	chose := answerWords(prompt, action, reply)
	asked := printableLine(prompt.Message)
	d.activity.add(sess.ID, sess.Name(), child.ID, AgentActivityEntry{
		Kind:   ActivityAnswer,
		Target: attentionText(asked, activityTextMax),
		Text:   attentionText(chose+", by "+name+" ["+shortWindowID(lead)+"]", activityTextMax),
	}, true)

	var b strings.Builder
	b.WriteString("[tuios recorded this answer.]\n\n")
	fmt.Fprintf(&b, "%s (%s) answered a prompt of %s (%s).\n", name, shortWindowID(lead), childName, shortWindowID(child.ID))
	fmt.Fprintf(&b, "Answer: %s\nPrompt id: %s\n\nThe prompt:\n", chose, promptID)
	for _, l := range prompt.Lines {
		fmt.Fprintf(&b, "  %s\n", attentionText(printableLine(l), maxPromptLineRunes))
	}
	fmt.Fprintf(&b, "\nTo stop this, run %s", setLeadCommand(leadSess.Name(), lead, 0))

	d.leadMailMu.Lock()
	thread := d.leadMail[lead]
	d.leadMailMu.Unlock()
	stored := d.agents.send(leadSess.Name(), AgentMessage{
		Kind:      agentMsgDirect,
		From:      lead,
		FromLabel: windowLabelOf(lw),
		To:        AgentInboxHuman,
		ToLabel:   AgentInboxHuman,
		Subject:   cutUTF8("Answered "+childName+": "+chose, agentMsgMaxSubject),
		Text:      cutUTF8(b.String(), agentMsgMaxText),
		ReplyTo:   thread,
	})
	d.leadMailMu.Lock()
	if d.leadMail == nil {
		d.leadMail = make(map[string]uint64)
	}
	d.leadMail[lead] = stored.ID
	d.leadMailMu.Unlock()
	d.broadcastToSession(leadSess.ID, MsgAgentMail, &AgentMailPayload{Message: stored}, "")
	d.events.publish(streamEvent{Type: EventAgentMessage, Session: leadSess.Name(), Window: stored.To})
	d.attention.noteMail(stored)
}

func windowNameOrID(w WindowState) string {
	if n := printableLine(windowLabelOf(w)); n != "" {
		return n
	}
	return shortWindowID(w.ID)
}

func (d *Daemon) noteChildPromptEvent(ev SessionEvent) {
	if ev.Type == EventWindowClosed {
		d.leadAsks.forget(ev.Window)
		d.fullAsks.forget(ev.Window)
		d.leadMailMu.Lock()
		delete(d.leadMail, ev.Window)
		d.leadMailMu.Unlock()
		d.trustedRepos.windowClosed(ev.Window)
		return
	}
	if ev.Type == EventAgentState && ev.State == AgentStateNeedsInput.Name() {
		go func() {
			if !d.trustPromptLook(ev.Window) && ev.link.linked {
				d.childPromptLook(ev.Window)
			}
		}()
	}
}

const (
	childLookTries = 6
	childLookEvery = 250 * time.Millisecond
)

func (d *Daemon) childPromptLook(window string) {
	for range childLookTries {
		if d.childPromptRouted(window) {
			return
		}
		select {
		case <-d.ctx.Done():
			return
		case <-time.After(childLookEvery):
		}
	}
}

func (d *Daemon) childPromptRouted(window string) bool {
	sess := d.sessionHoldingWindow(window)
	if sess == nil {
		return true
	}
	w, ok := findWindowState(sess.GetState(), window)
	if !ok || w.AgentLink == nil || w.StartedBy == nil || w.AgentState != AgentStateNeedsInput {
		return true
	}
	look, verr := d.lookAtPrompt(sess, window)
	if verr != nil || !look.found {
		return verr != nil
	}
	kind := leadKindOf(look.prompt)
	if kind == 0 || !look.prompt.Answerable() {
		return true
	}
	lead := *w.StartedBy
	leadSess := d.sessionHoldingWindow(lead.Window)
	if leadSess == nil {
		return true
	}
	lw, ok := findWindowState(leadSess.GetState(), lead.Window)
	if !ok {
		return true
	}
	if d.manager.grants.leadOf(lead.Window)&kind == 0 && !d.access.mayAnswerOnce(lead.Window, window, look.id) {
		if kind != leadStartup {
			return true
		}
		if !d.attention.setLeadOffer(sess.Name(), window, windowNameOrID(lw)) {
			return false
		}
		if verr := d.offerLeadAccess(lw, window, look.id); verr != nil && d.fullAsks.first(window, w.AgentStateAt) {
			LogError("tuios could not ask the person if agent %s may answer its child %s: %s", shortWindowID(lw.ID), shortWindowID(window), verr.Message)
			d.mailParent(lead, "", sess, w, "tuios could not ask the person for you", "The agent in pane "+shortWindowID(window)+
				" waits on a startup question. Too many requests for access wait for the person, so tuios did not ask if you may answer it. "+
				"tuios asks when a place is free. Tell the person that the agent waits.", "", "")
		}
		return true
	}
	offered := d.attention.setLeadOffer(sess.Name(), window, "")
	if d.leadAsks.first(window, w.AgentStateAt) {
		lines := make([]string, len(look.prompt.Lines))
		for i, l := range look.prompt.Lines {
			lines[i] = printableLine(l)
		}
		body := strings.Join(lines, "\n") + "\n\n[tuios: the person lets you answer this. Read it with tuios peek-prompt " + paneArgs(sess, window) +
			", then run tuios respond " + paneArgs(sess, window) + " --prompt-id ID approve, or deny. The person sees each answer.]"
		d.mailParent(lead, "", sess, w, "Your agent "+windowNameOrID(w)+" waits on a prompt", body, "", "")
	}
	return offered
}

func (a *attentionStore) setLeadOffer(sessionName, window, lead string) bool {
	if a == nil {
		return true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id, ok := a.byKey[attentionKey(AttentionApproval, sessionName, window, 0)]
	if !ok {
		return false
	}
	it := a.items[id]
	if it.LeadOffer == lead {
		return true
	}
	a.rev++
	it.LeadOffer, it.Seq = lead, a.rev
	a.publish(attentionEvent(AttentionUpdated, *it))
	a.changedLocked()
	return true
}

func (d *Daemon) routeChildPromptsOf(lead string) {
	for _, sess := range d.manager.AllSessions() {
		for _, w := range sess.GetState().Windows {
			if isOwnChild(lead, w) && w.AgentState == AgentStateNeedsInput {
				go d.childPromptLook(w.ID)
			}
		}
	}
}

func (d *Daemon) callerIsPerson(cs *connState, nonce, sessionID string) bool {
	if cs == nil {
		return true
	}
	if !cs.viaLink && (cs.paneOnly || d.paneAuthority(cs) != nil) {
		return false
	}
	if !cs.viaLink && d.mayActAsHuman(cs) {
		return true
	}
	_, ok := d.humanNonceFor(nonce, sessionID, cs)
	return ok
}

func (d *Daemon) verbSetLeadAnswers(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session    string    `json:"session"`
		Window     string    `json:"window"`
		Allow      *[]string `json:"allow"`
		Add        bool      `json:"add"`
		HumanNonce string    `json:"human_nonce"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Session == "" && p.Window == "" {
		return nil, invalidParam("window", "name the lead pane with window, or a session for each pane in it that no agent started")
	}
	sess := (*Session)(nil)
	if p.Session == "" {
		sess = d.sessionHoldingWindow(p.Window)
	}
	if sess == nil {
		var verr *verbError
		if sess, verr = d.resolveVerbSession(cs, p.Session); verr != nil {
			return nil, verr
		}
	}
	if !d.callerIsPerson(cs, p.HumanNonce, sess.ID) {
		return nil, hintedVerbError(ErrVerbForbidden, "set-lead-answers is for the person: the caller runs inside a pane of this daemon or over a link", &VerbHint{
			Detail: "Nothing was changed, and no grant allows it. The person runs it in a terminal outside tuios, or presses the key on the item in the Inbox. Ask them with tuios ask-human.",
		})
	}
	if p.Allow == nil || len(*p.Allow) == 0 {
		return nil, invalidParam("allow", "name what the lead may answer, or none", leadAnswerAccepted...)
	}
	var want leadKinds
	if len(*p.Allow) != 1 || !strings.EqualFold(strings.TrimSpace((*p.Allow)[0]), grantNone) {
		k, unknown := leadKindsFrom(*p.Allow)
		if unknown != "" {
			return nil, invalidParam("allow", echoName(unknown)+" is not a kind of prompt", leadAnswerAccepted...)
		}
		want = k
	}
	st := sess.GetState()
	var targets []WindowState
	if p.Window != "" {
		i, err := findWindowStateIndex(st.Windows, p.Window)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		targets = append(targets, st.Windows[i])
	} else {
		for _, w := range st.Windows {
			if w.StartedBy == nil && w.Host == "" {
				targets = append(targets, w)
			}
		}
		if len(targets) == 0 {
			return nil, invalidParam("session", "session "+echoName(sess.Name())+" has no pane that the person started. Name a pane with window")
		}
	}
	panes := make([]map[string]any, 0, len(targets))
	for _, w := range targets {
		if w.Host != "" {
			return nil, invalidParam("window", "window "+shortWindowID(w.ID)+" runs on "+w.Host+". Set it on that machine")
		}
		prev := d.manager.grants.baseLead(w.ID)
		next := want
		if p.Add {
			next |= prev
		}
		if !d.manager.grants.setLead(w.ID, next) {
			return nil, hintedVerbError(ErrVerbPTYNotFound, "window "+shortWindowID(w.ID)+" has no process of this daemon", &VerbHint{Param: "window"})
		}
		sess.saveLeadAnswers(w.ID, next)
		d.noteLeadSet(w.ID, next)
		LogBasic("Pane %s may answer [%s] prompts of its own children, was [%s], set by the person", shortWindowID(w.ID), strings.Join(next.names(), ","), strings.Join(prev.names(), ","))
		panes = append(panes, map[string]any{"window": w.ID, "name": windowLabelOf(w), "allow": next.names(), "previous": prev.names()})
		d.routeChildPromptsOf(w.ID)
	}
	return map[string]any{"type": "lead_answers_set", "session": sess.Name(), "panes": panes}, nil
}

func (s *Session) saveLeadAnswers(windowID string, k leadKinds) {
	var names []string
	if k != 0 {
		names = k.names()
	}
	_ = s.mutateState(func(st *SessionState) error {
		for i := range st.Windows {
			if st.Windows[i].ID == windowID {
				st.Windows[i].LeadAnswers = names
			}
		}
		return nil
	})
}
