package session

import (
	"cmp"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	"github.com/Gaurav-Gosain/tuios/internal/risk"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// Attention kinds. They are wire values: the kind field of an item and the
// kind filter of list-attention.
const (
	AttentionApproval = "approval"
	AttentionQuestion = "question"
	AttentionMail     = "mail"
	AttentionErrored  = "errored"
	AttentionFinished = "finished"
	// AttentionResume is a restored pane whose agent conversation can be
	// resumed. See agent_resume.go.
	AttentionResume = "resume"
	// AttentionOutbox is mail this machine holds for another machine whose
	// link is down, and deliveries that machine refused, one item per
	// machine. See host_outbox.go.
	AttentionOutbox = "outbox"
	// AttentionAsk is a question an agent or a script put to the person with
	// ask-human, with the answers it takes in Options. It closes when the
	// person answers or dismisses it, or the asking pane closes. See
	// ask_human.go.
	AttentionAsk = "ask"
	// AttentionPlan is a plan an agent in plan mode asks the person to
	// approve before it starts editing, held by the harness hook like an
	// approval. It shares the pane's blocking key with approval and question,
	// so it closes when the pane leaves needs_input, and the pane's
	// blocked_by stays approval for every consumer that reads it.
	AttentionPlan = "plan"
	// AttentionHeldMail is mail another machine keeps for this one because
	// its own link here is down, one item per machine: how many messages and
	// why, and nothing of the mail. That machine says so in the hello this
	// machine's link to it sends. See held_mail.go.
	AttentionHeldMail = "held_mail"
	// AttentionRexRun is a block of a Rex server that runs in a minimized
	// layer, where Rex puts a command it runs for an agent. Rex names the
	// block. It closes when the layer is shown again or the block ends. See
	// rex_runs.go.
	AttentionRexRun = "rex_run"
	// AttentionCommand is a shell command that ran longer than [shell]
	// slow_command_seconds and ended. It closes when the person focuses the
	// pane, or the pane closes. See slow_commands.go.
	AttentionCommand = "command"
	// AttentionNotice is something about a pane that the person can look at and
	// that no agent waits for, such as a queued message that a text in the
	// prompt box holds. It raises no alert and counts nowhere. A client that
	// predates the kind lists it and raises no alert either.
	AttentionNotice = "notice"
)

// AttentionKindNames lists the kinds in the order the Inbox groups them: what
// blocks an agent first, then what an agent said, then what went wrong, then
// what a restart left to bring back, then what finished, then mail still
// waiting to leave. list-attention sorts by it. A plan follows the approvals
// it is a larger kind of, and an ask sits with them: something is waiting on
// the answer.
var AttentionKindNames = []string{AttentionApproval, AttentionPlan, AttentionAsk, AttentionQuestion, AttentionMail, AttentionErrored, AttentionResume, AttentionFinished, AttentionCommand, AttentionNotice, AttentionRexRun, AttentionOutbox, AttentionHeldMail}

// Close reasons an attention event carries on its closing action.
const (
	// AttentionClosedResolved: the fact behind the item stopped being true,
	// such as the pane leaving needs_input.
	AttentionClosedResolved = "resolved"
	// AttentionClosedSeen: an attached client focused the pane.
	AttentionClosedSeen = "seen"
	// AttentionClosedRead: the person's mail in the thread was read.
	AttentionClosedRead = "read"
	// AttentionClosedDismissed: a verified human dismissed it.
	AttentionClosedDismissed = "dismissed"
	// AttentionClosedWindow: the pane the item was about closed, or its
	// program ended. An item that waits for an answer closes when the program
	// ends, even while the pane stays open to show its last screen.
	AttentionClosedWindow = "window_closed"
	// AttentionClosedSession: the session the item was in ended.
	AttentionClosedSession = "session_closed"
	// AttentionClosedEvicted: the queue was over its cap and this was the oldest.
	AttentionClosedEvicted = "evicted"
	// AttentionClosedAnswered: the person answered a held approval from the
	// Inbox. The closing item carries the answer and who gave it.
	AttentionClosedAnswered = "answered"
	// AttentionClosedHostRemoved: the item came from a linked host that was
	// taken out of the [hosts] table.
	AttentionClosedHostRemoved = "host_removed"
	// AttentionClosedAgentsDisabled: the person turned the agent features
	// off. A held approval goes back to its harness, which asks in its pane.
	AttentionClosedAgentsDisabled = "agents_disabled"
	// AttentionClosedSnoozed: the person snoozed the item. It opens again
	// with the same id and since when the snooze ends or its fact changes.
	// A client that predates snoozing reads it as any other close.
	AttentionClosedSnoozed = "snoozed"
)

// Actions an attention event carries.
const (
	AttentionOpened  = "open"
	AttentionUpdated = "update"
	AttentionClosed  = "close"
)

const attentionMaxItems = 1024

const attentionCrowd = attentionMaxItems / 8

const attentionMailPerSender = 32

const attentionMaxSummary = 160

const (
	attentionSaveDelay = 500 * time.Millisecond
	attentionSaveEvery = 2 * time.Second
)

// AttentionItem is one thing waiting for the person.
type AttentionItem struct {
	// ID is stable for the item's life and unique across daemon restarts on
	// this machine. It is what dismiss-attention takes.
	ID string `json:"id"`
	// Kind is one of AttentionKindNames.
	Kind string `json:"kind"`
	// Host is the machine the item is on, empty for this one. It is here so a
	// hub can merge items from linked hosts into the same list; this daemon
	// only produces its own.
	Host string `json:"host,omitempty"`
	// Session is the session name, the one every verb addresses it by.
	Session string `json:"session"`
	// Window is the pane the item is about: the blocked or finished agent, or
	// the pane that sent the mail. Empty when there is none.
	Window string `json:"window,omitempty"`
	// Workspace is the pane's workspace when the item last changed.
	Workspace int `json:"workspace,omitempty"`
	// Harness is the harness id, when one is known.
	Harness string `json:"harness,omitempty"`
	// Name is what to call the pane: its name, else its title, else the
	// sender's label for mail.
	Name string `json:"name,omitempty"`
	// Summary is one line: the question a blocked agent asked, the error, the
	// note a finished turn carried, or the mail's subject. Control characters
	// are removed, likely secrets are masked and it is cut to 160 bytes.
	Summary string `json:"summary,omitempty"`
	// RiskyFlags are, on a resume item, the flags in the command that turn
	// off approvals or sandboxing (see ResumeWarning).
	RiskyFlags []string `json:"risky_flags,omitempty"`
	// AgentSessionID is, on a resume item, the conversation the command
	// resumes. A pane that reports this conversation closes the item.
	AgentSessionID string `json:"agent_session_id,omitempty"`
	// LeftOut are, on a resume item, the options that the agent had and that
	// the command omits. Such an item has no Batch, and a resume of every agent
	// does not start it.
	LeftOut []string `json:"left_out,omitempty"`
	// NewPane says, on a resume item, that the prompt of the pane can hold
	// text, so the resume opens a new pane beside it.
	NewPane bool `json:"new_pane,omitempty"`
	// Ended is, on a resume item, why the agent ended with no request, in
	// words. An item that an older daemon made after a restart has none.
	Ended        string `json:"ended,omitempty"`
	EndedAt      int64  `json:"ended_at,omitempty"`
	LastActivity string `json:"last_activity,omitempty"`
	LeadRun      string `json:"lead_run,omitempty"`
	LeadMachine  string `json:"lead_machine,omitempty"`
	LeadAs       string `json:"lead_as,omitempty"`
	AgentResume  bool   `json:"agent_resume,omitempty"`
	// Batch is the same on the resume items of agents that ended together. A
	// client can show them as one.
	Batch string `json:"batch,omitempty"`
	// WaitsFor says why a resume that was asked for has not run yet: "memory"
	// or "turn", since tuios resumes one agent after another.
	WaitsFor string `json:"waits_for,omitempty"`
	// Options are the answers reply-approval takes for this item, set only
	// while RequestID is: once, always and deny, or the subset the harness can
	// honour. See approvals.go.
	Options []string `json:"options,omitempty"`
	// RequestID is set while a harness hook is holding its permission prompt
	// for an answer from the Inbox, and names that request to reply-approval.
	// It is cleared when the hold ends, whatever ended it, and the item then
	// stays open as long as the pane is still blocked.
	RequestID string `json:"request_id,omitempty"`
	// AlwaysScope is what answering always allows from now on, one rule per
	// line, set only while RequestID is and Options holds always. A client
	// shows it beside the key; the daemon refuses to offer always without it.
	AlwaysScope []string `json:"always_scope,omitempty"`
	// Expires is when the hold ends, in unix nanoseconds, set with RequestID.
	Expires int64 `json:"expires,omitempty"`
	// Answer and AnsweredBy are set only on the item a close event with reason
	// answered carries: the decision the person made and the client they made
	// it from, so every other client can say it was answered elsewhere.
	Answer     string `json:"answer,omitempty"`
	AnsweredBy string `json:"answered_by,omitempty"`
	// Since is when the item started waiting, in unix nanoseconds. An update
	// keeps it, so the wait time an Inbox row shows is the whole wait. Another
	// request of the same pane starts it again.
	Since int64 `json:"since"`
	held  string
	read  string
	// LeadOffer is set on a child agent's start-up prompt that the agent which
	// started it may not answer yet: the name of that agent, which Parent
	// addresses. A client offers to let it, with set-lead-answers.
	LeadOffer string `json:"lead_offer,omitempty"`
	// TrustOffer is set on an agent's folder trust prompt: the prompt, and the
	// repository a client offers to trust with trusted-repos.
	TrustOffer *TrustOffer `json:"trust_offer,omitempty"`
	// Seq is the queue's revision when the item last changed. It only ever
	// goes up, across restarts too.
	Seq uint64 `json:"seq"`
	// Thread is the mail thread, for a mail item.
	Thread uint64 `json:"thread,omitempty"`
	// HeldID is set on a mail item whose newest message is mail from another
	// machine held for the person (hold_mail): the message id
	// release-agent-message takes. HeldFor is the name of the window it was
	// addressed to, empty for a notice to the session.
	HeldID  uint64 `json:"held_id,omitempty"`
	HeldFor string `json:"held_for,omitempty"`
	// ForHost is set on an outbox item: the machine the mail waits for. It is
	// not Host, which marks an item mirrored from another machine; an outbox
	// item is this machine's own.
	ForHost string `json:"for_host,omitempty"`
	// Count is how many unread messages a mail item stands for, or how many
	// turns a finished item stands for.
	Count        int  `json:"count,omitempty"`
	CanKeepDraft bool `json:"can_keep_draft,omitempty"`
	offer        draftOffer
	// Seen is how many of a mail item's unread messages the recipient looked
	// at with a peek and did not read. It is part of Count, never added to it,
	// and absent while none is seen.
	Seen int `json:"seen,omitempty"`
	// CompletionSeq is the pane's completion_seq when a finished item last
	// changed. Focusing the pane at that count or later closes it.
	CompletionSeq uint64 `json:"completion_seq,omitempty"`
	// Closed is the close reason, set only on the item an attention event
	// with action close carries.
	Closed string `json:"closed,omitempty"`
	// Stale is set on an item from another machine whose link is down. The
	// item is what that machine said last, and nobody here can check it now.
	// SeenAt is when this daemon last heard from that machine, in unix
	// nanoseconds. Both are empty for an item of this machine.
	Stale  bool  `json:"stale,omitempty"`
	SeenAt int64 `json:"seen_at,omitempty"`
	// MarkedUnread is set on a finished item the person reopened with mark
	// unread after looking at the pane.
	MarkedUnread bool `json:"marked_unread,omitempty"`
	// DenyMessage is set when the harness takes a reason with a deny, so the
	// Inbox can offer to type one.
	DenyMessage bool `json:"deny_message,omitempty"`

	// SnoozedUntil is when a snoozed item opens again, in unix nanoseconds,
	// set on an item listed with include_snoozed. -1 means it waits until its
	// fact changes. Zero on an item that is not snoozed.
	SnoozedUntil int64 `json:"snoozed_until,omitempty"`
	// Risk names the risk rules an approval's command matched, set on an
	// approval or plan item whose request did. An allow from the Inbox then
	// needs risk_ack naming exactly these. See internal/risk.
	Risk []string `json:"risk,omitempty"`
	// PlanLines and PlanSHA describe a plan item's text, which is served by
	// get-approval rather than carried here: how many lines it has, and the
	// digest an answer names so it applies only to the plan that was shown.
	PlanLines int    `json:"plan_lines,omitempty"`
	PlanSHA   string `json:"plan_sha,omitempty"`
	// HeldEdit and EditLines say a hook holds an Edit, MultiEdit or Write,
	// and how many lines its hunks hold. The body and its digest, edit_sha,
	// which an allow must name, are served only by get-approval: the item
	// never carries the digest, so an allow cannot be made from the item
	// alone. A client that draws no diff shows such an item without an allow.
	HeldEdit  bool `json:"held_edit,omitempty"`
	EditLines int  `json:"edit_lines,omitempty"`
	// Upgrade is set on the ask a live upgrade from a pane puts to the person
	// (upgrade_confirm.go). A client shows it as a dialog of its own, not as
	// an Inbox question.
	Upgrade *UpgradeAsk `json:"upgrade,omitempty"`
	// Plugin is set on the ask a plugin change from a pane puts to the
	// person (plugin_confirm.go). A client shows it in the same dialog.
	Plugin *PluginTrustAsk `json:"plugin,omitempty"`
	// Secret is set on an ask that is a program's prompt for a secret, such
	// as an ssh key's passphrase (askpass.go). A client shows it as a dialog
	// with a hidden field. It is never saved, and never holds the answer.
	Secret *SecretAsk `json:"secret,omitempty"`
	// Access is set on a request for access (access.go). A client shows it in
	// the access dialog, and answer-ask takes only an answer from there.
	Access *AccessAsk `json:"access,omitempty"`

	// Parent and Root are set on an item about a child agent, a pane another
	// agent started (agent_parent.go): the agent that started it and the
	// first agent of the chain. A client groups a chain's items under its
	// root by them. Match a pane by its window id: the session name is the
	// one the link was made in.
	Parent *PaneRef `json:"parent,omitempty"`
	Root   *PaneRef `json:"root,omitempty"`
	// WithParentUntil is set while a delegated child's question waits for
	// its parent agent before it is the person's: when the wait ends, in
	// unix nanoseconds. The item is open and can be answered, but it is not
	// counted and raises no alert until then. Zero for every other item.
	// See attention_children.go.
	WithParentUntil int64 `json:"with_parent_until,omitempty"`
	// Queued identifies the prompt in a queue question or a failure notice.
	// A question about an agent's mail uses "mail".
	Queued string `json:"queued,omitempty"`
	// Talked is set on a finished or errored item when the person typed the last
	// prompt of the agent, and not another agent or its mail. A client raises an
	// alert for such an item only then.
	Talked bool `json:"talked,omitempty"`
	// Rex names the Rex block of a rex_run item.
	Rex *RexRunRef `json:"rex,omitempty"`
	// Given is set on the line that says what the person let another machine
	// do. A client offers to undo it, with remove-access.
	Given *AccessGiven `json:"given,omitempty"`

	remoteSeq uint64
	noPush    bool
}

type attentionStore struct {
	mu            sync.Mutex
	undoWindow    time.Duration
	heldDismissed map[string]int
	retryDelivery map[string]string
	items         map[string]*AttentionItem
	byKey         map[string]string
	nextID        uint64
	rev           uint64

	publish     func(streamEvent)
	currentSeq  func() uint64
	keepsResume func(AttentionItem) bool

	path      string
	saveTimer *time.Timer
	savedAt   time.Time
	file      fileSaver
	frozen    bool

	holds        map[string]*approvalHold
	settled      map[string]approvalOutcome
	settledOrder []string

	savingMachine   string
	asks            map[string]*askHold
	askSettled      map[string]askOutcome
	askSettledOrder []string

	hostItems      map[string]*AttentionItem
	hostHidden     map[string]uint64
	hostMutedItems map[string]AttentionItem
	muted          map[string]bool

	pendingWarnings []AttentionItem
	snoozed         map[string]*AttentionItem
	snoozedKey      map[string]string
	hostSnoozed     map[string]*AttentionItem
	wakeTimer       *time.Timer
	wakeAt          int64
	wakeGen         uint64
	undo            []attentionUndo
	now             func() time.Time
	beforeRestore   func()

	parentFirst   atomic.Bool
	leadMayAnswer func(window string) bool
	parentTimer   *time.Timer
	parentAt      int64
	parentGen     uint64
	parentHold    time.Duration

	risk atomic.Pointer[riskSet]
}

func newAttentionStore(publish func(streamEvent), currentSeq func() uint64) *attentionStore {
	return &attentionStore{
		items:          make(map[string]*AttentionItem),
		byKey:          make(map[string]string),
		hostItems:      make(map[string]*AttentionItem),
		hostHidden:     make(map[string]uint64),
		hostMutedItems: make(map[string]AttentionItem),
		muted:          make(map[string]bool),
		publish:        publish,
		currentSeq:     currentSeq,
		now:            time.Now,
	}
}

func attentionPath() string {
	return filepath.Join(getResurrectionDir(), "attention", "items.json")
}

func attentionKey(kind, session, window string, thread uint64) string {
	class := kind
	switch kind {
	case AttentionApproval, AttentionQuestion, AttentionPlan:
		class = "block"
	case AttentionMail:
		return "mail\x00" + session + "\x00" + strconv.FormatUint(thread, 10)
	}
	return class + "\x00" + session + "\x00" + window
}

func deliveryNoticeKey(session, window string) string {
	return attentionKey("delivery", session, window, 0)
}

func attentionItemKey(it *AttentionItem) string {
	switch it.Kind {
	case AttentionOutbox:
		return "outbox\x00" + it.ForHost
	case AttentionHeldMail:
		return "held\x00" + it.ForHost
	case AttentionRexRun:
		if it.Rex != nil {
			return rexRunKey(it.Rex.Server, it.Rex.Block)
		}
	case AttentionAsk:
		return "ask\x00" + it.Session + "\x00" + it.RequestID
	case AttentionFinished:
		if it.Given != nil {
			return machineAllowedKey(it.Given)
		}
	case AttentionErrored, AttentionNotice:
		if it.uncertainPrompt() && it.Queued == "" {
			return uncertainKey(it.Session, it.Window)
		}
		if it.Kind == AttentionNotice && it.Queued != "" {
			return "queue\x00" + it.Session + "\x00" + it.Window + "\x00" + it.Queued
		}
		if it.DeliveryNotice() || it.Kind == AttentionNotice && strings.HasPrefix(it.Summary, queueHeldPrefix) {
			return deliveryNoticeKey(it.Session, it.Window)
		}
		if it.Session == "" && it.Window == "" {
			return "notice\x00" + it.Name
		}
	}
	return attentionKey(it.Kind, it.Session, it.Window, it.Thread)
}

func (a *attentionStore) noteOutbox(host string, waiting int, fails []outboxFailure, since int64, why string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	key := "outbox\x00" + host
	if waiting == 0 && len(fails) == 0 {
		a.closeKeyLocked(key, AttentionClosedResolved)
		return
	}
	it := AttentionItem{
		Kind:    AttentionOutbox,
		ForHost: host,
		Name:    attentionText(host, attentionMaxSummary),
		Summary: attentionText(outboxSummary(host, waiting, fails, why), attentionMaxSummary),
		Count:   waiting,
	}
	if since == 0 && len(fails) > 0 {
		since = fails[0].At
	}
	if _, ok := a.byKey[key]; !ok && since != 0 {
		it.Since = since
	}
	a.upsertLocked(it)
}

//go:noinline
func attentionEvent(action string, it AttentionItem) streamEvent {
	return streamEvent{
		Type:      EventAttention,
		Host:      it.Host,
		Session:   it.Session,
		Window:    it.Window,
		Action:    action,
		Attention: &it,
	}
}

func (a *attentionStore) upsertLocked(next AttentionItem) {
	key := attentionItemKey(&next)
	if id, ok := a.byKey[key]; ok {
		cur := a.items[id]
		next.ID, next.Since, next.held, next.read = cur.ID, cur.Since, cur.held, cur.read
		next.Seq = cur.Seq
		if cur.RequestID != "" && next.RequestID == "" {
			if next.Kind == AttentionApproval {
				if h := a.holds[cur.RequestID]; h != nil {
					h.latest = next.Summary
				}
				next.RequestID, next.Options, next.Expires = cur.RequestID, cur.Options, cur.Expires
				next.AlwaysScope, next.Summary = cur.AlwaysScope, cur.Summary
				next.Kind, next.Risk, next.DenyMessage = cur.Kind, cur.Risk, cur.DenyMessage
				next.PlanLines, next.PlanSHA = cur.PlanLines, cur.PlanSHA
				next.HeldEdit, next.EditLines = cur.HeldEdit, cur.EditLines
			} else {
				a.endHoldLocked(cur.RequestID, approvalOutcome{Reason: approvalEndResolved}, false)
			}
		}
		next.Risk = stickyRisk(cur.Risk, next.Risk)
		if next.LeadOffer == "" && next.Kind == cur.Kind && next.Summary == cur.Summary {
			next.LeadOffer = cur.LeadOffer
		}
		if next.TrustOffer == nil && next.Kind == cur.Kind && next.Summary == cur.Summary {
			next.TrustOffer = cur.TrustOffer
		}
		if next.RequestID != "" {
			next.WithParentUntil = 0
		}
		if attentionSame(*cur, next) {
			return
		}
		a.rev++
		next.Seq = a.rev
		*cur = next
		a.publish(attentionEvent(AttentionUpdated, *cur))
		a.changedLocked()
		return
	}
	if a.wakeOnChangeLocked(key, next) {
		return
	}
	if len(a.items) >= attentionMaxItems && next.uncertainPrompt() {
		a.deferWarningLocked(next)
		return
	}
	if !a.makeRoomLocked(&next) {
		a.deferDeliveryLocked(&next)
		a.noteFullLocked(&next)
		return
	}
	a.openLocked(key, next)
}

func (a *attentionStore) openLocked(key string, next AttentionItem) {
	delete(a.retryDelivery, key)
	a.nextID++
	a.rev++
	next.ID = strconv.FormatUint(a.nextID, 10)
	next.Seq = a.rev
	if next.Since == 0 {
		next.Since = time.Now().UnixNano()
	}
	it := next
	a.items[it.ID] = &it
	a.byKey[key] = it.ID
	a.publish(attentionEvent(AttentionOpened, it))
	a.changedLocked()
}

func attentionSame(a, b AttentionItem) bool {
	return a.Session == b.Session && a.CanKeepDraft == b.CanKeepDraft && a.offer == b.offer && a.noPush == b.noPush && a.Kind == b.Kind && a.Workspace == b.Workspace && a.Harness == b.Harness &&
		a.Name == b.Name && a.Summary == b.Summary && a.Count == b.Count && a.Seen == b.Seen &&
		a.CompletionSeq == b.CompletionSeq && a.Window == b.Window &&
		a.RequestID == b.RequestID && a.Expires == b.Expires && a.Stale == b.Stale &&
		a.HeldID == b.HeldID && a.HeldFor == b.HeldFor && a.ForHost == b.ForHost && a.LeadOffer == b.LeadOffer && sameTrustOffer(a.TrustOffer, b.TrustOffer) &&
		slices.Equal(a.Options, b.Options) && slices.Equal(a.AlwaysScope, b.AlwaysScope) &&
		a.SnoozedUntil == b.SnoozedUntil && a.MarkedUnread == b.MarkedUnread &&
		slices.Equal(a.Risk, b.Risk) && a.DenyMessage == b.DenyMessage &&
		a.PlanLines == b.PlanLines && a.PlanSHA == b.PlanSHA &&
		a.HeldEdit == b.HeldEdit && a.EditLines == b.EditLines &&
		samePaneRef(a.Parent, b.Parent) && samePaneRef(a.Root, b.Root) &&
		a.WithParentUntil == b.WithParentUntil && a.AgentSessionID == b.AgentSessionID &&
		a.EndedAt == b.EndedAt && a.LastActivity == b.LastActivity && a.AgentResume == b.AgentResume &&
		a.LeadRun == b.LeadRun && a.LeadMachine == b.LeadMachine && a.LeadAs == b.LeadAs && slices.Equal(a.RiskyFlags, b.RiskyFlags) &&
		a.Talked == b.Talked && a.Ended == b.Ended && a.NewPane == b.NewPane && slices.Equal(a.LeftOut, b.LeftOut) && a.Batch == b.Batch && a.WaitsFor == b.WaitsFor &&
		(a.Rex == nil) == (b.Rex == nil) && (a.Rex == nil || *a.Rex == *b.Rex)
}

func (a *attentionStore) closeLocked(id, reason string) bool {
	return a.closeWithLocked(id, reason, nil)
}

func (a *attentionStore) closeWithLocked(id, reason string, fill func(*AttentionItem)) bool {
	it, ok := a.items[id]
	if !ok {
		return false
	}
	if it.RequestID != "" && reason != AttentionClosedAnswered {
		if it.Kind == AttentionAsk {
			a.endAskLocked(it.RequestID, askOutcome{Reason: reason})
		} else {
			a.endHoldLocked(it.RequestID, approvalOutcome{Reason: reason}, false)
		}
	}
	delete(a.items, id)
	delete(a.byKey, attentionItemKey(it))
	a.rev++
	closed := *it
	closed.Seq = a.rev
	closed.Closed = reason
	if fill != nil {
		fill(&closed)
	}
	a.publish(attentionEvent(AttentionClosed, closed))
	if reason == AttentionClosedEvicted {
		a.deferDeliveryLocked(it)
		if it.uncertainPrompt() {
			a.deferWarningLocked(*it)
		}
	} else {
		a.fillWarningsLocked()
	}
	a.changedLocked()
	if it.WithParentUntil != 0 {
		a.armParentLocked()
	}
	a.dropFullNoticeLocked()
	return true
}

func (a *attentionStore) closeKeyLocked(key, reason string) {
	delete(a.retryDelivery, key)
	if id, ok := a.byKey[key]; ok {
		a.closeLocked(id, reason)
	}
	if id, ok := a.snoozedKey[key]; ok {
		a.dropSnoozedLocked(id, reason)
	}
}

func attentionWaits(kind string) bool {
	switch kind {
	case AttentionApproval, AttentionPlan, AttentionQuestion, AttentionAsk:
		return true
	}
	return false
}

func attentionSource(it *AttentionItem) string {
	switch {
	case it.Rex != nil:
		return "rex\x00" + it.Rex.Server
	case it.Root != nil:
		return "root\x00" + it.Root.Window
	}
	return "session\x00" + it.Session
}

func attentionNotice(it *AttentionItem) bool {
	return it.Kind == AttentionErrored && it.Session == "" && it.Window == ""
}

func (a *attentionStore) fullLocked() bool {
	n := len(a.items)
	if _, ok := a.byKey[attentionItemKey(&AttentionItem{Kind: AttentionErrored, Name: attentionFullName})]; ok {
		n--
	}
	return n >= attentionMaxItems
}

func (a *attentionStore) makeRoomLocked(next *AttentionItem) bool {
	if !a.fullLocked() && (next.Kind != AttentionMail || a.mailLocked() < attentionMaxItems/2) {
		return true
	}
	victim := a.payerLocked(next)
	return victim != nil && a.closeLocked(victim.ID, AttentionClosedEvicted)
}

func (a *attentionStore) mailLocked() int {
	n := 0
	for _, it := range a.items {
		if it.Kind == AttentionMail {
			n++
		}
	}
	return n
}

func (a *attentionStore) payerLocked(next *AttentionItem) *AttentionItem {
	type sender struct {
		source, window string
		waits          bool
	}
	sources, senders, mail, mails := map[string]int{}, map[sender]int{}, 0, map[string]int{}
	senderOf := func(it *AttentionItem) sender {
		return sender{attentionSource(it), it.Window, attentionWaits(it.Kind)}
	}
	for _, it := range a.items {
		if !attentionNotice(it) {
			sources[attentionSource(it)]++
			senders[senderOf(it)]++
		}
		if it.Kind == AttentionMail {
			mail++
			mails[attentionSource(it)]++
		}
	}
	own := attentionSource(next)
	after := sources[own] + 1
	crowds := func(it *AttentionItem) bool { return sources[attentionSource(it)] > attentionCrowd }
	mailRoom := attentionMaxItems / 2
	if next.Kind == AttentionMail {
		mailRoom = attentionCrowd
	}
	pays := func(it *AttentionItem) bool {
		source := attentionSource(it)
		switch {
		case it.Kind == AttentionMail && next.Kind == AttentionMail:
			return mail >= mailRoom && mails[source] > 1 && (source == own || mails[source] > mails[own]+1)
		case next.Kind == AttentionMail && mail >= attentionMaxItems/2:
			return false
		case it.Kind == AttentionMail && mail <= mailRoom:
			return false
		case next.Kind == AttentionMail && mail < mailRoom:
			return true
		case !attentionWaits(it.Kind):
			return source == own || sources[source] >= after
		}
		return sources[source] > after && (crowds(it) || attentionWaits(next.Kind) || next.Kind == AttentionMail)
	}
	before := func(it, than *AttentionItem) bool {
		waits := attentionWaits(it.Kind)
		size := cmp.Compare(sources[attentionSource(it)], sources[attentionSource(than)])
		switch crowd := crowds(it); {
		case crowd != crowds(than):
			return crowd
		case crowd && size != 0:
			return size > 0
		case waits != attentionWaits(than.Kind):
			return !waits
		case size != 0:
			return size > 0
		}
		if n := cmp.Compare(senders[senderOf(it)], senders[senderOf(than)]); n != 0 {
			return n > 0
		}
		if done := it.Kind == AttentionFinished; done != (than.Kind == AttentionFinished) {
			return done
		}
		if waits || it.Kind == AttentionMail {
			return it.Since > than.Since
		}
		return it.Since < than.Since
	}
	var victim *AttentionItem
	for _, it := range a.items {
		if !attentionNotice(it) && pays(it) && (victim == nil || before(it, victim)) {
			victim = it
		}
	}
	return victim
}

const attentionFullName = "Inbox"

func (a *attentionStore) noteFullLocked(next *AttentionItem) {
	notice := AttentionItem{
		Kind:    AttentionErrored,
		Name:    attentionFullName,
		Summary: "The Inbox was full and did not show some new items. Look at the panes that need input, and dismiss old items.",
	}
	key := attentionItemKey(&notice)
	if _, ok := a.byKey[key]; ok {
		return
	}
	LogBasic("The Inbox holds %d items and is full. A new item is not shown: kind %s, session %s, window %s. Later ones are not logged until the notice in the Inbox closes", len(a.items), next.Kind, next.Session, shortWindowID(next.Window))
	a.openLocked(key, notice)
}

func (a *attentionStore) dropFullNoticeLocked() {
	if len(a.items) <= attentionMaxItems-attentionCrowd {
		a.closeKeyLocked(attentionItemKey(&AttentionItem{Kind: AttentionErrored, Name: attentionFullName}), AttentionClosedResolved)
	}
}

func (a *attentionStore) openMailFromLocked(window string) int {
	n := 0
	for _, it := range a.items {
		if it.Kind == AttentionMail && it.Window == window {
			n++
		}
	}
	return n
}

func (a *attentionStore) noteSessionEvent(sessionName string, ev SessionEvent) {
	if a == nil {
		return
	}
	switch ev.Type {
	case EventAgentState, eventAttentionDetail:
		a.noteAgentState(sessionName, ev)
	case EventWindowClosed:
		a.closeWindow(sessionName, ev.Window)
	case EventWindowExit:
		a.closeExited(sessionName, ev.Window)
	case EventWindowMoved:
		a.windowWorkspace(sessionName, ev.Window, ev.Workspace)
	case eventCompletionSeen:
		a.noteCompletionSeen(sessionName, ev.Window, ev.completionSeq)
	case eventPaneFocused:
		a.noteFocused(sessionName, ev.Window)
		a.commandSeen(sessionName, ev.Window)
	}
}

func (a *attentionStore) noteAgentState(sessionName string, ev SessionEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()
	state := ev.State
	base := AttentionItem{
		Session:   sessionName,
		Window:    ev.Window,
		Workspace: ev.hookWorkspace,
		Harness:   ev.hookHarness,
		Name:      attentionText(ev.hookTitle, attentionMaxSummary),
	}
	if id := shortWindowID(ev.Window); ev.hookProgram && !strings.Contains(base.Name, id) {
		base.Name += " [" + id + "]"
	}
	if ev.link.linked {
		parent, root := ev.link.parent, ev.link.root
		base.Parent, base.Root = &parent, &root
	}

	a.closeKeyLocked(attentionKey(AttentionNotice, sessionName, ev.Window, 0), AttentionClosedResolved)
	if !fanReadyStates[state] {
		a.closeKeyLocked(deliveryNoticeKey(sessionName, ev.Window), AttentionClosedResolved)
	}
	if state != AgentStateNeedsInput.Name() {
		a.closeKeyLocked(attentionKey(AttentionApproval, sessionName, ev.Window, 0), AttentionClosedResolved)
	}
	if state != AgentStateErrored.Name() {
		a.closeKeyLocked(attentionKey(AttentionErrored, sessionName, ev.Window, 0), AttentionClosedResolved)
	}
	switch state {
	case AgentStateWorking.Name(), AgentStateNeedsInput.Name(), AgentStateErrored.Name(), AgentStateLimitReached.Name():
		a.closeKeyLocked(attentionKey(AttentionFinished, sessionName, ev.Window, 0), AttentionClosedResolved)
	}
	switch state {
	case AgentStateNone.Name(), AgentStateNeedsInput.Name(), AgentStateErrored.Name(), AgentStateLimitReached.Name():
		a.releaseChildrenOfLocked(ev.Window)
	}
	switch state {
	case AgentStateWorking.Name(), AgentStateNeedsInput.Name():
		a.closeKeyLocked(attentionKey(AttentionResume, sessionName, ev.Window, 0), AttentionClosedResolved)
	}

	switch state {
	case AgentStateNeedsInput.Name():
		if ev.agentQuiet && !AgentKindReachesPerson(ev.hookKind) {
			key := attentionKey(AttentionQuestion, sessionName, ev.Window, 0)
			cur, open := a.items[a.byKey[key]]
			if !open || cur.Kind != AttentionQuestion {
				if open && cur.Kind == AttentionApproval {
					a.closeKeyLocked(key, AttentionClosedResolved)
				}
				break
			}
		}
		if a.askShownLocked(sessionName, ev.Window, ev.hookMessage) {
			break
		}
		it := base
		it.Kind = AttentionQuestion
		if ev.hookKind == "approval" {
			it.Kind = AttentionApproval
			it.Risk = risk.Names(a.riskOfLine(ev.hookMessage, ev.hookRoot, ev.hookRunDir))
		}
		it.Summary = attentionText(ev.hookMessage, attentionMaxSummary)
		toLead := it.Kind == AttentionQuestion && ev.link.asksParent && !AgentKindReachesPerson(ev.hookKind) && a.parentFirst.Load()
		if it.Kind == AttentionApproval && ev.link.linked && a.leadMayAnswer != nil {
			toLead = a.leadMayAnswer(ev.link.parent.Window)
		}
		if toLead {
			it.WithParentUntil = a.parentHoldUntilLocked(it.Kind, attentionKey(it.Kind, sessionName, ev.Window, 0))
		}
		a.upsertLocked(it)
		if it.WithParentUntil != 0 {
			a.armParentLocked()
		}
	case AgentStateErrored.Name():
		if ev.agentQuiet {
			break
		}
		it := base
		it.Kind, it.Talked = AttentionErrored, ev.agentTalked
		it.Summary = attentionText(ev.hookMessage, attentionMaxSummary)
		a.upsertLocked(it)
	}

	if !ev.agentQuiet && ev.completionSeq > ev.prevCompletionSeq && agentStateFinishes(AgentState(state)) {
		it := base
		it.Kind, it.Talked = AttentionFinished, ev.agentTalked
		it.Summary = attentionText(ev.hookMessage, attentionMaxSummary)
		it.CompletionSeq = ev.completionSeq
		it.Count = 1
		if cur := a.openOrSnoozedLocked(attentionKey(AttentionFinished, sessionName, ev.Window, 0)); cur != nil {
			it.Count = cur.Count + int(ev.completionSeq-ev.prevCompletionSeq)
		}
		a.upsertLocked(it)
	}
}

func (a *attentionStore) noteCompletionSeen(sessionName, window string, seen uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	key := attentionKey(AttentionFinished, sessionName, window, 0)
	if id, ok := a.snoozedKey[key]; ok && a.snoozed[id].CompletionSeq <= seen {
		a.dropSnoozedLocked(id, AttentionClosedSeen)
	}
	id, ok := a.byKey[key]
	if !ok || a.items[id].CompletionSeq > seen {
		return
	}
	a.closeLocked(id, AttentionClosedSeen)
}

func (a *attentionStore) closeWindow(sessionName, window string) {
	if window == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.forgetWarningsLocked(sessionName, window)
	for _, kind := range []string{AttentionApproval, AttentionErrored, AttentionFinished, AttentionResume, AttentionCommand, AttentionNotice} {
		a.closeKeyLocked(attentionKey(kind, sessionName, window, 0), AttentionClosedWindow)
	}
	a.closeKeyLocked(deliveryNoticeKey(sessionName, window), AttentionClosedWindow)
	a.closeKeyLocked(keptDraftKey(sessionName, window), AttentionClosedWindow)
	a.releaseChildrenOfLocked(window)
	for id, it := range a.openItemsLocked() {
		if it.Kind == AttentionAsk && it.Session == sessionName && it.Window == window {
			a.closeLocked(id, AttentionClosedWindow)
		}
	}
}

func (a *attentionStore) closeExited(sessionName, window string) {
	if window == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.forgetWarningsLocked(sessionName, window)
	for _, kind := range []string{AttentionApproval, AttentionPlan, AttentionQuestion, AttentionNotice} {
		a.closeKeyLocked(attentionKey(kind, sessionName, window, 0), AttentionClosedWindow)
	}
	a.closeKeyLocked(deliveryNoticeKey(sessionName, window), AttentionClosedWindow)
	a.closeKeyLocked(keptDraftKey(sessionName, window), AttentionClosedWindow)
	a.releaseChildrenOfLocked(window)
	for id, it := range a.openItemsLocked() {
		if it.Kind == AttentionAsk && it.Session == sessionName && it.Window == window {
			a.closeLocked(id, AttentionClosedWindow)
		}
	}
}

func (a *attentionStore) windowWorkspace(sessionName, window string, workspace int) {
	if window == "" || workspace < 1 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, it := range a.snoozed {
		if it.Kind == AttentionFinished && it.Session == sessionName && it.Window == window && it.Workspace != workspace {
			it.Workspace = workspace
			a.changedLocked()
		}
	}
	for i := range a.undo {
		if it := &a.undo[i].item; it.Host == "" && it.Session == sessionName && it.Window == window {
			it.Workspace = workspace
		}
	}
	for _, id := range a.sortedIDsLocked() {
		it := a.items[id]
		if it.Host != "" || it.Session != sessionName || it.Window != window || it.Workspace == workspace {
			continue
		}
		a.rev++
		it.Workspace, it.Seq = workspace, a.rev
		a.publish(attentionEvent(AttentionUpdated, *it))
		a.changedLocked()
	}
}

func (a *attentionStore) openResume(it AttentionItem) {
	if a == nil {
		return
	}
	it.Kind = AttentionResume
	a.mu.Lock()
	defer a.mu.Unlock()
	if it.Ended == "" && it.AgentSessionID != "" {
		cur := a.openOrSnoozedLocked(attentionItemKey(&it))
		if cur != nil && cur.AgentSessionID == it.AgentSessionID && cur.Harness == it.Harness && cur.Ended != "" {
			return
		}
	}
	a.upsertLocked(it)
}

const heldPromptSummary = "waiting at a screen tuios does not recognise: look at the pane and answer it"

func (a *attentionStore) openHeldPrompt(sessionName string, w WindowState) string {
	if a == nil {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.upsertLocked(AttentionItem{
		Kind:      AttentionQuestion,
		Session:   sessionName,
		Window:    w.ID,
		Workspace: w.Workspace,
		Harness:   w.AgentHarness,
		Name:      attentionText(windowLabelOf(&w), attentionMaxSummary),
		Summary:   heldPromptSummary,
	})
	return heldPromptSummary
}

func (a *attentionStore) closeHeldPrompt(sessionName, window, summary string) {
	a.closeSummary(AttentionQuestion, attentionKey(AttentionQuestion, sessionName, window, 0), func(s string) bool { return s == summary })
}

func (a *attentionStore) closeNotice(sessionName, window, summary string) {
	a.closeSummary(AttentionNotice, attentionKey(AttentionNotice, sessionName, window, 0), func(s string) bool { return s == summary })
}

func (a *attentionStore) closeSummary(kind, key string, mine func(summary string) bool) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if summary, ok := a.retryDelivery[key]; ok && mine(summary) {
		delete(a.retryDelivery, key)
	}
	if id, ok := a.snoozedKey[key]; ok {
		if it := a.snoozed[id]; it.Kind == kind && mine(it.Summary) {
			a.dropSnoozedLocked(id, AttentionClosedResolved)
		}
	}
	id, ok := a.byKey[key]
	if !ok {
		return
	}
	if it := a.items[id]; it.Kind == kind && mine(it.Summary) {
		a.closeLocked(id, AttentionClosedResolved)
	}
}

func (a *attentionStore) closeResume(sessionName, window, reason string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeKeyLocked(attentionKey(AttentionResume, sessionName, window, 0), reason)
}

func (a *attentionStore) closeResumesOf(harnessID, conversation string) {
	if a == nil || conversation == "" {
		return
	}
	match := func(it *AttentionItem) bool {
		return it.Kind == AttentionResume && it.AgentSessionID == conversation &&
			(harnessID == "" || it.Harness == "" || it.Harness == harnessID)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, it := range a.openItemsLocked() {
		if match(it) {
			a.closeLocked(id, AttentionClosedResolved)
		}
	}
	for _, id := range a.snoozedIDsLocked() {
		if match(a.snoozed[id]) {
			a.dropSnoozedLocked(id, AttentionClosedResolved)
		}
	}
}

func (a *attentionStore) closeSession(sessionName string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.forgetWarningsLocked(sessionName, "")
	for key := range a.retryDelivery {
		if strings.HasPrefix(key, deliveryNoticeKey(sessionName, "")) {
			delete(a.retryDelivery, key)
		}
	}
	for id, it := range a.openItemsLocked() {
		if it.Session == sessionName {
			a.closeLocked(id, AttentionClosedSession)
		}
	}
	for _, id := range a.snoozedIDsLocked() {
		if a.snoozed[id].Session == sessionName {
			a.dropSnoozedLocked(id, AttentionClosedSession)
		}
	}
}

func (a *attentionStore) openItemsLocked() iter.Seq2[string, *AttentionItem] {
	return func(yield func(string, *AttentionItem) bool) {
		for _, id := range a.sortedIDsLocked() {
			if it := a.items[id]; it != nil && !yield(id, it) {
				return
			}
		}
	}
}

func (a *attentionStore) sortedIDsLocked() []string {
	ids := make([]string, 0, len(a.items))
	for id := range a.items {
		ids = append(ids, id)
	}
	sortx.SortFunc(ids, func(x, y string) int {
		return cmp.Compare(a.items[x].Seq, a.items[y].Seq)
	})
	return ids
}

func (a *attentionStore) noteMail(msg AgentMessage) {
	if a == nil || msg.Kind != agentMsgDirect || msg.To != AgentInboxHuman || msg.From == AgentInboxHuman && !msg.Held {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	cur := a.openOrSnoozedLocked(attentionKey(AttentionMail, msg.Session, "", msg.ThreadID))
	if cur == nil && !msg.Held && msg.From != "" && a.openMailFromLocked(msg.From) >= attentionMailPerSender {
		return
	}
	a.upsertLocked(mailThreadItem(msg, cur))
}

func mailThreadItem(msg AgentMessage, cur *AttentionItem) AttentionItem {
	name := msg.FromLabel
	if msg.Origin == AgentOriginLink {
		host := msg.OriginHost
		if host == "" {
			host = "another machine"
		}
		name += " @ " + host
	}
	summary := strings.TrimSpace(msg.Subject)
	if summary == "" {
		summary, _, _ = strings.Cut(strings.TrimSpace(msg.Text), "\n")
	}
	it := AttentionItem{
		Kind:    AttentionMail,
		Session: msg.Session,
		Window:  msg.From,
		Name:    attentionText(name, attentionMaxSummary),
		Summary: attentionText(summary, attentionMaxSummary),
		Thread:  msg.ThreadID,
		Count:   1,
		Since:   msg.SentAt,
	}
	if msg.Held {
		it.HeldID = msg.ID
		it.HeldFor = attentionText(msg.HeldForLabel, attentionMaxSummary)
		if it.HeldFor == "" {
			it.HeldFor = "the session"
		}
	}
	if cur != nil {
		it.Count = cur.Count + 1
		it.Seen = cur.Seen
		if it.Window == "" {
			it.Window = cur.Window
		}
		if it.HeldID == 0 {
			it.HeldID, it.HeldFor = cur.HeldID, cur.HeldFor
		}
	}
	if msg.SeenAt != 0 {
		it.Seen++
	}
	return it
}

func (d *Daemon) refreshHumanMail(sess *Session, threads map[uint64]bool) {
	a := d.attention
	if a == nil || len(threads) == 0 {
		return
	}
	name := sess.Name()
	remaining := make(map[uint64]*AttentionItem, len(threads))
	for _, msg := range d.agents.unreadFor(sess.ID, AgentInboxHuman) {
		if !threads[msg.ThreadID] || msg.From == AgentInboxHuman && !msg.Held {
			continue
		}
		msg.Session = name
		next := mailThreadItem(msg, remaining[msg.ThreadID])
		remaining[msg.ThreadID] = &next
	}
	for thread := range threads {
		if next := remaining[thread]; next != nil {
			a.refreshMailItem(*next)
		} else {
			a.noteMailRead(name, thread)
		}
	}
}

func (a *attentionStore) refreshMailItem(next AttentionItem) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cur := a.openOrSnoozedLocked(attentionItemKey(&next))
	if cur == nil {
		return
	}
	if cur.SnoozedUntil != 0 {
		next.ID, next.Seq, next.Since, next.SnoozedUntil = cur.ID, cur.Seq, cur.Since, cur.SnoozedUntil
		*cur = next
		a.changedLocked()
		return
	}
	a.upsertLocked(next)
}

func (a *attentionStore) noteMailSeen(sessionName string, thread uint64, seen int) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	cur := a.openOrSnoozedLocked(attentionKey(AttentionMail, sessionName, "", thread))
	if cur == nil {
		return
	}
	if cur.SnoozedUntil != 0 {
		cur.Seen = min(seen, cur.Count)
		a.changedLocked()
		return
	}
	it := *cur
	it.Seen = min(seen, it.Count)
	a.upsertLocked(it)
}

func (a *attentionStore) noteMailRead(sessionName string, thread uint64) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeKeyLocked(attentionKey(AttentionMail, sessionName, "", thread), AttentionClosedRead)
}

