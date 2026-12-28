package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
)

const (
	respondDefaultWait = 5 * time.Second
	respondMaxWait     = 30 * time.Second
	respondPoll        = 50 * time.Millisecond
	respondStateGrace  = screenSettleDelay + 200*time.Millisecond
)

const maxPromptLineRunes = 400

const maxRespondText = 4096

type respondSlots struct {
	mu    sync.Mutex
	slots map[string]*respondSlot
}

type respondSlot struct {
	mu       sync.Mutex
	answered string
	users    int
}

const maxRespondSlots = 512

func (r *respondSlots) slot(key string) *respondSlot {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.slots == nil {
		r.slots = make(map[string]*respondSlot)
	}
	if s, ok := r.slots[key]; ok {
		s.users++
		return s
	}
	if len(r.slots) >= maxRespondSlots {
		for k, s := range r.slots {
			if s.users == 0 {
				delete(r.slots, k)
			}
		}
	}
	s := &respondSlot{users: 1}
	r.slots[key] = s
	return s
}

func (r *respondSlots) release(s *respondSlot) {
	r.mu.Lock()
	s.users--
	r.mu.Unlock()
}

type promptLook struct {
	window WindowState
	prompt harness.Prompt
	found  bool
	id     string
	reason string
}

func (d *Daemon) lookAtPrompt(sess *Session, windowID string) (promptLook, *verbError) {
	return d.readPrompt(sess, windowID, false)
}

func (d *Daemon) readPrompt(sess *Session, windowID string, checking bool) (promptLook, *verbError) {
	st := sess.GetState()
	i, err := findWindowStateIndex(st.Windows, windowID)
	if err != nil {
		return promptLook{}, mapResolveErr(err, sess)
	}
	w := st.Windows[i]
	look := promptLook{window: w}
	if !checking && w.AgentState != AgentStateNeedsInput {
		look.reason = "the pane is not waiting on a prompt: its state is " + w.AgentState.Name()
		return look, nil
	}
	if agentBlockedBy(w) == harness.PromptKindAuth {
		look.reason = "the pane waits for a login, which is answered in the pane"
		return look, nil
	}
	reg := d.agentMatcher.registry
	hid := w.AgentHarness
	if reg == nil || hid == "" {
		look.reason = "tuios does not know which agent runs in the pane, so no rule can read its prompt"
		return look, nil
	}
	pty := sess.GetPTY(w.PTYID)
	if pty == nil {
		return promptLook{}, hintedVerbError(ErrVerbPTYNotFound, "the pane's shell has exited", nil)
	}
	var screen harness.Prompt
	screenOK := false
	if lines := reg.ScreenLines(hid); lines > 0 {
		rows := strings.Split(pty.CaptureContent(false, false), "\n")
		screen, screenOK = reg.PanePrompt(hid, rows)
	}
	title, titleOK := reg.TitlePrompt(hid, pty.Title())
	switch {
	case screenOK && screen.Answerable():
		look.prompt, look.found = screen, true
	case titleOK && title.Answerable():
		look.prompt, look.found = title, true
	case screenOK:
		look.prompt, look.found = screen, true
	case titleOK:
		look.prompt, look.found = title, true
	default:
		look.reason = "no rule of " + hid + " reads a prompt on the pane now"
		return look, nil
	}
	if look.prompt.Answerable() && crushScreenWins(hid) && !d.paneRunsHarness(sess, w.PTYID, hid) {
		look.prompt = look.prompt.WithoutAnswers()
		look.id = promptID(w, hid, look.prompt)
		look.reason = "tuios does not see " + hid + " running in the pane, so the prompt is answered in the pane"
		return look, nil
	}
	look.id = promptID(w, hid, look.prompt)
	if !look.prompt.Answerable() {
		look.reason = "the rule that reads this prompt declares no answers, so it is answered in the pane"
	}
	return look, nil
}

func (l promptLook) screenKey() string {
	key, _ := approvalClock(l.window, promptKey(l.prompt))
	return key
}

func (d *Daemon) notePromptScreen(sess *Session, window string) {
	if !d.attention.promptRead(sess.Name(), window) {
		return
	}
	if look, verr := d.lookAtPrompt(sess, window); verr == nil && look.found {
		d.attention.promptShown(sess.Name(), window, look.screenKey(), false)
	}
}

