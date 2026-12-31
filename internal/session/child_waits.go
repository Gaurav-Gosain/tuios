package session

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
)

const (
	childLookTries   = 6
	childLookEvery   = 250 * time.Millisecond
	childLookSettle  = 100 * time.Millisecond
	childUnreadAfter = 5 * time.Second
	childEndSettle   = 5 * time.Second
	childLinesInMail = 40
)

type childWait struct {
	childWaitRecord
	pause *childPause
}

type childWaitRecord struct {
	Key       string    `json:"key,omitempty"`
	May       bool      `json:"may,omitempty"`
	Since     time.Time `json:"since,omitzero"`
	TimedLead PaneRef   `json:"timed_lead,omitzero"`
	Expired   bool      `json:"expired,omitempty"`
	ForPerson bool      `json:"for_person,omitempty"`
	Paused    bool      `json:"paused,omitempty"`
}

type childWaitTable struct {
	mu    sync.Mutex
	waits map[string]*childWait
	count atomic.Int32
	clock *waitClock
}

func (t *childWaitTable) known(window, key string, may bool) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	w := t.waits[window]
	return w != nil && w.Key == key && w.May == may
}

func (t *childWaitTable) tell(window string, p childPrompt, lead PaneRef) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	w := t.waits[window]
	if p.expired() {
		if w == nil || w.Key != p.key || w.TimedLead.Window == "" {
			return false
		}
		w.TimedLead, w.Expired = PaneRef{}, true
		return true
	}
	if w == nil {
		if t.waits == nil {
			t.waits = make(map[string]*childWait)
		}
		w = &childWait{childWaitRecord: childWaitRecord{Since: time.Now()}}
		t.waits[window] = w
		t.count.Add(1)
	} else if w.Key == p.key && (w.Expired || w.May == p.may) {
		return false
	}
	w.Key, w.May, w.Expired, w.ForPerson = p.key, p.may, false, p.forPerson()
	w.TimedLead = PaneRef{}
	if p.clock != "" {
		w.TimedLead = lead
	}
	return true
}

type childPause struct{ timer *time.Timer }

func (t *childWaitTable) pauseWait(window string, over func(*childPause)) {
	if t.count.Load() == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if w := t.waits[window]; w != nil && w.pause == nil {
		w.startPause(t.clock, over)
	}
}

func (w *childWait) startPause(clock *waitClock, over func(*childPause)) {
	pause := new(childPause)
	pause.timer = clock.AfterFunc(childEndSettle, func() { over(pause) })
	w.pause = pause
}

func (t *childWaitTable) goOn(window string) {
	if t.count.Load() == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	w := t.waits[window]
	if w == nil || w.pause == nil {
		return
	}
	w.pause.timer.Stop()
	w.pause = nil
	if !w.ForPerson {
		w.Key = ""
	}
}

func (t *childWaitTable) again(window string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if w := t.waits[window]; w != nil {
		w.Key = ""
	}
}

func (t *childWaitTable) end(window string, pause *childPause) *childWait {
	if t.count.Load() == 0 {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	w := t.waits[window]
	if w == nil || pause != nil && w.pause != pause {
		return nil
	}
	if w.pause != nil {
		w.pause.timer.Stop()
	}
	delete(t.waits, window)
	t.count.Add(-1)
	return w
}

func (t *childWaitTable) holds(window string) bool {
	if t.count.Load() == 0 {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	w := t.waits[window]
	return w != nil && w.pause == nil
}

func (t *childWaitTable) handoffState() map[string]childWaitRecord {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]childWaitRecord, len(t.waits))
	for window, w := range t.waits {
		rec := w.childWaitRecord
		rec.Paused = w.pause != nil
		out[window] = rec
	}
	return out
}

func (t *childWaitTable) restore(waits map[string]childWaitRecord, over func(string, *childPause)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.waits = make(map[string]*childWait, len(waits))
	for window, rec := range waits {
		w := &childWait{childWaitRecord: rec}
		if rec.Paused {
			w.startPause(t.clock, func(pause *childPause) { over(window, pause) })
		}
		t.waits[window] = w
	}
	t.count.Store(int32(len(waits))) //nolint:gosec // one for each pane at most
}