func (a *attentionStore) dismiss(id string) (AttentionItem, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if id != "" && a.savingMachine == id {
		return AttentionItem{ID: id}, false
	}
	if it, ok := a.hostItems[id]; ok {
		out := *it
		a.hideHostLocked(id)
		a.rememberUndoLocked(out, AttentionClosedDismissed)
		return out, true
	}
	if it, ok := a.hostSnoozed[id]; ok {
		out := *it
		out.SnoozedUntil = 0
		a.dropHostSnoozedLocked(id, AttentionClosedDismissed)
		a.hostHidden[id] = out.remoteSeq
		a.rememberUndoLocked(out, AttentionClosedDismissed)
		return out, true
	}
	if it, ok := a.snoozed[id]; ok {
		out := *it
		out.SnoozedUntil = 0
		a.dropSnoozedLocked(id, AttentionClosedDismissed)
		a.rememberUndoLocked(out, AttentionClosedDismissed)
		return out, true
	}
	it, ok := a.items[id]
	if !ok {
		return AttentionItem{}, false
	}
	out := *it
	a.closeLocked(id, AttentionClosedDismissed)
	a.rememberUndoLocked(out, AttentionClosedDismissed)
	return out, true
}

type attentionQuery struct {
	session string
	kinds   map[string]bool
	snoozed bool
	host    string
}

