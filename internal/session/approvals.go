package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
	"github.com/Gaurav-Gosain/tuios/internal/risk"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// Approval decisions. They are wire values: the decision reply-approval takes
// and request-approval returns.
const (
	// ApprovalOnce allows this one call.
	ApprovalOnce = "once"
	// ApprovalAlways allows it and tells the harness to stop asking for calls
	// like it, in whatever way the harness does that.
	ApprovalAlways = "always"
	// ApprovalDeny refuses the call.
	ApprovalDeny = "deny"
	// ApprovalAsk is not a decision: it ends the hold with none, so the
	// harness asks in its pane. It is what going to the pane means.
	ApprovalAsk = "ask"
)

var approvalDecisions = []string{ApprovalOnce, ApprovalAlways, ApprovalDeny}

var approvalReplies = []string{ApprovalOnce, ApprovalAlways, ApprovalDeny, ApprovalAsk}

const (
	approvalEndAnswered   = AttentionClosedAnswered
	approvalEndTimeout    = "timeout"
	approvalEndDisabled   = "disabled"
	approvalEndNotBlocked = "not_blocked"
	approvalEndSuperseded = "superseded"
	approvalEndHandedBack = "handed_back"
	approvalEndViewed     = "viewed"
	approvalEndCallerGone = "caller_gone"
	approvalEndShutdown   = "shutdown"
	approvalEndNotShown   = "not_shown"
	approvalEndChanged    = "changed"
	approvalEndResolved   = AttentionClosedResolved
)

// DefaultApprovalHold is how long a hold lasts when the config names none.
const DefaultApprovalHold = 120 * time.Second

var (
	minApprovalHold = 10 * time.Second
	maxApprovalHold = 300 * time.Second
)

const approvalSettledMax = 256

const approvalMaxMessage = 500

// ApprovalPolicy is the [agents.approvals] table as the daemon uses it.
type ApprovalPolicy struct {
	// Enabled holds the harness ids whose approvals may be held, canonical.
	Enabled map[string]bool
	// Hold is how long a hold lasts, already bounded.
	Hold time.Duration
	// Plans says a plan may be held too (hold_plans), for the same harnesses.
	Plans bool
	// Risk are the rules that mark an approval risky: the shipped ones and
	// the person's, from [agents.approvals.risk]. See internal/risk.
	Risk []risk.Rule
	// PanesMayAllow lets a pane with the respond grant allow a risky prompt.
	PanesMayAllow bool
}

// ApprovalPolicyFromConfig reads the table. Harness names are resolved to the
// ids hooks report under, so claude and claude-code are the same harness.
func ApprovalPolicyFromConfig(c config.ApprovalsConfig) ApprovalPolicy {
	p := ApprovalPolicy{
		Hold:          time.Duration(c.HoldSeconds) * time.Second,
		Plans:         c.PlansHeld(),
		Risk:          risk.FromConfig(c.Risk),
		PanesMayAllow: c.Risk.PanesMayAllow,
	}
	for _, name := range c.Enabled {
		id := canonicalHarness(name)
		if id == "" {
			continue
		}
		if p.Enabled == nil {
			p.Enabled = make(map[string]bool)
		}
		p.Enabled[id] = true
	}
	return p
}

// Holds reports whether the Inbox may answer a prompt of harness, or a plan.
func (p ApprovalPolicy) Holds(harness string, plan bool) bool {
	return p.Enabled[canonicalHarness(harness)] && (!plan || p.Plans)
}

func narrowApprovalPolicy(was, next ApprovalPolicy) (kept ApprovalPolicy, waits bool) {
	kept = next
	for _, r := range was.Risk {
		found := false
		for _, item := range next.Risk {
			if r.Same(item) {
				found = true
				break
			}
		}
		if !found {
			kept.Risk = append(slices.Clone(kept.Risk), r)
			waits = true
		}
	}
	if next.PanesMayAllow && !was.PanesMayAllow {
		kept.PanesMayAllow = false
		waits = true
	}
	return kept, waits
}

func canonicalHarness(name string) string {
	if id, ok := integration.Canonical(name); ok {
		return id
	}
	return strings.ToLower(strings.TrimSpace(name))
}

func (p ApprovalPolicy) holdFor() time.Duration {
	switch {
	case p.Hold <= 0:
		return DefaultApprovalHold
	case p.Hold < minApprovalHold:
		return minApprovalHold
	case p.Hold > maxApprovalHold:
		return maxApprovalHold
	}
	return p.Hold
}