func (d *Daemon) noteChildWaitEvent(ev SessionEvent) {
	switch ev.Type {
	case EventWindowClosed:
		d.childWaitEnded(ev.Window, "its pane closed", nil)
		d.leadMailMu.Lock()
		for key := range d.leadMail {
			if pane, _, _ := strings.Cut(key, "\x00"); pane == ev.Window {
				delete(d.leadMail, key)
			}
		}
		d.leadMailMu.Unlock()
		d.trustedRepos.windowClosed(ev.Window)
	case EventAgentState, eventAttentionDetail:
		if ev.State != AgentStateNeedsInput.Name() {
			d.childWaits.pauseWait(ev.Window, func(pause *childPause) { d.childPauseOver(ev.Window, "it is "+ev.State, pause) })
			return
		}
		d.childWaits.goOn(ev.Window)
		go func() {
			if ev.hookHarness == "" && ev.link.linked {
				d.childWaitLook(ev.Window)
			}
			if !d.trustPromptLook(ev.Window) && ev.hookHarness != "" && ev.link.linked {
				d.childWaitLook(ev.Window)
			}
		}()
	}
}

func (d *Daemon) childPauseOver(window, why string, pause *childPause) {
	if d.ctx.Err() == nil {
		d.childWaitEnded(window, why, pause)
	}
}

func (d *Daemon) childWaitEnded(window, why string, pause *childPause) {
	if wait := d.childWaits.end(window, pause); wait != nil {
		LogBasic("Child agent %s waits no more after %s: %s", shortWindowID(window), time.Since(wait.Since).Round(100*time.Millisecond), why)
		if wait.TimedLead.Window != "" {
			go d.endApprovalMail(wait.TimedLead, window)
		}
	}
}

func (d *Daemon) endApprovalMail(lead PaneRef, window string) {
	body := "The Claude Code approval timer ended in pane " + shortWindowID(window) + ". Check the pane for the result."
	d.mailParent(lead, "", nil, WindowState{ID: window}, "Claude Code approval ended", body, "", "")
}

func (d *Daemon) noteChildScreen(window string) {
	if d.childWaits.holds(window) {
		go d.childWaitRouted(window, false)
	}
}

func (d *Daemon) childWaitLook(window string) {
	for try := 1; !d.childWaitRouted(window, try >= childLookTries); try++ {
		select {
		case <-d.ctx.Done():
			return
		case <-time.After(childLookEvery):
		}
	}
}

type childPrompt struct {
	clock      string
	key        string
	lines      []string
	options    []harness.Option
	may        bool
	mayDeny    bool
	once       bool
	startup    bool
	question   bool
	answerable bool
	partial    bool
	asked      bool
	unread     bool
	id         string
}

const unreadQuestion = "It waits, but tuios cannot read the question."

func blankLines(lines []string) bool {
	return !slices.ContainsFunc(lines, func(l string) bool { return strings.TrimSpace(l) != "" })
}

func (d *Daemon) promptUnsettled(w WindowState) bool {
	return d.clock.Since(time.Unix(0, w.AgentStateAt)) < childUnreadAfter
}