func (q attentionQuery) matchHost(itemHost string) bool {
	switch {
	case q.host == "":
		return q.session == "" || itemHost == ""
	case q.host == localAttentionHost:
		return itemHost == ""
	default:
		return itemHost == q.host
	}
}

const localAttentionHost = "local"

func (a *attentionStore) list(q attentionQuery) ([]AttentionItem, map[string]int, uint64) {
	items, counts, seq, _ := a.listWithWarnings(q)
	return items, counts, seq
}

func (a *attentionStore) listWithWarnings(q attentionQuery) ([]AttentionItem, map[string]int, uint64, []AttentionItem) {
	a.mu.Lock()
	defer a.mu.Unlock()
	counts := make(map[string]int, len(AttentionKindNames))
	for _, k := range AttentionKindNames {
		counts[k] = 0
	}
	out := make([]AttentionItem, 0, len(a.items)+len(a.hostItems))
	add := func(it *AttentionItem) {
		if it.WithParentUntil == 0 {
			counts[it.Kind]++
		}
		if !q.matchHost(it.Host) {
			return
		}
		if q.session != "" && it.Session != q.session {
			return
		}
		if len(q.kinds) > 0 && !q.kinds[it.Kind] {
			return
		}
		out = append(out, *it)
	}
	for _, it := range a.items {
		add(it)
	}
	for _, it := range a.hostItems {
		add(it)
	}
	SortAttention(out)
	if q.snoozed {
		var sleeping []AttentionItem
		for _, m := range []map[string]*AttentionItem{a.snoozed, a.hostSnoozed} {
			for _, it := range m {
				if q.matchHost(it.Host) && (q.session == "" || it.Session == q.session) && (len(q.kinds) == 0 || q.kinds[it.Kind]) {
					sleeping = append(sleeping, *it)
				}
			}
		}
		SortAttention(sleeping)
		out = append(out, sleeping...)
	}
	var seq uint64
	if a.currentSeq != nil {
		seq = a.currentSeq()
	}
	var warnings []AttentionItem
	if q.matchHost("") && (len(q.kinds) == 0 || q.kinds[AttentionNotice]) {
		warnings = a.queueWarningsLocked(q.session, "")
	}
	return out, counts, seq, warnings
}

