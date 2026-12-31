package daemonclient

import "encoding/json"

// VerbHint is the structured remedy attached to an error envelope. Every field
// is optional; a hint is only attached when at least one field is meaningful.
type VerbHint struct {
	// Verb names the protocol verb that resolves or explains the failure, e.g.
	// "list-verbs" for an unknown verb or "new-window" for an empty session.
	Verb string `json:"verb,omitempty"`
	// Command is the exact CLI invocation that resolves the failure, written so
	// it can be copied and run as-is (placeholders are in <angle brackets>).
	Command string `json:"command,omitempty"`
	// Param names the offending parameter for invalid_params.
	Param string `json:"param,omitempty"`
	// Accepted lists the values Param will take, when that set is closed.
	Accepted []string `json:"accepted,omitempty"`
	// DidYouMean is the closest match to what the caller asked for, when one is
	// close enough to be worth suggesting.
	DidYouMean string `json:"did_you_mean,omitempty"`
	// Available lists what does exist (session names, window ids, verb names),
	// so an agent can pick a valid target without a second round trip.
	Available []string `json:"available,omitempty"`
	// Detail is one sentence of extra context that does not fit the fields
	// above, such as why a wait-for timed out.
	Detail string `json:"detail,omitempty"`
	// Confirm is the token a selector write takes to go ahead, on a
	// confirm_required error. It is the hash of the set Available lists: pass
	// it back as confirm and the write goes to that set, or is refused again
	// if the set changed. See selector.go.
	Confirm string `json:"confirm,omitempty"`
	// Missing lists the link capabilities a forbidden refusal over a link
	// lacks, such as "files".
	Missing []string `json:"missing,omitempty"`
	// Table is the config table on the refusing machine that grants Missing,
	// such as [hosts.laptop].
	Table string `json:"table,omitempty"`
	// Host is the [hosts] entry, on the caller's side, of the machine that
	// refused, when a daemon passes on a refusal it got over its link.
	Host string `json:"host,omitempty"`
}

// ViewerReport is what a viewer says about the terminal it shows a pane in.
type ViewerReport struct {
	// Bg, Fg and Palette are #rrggbb colours, and sixteen comma-separated
	// ones, as a client pushes them (SessionState.PaneReportBg and so on).
	// Empty is unknown.
	Bg      string `json:"bg,omitempty"`
	Fg      string `json:"fg,omitempty"`
	Palette string `json:"palette,omitempty"`
	// Kitty and Sixel are the graphics the terminal draws.
	Kitty bool `json:"kitty,omitempty"`
	Sixel bool `json:"sixel,omitempty"`
	// RexBlock is the Rex block the terminal is, from REX_BLOCK, so Rex can
	// find the block that shows a pane. Empty outside Rex.
	RexBlock string `json:"rex_block,omitempty"`
}