func (d *Daemon) childWaitRouted(window string, last bool) bool {
	sess := d.sessionHoldingWindow(window)
	if sess == nil {
		return true
	}
	w, ok := findWindowState(sess.GetState(), window)
	if !ok || w.AgentLink == nil || w.StartedBy == nil || w.AgentState != AgentStateNeedsInput {
		return true
	}
	lead := *w.StartedBy
	leadSess := d.sessionHoldingWindow(lead.Window)
	if leadSess == nil {
		d.attention.releaseParentHold(sess.Name(), window)
		return true
	}
	lw, ok := findWindowState(leadSess.GetState(), lead.Window)
	if !ok {
		d.attention.releaseParentHold(sess.Name(), window)
		return true
	}
	hold := d.leadHold(leadSess, lw)
	delegated := w.Delegation != nil && !delegateFinished(w.Delegation.State) && !AgentKindReachesPerson(agentBlockedBy(w))
	limited := delegated || d.attention.limitParentHold(sess.Name(), window, hold)
	look, verr := d.lookAtPrompt(sess, window)
	if verr != nil {
		return true
	}
	blocked := agentBlockedBy(w)
	if !look.found && !last && blocked != harness.PromptKindAuth {
		return false
	}
	if look.found {
		d.access.onlyPrompt(window, look.id)
	}
	p := d.childPromptOf(sess, w, lead.Window, look)
	if p.question && w.Delegation != nil && !delegateFinished(w.Delegation.State) {
		return true
	}
	if blocked != harness.PromptKindAuth && len(p.options) == 0 && blankLines(p.lines) {
		if d.promptUnsettled(w) {
			return false
		}
		p.may, p.mayDeny, p.partial, p.unread = false, false, false, true
	}
	if look.found && !d.childWaits.known(window, p.key, p.may) {
		time.Sleep(childLookSettle)
		again, verr := d.lookAtPrompt(sess, window)
		key, _ := approvalClock(w, promptKey(again.prompt))
		if (!last || p.clock != "") && (verr != nil || !again.found || key != p.key) {
			return last
		}
	}
	offer := ""
	if p.startup && !p.may {
		offer = windowNameOrID(lw)
	}
	if !p.question && !d.attention.setLeadOffer(sess.Name(), window, offer) && !last {
		return false
	}
	var full *verbError
	if offer != "" {
		full = d.offerLeadAccess(lw, window, look.id)
	}
	if !p.may {
		d.attention.releaseParentHold(sess.Name(), window)
	}
	if !limited && !d.attention.limitParentHold(sess.Name(), window, hold) && !last {
		return false
	}
	if full == nil && p.forPerson() && !p.expired() && d.promptUnsettled(w) {
		d.clock.AfterFunc(childUnreadAfter-d.clock.Since(time.Unix(0, w.AgentStateAt)), func() {
			if d.ctx.Err() == nil {
				d.childWaitLook(window)
			}
		})
		return true
	}
	if !d.childWaits.tell(window, p, lead) {
		return true
	}
	if p.expired() {
		d.endApprovalMail(lead, window)
		return true
	}
	if p.question && !d.attention.parentFirst.Load() && !p.may {
		return true
	}
	held := p.may && d.attention.holdForLead(sess.Name(), window, hold)
	p.asked = !held
	name := QuotedAgentName(windowNameOrID(w), 40)
	LogBasic("Child agent %s waits on a prompt (%s). Its lead %s may answer it: %t", shortWindowID(window), cmp.Or(blocked, "no kind"), shortWindowID(lead.Window), p.may)
	subject := "Your agent " + name + " waits on a prompt"
	if p.question {
		subject = "Your agent " + name + " asks a question"
	}
	body := d.childWaitWords(sess, w, p)
	if full != nil {
		LogError("tuios could not ask the person if agent %s may answer its child %s: %s", shortWindowID(lead.Window), shortWindowID(window), full.Message)
		subject = "tuios could not ask the person for you"
		body = "The agent in pane " + shortWindowID(window) + " waits on a startup question. Too many requests for access wait for the person, so tuios did not ask if you may answer it. " +
			"tuios asks when a place is free. Tell the person that the agent waits."
	}
	if p.clock != "" {
		if p.may || p.mayDeny {
			body = "Run tuios peek-prompt " + paneArgs(sess, w.ID) + ". Replace PROMPT_ID with the current ID. " + body
		}
		body = p.deadline() + body
	}
	mailID := d.mailParent(lead, "", sess, w, subject, body, "", "")
	if mailID == 0 {
		if held {
			d.attention.releaseParentHold(sess.Name(), window)
		}
		return true
	}
	d.hurryMailWake(lead.Window, mailID)
	return true
}

func (d *Daemon) childPromptOf(sess *Session, w WindowState, lead string, look promptLook) childPrompt {
	blocked := agentBlockedBy(w)
	p := childPrompt{question: !AgentKindReachesPerson(blocked)}
	if !look.found {
		p.lines = d.delegateQuestionOf(sess, w).Lines
		p.key, p.clock = approvalClock(w, blocked+"\x00"+strings.Join(p.lines, "\n"))
		return p
	}
	p.key, p.clock = approvalClock(w, promptKey(look.prompt))
	p.id = look.id
	for _, l := range look.prompt.Lines {
		p.lines = append(p.lines, printableLine(l))
	}
	for _, o := range look.prompt.Options {
		p.options = append(p.options, harness.Option{N: o.N, Label: printableLine(o.Label)})
	}
	p.answerable, p.partial = look.prompt.Answerable(), !look.prompt.Whole
	if p.partial {
		p.question = p.question && !childPromptGated(look)
		return p
	}
	if childPromptGated(look) {
		kind := leadKindOf(look.prompt)
		p.question = false
		p.startup = kind == leadStartup && p.answerable
		p.once = d.access.mayAnswerOnce(lead, w.ID, look.id)
		p.may = p.answerable && (p.once || d.manager.grants.leadOf(lead)&kind != 0)
		if p.may && d.leadMayOnlyDeny(sess, w, look.prompt) {
			p.may, p.mayDeny = false, true
		}
		return p
	}
	kind := look.prompt.Kind
	p.once = d.access.mayAnswerOnce(lead, w.ID, look.id)
	p.may = p.answerable && p.once || p.answerable && p.question && d.attention.parentFirst.Load() && blocked == harness.PromptKindQuestion && (kind == "" || kind == harness.PromptKindQuestion)
	return p
}

var autoBlockClock = lazyre.New(`(?i)\bwill\s+automatically\s+block\s+this\s+request\s+in\s+([0-9]{1,4}:[0-5][0-9])\b`)