// SortAttention puts items in Inbox order: by kind in AttentionKindNames
// order, then oldest first, then by id so the order is total.
func SortAttention(items []AttentionItem) {
	sort.Slice(items, func(i, j int) bool {
		x, y := items[i], items[j]
		if c := cmp.Compare(AttentionKindRank(x.Kind), AttentionKindRank(y.Kind)); c != 0 {
			return c < 0
		}
		if c := cmp.Compare(x.Since, y.Since); c != 0 {
			return c < 0
		}
		return x.Seq < y.Seq
	})
}

// AttentionKindRank is a kind's place in the Inbox order. An unknown kind
// sorts last.
func AttentionKindRank(kind string) int {
	if i := slices.Index(AttentionKindNames, kind); i >= 0 {
		return i
	}
	return len(AttentionKindNames)
}

type attentionFile struct {
	Version int             `json:"version"`
	NextID  uint64          `json:"next_id"`
	Rev     uint64          `json:"rev"`
	Items   []AttentionItem `json:"items"`
}

func (a *attentionStore) changedLocked() {
	if a.path == "" || a.frozen {
		return
	}
	if a.saveTimer != nil {
		return
	}
	a.saveTimer = time.AfterFunc(max(attentionSaveDelay, time.Until(a.savedAt.Add(attentionSaveEvery))), func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.saveTimer == nil {
			return
		}
		a.saveTimer = nil
		if !a.frozen {
			a.saveLocked()
		}
	})
}