// SetApprovalPolicy replaces the approval policy. Holds already running keep
// the length they started with.
func (d *Daemon) SetApprovalPolicy(p ApprovalPolicy) {
	d.approvals.Store(&p)
	if d.attention != nil {
		d.attention.setRisk(p.Risk)
	}
}

func (d *Daemon) approvalPolicy() ApprovalPolicy {
	if p := d.approvals.Load(); p != nil {
		return *p
	}
	return ApprovalPolicy{}
}

type approvalOutcome struct {
	Decision string
	Message  string
	Reason   string
	By       string
}

type approvalHold struct {
	id            string
	itemID        string
	session       string
	window        string
	options       []string
	summary       string
	latest        string
	kind          string
	tool, target  string
	root, runDir  string
	risk          []risk.Hit
	plan, planSHA string
	edit          *integration.EditBody
	editSHA       string
	denyMessage   bool
	done          chan approvalOutcome
}

func newApprovalID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strings.ReplaceAll(time.Now().Format("150405.000000000"), ".", "")
	}
	return hex.EncodeToString(b[:])
}

type holdSpec struct {
	session, window            string
	kind                       string
	summary                    string
	options                    []string
	scope                      []string
	expires                    time.Time
	tool, target, root, runDir string
	risk                       []risk.Hit
	plan                       string
	edit                       *integration.EditBody
	denyMessage                bool
}

func (a *attentionStore) startHold(spec holdSpec) (*approvalHold, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if sid, ok := a.snoozedKey[attentionKey(AttentionApproval, spec.session, spec.window, 0)]; ok && a.snoozed[sid].Kind == AttentionApproval {
		a.wakeLocked(sid)
	}
	id, ok := a.byKey[attentionKey(AttentionApproval, spec.session, spec.window, 0)]
	if !ok || (a.items[id].Kind != AttentionApproval && a.items[id].Kind != AttentionPlan) {
		return nil, approvalEndNotBlocked
	}
	it := a.items[id]
	if it.RequestID != "" {
		a.endHoldLocked(it.RequestID, approvalOutcome{Reason: approvalEndSuperseded}, false)
	}
	if a.holds == nil {
		a.holds = make(map[string]*approvalHold)
	}
	kind := spec.kind
	if kind != AttentionPlan {
		kind = AttentionApproval
	}
	h := &approvalHold{
		id:          newApprovalID(),
		itemID:      id,
		session:     spec.session,
		window:      spec.window,
		options:     slices.Clone(spec.options),
		summary:     spec.summary,
		kind:        kind,
		tool:        spec.tool,
		target:      spec.target,
		root:        spec.root,
		runDir:      spec.runDir,
		risk:        slices.Clone(spec.risk),
		denyMessage: spec.denyMessage,
		done:        make(chan approvalOutcome, 1),
	}
	if kind == AttentionPlan {
		h.plan, h.planSHA = spec.plan, planDigest(spec.plan)
	} else if spec.edit != nil {
		body := *spec.edit
		body.Hunks = slices.Clone(spec.edit.Hunks)
		h.edit, h.editSHA = &body, body.Digest()
	}
	scope := spec.scope
	if !slices.Contains(spec.options, ApprovalAlways) {
		scope = nil
	}
	a.holds[h.id] = h
	a.rev++
	a.asksAgainLocked(it, h)
	it.RequestID, it.Options, it.Expires = h.id, h.options, spec.expires.UnixNano()
	it.Summary, it.AlwaysScope = spec.summary, slices.Clone(scope)
	it.Kind, it.Risk, it.DenyMessage = kind, stickyRisk(it.Risk, risk.Names(h.risk)), h.denyMessage
	it.PlanLines, it.PlanSHA = 0, h.planSHA
	if kind == AttentionPlan {
		it.PlanLines = planLineCount(h.plan)
	}
	it.HeldEdit, it.EditLines = h.edit != nil, 0
	if h.edit != nil {
		it.EditLines = h.edit.Lines()
	}
	it.Seq = a.rev
	a.publish(attentionEvent(AttentionUpdated, *it))
	a.changedLocked()
	return h, ""
}

func (a *attentionStore) asksAgainLocked(it *AttentionItem, h *approvalHold) {
	if it.held != "" {
		it.Since, it.Risk = time.Now().UnixNano(), nil
		if it.Summary != it.held {
			it.Risk = risk.Names(a.riskOfLine(it.Summary, h.root, h.runDir))
		}
	}
	it.held = h.summary
}