func approvalClock(w WindowState, key string) (string, string) {
	if w.AgentHarness != "claude-code" || agentBlockedBy(w) != harness.PromptKindApproval {
		return key, ""
	}
	m := autoBlockClock().FindStringSubmatchIndex(key)
	if m == nil {
		return key, ""
	}
	return key[:m[2]] + key[m[3]:], key[m[2]:m[3]]
}

func (p childPrompt) forPerson() bool { return !p.may && !p.mayDeny }

func (p childPrompt) expired() bool {
	return p.clock != "" && strings.Trim(p.clock, "0:") == ""
}

func (p childPrompt) deadline() string {
	mins, secs, _ := strings.Cut(p.clock, ":")
	m, _ := strconv.Atoi(mins)
	s, _ := strconv.Atoi(secs)
	at := time.Now().UTC().Add(time.Duration(60*m+s) * time.Second)
	return "If nobody answers, Claude Code automatically blocks this request at " + at.Format("15:04:05 MST") + ". The timer shows " + p.clock + ". "
}

func promptKey(p harness.Prompt) string {
	var b strings.Builder
	b.WriteString(p.Kind)
	for _, l := range p.Lines {
		b.WriteString("\n")
		b.WriteString(strings.TrimSpace(strings.TrimLeft(printableLine(l), " \t❯›>│|")))
	}
	for _, o := range p.Options {
		fmt.Fprintf(&b, "\n%d.%s", o.N, printableLine(o.Label))
	}
	return b.String()
}

func (d *Daemon) childWaitWords(sess *Session, w WindowState, p childPrompt) string {
	if p.clock != "" && (p.may || p.mayDeny) {
		p.id = "PROMPT_ID"
	}
	if p.mayDeny {
		return "[tuios: a risk rule matched this call, so only the person can allow it. " + personPresses(windowNameOrID(w), w, p) +
			" To deny it, run tuios respond " + paneArgs(sess, w.ID) + " --prompt-id " + p.id + " deny]"
	}
	if p.unread {
		return "[tuios: " + unreadQuestion + " " + personPresses(windowNameOrID(w), w, p) + "]"
	}
	if p.partial {
		p.options = nil
		return "[tuios: tuios cannot see all of this prompt, so only the person can answer it. " + personPresses(windowNameOrID(w), w, p) + "]"
	}
	if !p.may {
		return "[tuios: only the person can answer this. " + personPresses(windowNameOrID(w), w, p) + "]"
	}
	lines := slices.Clone(p.lines)
	for _, o := range p.options {
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, o.Label) }) {
			lines = append(lines, strconv.Itoa(o.N)+". "+o.Label)
		}
	}
	at := paneArgs(sess, w.ID)
	head := "The prompt:\n"
	if n := len(lines); n > childLinesInMail {
		lines = lines[n-childLinesInMail:]
		head = "These are the last " + strconv.Itoa(childLinesInMail) + " lines of the prompt. Before you answer, read all of it with tuios peek-prompt " + at + ":\n"
	}
	body := head + strings.Join(UntrustedBodyLines(strings.Join(lines, "\n"), UntrustedGutter), "\n") + "\n\n"
	respond := "tuios respond " + at + " --prompt-id " + p.id + " "
	one := ""
	if p.once {
		one = "the person lets you answer this one prompt. "
	}
	if p.question {
		person := "The person is asked if it still waits in a while."
		if p.asked {
			person = "The person is asked too."
		}
		return body + "[tuios: " + one + "Answer it with " + respond + "choose N. " + person + "]"
	}
	if !p.once {
		one = "the person lets you answer this. "
	}
	return body + "[tuios: " + one + "Read the prompt, then run " + respond + "approve, or " + respond + "deny. The person sees each answer.]"
}

func personPresses(name string, w WindowState, p childPrompt) string {
	if agentBlockedBy(w) == harness.PromptKindAuth {
		return "They sign in in the pane “" + name + "”."
	}
	if !p.answerable || len(p.options) == 0 {
		return "They open the pane “" + name + "” and answer it there."
	}
	keys := make([]string, len(p.options))
	for i, o := range p.options {
		keys[i] = strconv.Itoa(o.N) + " (“" + strings.NewReplacer("“", "", "”", "").Replace(cutUTF8(o.Label, 40)) + "”)"
	}
	return "In the pane “" + name + "” they press " + strings.Join(keys, " or ") + "."
}

func parentMayRespond(pa *paneAuth, target WindowState) bool {
	return isOwnChild(pa.provenPane(), target) && agentBlockedBy(target) == harness.PromptKindQuestion
}