func (a *attentionStore) encodeLocked() []byte {
	f := attentionFile{Version: 1, NextID: a.nextID, Rev: a.rev, Items: make([]AttentionItem, 0, len(a.items)+len(a.snoozed))}
	for _, id := range a.sortedIDsLocked() {
		if a.items[id].Upgrade == nil && a.items[id].Plugin == nil && a.items[id].Secret == nil && a.items[id].Access == nil {
			f.Items = append(f.Items, *a.items[id])
		}
	}
	for _, id := range a.snoozedIDsLocked() {
		if a.snoozed[id].Secret == nil {
			f.Items = append(f.Items, *a.snoozed[id])
		}
	}
	f.Items = append(f.Items, a.pendingWarnings...)
	data, err := jsonx.Marshal(f)
	if err != nil {
		return nil
	}
	return data
}

func (a *attentionStore) saveLocked() {
	if a.path != "" {
		if data := a.encodeLocked(); data != nil {
			a.savedAt = time.Now()
			a.file.save(a.path, data)
		}
	}
}

func (a *attentionStore) submit(freeze bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.saveTimer != nil {
		a.saveTimer.Stop()
		a.saveTimer = nil
	} else if !freeze {
		return
	}
	a.frozen = a.frozen || freeze
	a.saveLocked()
}