func (a *attentionStore) promptRead(sessionName, window string) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	it := a.items[a.byKey[attentionKey(AttentionApproval, sessionName, window, 0)]]
	return it != nil && it.read != ""
}

func (a *attentionStore) promptShown(sessionName, window, key string, reads bool) {
	if a == nil || key == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	it := a.items[a.byKey[attentionKey(AttentionApproval, sessionName, window, 0)]]
	if it == nil || it.read == key || it.read == "" && !reads {
		return
	}
	first := it.read == ""
	it.read = key
	if first {
		return
	}
	a.rev++
	it.Seq = a.rev
	a.publish(attentionEvent(AttentionUpdated, *it))
	a.changedLocked()
}

func (l promptLook) sameMenu(other promptLook) bool {
	return other.found && l.window.PTYID == other.window.PTYID && l.window.AgentHarness == other.window.AgentHarness && l.prompt.SameMenu(other.prompt)
}

func promptID(w WindowState, hid string, p harness.Prompt) string {
	h := sha256.New()
	put := func(s string) {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	put(w.ID)
	put(w.PTYID)
	put(strconv.FormatInt(w.AgentStateAt, 10))
	put(hid)
	put(p.Source)
	if !p.FolderTrust {
		put(strconv.Itoa(p.Rule))
	} else {
		put("folder trust")
	}
	for _, l := range p.IdentityLines() {
		put(l)
	}
	for _, o := range p.Options {
		put(strconv.Itoa(o.N) + "." + o.Label)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func printableLine(s string) string {
	return promptLine(s, nil)
}

func promptLine(s string, partial *bool) string {
	var b strings.Builder
	n, last := 0, 0
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r < 0xa0) || invisible.Rune(r) {
			continue
		}
		if n == maxPromptLineRunes {
			if partial != nil {
				*partial = true
				return b.String()[:last] + "…"
			}
			break
		}
		last = b.Len()
		b.WriteRune(r)
		n++
	}
	return strings.TrimRight(b.String(), " ")
}

func (d *Daemon) resolvePromptWindow(cs *connState, sessionName, window string) (*Session, *WindowState, *verbError) {
	if window == "" {
		return nil, nil, invalidParam("window", "window is required: name the pane whose prompt to read")
	}
	sess, verr := d.resolveVerbSession(cs, sessionName)
	if verr != nil {
		return nil, nil, verr
	}
	st := sess.GetState()
	i, err := findWindowStateIndex(st.Windows, window)
	if err != nil {
		return nil, nil, mapResolveErr(err, sess)
	}
	return sess, &st.Windows[i], nil
}

func (d *Daemon) refreshRedrawnPrompt(sess *Session, w *WindowState) {
	reg := d.agentMatcher.registry
	if reg == nil || d.agentsOff.Load() || w.AgentState == AgentStateNeedsInput || !sess.agentClaimFor(w.ID).leftPrompt {
		return
	}
	pty := sess.GetPTY(w.PTYID)
	if pty == nil || !pty.settleArmed.Load() {
		return
	}
	if _, blocked := screenBlocked(pty, w.AgentHarness, reg); blocked {
		sess.lookAtPane(w.PTYID, reg, paneLook{screen: true})
	}
}

func (d *Daemon) verbPeekPrompt(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, w, verr := d.resolvePromptWindow(cs, p.Session, p.Window)
	if verr != nil {
		return nil, verr
	}
	d.refreshRedrawnPrompt(sess, w)
	look, verr := d.lookAtPrompt(sess, w.ID)
	if verr != nil {
		return nil, verr
	}
	out := peekResult(sess, look, time.Now())
	if look.found {
		d.attention.promptShown(sess.Name(), w.ID, look.screenKey(), true)
		if lead, why := d.promptLeadOf(sess, look); why == "" {
			out["lead"] = windowNameOrID(*lead)
		}
	}
	return out, nil
}

// PromptPeek is the peek-prompt result as a client decodes it. The daemon
// writes the same fields in peekResult. Partial says that tuios cannot be sure
// that Lines is all of the prompt, and only a person answers such a prompt.
type PromptPeek struct {
	Session    string           `json:"session"`
	Window     string           `json:"window"`
	Name       string           `json:"name"`
	Harness    string           `json:"harness"`
	State      string           `json:"state"`
	StateAt    int64            `json:"state_at"`
	WaitingMS  int64            `json:"waiting_ms"`
	Blocked    bool             `json:"blocked"`
	Found      bool             `json:"found"`
	Answerable bool             `json:"answerable"`
	Reason     string           `json:"reason"`
	Source     string           `json:"source"`
	Kind       string           `json:"kind"`
	Message    string           `json:"message"`
	PromptID   string           `json:"prompt_id"`
	Lines      []string         `json:"lines"`
	Partial    bool             `json:"partial,omitempty"`
	Detail     []string         `json:"detail,omitempty"`
	Options    []harness.Option `json:"options"`
	Actions    []string         `json:"actions"`
	// Lead is the name of the agent that let-lead-answer can hand this
	// prompt to: the one that started the pane. Empty when there is none.
	Lead string `json:"lead,omitempty"`
}

// Offers reports whether the peek lists action among the answers.
//
//go:noinline
func (p *PromptPeek) Offers(action string) bool {
	return slices.Contains(p.Actions, action)
}

// PromptResponse is the respond result as a client decodes it.
type PromptResponse struct {
	Window    string `json:"window"`
	Action    string `json:"action"`
	Sent      string `json:"sent"`
	PromptID  string `json:"prompt_id"`
	SettledBy string `json:"settled_by"`
	State     string `json:"state"`
	Message   string `json:"message"`
}

func peekResult(sess *Session, look promptLook, now time.Time) map[string]any {
	w := look.window
	waiting := int64(0)
	if w.AgentState == AgentStateNeedsInput && w.AgentStateAt > 0 {
		waiting = max(now.Sub(time.Unix(0, w.AgentStateAt)).Milliseconds(), 0)
	}
	var detail []string
	lines := []string{}
	options := []harness.Option{}
	actions := []string{}
	source, kind, message := "", "", ""
	rule := -1
	partial := look.found && !look.prompt.Whole
	if look.found {
		pr := look.prompt
		for _, l := range pr.Detail {
			detail = append(detail, promptLine(l, &partial))
		}
		for _, l := range pr.Lines {
			lines = append(lines, promptLine(l, &partial))
		}
		for _, o := range pr.Options {
			options = append(options, harness.Option{N: o.N, Label: promptLine(o.Label, &partial)})
		}
		if a := pr.Actions(); a != nil {
			actions = a
		}
		source, kind, message, rule = pr.Source, pr.Kind, promptLine(pr.Message, &partial), pr.Rule
	}
	if kind == "" {
		kind = w.AgentKind
	}
	return map[string]any{
		"type":       "prompt_peek",
		"session":    sess.Name(),
		"window":     w.ID,
		"name":       windowLabelOf(&w),
		"harness":    w.AgentHarness,
		"state":      w.AgentState.Name(),
		"state_at":   w.AgentStateAt,
		"waiting_ms": waiting,
		"blocked":    w.AgentState == AgentStateNeedsInput,
		"found":      look.found,
		"answerable": len(actions) > 0,
		"partial":    partial,
		"reason":     look.reason,
		"source":     source,
		"rule":       rule,
		"kind":       kind,
		"message":    message,
		"prompt_id":  look.id,
		"lines":      lines,
		"detail":     detail,
		"options":    options,
		"actions":    actions,
		"untrusted":  true,
	}
}

func (d *Daemon) mayRespond(cs *connState, nonce, sessionID string) bool {
	if _, ok := d.humanNonceFor(nonce, sessionID, cs); ok {
		return true
	}
	return d.shellActsAsHuman(cs)
}

const shellAnswerer = "shell"

func (d *Daemon) shellActsAsHuman(cs *connState) bool {
	return d.respondFromShell && cs != nil && cs.peerPID > 0 && d.mayActAsHuman(cs)
}

func promptChangedError(w *WindowState, why string) *verbError {
	return verbErrCmdVerb(ErrVerbPromptChanged, "nothing was pressed: "+why, "tuios peek-prompt -w "+shortWindowID(w.ID), "peek-prompt", "Read the prompt again with peek-prompt, and answer what it shows now, passing the prompt_id it gives.")
}

func (d *Daemon) verbRespond(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session    string   `json:"session"`
		Window     string   `json:"window"`
		Action     string   `json:"action"`
		Value      string   `json:"value"`
		PromptID   string   `json:"prompt_id"`
		HumanNonce string   `json:"human_nonce"`
		Timeout    int      `json:"timeout"`
		RiskAck    []string `json:"risk_ack"`

		Expect *paneExpect `json:"expect"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if verr := p.Expect.needsWindow(p.Window); verr != nil {
		return nil, verr
	}
	if p.Expect != nil && (p.Expect.AtRest || p.Expect.NoQuestion) {
		return nil, invalidParam("expect", "respond answers a question, so expect takes only harness and agent_session_id. prompt_id names the question")
	}
	if !isAnswerAction(p.Action) {
		return nil, hintedVerbError(ErrVerbInvalidParams, "action: "+echoName(p.Action)+" is not an answer", &VerbHint{
			Param:    "action",
			Accepted: harness.AnswerActions,
		})
	}
	if len(p.Value) > maxRespondText {
		return nil, invalidParam("value", "value is longer than "+strconv.Itoa(maxRespondText)+" bytes")
	}
	sess, w, verr := d.resolvePromptWindow(cs, p.Session, p.Window)
	if verr != nil {
		return nil, verr
	}
	byPane := ""
	asPerson := d.mayRespond(cs, p.HumanNonce, sess.ID)
	asParent, asLead := false, false
	var caller *paneAuth
	if !asPerson {
		if caller = d.paneAuthority(cs); caller != nil {
			asParent = d.attention.parentFirst.Load() && parentMayRespond(caller, *w)
			asLead = d.leadKindsFor(caller, w) != 0
			byPane = caller.window
		}
	}
	mayAnswerAny := asPerson || asParent
	if !mayAnswerAny {
		mayAnswerAny = d.paneMayRespond(cs, sess.Name())
		if !mayAnswerAny && !asLead && isOwnChild(byPane, *w) {
			if why := d.childApprovalRefusal(byPane, w); why != "" {
				return nil, childApprovalForbidden(why, "")
			}
		}
		if !mayAnswerAny && !asLead {
			return nil, verbErrParam(ErrVerbNotHuman, "respond is for the person at an attached client", "human_nonce", "Answering an agent's prompt is acting as the person, so it takes the nonce of a client attached right now, from a process outside every pane: the Inbox's peek sends its own. A shell outside tuios may respond when the daemon runs with [daemon] respond_from_shell = true, and a pane may when the person gave it the respond grant with tuios set-pane-grants. An agent that wants a prompt answered should ask the person with send-agent-message -w human.")
		}
	}
	if !asPerson && !asLead {
		if why := d.childApprovalRefusal(byPane, w); why != "" {
			return nil, childApprovalForbidden(why, "")
		}
	}
	wait := respondDefaultWait
	if p.Timeout > 0 {
		wait = min(time.Duration(p.Timeout)*time.Millisecond, respondMaxWait)
	}

	slot := d.responds.slot(sess.ID + "\x00" + w.ID)
	defer d.responds.release(slot)
	slot.mu.Lock()
	defer slot.mu.Unlock()

	if verr := d.expectRefusal(sess, w.ID, p.Expect); verr != nil {
		return nil, verr
	}
	look, verr := d.lookAtPrompt(sess, w.ID)
	if verr != nil {
		return nil, verr
	}
	switch {
	case !look.found:
		return nil, promptChangedError(&look.window, look.reason)
	case p.PromptID != "" && p.PromptID != look.id:
		return nil, promptChangedError(&look.window, "the prompt on the pane is not the one prompt_id names")
	case slot.answered != "" && slot.answered == look.id:
		return nil, promptChangedError(&look.window, "this prompt was already answered, by this client or another")
	}
	if isOwnChild(byPane, look.window) && !look.prompt.Whole {
		return nil, childApprovalForbidden("tuios cannot see all of the prompt in window "+shortWindowID(look.window.ID)+", so only the person answers it", "The text is cut, or the agent can write a line that looks like the top of the prompt.")
	}
	gated := !asPerson && look.window.AgentLink != nil && look.window.ID != byPane && childPromptGated(look)
	handed := !asPerson && asLead && isOwnChild(byPane, look.window) && d.access.mayAnswerOnce(byPane, w.ID, look.id)
	if gated {
		if verr := d.leadRefusal(sess, look, byPane, d.leadKindsFor(caller, &look.window), p.PromptID, p.Action, p.Value); verr != nil {
			return nil, verr
		}
	} else if !mayAnswerAny && handed {
		if p.PromptID == "" {
			return nil, invalidParam("prompt_id", "prompt_id is required: a lead answers only a prompt that it has read. peek-prompt gives it")
		}
	} else if !mayAnswerAny {
		return nil, childApprovalForbidden("the person lets this pane answer only the start-up prompts and the tool calls of its child agents, and window "+shortWindowID(look.window.ID)+" shows another prompt", "")
	}
	if asParent && !gated && look.prompt.Kind != "" && look.prompt.Kind != harness.PromptKindQuestion {
		return nil, childApprovalForbidden("window "+shortWindowID(look.window.ID)+" is your child agent, but its screen shows a "+look.prompt.Kind+" prompt, which only the person answers", "")
	}
	reply, err := look.prompt.Resolve(p.Action, p.Value)
	if err != nil {
		return nil, hintedVerbError(ErrVerbInvalidParams, "action: "+err.Error(), &VerbHint{
			Param:     "action",
			Available: look.prompt.Actions(),
			Detail:    "The actions this prompt offers now are listed. Anything else is answered in the pane.",
		})
	}
	var seen []string
	if byPane != "" {
		seen = d.promptRisk(sess, look.window, look.prompt)
	}
	if verr := d.respondRiskRefusal(sess, w.ID, look.prompt, p.Action, reply, p.RiskAck, byPane != "", seen); verr != nil {
		return nil, verr
	}
	pty := sess.GetPTY(look.window.PTYID)
	if pty == nil {
		return nil, hintedVerbError(ErrVerbPTYNotFound, "the pane's shell has exited", nil)
	}
	hidden := 0
	if reply.Text != "" {
		reply.Text, hidden = invisible.StripHidden(reply.Text)
		if strings.TrimSpace(promptBody(reply.Text)) == "" {
			return nil, invalidParam("value", "Type an answer.")
		}
	}
	current, verr := d.lookAtPrompt(sess, w.ID)
	if verr != nil {
		return nil, verr
	}
	if !current.found || current.id != look.id || !current.prompt.Answerable() {
		return nil, promptChangedError(&look.window, "The prompt changed. Check the pane.")
	}
	fresh, resolveErr := current.prompt.Resolve(p.Action, p.Value)
	if resolveErr != nil || !slices.Equal(fresh.Move, reply.Move) || !slices.Equal(fresh.Keys, reply.Keys) || !slices.Equal(fresh.BeforeText, reply.BeforeText) {
		return nil, promptChangedError(&look.window, "The selection changed. Check the pane.")
	}
	if verr := d.expectRefusal(sess, w.ID, p.Expect); verr != nil {
		return nil, verr
	}
	ended := asPerson && d.personAnswers(w.ID)
	if ended {
		defer func() { go d.childWaitAgain(w.ID) }()
	}
	if verr := d.moveToAnswer(sess, pty, look, p.Action, p.Value, reply, wait); verr != nil {
		return nil, verr
	}
	if len(reply.BeforeText) > 0 {
		if _, err := pty.Write(reply.BeforeText); err != nil {
			return nil, promptWriteError(err)
		}
		deadline := time.Now().Add(min(wait, 2*time.Second))
		for {
			current, err := d.readPrompt(sess, w.ID, true)
			if err == nil && look.sameMenu(current) && current.prompt.TextEditor() && current.prompt.Answerable() {
				break
			}
			if time.Now().After(deadline) || d.ctx.Err() != nil {
				return nil, hintedVerbError(ErrVerbTimeout, "The answer field did not open. Open the pane to answer.", nil)
			}
			time.Sleep(respondPoll)
		}
	}
	pty.answered.Store(&typedAnswer{prompt: look.id, at: time.Now().UnixNano()})
	if reply.Text != "" {
		ctx := d.ctx
		if len(reply.BeforeText) > 0 || look.prompt.TextEditor() {
			ctx = withSubmitGuard(ctx, func() *verbError {
				current, err := d.readPrompt(sess, w.ID, true)
				if err != nil {
					return err
				}
				if !look.sameMenu(current) || !current.prompt.TextEditor() {
					return hintedVerbError(ErrVerbInvalidParams, "The answer field changed. Open the pane to answer.", nil)
				}
				return nil
			})
		}
		if _, werr := submitPrompt(ctx, pty, reply.Text, d.inputProfileFor(sess, w.ID)); werr != nil {
			return nil, promptWriteError(werr)
		}
	} else if _, werr := pty.Write(reply.Keys); werr != nil {
		return nil, promptWriteError(werr)
	}
	slot.answered = look.id
	if handed && d.access.useOnce(byPane, w.ID, look.id) {
		d.countHanded(byPane, leadKindOf(look.prompt))
	}
	if gated || handed {
		d.recordLeadAnswer(sess, &look.window, byPane, look.prompt, look.id, p.Action, reply, handed)
		LogBasic("respond: %s %s on %s/%s (prompt %s), by lead pane %s that the person let answer it", p.Action, reply.Sent, sess.Name(), shortWindowID(w.ID), look.id, shortWindowID(byPane))
	} else if byPane != "" {
		LogBasic("respond: %s %s on %s/%s (prompt %s), by pane %s under its respond grant", p.Action, reply.Sent, sess.Name(), shortWindowID(w.ID), look.id, shortWindowID(byPane))
	} else {
		LogBasic("respond: %s %s on %s/%s (prompt %s)", p.Action, reply.Sent, sess.Name(), shortWindowID(w.ID), look.id)
	}

	settledBy, now := d.waitPromptAnswered(sess, w.ID, look, wait)
	out := map[string]any{
		"type":              "prompt_response",
		"session":           sess.Name(),
		"window":            w.ID,
		"action":            p.Action,
		"sent":              reply.Sent,
		"prompt_id":         look.id,
		"settled_by":        settledBy,
		"state":             now.AgentState.Name(),
		"message":           printableLine(now.AgentMessage),
		"invisible_removed": hidden,
	}
	if byPane != "" {
		out["by_pane"] = byPane
	}
	if now.AgentState == AgentStateNeedsInput && settledBy == respondSettledPrompt {
		d.childWaits.again(w.ID)
		if now.AgentLink != nil {
			go d.childWaitLook(w.ID)
		}
	}
	return out, nil
}

const (
	respondSettledState   = "state"
	respondSettledPrompt  = "prompt"
	respondSettledTimeout = "timeout"
	respondSettledGone    = "gone"
)

func (d *Daemon) moveToAnswer(sess *Session, pty *PTY, look promptLook, action, value string, reply harness.Reply, wait time.Duration) *verbError {
	if len(reply.Move) == 0 {
		return nil
	}
	if _, err := pty.Write(reply.Move); err != nil {
		return promptWriteError(err)
	}
	for deadline := time.Now().Add(min(wait, 2*time.Second)); ; time.Sleep(respondPoll) {
		current, err := d.readPrompt(sess, look.window.ID, true)
		if err == nil && look.sameMenu(current) {
			next, e := current.prompt.Resolve(action, value)
			if e == nil && current.prompt.Ready(next) && slices.Equal(next.Keys, reply.Keys) && slices.Equal(next.BeforeText, reply.BeforeText) {
				return nil
			}
		}
		if time.Now().After(deadline) || d.ctx.Err() != nil {
			return hintedVerbError(ErrVerbTimeout, "The selection did not change. Open the pane to answer.", nil)
		}
	}
}

func (d *Daemon) waitPromptAnswered(sess *Session, windowID string, answered promptLook, wait time.Duration) (string, WindowState) {
	deadline := time.Now().Add(wait)
	var promptGoneAt time.Time
	for {
		look, verr := d.readPrompt(sess, windowID, true)
		same := look.found && answered.prompt.SameQuestion(look.prompt)
		if same {
			promptGoneAt = time.Time{}
		}
		switch {
		case verr != nil:
			return respondSettledGone, WindowState{ID: windowID}
		case !same && look.window.AgentState != AgentStateNeedsInput:
			return respondSettledState, look.window
		case !same && promptGoneAt.IsZero():
			promptGoneAt = time.Now()
			if pty := sess.GetPTY(look.window.PTYID); pty != nil {
				pty.runScreenLook()
			}
			continue
		case !same && time.Since(promptGoneAt) >= respondStateGrace:
			return respondSettledPrompt, look.window
		case !time.Now().Before(deadline):
			if !same {
				return respondSettledPrompt, look.window
			}
			return respondSettledTimeout, look.window
		}
		select {
		case <-d.ctx.Done():
			return respondSettledTimeout, look.window
		case <-time.After(respondPoll):
		}
	}
}

func isAnswerAction(a string) bool {
	return slices.Contains(harness.AnswerActions, a)
}

func childApprovalForbidden(why, way string) *verbError {
	if way != "" {
		way += " "
	}
	return verbErrDetail(ErrVerbForbidden, "respond is refused: "+why, "Nothing was pressed. "+way+"The approval is in the person's Inbox. Ask the person with send-agent-message -w human.")
}