func (a *attentionStore) endHold(requestID string, out approvalOutcome) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.endHoldLocked(requestID, out, true)
}

func (a *attentionStore) endHoldLocked(requestID string, out approvalOutcome, clearItem bool) bool {
	h, ok := a.holds[requestID]
	if !ok {
		return false
	}
	delete(a.holds, requestID)
	a.rememberLocked(requestID, out)
	h.done <- out
	if !clearItem {
		return true
	}
	if it, ok := a.items[h.itemID]; ok && it.RequestID == requestID {
		a.rev++
		it.RequestID, it.Options, it.Expires, it.AlwaysScope = "", nil, 0, nil
		if h.latest != "" {
			it.Summary = h.latest
		}
		it.Kind, it.DenyMessage, it.PlanLines, it.PlanSHA = AttentionApproval, false, 0, ""
		it.HeldEdit, it.EditLines = false, 0
		it.Risk = stickyRisk(it.Risk, risk.Names(a.riskOfLine(it.Summary, h.root, h.runDir)))
		it.Seq = a.rev
		a.publish(attentionEvent(AttentionUpdated, *it))
		a.changedLocked()
	}
	return true
}

func (a *attentionStore) rememberLocked(requestID string, out approvalOutcome) {
	if a.settled == nil {
		a.settled = make(map[string]approvalOutcome)
	}
	if _, ok := a.settled[requestID]; !ok {
		a.settledOrder = append(a.settledOrder, requestID)
	}
	a.settled[requestID] = out
	for len(a.settledOrder) > approvalSettledMax {
		delete(a.settled, a.settledOrder[0])
		a.settledOrder = a.settledOrder[1:]
	}
}

func (a *attentionStore) holdOn(session, window string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, h := range a.holds {
		if h.session == session && h.window == window {
			return id, true
		}
	}
	return "", false
}

var errNoHold = errors.New("no hold")

func (a *attentionStore) answer(requestID, decision, message, by, shown string, riskAck []string, planSHA, editSHA string, now []risk.Hit) (out approvalOutcome, h approvalHold, applied bool, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	hold, ok := a.holds[requestID]
	if !ok {
		if prev, ok := a.settled[requestID]; ok {
			return prev, approvalHold{id: requestID}, false, nil
		}
		return approvalOutcome{}, approvalHold{}, false, errNoHold
	}
	if decision == ApprovalAsk {
		out = approvalOutcome{Reason: approvalEndHandedBack, By: by}
		a.endHoldLocked(requestID, out, true)
		return out, *hold, true, nil
	}
	if !slices.Contains(hold.options, decision) {
		return approvalOutcome{}, *hold, false, errBadDecision
	}
	if shown == "" && decision != ApprovalDeny {
		return approvalOutcome{}, *hold, false, errSummaryRequired
	}
	if shown != "" && shown != hold.summary {
		return approvalOutcome{Reason: approvalEndChanged}, *hold, false, nil
	}
	if decision != ApprovalDeny {
		if hold.kind == AttentionPlan && planSHA != hold.planSHA {
			return approvalOutcome{Reason: approvalEndChanged}, *hold, false, nil
		}
		if hold.edit != nil && (hold.editSHA == "" || editSHA != hold.editSHA) {
			return approvalOutcome{}, *hold, false, errEditUnreviewed
		}
		a.addHoldRiskLocked(hold, now)
		if len(hold.risk) > 0 && !sameRuleSet(riskAck, risk.Names(hold.risk)) {
			return approvalOutcome{}, *hold, false, errRiskUnacknowledged
		}
	}
	out = approvalOutcome{Decision: decision, Message: message, Reason: approvalEndAnswered, By: by}
	a.endHoldLocked(requestID, out, false)
	a.closeWithLocked(hold.itemID, AttentionClosedAnswered, func(it *AttentionItem) {
		it.Answer, it.AnsweredBy = decision, by
	})
	return out, *hold, true, nil
}

var errBadDecision = errors.New("decision not offered")

var errSummaryRequired = errors.New("summary required")

func (a *attentionStore) noteFocused(session, window string) {
	if a == nil || window == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id, ok := a.byKey[attentionKey(AttentionApproval, session, window, 0)]
	if !ok || a.items[id].RequestID == "" {
		return
	}
	a.endHoldLocked(a.items[id].RequestID, approvalOutcome{Reason: approvalEndViewed}, true)
}