// WindowRow is one window as list-windows gives it.
type WindowRow struct {
	ID             string           `json:"window_id"`
	PTY            string           `json:"pty_id"`
	Title          string           `json:"title"`
	DisplayName    string           `json:"display_name"`
	Name           string           `json:"name"`
	CustomName     string           `json:"custom_name"`
	Cwd            string           `json:"cwd"`
	Width          int              `json:"width"`
	Height         int              `json:"height"`
	PID            int              `json:"pid"`
	Focused        bool             `json:"focused"`
	Minimized      bool             `json:"minimized"`
	MinimizedAt    int64            `json:"minimized_at"`
	Zoomed         bool             `json:"zoomed"`
	Floating       bool             `json:"floating"`
	Popup          bool             `json:"popup"`
	PopupWidth     string           `json:"popup_width"`
	PopupHeight    string           `json:"popup_height"`
	Scratch        bool             `json:"scratch"`
	ScratchName    string           `json:"scratch_name"`
	Rail           string           `json:"rail"`
	Stack          string           `json:"stack"`
	StackIndex     int              `json:"stack_index"`
	Workspace      int              `json:"workspace"`
	X              int              `json:"x"`
	Y              int              `json:"y"`
	Agent          string           `json:"agent_state"`
	AgentMsg       string           `json:"agent_message"`
	AgentKind      string           `json:"agent_kind"`
	AgentAt        int64            `json:"agent_state_at"`
	AgentReason    string           `json:"agent_reason"`
	Harness        string           `json:"agent_harness"`
	Foreground     string           `json:"foreground_cmd"`
	RunningCmdline string           `json:"running_cmdline,omitempty"`
	LastCmdline    string           `json:"last_cmdline,omitempty"`
	Host           string           `json:"host"`
	Program        []map[string]any `json:"program_status"`
	// Exited and its exit status say the window's process ended; KeepOpen
	// says the window stays after that (new-window keep_open). A daemon
	// from before these fields sends neither, and guios closes none of its
	// windows (exits.go).
	// Kind and URI name a window a native renderer draws, and what it
	// shows: kind web is a browser pane on the page in uri. Empty for a
	// terminal.
	Kind string `json:"kind"`
	URI  string `json:"uri"`
	// Surface is a tml window's surface id.
	Surface  string `json:"surface"`
	Exited   bool   `json:"exited"`
	ExitCode int    `json:"exit_code"`
	Signal   int    `json:"signal"`
	KeepOpen bool   `json:"keep_open"`
}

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
	// AttentionNotice is something about a pane that the person can look at and
	// that no agent waits for. It raises no alert and counts nowhere.
	AttentionNotice = "notice"
)

// AttentionKindNames lists the kinds in the order the Inbox groups them: what
// blocks an agent first, then what an agent said, then what went wrong, then
// what a restart left to bring back, then what finished, then mail still
// waiting to leave. list-attention sorts by it. A plan follows the approvals
// it is a larger kind of, and an ask sits with them: something is waiting on
// the answer.
var AttentionKindNames = []string{AttentionApproval, AttentionPlan, AttentionAsk, AttentionQuestion, AttentionMail, AttentionErrored, AttentionResume, AttentionFinished, AttentionNotice, AttentionOutbox, AttentionHeldMail}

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
	// LeftOut names the options of the first start that the resume omits. Such
	// an agent has no Batch, and resume-agent with all does not start it.
	LeftOut []string `json:"left_out,omitempty"`
	// NewPane says that the resume opens a new pane, since the prompt of this
	// one can hold text.
	NewPane bool `json:"new_pane,omitempty"`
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
	// keeps it, so the wait time an Inbox row shows is the whole wait.
	Since int64 `json:"since"`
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
	Count int `json:"count,omitempty"`
	// CanKeepDraft is true when keep-draft can take the item.
	CanKeepDraft bool `json:"can_keep_draft,omitempty"`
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
	Plugin json.RawMessage `json:"plugin,omitempty"`
	// Secret is set on an ask that is a program's prompt for a secret, such
	// as an ssh key's passphrase (askpass.go). A client shows it as a dialog
	// with a hidden field. It is never saved, and never holds the answer.
	Secret *SecretAsk `json:"secret,omitempty"`
	// Access is set on a request for access. A client shows it in the access
	// dialog, and answer-ask takes only an answer from there.
	Access *AccessAsk `json:"access,omitempty"`

	// LeadOffer is set on a child agent's start-up prompt that the agent which
	// started it may not answer yet: the name of that agent, which Parent
	// addresses. A client offers to let it, with set-lead-answers.
	LeadOffer string `json:"lead_offer,omitempty"`
	// TrustOffer is set on an agent's folder trust prompt: the prompt, and the
	// repository a client offers to trust with trusted-repos.
	TrustOffer *TrustOffer `json:"trust_offer,omitempty"`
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
	// Queued is set on the question about a prompt that waited in the queue
	// when tuios stopped: the prompt's id, or "mail" for the mail of an agent.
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
}

// AccessGiven is an access that the person gave to another machine. ID is
// what remove-access takes.
type AccessGiven struct {
	ID      string `json:"id"`
	Machine string `json:"machine"`
	Access  string `json:"access"`
	// WithKey says that the machine has it only when it proves its paired key.
	WithKey bool `json:"with_key,omitempty"`
}