func (a *attentionStore) saveNow() {
	a.submit(false)
	a.file.savedBy(time.Now().Add(saveReplyWait))
}

func (a *attentionStore) load(path string, live func(session, window string) bool) {
	a.loadKeeping(path, live, nil, nil)
}

func (a *attentionStore) loadKeeping(path string, live, waiting func(session, window string) bool, inherited []byte) {
	var f attentionFile
	data := inherited
	if data == nil {
		data, _ = os.ReadFile(path)
	}
	if data != nil {
		if err := jsonx.Unmarshal(data, &f); err != nil || f.Version != 1 {
			LogError("Discarding the saved attention queue, it could not be read: %v", err)
			f = attentionFile{}
		}
	}
	var warnings []AttentionItem
	kept := make([]AttentionItem, 0, len(f.Items))
	for _, it := range f.Items {
		switch it.Kind {
		case AttentionNotice:
			if waiting != nil && it.uncertainPrompt() && live(it.Session, it.Window) {
				it.Name = uncertainLabel(it.Name, it.Window)
				warnings = append(warnings, it)
			}
			continue
		case AttentionErrored, AttentionFinished, AttentionCommand:
			if it.ID == "" || it.Given == nil && !live(it.Session, it.Window) {
				continue
			}
		case AttentionApproval, AttentionPlan, AttentionQuestion:
			if waiting == nil || it.ID == "" || !waiting(it.Session, it.Window) {
				continue
			}
			it.RequestID, it.Options, it.AlwaysScope, it.Expires = "", nil, nil, 0
		case AttentionResume:
			if it.ID == "" || a.keepsResume == nil || !a.keepsResume(it) {
				continue
			}
		default:
			continue
		}
		it.Closed = ""
		kept = append(kept, it)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.path = path
	opened := len(a.items) > 0
	a.nextID = max(a.nextID, f.NextID)
	a.rev = max(a.rev, f.Rev)
	for _, it := range append(kept, warnings...) {
		if it.uncertainPrompt() {
			if it.ID == "" || it.SnoozedUntil == 0 && len(a.items) >= attentionMaxItems {
				a.deferWarningLocked(it)
				continue
			}
		} else if len(a.items)+len(a.snoozed) >= attentionMaxItems {
			continue
		}
		key := attentionItemKey(&it)
		if id, dup := a.byKey[key]; dup {
			if it.Kind != AttentionResume || a.items[id].AgentSessionID != it.AgentSessionID || a.items[id].Harness != it.Harness {
				continue
			}
			cur := a.items[id]
			if cur.EndedAt > 0 && it.EndedAt > 0 && cur.EndedAt != it.EndedAt {
				continue
			}
			if it.EndedAt == 0 {
				it.EndedAt = cur.EndedAt
			}
			if it.LastActivity == "" {
				it.LastActivity = cur.LastActivity
			}
			if it.LeadRun == "" {
				it.LeadRun, it.LeadMachine, it.LeadAs = cur.LeadRun, cur.LeadMachine, cur.LeadAs
			}
			delete(a.items, id)
			delete(a.byKey, key)
		}
		if _, dup := a.snoozedKey[key]; dup {
			continue
		}
		item := it
		_, taken := a.items[item.ID]
		if _, sleeping := a.snoozed[item.ID]; taken || sleeping {
			a.nextID++
			item.ID = strconv.FormatUint(a.nextID, 10)
		}
		if item.SnoozedUntil != 0 {
			a.putSnoozedLocked(&item)
			continue
		}
		a.items[item.ID] = &item
		a.byKey[key] = item.ID
	}
	a.fillWarningsLocked()
	a.armWakeLocked()
	a.armParentLocked()
	if opened || inherited != nil {
		a.changedLocked()
	}
}

var attentionSecret = lazyre.New(`(?i)\b((?:[a-z0-9_]*(?:token|secret|password|passwd|api[_-]?key|access[_-]?key|private[_-]?key|credential)s?)\s*[=:]\s*|bearer\s+)("[^"]*"|'[^']*'|[^\s"']+)`)

var attentionSecretWords = []string{"token", "secret", "passw", "key", "credential", "bearer"}

func attentionMaySecret(s string) bool {
	lower := strings.ToLower(s)
	for _, w := range attentionSecretWords {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
}

//go:noinline
func attentionText(s string, limit int) string {
	var b strings.Builder
	b.Grow(min(len(s), limit+8))
	space := false
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t' || r == '\r' || r == ' ':
			space = true
			continue
		case r < 0x20 || (r >= 0x7f && r < 0xa0):
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
		if b.Len() > limit*4 {
			break
		}
	}
	out := b.String()
	if attentionMaySecret(out) {
		out = attentionSecret().ReplaceAllString(out, "${1}[redacted]")
	}
	if len(out) <= limit {
		return out
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(out[cut]) {
		cut--
	}
	return strings.TrimSpace(out[:cut])
}

func (a *attentionStore) renameSession(old, newName string) {
	if a == nil || old == newName {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	moved := false
	for i := range a.undo {
		if it := &a.undo[i].item; it.Host == "" && it.Session == old {
			it.Session = newName
		}
	}
	for key, summary := range a.retryDelivery {
		if window, ok := strings.CutPrefix(key, deliveryNoticeKey(old, "")); ok {
			delete(a.retryDelivery, key)
			a.retryDelivery[deliveryNoticeKey(newName, window)] = summary
		}
	}
	for i := range a.pendingWarnings {
		if a.pendingWarnings[i].Session == old {
			a.pendingWarnings[i].Session = newName
			moved = true
		}
	}
	for id, it := range a.items {
		if it.Session != old {
			continue
		}
		if a.byKey[attentionItemKey(it)] == id {
			delete(a.byKey, attentionItemKey(it))
		}
		it.Session = newName
		a.byKey[attentionItemKey(it)] = id
		a.rev++
		it.Seq = a.rev
		a.publish(attentionEvent(AttentionUpdated, *it))
		moved = true
	}
	for id, it := range a.snoozed {
		if it.Session != old {
			continue
		}
		if a.snoozedKey[attentionItemKey(it)] == id {
			delete(a.snoozedKey, attentionItemKey(it))
		}
		it.Session = newName
		a.snoozedKey[attentionItemKey(it)] = id
		moved = true
	}
	for _, h := range a.asks {
		if h.session == old {
			h.session = newName
		}
	}
	for _, h := range a.holds {
		if h.session == old {
			h.session = newName
		}
	}
	if moved {
		a.rev++
		a.changedLocked()
	}
}

func (a *attentionStore) closeAll(reason string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pendingWarnings = nil
	a.retryDelivery = nil
	for _, id := range a.sortedIDsLocked() {
		a.closeLocked(id, reason)
	}
	for _, id := range a.snoozedIDsLocked() {
		a.dropSnoozedLocked(id, reason)
	}
}

// NeedsYou reports whether the jump key should visit this item.
func (it AttentionItem) NeedsYou() bool {
	if it.Stale || it.SnoozedUntil != 0 || it.WithParentUntil != 0 {
		return false
	}
	switch it.Kind {
	case AttentionFinished, AttentionOutbox, AttentionHeldMail, AttentionRexRun, AttentionCommand, AttentionNotice:
		return false
	}
	return true
}