const approvalMaxScope = integration.MaxScopeLines

func approvalLineShown(line string) bool {
	return line != "" && invisible.Printable(line) && attentionText(line, attentionMaxSummary) == line
}

func approvalScopeShown(scope []string) bool {
	if len(scope) == 0 || len(scope) > approvalMaxScope {
		return false
	}
	for _, line := range scope {
		if !approvalLineShown(line) {
			return false
		}
	}
	return true
}

func approvalResult(requestID string, out approvalOutcome) map[string]any {
	res := map[string]any{
		"type":       "approval_result",
		"request_id": requestID,
		"decision":   out.Decision,
		"reason":     out.Reason,
	}
	if out.Message != "" {
		res["message"] = out.Message
	}
	if out.By != "" {
		res["answered_by"] = out.By
	}
	return res
}

func (d *Daemon) verbRequestApproval(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session     string                `json:"session"`
		Window      string                `json:"window"`
		Harness     string                `json:"harness"`
		Options     []string              `json:"options"`
		Summary     string                `json:"summary"`
		Scope       []string              `json:"always_scope"`
		Kind        string                `json:"kind"`
		Plan        string                `json:"plan"`
		Tool        string                `json:"tool"`
		Target      string                `json:"target"`
		DenyMessage bool                  `json:"deny_message"`
		Cwd         string                `json:"cwd"`
		Edit        *integration.EditBody `json:"edit"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if cs != nil && cs.viaLink {
		return nil, verbErrDetail(ErrVerbForbidden, "request-approval is refused over a link: an approval is held by the hook of a pane on this machine", "Nothing was held. Run the hook on the machine the pane is on.")
	}
	if p.Kind != "" && !slices.Contains(approvalKinds, p.Kind) {
		return nil, invalidParam("kind", "kind is approval or plan", approvalKinds...)
	}
	isPlan := p.Kind == AttentionPlan
	switch {
	case isPlan && strings.TrimSpace(p.Plan) == "":
		return nil, invalidParam("plan", "plan is required with kind plan: the plan's text")
	case !isPlan && p.Plan != "":
		return nil, invalidParam("plan", "plan is only taken with kind plan")
	case len(p.Plan) > approvalMaxPlan || !utf8.ValidString(p.Plan):
		return nil, invalidParam("plan", "plan must be UTF-8 text of at most "+strconv.Itoa(approvalMaxPlan)+" bytes")
	case len(p.Tool) > approvalMaxTool:
		return nil, invalidParam("tool", "tool is longer than "+strconv.Itoa(approvalMaxTool)+" bytes")
	case len(p.Target) > approvalMaxTarget:
		return nil, invalidParam("target", "target is longer than "+strconv.Itoa(approvalMaxTarget)+" bytes")
	}
	if p.Edit != nil {
		if verr := checkEditRequest(p.Edit, isPlan, p.Tool, p.Target, p.Summary); verr != nil {
			return nil, verr
		}
	} else if !isPlan && fileToolCall(p.Tool, p.Summary) {
		return nil, invalidParam("edit", "edit is required for a file tool: an edit is only held with its whole body")
	}
	harnessID := canonicalHarness(p.Harness)
	if harnessID == "" {
		return nil, invalidParam("harness", "harness is required: the id of the harness whose prompt this is, e.g. claude-code")
	}
	if p.Window == "" {
		return nil, invalidParam("window", "window is required: the pane whose prompt is held, normally $TUIOS_PANE_ID")
	}
	if p.Summary == "" {
		return nil, invalidParam("summary", "summary is required: the line the person answers from, the message the hook reported")
	}
	options := p.Options
	if len(options) == 0 {
		options = []string{ApprovalOnce, ApprovalDeny}
	}
	for _, o := range options {
		if !slices.Contains(approvalDecisions, o) {
			return nil, invalidParam("options", "options: "+echoName(o)+" is not a decision", approvalDecisions...)
		}
	}
	if slices.Contains(options, ApprovalAlways) && (p.Edit != nil || !approvalScopeShown(p.Scope)) {
		options = sortx.DeleteFunc(slices.Clone(options), func(o string) bool { return o == ApprovalAlways })
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	st := sess.GetState()
	idx, err := findWindowStateIndex(st.Windows, p.Window)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	w := st.Windows[idx]

	policy := d.approvalPolicy()
	if !policy.Enabled[harnessID] && d.paneProtocol(w.ID) == "" {
		return approvalResult("", approvalOutcome{Reason: approvalEndDisabled}), nil
	}
	if isPlan && !policy.Plans {
		return approvalResult("", approvalOutcome{Reason: approvalEndDisabled}), nil
	}
	if fromPane, own := d.peerPane(cs); fromPane && own != w.ID {
		return nil, verbErrParam(ErrVerbForbidden, "request-approval from inside a pane may only hold that pane's own prompt", "window", "Nothing was held. The hook finds its pane from TUIOS_PANE_ID; a process in one pane cannot open an approval for another.")
	}
	if w.AgentState != AgentStateNeedsInput {
		return approvalResult("", approvalOutcome{Reason: approvalEndNotBlocked}), nil
	}
	if d.paneInFrontOfPerson(sess, w.ID) {
		return approvalResult("", approvalOutcome{Reason: approvalEndViewed}), nil
	}
	summary := p.Summary
	if isPlan {
		summary = attentionText(summary, attentionMaxSummary)
		if summary == "" {
			return approvalResult("", approvalOutcome{Reason: approvalEndNotShown}), nil
		}
	} else if !approvalLineShown(summary) {
		return approvalResult("", approvalOutcome{Reason: approvalEndNotShown}), nil
	}

	spec := holdSpec{
		session:     sess.Name(),
		window:      w.ID,
		kind:        AttentionApproval,
		summary:     summary,
		options:     options,
		scope:       p.Scope,
		tool:        p.Tool,
		target:      p.Target,
		root:        sess.windowApprovalRoot(managedWorktreePath(st.Worktree), w.ID, w.AgentSessionID),
		runDir:      resolvedRunDir(approvalRunDir(p.Cwd, sess.paneRunDir(w.PTYID))),
		denyMessage: p.DenyMessage,
	}
	if isPlan {
		spec.kind, spec.plan, spec.tool, spec.target = AttentionPlan, p.Plan, "", ""
	} else {
		spec.edit = p.Edit
		spec.risk = d.attention.riskOfCall(spec.tool, spec.target, summary, spec.root, spec.runDir)
	}
	holdFor := policy.holdFor()
	spec.expires = time.Now().Add(holdFor)
	hold, reason := d.attention.startHold(spec)
	if hold == nil {
		return approvalResult("", approvalOutcome{Reason: reason}), nil
	}
	if d.agentsOff.Load() {
		d.attention.closeAll(AttentionClosedAgentsDisabled)
		return approvalResult(hold.id, <-hold.done), nil
	}
	LogBasic("Approval %s held for %s in %s (%s) for up to %s", hold.id, w.ID, sess.Name(), harnessID, holdFor)
	if hold.kind == AttentionPlan {
		d.autoStage(sess, heldBy(w.ID), movePlanHeld, taskReasonPlanHeld)
	}

	var gone <-chan struct{}
	switch {
	case cs != nil && cs.forwardedHook.Load():
		var stop func()
		gone, stop = watchPeerProcess(cs.peerPID)
		defer stop()
	case cs != nil && cs.conn != nil:
		var stop func()
		gone, stop = watchPeerGone(cs.conn)
		defer stop()
	}
	timer := time.NewTimer(holdFor)
	defer timer.Stop()
	select {
	case out := <-hold.done:
		return approvalResult(hold.id, out), nil
	case <-timer.C:
		d.attention.endHold(hold.id, approvalOutcome{Reason: approvalEndTimeout})
	case <-gone:
		d.attention.endHold(hold.id, approvalOutcome{Reason: approvalEndCallerGone})
	case <-d.ctx.Done():
		d.attention.endHold(hold.id, approvalOutcome{Reason: approvalEndShutdown})
	}
	out := <-hold.done
	LogBasic("Approval %s ended: %s", hold.id, out.Reason)
	return approvalResult(hold.id, out), nil
}

func (d *Daemon) verbReplyApproval(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		RequestID  string   `json:"request_id"`
		Session    string   `json:"session"`
		Window     string   `json:"window"`
		Decision   string   `json:"decision"`
		Message    string   `json:"message"`
		HumanNonce string   `json:"human_nonce"`
		Summary    string   `json:"summary"`
		RiskAck    []string `json:"risk_ack"`
		PlanSHA    string   `json:"plan_sha"`
		EditSHA    string   `json:"edit_sha"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if !slices.Contains(approvalReplies, p.Decision) {
		msg := "decision is required"
		if p.Decision != "" {
			msg = "decision: " + echoName(p.Decision) + " is not a decision"
		}
		return nil, invalidParam("decision", msg, approvalReplies...)
	}
	if !d.humanNonceHeld(p.HumanNonce, cs) {
		return nil, verbErrParam(ErrVerbNotHuman, "reply-approval is for the person at an attached client", "human_nonce", "Nothing was answered. Only a client attached right now can answer an approval, by passing the nonce its attach reply carried. An agent never can.")
	}
	requestID := p.RequestID
	if requestID == "" {
		if p.Window == "" {
			return nil, invalidParam("request_id", "request_id is required, or session and window to answer the pane's held prompt")
		}
		sess, verr := d.resolveVerbSession(cs, p.Session)
		if verr != nil {
			return nil, verr
		}
		st := sess.GetState()
		idx, err := findWindowStateIndex(st.Windows, p.Window)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		id, ok := d.attention.holdOn(sess.Name(), st.Windows[idx].ID)
		if !ok {
			return nil, noHoldError("no approval is held for window " + echoName(p.Window))
		}
		requestID = id
	}
	holdSession, _ := d.attention.holdSession(requestID)
	by, ok := d.humanNonceFor(p.HumanNonce, d.sessionIDOf(holdSession), cs)
	if !ok {
		return nil, nonceScopeError("reply-approval")
	}
	message := attentionText(p.Message, approvalMaxMessage)
	var now []risk.Hit
	if p.Decision == ApprovalOnce || p.Decision == ApprovalAlways {
		now = d.attention.recheckRisk(requestID)
	}
	out, hold, applied, err := d.attention.answer(requestID, p.Decision, message, by, p.Summary, p.RiskAck, p.PlanSHA, p.EditSHA, now)
	if applied {
		d.personAnswers(hold.window)
	}
	switch {
	case errors.Is(err, errNoHold):
		return nil, noHoldError("no approval is held under request " + echoName(requestID))
	case errors.Is(err, errSummaryRequired):
		return nil, invalidParam("summary", "an allow must name the line the person read: pass summary, the line the Inbox item shows. Nothing was answered and the hold runs on")
	case errors.Is(err, errBadDecision):
		return nil, invalidParam("decision", "this prompt does not offer "+echoName(p.Decision), append(slices.Clone(hold.options), ApprovalAsk)...)
	case errors.Is(err, errEditUnreviewed):
		return nil, editUnreviewedError()
	case errors.Is(err, errRiskUnacknowledged):
		return nil, riskUnacknowledgedError(risk.Names(hold.risk), "Nothing was answered and the hold runs on. The Inbox allows a risky call on a second press of the same key; a client that predates that answers it in the pane.")
	}
	if !applied && out.Reason == approvalEndChanged {
		res := map[string]any{
			"type":       "approval_replied",
			"request_id": requestID,
			"decision":   "",
			"applied":    false,
			"reason":     approvalEndChanged,
			"summary":    hold.summary,
			"session":    hold.session,
			"window":     hold.window,
		}
		if hold.planSHA != "" {
			res["plan_sha"] = hold.planSHA
		}
		return res, nil
	}
	if !applied && out.Decision == "" && p.Decision != ApprovalAsk {
		return nil, noHoldError("the hold on request " + echoName(requestID) + " ended (" + out.Reason + ") before this reply")
	}
	if applied && out.Decision != "" {
		LogBasic("Approval %s answered %s by %s", requestID, out.Decision, by)
		if sess, _ := d.manager.ResolveSession(hold.session); sess != nil {
			_, _, _, _ = sess.applyAgentReport(hold.window, AgentReport{
				State:    AgentStateWorking,
				IfState:  []AgentState{AgentStateNeedsInput},
				fromPane: true,
			})
			if hold.kind == AttentionPlan {
				d.notePlanAnswered(sess, hold.window, out.Decision)
			}
		}
	}
	decision := out.Decision
	if applied && p.Decision == ApprovalAsk {
		decision = ApprovalAsk
	}
	res := map[string]any{
		"type":       "approval_replied",
		"request_id": requestID,
		"decision":   decision,
		"applied":    applied,
		"reason":     out.Reason,
	}
	if out.By != "" {
		res["answered_by"] = out.By
	}
	if hold.session != "" {
		res["session"], res["window"] = hold.session, hold.window
	}
	return res, nil
}