// RexRunRef names the Rex block of a rex_run item: the server by the name
// list-rex gives, the Rex session and its label, the block, and the program
// in its foreground.
type RexRunRef struct {
	Server       string `json:"server"`
	Session      string `json:"session_id"`
	SessionLabel string `json:"session_label,omitempty"`
	Block        string `json:"block_id"`
	Command      string `json:"command,omitempty"`
}

// UpgradeAsk is what the upgrade dialog shows besides the asking pane: the
// binary that would run as the daemon, by its full path, and the version it
// says it is.
type UpgradeAsk struct {
	Binary  string `json:"binary"`
	Version string `json:"version"`
	// CloseExited names the exited panes on other machines the upgrade
	// closes (session: name (id) on machine), so it does not happen unasked.
	CloseExited []string `json:"close_exited,omitempty"`
}

// AccessAsk is what the access dialog shows besides the asking pane. The
// daemon writes Meaning and Warning. Only Reason is the agent's text.
type AccessAsk struct {
	// Kind is who asks: lead, pane, machine or link-lead. The last is a machine
	// whose agents want to lead the agents that they start here. It is restore
	// when tuios offers a pane the access that it lost in a save that failed.
	Kind string `json:"kind"`
	// Access is what is asked for: a lead answer, a pane grant or a link
	// capability, by its name in the protocol.
	Access string `json:"access"`
	// Wants finishes the sentence "NAME asks to", for a one-line notice.
	Wants string `json:"wants"`
	// Machine is the machine that asks, for the kind machine.
	Machine string `json:"machine,omitempty"`
	// Listed is the name that this machine has in the list of the person,
	// when the machine says so and the name is not Machine.
	Listed string `json:"listed,omitempty"`
	// Who is the program and the pane that ask, as tuios knows them. The
	// item's Name is what the pane calls itself.
	Who string `json:"who,omitempty"`
	// NameWarnings say why a name can mislead the reader.
	NameWarnings []string `json:"name_warnings,omitempty"`
	// Agents are the agents whose prompts the answer covers. An answer to
	// answer-ask gives them back in prompts, each as WINDOW:PROMPT.
	Agents []AccessPrompt `json:"agents,omitempty"`
	// Reason is what the agent says it needs the access for.
	Reason string `json:"reason,omitempty"`
	// Meaning is what the access lets the asker do, one sentence each.
	Meaning []string `json:"meaning,omitempty"`
	// Warning is set when the access can do harm that is easy to miss.
	Warning string `json:"warning,omitempty"`
}

// AccessPrompt is one agent that waits on a prompt which a request for access
// covers. Who is the program and the pane, and Name is what the pane calls
// itself.
type AccessPrompt struct {
	Window  string `json:"window"`
	Session string `json:"session,omitempty"`
	Who     string `json:"who"`
	Name    string `json:"name,omitempty"`
	Prompt  string `json:"prompt"`
}

// SecretAsk is what the secret dialog shows besides the asking pane. Nothing
// in it is the answer.
type SecretAsk struct {
	// Kind is the prompt's kind: passphrase, password, pin or secret
	// (internal/askpass).
	Kind string `json:"kind"`
	// Prompt is the prompt as the program wrote it.
	Prompt string `json:"prompt"`
	// Program is the command line of the program that asks, as the kernel
	// records it, with the passwords and tokens in it masked
	// (askpass.MaskCommandLine).
	Program string `json:"program,omitempty"`
}

// PaneRef names a pane by its session and window id.
type PaneRef struct {
	Session string `json:"session"`
	Window  string `json:"window"`
}

// TrustOffer is what a client can offer on an agent's folder trust prompt.
// Repo and Name are empty when there is no repository to offer.
type TrustOffer struct {
	PromptID string `json:"prompt_id"`
	Repo     string `json:"repo,omitempty"`
	Name     string `json:"name,omitempty"`
}