func noHoldError(msg string) *verbError {
	return hintedVerbError(ErrVerbInvalidParams, msg, &VerbHint{
		Param:   "request_id",
		Verb:    "list-attention",
		Command: "tuios list-attention",
		Detail:  "A hold ends when it times out, when the pane moves on, when someone answers it, or when the prompt is handed back to the pane. The harness then asks in its pane, so answer it there.",
	})
}

func (a *attentionStore) holdSession(requestID string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if h, ok := a.holds[requestID]; ok {
		return h.session, true
	}
	return "", false
}

func nonceScopeError(verb string) *verbError {
	return verbErrParamVerb(ErrVerbNotHuman, verb+" is refused: the human_nonce is for another session", "human_nonce", "attach-presence", "Nothing was done. A presence made for one session acts only in that session. To act in every session, call attach-presence with no session.")
}

func (d *Daemon) paneInFrontOfPerson(sess *Session, window string) bool {
	if sess.GetState().FocusedWindowID != window {
		return false
	}
	var attached []*connState
	d.clientsMu.RLock()
	for _, cs := range d.clients {
		cs.mu.Lock()
		if cs.attached && cs.isTUIClient && cs.sessionID == sess.ID {
			attached = append(attached, cs)
		}
		cs.mu.Unlock()
	}
	d.clientsMu.RUnlock()
	for _, item := range attached {
		if d.mayActAsHuman(item) {
			return true
		}
	}
	return false
}

type peerPlacer func(cs *connState) (fromPane bool, window string)

func (d *Daemon) peerPane(cs *connState) (bool, string) {
	if window, _ := provenPane(cs); window != "" {
		return true, window
	}
	if place := d.approvalPeer.Load(); place != nil {
		return (*place)(cs)
	}
	return d.peerPaneWindow(cs)
}

func (d *Daemon) peerPaneWindow(cs *connState) (bool, string) {
	if !d.connFromPane(cs) {
		return false, ""
	}
	if d.peerChanged(cs) {
		return true, ""
	}
	pid := cs.peerPID
	shells := d.localPaneShells()
	chain := []int{pid}
	for cur, depth := pid, 0; depth < paneOriginMaxDepth; depth++ {
		ppid, _, ok := readProcLineage(cur)
		if !ok || ppid <= 1 {
			break
		}
		chain = append(chain, ppid)
		cur = ppid
	}
	if m, ok := matchPaneByProcess(shells, 0, chain); ok {
		return true, m.pane.windowID
	}
	if _, tty, ok := readProcLineage(pid); ok && tty != 0 {
		for _, sh := range shells {
			if _, shTTY, ok := readProcLineage(sh.shellPID); ok && shTTY == tty {
				return true, sh.windowID
			}
		}
	}
	if d.startedByDaemon(cs) {
		return true, ""
	}
	if id, ok := procinfo.EnvVar(pid, envvars.PaneID); ok && id != "" && d.holdsWindow(id) {
		return true, id
	}
	return true, ""
}

func watchPeerGone(conn net.Conn) (<-chan struct{}, func()) {
	gone := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		var b [1]byte
		_, err := conn.Read(b[:])
		if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			return
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return
		}
		close(gone)
	}()
	return gone, func() {
		_ = conn.SetReadDeadline(time.Now())
		<-finished
		_ = conn.SetReadDeadline(time.Time{})
	}
}

const peerProcessPoll = 500 * time.Millisecond

func watchPeerProcess(pid int) (<-chan struct{}, func()) {
	gone := make(chan struct{})
	quit := make(chan struct{})
	finished := make(chan struct{})
	start, ok := procinfo.StartTime(pid)
	go func() {
		defer close(finished)
		tick := time.NewTicker(peerProcessPoll)
		defer tick.Stop()
		for {
			select {
			case <-quit:
				return
			case <-tick.C:
			}
			if now, alive := procinfo.StartTime(pid); !ok || !alive || now != start {
				close(gone)
				return
			}
		}
	}()
	return gone, func() {
		close(quit)
		<-finished
	}
}

func approvalRunDir(harnessCwd, live string) string {
	if harnessCwd != "" && filepath.IsAbs(harnessCwd) {
		return filepath.Clean(harnessCwd)
	}
	return live
}

func resolvedRunDir(dir string) string {
	if dir == "" || !filepath.IsAbs(dir) {
		return ""
	}
	return realPath(filepath.Clean(dir))
}
