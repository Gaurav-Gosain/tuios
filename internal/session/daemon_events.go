package session

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// This file implements the daemon's event hub: the fan-out that backs the
// subscribe verb's long-lived event stream and the wait-for verb's blocking
// waits. Event sources (PTY output/bell/mode changes, window and session
// lifecycle) publish typed events to the hub, which stamps each with a
// daemon-global monotonic sequence number and delivers it to every matching
// subscriber. Subscribers have a bounded queue: a slow subscriber's events are
// dropped and a gap marker is delivered rather than blocking the daemon (the
// same slow-client discipline used by daemon_stream.go for raw PTY output).
//
// The hub also keeps the most recent events in a bounded ring, so a subscriber
// that reconnects can ask for everything after the last seq it saw. Each daemon
// start picks a random boot id that is stamped on every event: a seq is only
// meaningful next to the boot id it came with, because a restarted daemon
// numbers from 1 again.

// Event type discriminators carried in a stream event's "type" field. These are
// part of the public protocol surface; keep the string values stable.
const (
	EventWindowCreated     = "window-created"     // a window was created
	EventWindowClosed      = "window-closed"      // a window was closed/removed
	EventWindowExit        = "window-exit"        // a window's shell process exited
	EventWindowRetitled    = "window-retitled"    // a window's title/name changed
	EventWindowFocused     = "window-focused"     // a window became the focused window
	EventWindowMoved       = "window-moved"       // a window moved to another workspace
	EventWindowMinimized   = "window-minimized"   // a window was minimized
	EventWindowRestored    = "window-restored"    // a minimized window was restored
	EventWorkspaceSwitched = "workspace-switched" // the session's current workspace changed
	// EventWorkspaceRenamed: a workspace's name was set, changed or cleared.
	// Workspace is the workspace, and Title its new name, absent when cleared.
	EventWorkspaceRenamed = "workspace-renamed"
	// EventWindowForeground: the program a pane runs changed, as a command
	// starting at the shell's prompt or ending. Title is the program's name,
	// absent when the shell is back. It is opt-in.
	EventWindowForeground = "window-foreground"
	// EventWindowCwd: a pane's shell moved to another folder, as its OSC 7
	// report or its process says. Title is the new folder. It is opt-in.
	EventWindowCwd = "window-cwd"
	// EventLayoutChanged: the panes on a workspace now sit differently. A
	// pane opened, closed, moved, was minimized, zoomed or resized, or the
	// session changed size. Workspace names it. It carries no rectangles: a
	// client that mirrors the layout reads list-windows again. It is opt-in
	// and not kept for replay, since a dragged split raises one per step.
	EventLayoutChanged = "layout-changed"
	EventAgentState    = "agent-state" // a window's agent state changed
	// EventAgentSeen: the person looked at a pane whose agent finished a turn
	// they had not seen, or marked such a pane unread again. Window names the
	// pane, and Action is seen or unread. The agent state does not change, so
	// no agent-state event comes with it. list-agents' finished_unread reads
	// the same fact.
	EventAgentSeen = "agent-seen"
	// EventAgentMessage is one agent leaving a message for another. Window is
	// the recipient's window id, or empty for a session-wide notice. It carries
	// nothing else on purpose: a subscriber reads the message back from the ring
	// rather than trusting a payload that went stale the moment it was queued.
	EventAgentMessage = "agent-message"
	EventOutput       = "output" // a window produced output (activity)
	EventBell         = "bell"   // a window rang the terminal bell
	// EventNotification is a window sending a desktop notification with OSC 9,
	// OSC 777 or OSC 99. Title and Body carry its text.
	EventNotification   = "notification"
	EventModeChanged    = "mode-changed"    // a terminal mode toggled (e.g. alt-screen)
	EventSessionCreated = "session-created" // a session was created
	// EventDaemonUpgraded is the daemon's image replaced by a live upgrade,
	// with every pane still running. Title is the build the panes came from
	// and Body the build that has them now; State is fallback when the new
	// binary could not take them and the previous one did, and recovered
	// when the new image died first and the previous binary was started by
	// the handoff's keeper, under a new pid. Raised once, by the image that
	// took the panes over.
	EventDaemonUpgraded = "daemon-upgraded"
	EventSessionClosed  = "session-closed" // a session was terminated
	// EventSessionLabelled: a session's display name was set, changed or
	// cleared. Title is the new display name, absent when cleared. A rename
	// raises session-closed and session-created instead.
	EventSessionLabelled = "session-labelled"
	EventGap             = "gap" // slow-subscriber marker: N events were dropped
	// EventClientSessionChanged reports a client attaching, detaching or switching.
	EventClientSessionChanged = "client-session-changed"
	// EventAttention is a change to the Inbox, the daemon's attention queue:
	// an item opened, updated or closed. Action says which, and Attention
	// carries the item. See attention.go.
	EventAttention = "attention"
	// EventHostChanged says what this daemon knows about a linked host moved:
	// its link came up or went down, or its sessions or agents changed. Host
	// names it and Status is its link status. It carries nothing else, so a
	// client that shows hosts lists them again. See host_fleet.go.
	EventHostChanged = "host-changed"
	// EventWorktreeRemoved says a git worktree tuios made was removed: by
	// remove-worktree, or by the undo of a setup or a delegation that did
	// not start. Path is the folder that is gone and Session the worktree's
	// session, which may be gone too. A plugin hook on worktree.removed runs
	// on it, so a tool that keeps something per folder can clean up.
	EventWorktreeRemoved = "worktree-removed"
	// EventPrompt, EventCommandStarted and EventCommandFinished follow a
	// shell's commands through its OSC 133 marks (shell_commands.go). A shell
	// without that integration raises none of them. EventPrompt is the shell
	// showing a prompt after anything else; EventCommandStarted carries the
	// command line in Cmdline; EventCommandFinished carries Cmdline, ExitCode
	// (absent when the shell sent no status), DurationMS and CommandSeq.
	EventPrompt          = "prompt"
	EventCommandStarted  = "command-started"
	EventCommandFinished = "command-finished"
	// EventAgentActivity is one entry of an agent pane's activity ring: a
	// prompt, a tool call, a tool result or the end of a turn, as its hooks
	// reported them. It is chatty, so it reaches only a subscriber that names
	// it in types. See agent_activity.go.
	EventAgentActivity = "agent-activity"
	// EventTranscript says the transcript a pane is joined to grew, so a
	// reader of agent-transcript can read again. Cursor is the cursor a read
	// to the end returns now. It carries nothing of the file, and it reaches
	// only a subscriber that names it in types. See verb_agent_transcript.go.
	EventTranscript = "transcript"
	// EventTransfer is a change of a copy the daemon runs (transfer.go):
	// Action is created, state, ended or removed, and Transfer is the job's
	// row as transfer-list gives it. A copy's state is said once per change.
	// removed says a copy that ended left the list, by transfer-clear or 30
	// minutes after it ended, and carries the last row it had.
	EventTransfer = "transfer"
	// EventTransferProgress is a copy's row while its bytes move, at most
	// four times a second per copy. It reaches only a subscriber that names
	// it in types, and it is not kept for replay: the next one replaces it.
	EventTransferProgress = "transfer-progress"
	// EventTransferFile is one file of a copy: Action and File.State are
	// done, same, skipped, conflict or failed. It reaches only a subscriber
	// that names it in types, and it is not kept for replay.
	EventTransferFile = "transfer-file"
	// EventTML is what a person did on a TML surface that its owner hears:
	// an emit action, or the close. TML carries the surface, the name and
	// the value. It reaches only a subscriber that names it in types, and a
	// tml-open with events. See tml_surface.go.
	EventTML = "tml-event"
	// EventTMLSurface follows a TML surface for a client that draws it from
	// verbs, such as guios, which has no attach for the pushes a TUI gets.
	// TMLSurface carries the surface, its versions, the JSON Patch that made
	// the version when one did and is small, and the close. A client that
	// holds the version before applies the patch; any other reads the
	// surface with tml-get. It reaches only a subscriber that names it in
	// types, and it is not kept for replay.
	EventTMLSurface = "tml-surface"
	// EventTaskClaimed, EventTaskFinished and EventTaskChanged follow the
	// task cards of a session (task.go). Task carries the card's row as
	// list-tasks gives it. On claimed and finished, Window is the pane that
	// held the card. On changed, Action says what happened: added, staged,
	// blocked, unblocked, released or removed, and Reason carries why a card
	// was released without its holder asking (pane closed, agent left,
	// restart).
	EventTaskClaimed  = "task-claimed"
	EventTaskFinished = "task-finished"
	EventTaskChanged  = "task-changed"
	// EventFanVerdict says a judge recorded its verdict on a fan: one event
	// for each attempt's session, with Title the session the verdict picks.
	// See fan_judge.go.
	EventFanVerdict = "fan-verdict"
	// EventOptionSet says set-option recorded a value for a session: Key is
	// the option's path and Value the value. It fires whether or not a
	// client applied it, so a client that draws the session without being
	// its TUI (guios follows appearance.theme by it) sees the change. It
	// reaches only a subscriber that names it in types.
	EventOptionSet = "option-set"
	// EventKeepAwake says the daemon took or dropped its hold that keeps the
	// machine awake, or [daemon] keep_awake changed (keep_awake.go). Mode is
	// off, on or agents, State is held or released, Working is the number of
	// working agent panes on this machine, and Reason says why the machine
	// could not be held awake, when it could not. It names no session.
	EventKeepAwake = "keep-awake"
	// EventTheme is the theme a TUI client shows, on each change, previews
	// from the theme picker included (theme_event.go). Theme carries the id,
	// the background, whether it is light and whether it is a preview. It
	// reaches only a subscriber that names it in types.
	EventTheme      = "theme"
	EventSubscribed = "subscribed" // subscribe ack result type
)

// defaultEventQueue bounds a subscriber's per-connection event queue. When it is
// full the hub drops the event and records the drop as a gap rather than blocking
// the publisher (and thus the daemon).
const defaultEventQueue = 256

// maxEventQueue caps the queue a subscriber may ask for. The size comes from
// the client, and the channel is allocated whole at subscribe: an event is
// about 400 bytes, so an uncapped queue of 50,000,000 asks for 19 GB. A larger
// ask gets this size. A reader that falls further behind gets a gap marker
// and resumes from the ring, which holds defaultEventRing events.
const maxEventQueue = 4096

// defaultEventRing bounds how many events the hub keeps for replay. Output
// events are not kept (see eventHub.retain), so this counts lifecycle, agent
// and bell events, which arrive at human speed.
const defaultEventRing = 4096

// Reasons a gap marker carries. A gap without a reason predates them; readers
// should treat an unknown or missing reason as "resync".
const (
	// GapOverflow: the subscriber's queue was full and events were dropped.
	GapOverflow = "overflow"
	// GapEvicted: a resume asked for events the replay ring no longer holds.
	GapEvicted = "evicted"
	// GapBootChanged: a resume named a boot id from another daemon start, or
	// a seq this daemon has not reached, so the numbering is not comparable.
	GapBootChanged = "boot_changed"
	// GapNotRetained: a resume's filter admits output events, and output
	// events are not kept for replay, so some may be missing.
	GapNotRetained = "not_retained"
)

// streamEvent is one event as delivered on the wire (a JSON line). Seq is the
// daemon-global monotonic sequence number; every subscriber sees the same Seq for
// the same event. Zero-value fields are omitted so a bell event is not padded
// with an empty title, byte count, and so on.
type streamEvent struct {
	Seq     uint64 `json:"seq,omitempty"`
	Type    string `json:"type"`
	Session string `json:"session,omitempty"`
	Window  string `json:"window,omitempty"`
	PTYID   string `json:"pty_id,omitempty"`
	Title   string `json:"title,omitempty"`
	// ClientID identifies the daemon connection whose session changed.
	ClientID string `json:"client_id,omitempty"`
	// PID is the kernel peer process of the daemon connection.
	PID int `json:"pid,omitempty"`
	// Attached says whether the client entered or left Session.
	Attached *bool `json:"attached,omitempty"`
	// Body is a notification event's text. Title carries its title, which
	// OSC 9 never sets.
	Body    string `json:"body,omitempty"`
	Bytes   int    `json:"bytes,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Enabled bool   `json:"enabled,omitempty"`
	// State is the agent state an agent-state event reports, in its wire
	// spelling; a pane ceasing to be an agent reports "none" rather than
	// omitting the field, so the transition is visible.
	State string `json:"state,omitempty"`
	// Workspace carries the workspace a window moved to (window-moved) or the
	// workspace that became current (workspace-switched). Workspaces are 1-based,
	// so a zero value is always "not applicable" and is omitted.
	Workspace int    `json:"workspace,omitempty"`
	Dropped   uint64 `json:"dropped,omitempty"`
	// Reason says why a gap marker was sent, one of the Gap* constants, and
	// on an agent-state event why state is not the state the agent gave:
	// "silent" for a hooked pane that stopped reporting.
	Reason string `json:"reason,omitempty"`
	// BootID names the daemon start that numbered Seq. It is on every event
	// and on every gap marker.
	BootID string `json:"boot_id,omitempty"`
	Time   int64  `json:"time,omitempty"`
	// Action is what an attention event did to its item: open, update or
	// close. Attention is the item, and on close its closed field says why.
	Action    string         `json:"action,omitempty"`
	Attention *AttentionItem `json:"attention,omitempty"`
	// Host names the linked machine an event is about, empty for this one. It
	// is on the attention events of items mirrored from a host, on
	// host-changed, and on the events relayed from a host to a subscriber
	// that asked for them with hosts. Status is a host-changed event's link
	// status.
	Host   string `json:"host,omitempty"`
	Status string `json:"status,omitempty"`
	// Cmdline is the command line of a command-started or command-finished
	// event, cut to 512 bytes with likely secrets masked. ExitCode is the
	// status a command-finished reports, nil when the shell sent none.
	// DurationMS is how long it ran and CommandSeq how many commands the pane
	// has finished, this one included.
	Cmdline    string `json:"cmdline,omitempty"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	CommandSeq uint64 `json:"command_seq,omitempty"`
	// Entry is an agent-activity event's entry of the pane's activity ring.
	Entry *AgentActivityEntry `json:"entry,omitempty"`
	// Cursor is a transcript event's agent-transcript cursor.
	Cursor string `json:"cursor,omitempty"`
	// Transfer is a transfer or transfer-progress event's copy.
	Transfer *TransferRow `json:"transfer,omitempty"`
	// File is a transfer-file event's file.
	File *TransferFile `json:"file,omitempty"`
	// TML is a tml-event's surface, name and value.
	TML *TMLEvent `json:"tml,omitempty"`
	// TMLSurface is a tml-surface event's surface and versions.
	TMLSurface *TMLSurfaceEvent `json:"tml_surface,omitempty"`
	// Task is a task event's card, as list-tasks gives its row.
	Task *TaskRow `json:"task,omitempty"`
	// Key and Value are an option-set event's option path and value.
	Key   string `json:"key,omitempty"`
	Value string `json:"value,omitempty"`
	// Dispatch is a task-dispatch event's status (task_dispatch.go).
	Dispatch *DispatchStatus `json:"dispatch,omitempty"`
	// Working is a keep-awake event's count of working agent panes.
	Working *int `json:"working,omitempty"`
	// Path is a worktree-removed event's folder.
	Path string `json:"path,omitempty"`
	// Theme is a theme event's theme.
	Theme *ThemeEvent `json:"theme,omitempty"`
	// Hold is a hold-changed event's hold (holds.go).
	Hold *HoldRow `json:"hold,omitempty"`

	// relayed marks an event copied from a linked host's own stream. It is
	// delivered only to a subscriber that asked for other machines' events,
	// since every other subscriber reads session and window as names on this
	// machine.
	relayed bool
}

// SessionEvent is the source-side event a Session emits through its event sink.
// The daemon's sink wrapper adds the session name, sequence number, and time
// before publishing to the hub. Window/PTYID are filled in by the per-PTY emitter
// or the window op that raises the event.
type SessionEvent struct {
	Type    string
	Window  string
	PTYID   string
	Title   string
	Body    string
	Bytes   int
	Mode    string
	Enabled bool
	State   string
	// Reason is why an agent-state event's State is not the state the agent
	// gave: AgentReasonSilent, or empty. See agent_silent.go.
	Reason    string
	Workspace int
	// The command fields of the prompt and command events. See streamEvent.
	Cmdline    string
	ExitCode   *int
	DurationMS int64
	CommandSeq uint64
	// Cursor is a transcript event's cursor. See streamEvent.
	Cursor string

	// The fields below carry everything the hook dispatcher needs, so it can
	// build a hook's environment from the event alone. That is not a
	// convenience: the sink runs with the session's state lock held, so a
	// dispatcher that read the session back would deadlock it.
	//
	// They are unexported so they cannot reach the wire. The subscribe stream
	// reports the state a session arrived at, and these say what it left, what a
	// window that is already gone was called, and which agent a transition was
	// about.
	// agentQuiet is the window's AgentQuiet. It is unexported, so it stays off
	// the wire and only the Inbox reads it.
	agentQuiet        bool
	hookTitle         string
	hookWorkspace     int
	hookPrevState     string
	hookPrevWorkspace int
	hookHarness       string
	hookMessage       string
	// hookProgram says the window's state comes from OSC 7501 records. The
	// Inbox then names the pane by its id as well as its title, since the
	// program can set the title.
	hookProgram bool

	// These feed the attention queue, and like the hook fields they never reach
	// the wire. hookKind is the blocked_by of a needs_input window.
	// completionSeq and prevCompletionSeq are the window's completion_seq after
	// and before the transition, so a finished turn can be told from a pane that
	// merely came to rest. A completion-seen event carries the count that was
	// seen in completionSeq.
	hookKind          string
	completionSeq     uint64
	prevCompletionSeq uint64
	// hookWorktree and hookAgentSession are what the approval root is made
	// from beside the window's start folder (windowApprovalRoot). hookRoot
	// is that root and hookRunDir the pane's folder now, both filled by the
	// daemon's sink before the queue reads them, so the queue never reads
	// session state under its own lock. Neither is the pane's reported
	// folder alone, which the pane sets.
	hookWorktree, hookAgentSession string
	hookRoot                       string
	hookRunDir                     string
	// link is the window's place in a chain of agents, for the Inbox: the
	// parent and the root its items carry, and whether a delegated task's
	// question goes to the parent first. See attention_children.go.
	link childLink
	// taskRow and taskReason are an eventTaskReleased's card, as list-tasks
	// gives it, and why it was let go (task.go).
	taskRow    *TaskRow
	taskReason string
	// conversation is an eventConversationEnded's record (conversations.go).
	conversation *Conversation
}

// eventCompletionSeen is raised when an attached client's state push shows it
// focused a pane with more finished turns than anybody had seen. It is internal:
// the daemon's sink hands it to the attention queue and never publishes it, and
// no hook fires on it.
const eventCompletionSeen = "completion-seen"

// eventCompletionUnseen is raised when the Inbox marks a pane's last finished
// turn unread again. Like eventCompletionSeen it raises no hook; the daemon's
// sink publishes both as agent-seen.
const eventCompletionUnseen = "completion-unseen"

// eventAttentionDetail is raised when a needs_input or errored window keeps its
// state but what the Inbox shows about it changes: the blocked_by kind, the
// message, the display title, the harness or the workspace. A hook reporting
// kind=approval after the screen tier already set needs_input is the common
// case. It is internal on the same terms as eventCompletionSeen: the Inbox
// updates its item, nothing is published and no hook fires, because the agent
// state did not change.
const eventAttentionDetail = "attention-detail"

// eventPaneFocused is raised when a push from a client the person holds moves
// the session's focus to another pane. It is internal on the same terms as
// eventCompletionSeen: the Inbox ends an approval hold on the pane, so the
// harness shows its own prompt to the person now looking at it.
const eventPaneFocused = "pane-focused"

// eventTaskReleased is raised by the state change that closed a pane or
// ended its agent, once per task card the pane held and the change let go
// (releasedTaskEvents). It is internal on the same terms as
// eventCompletionSeen: the daemon's sink turns it into a task-changed
// released event on the stream, and nothing else reads it.
const eventTaskReleased = "task-released"

// eventProgramStatus is raised when a pane's OSC 7501 records changed. It is
// internal: the daemon's sink copies the records into the window state and
// sets the pane's agent state from them, and never publishes it. The agent
// state change that follows is published and raises its hooks as usual.
const eventProgramStatus = "program-status"

// eventFilter selects which events a subscriber receives. A zero value matches
// everything. An empty types set matches all event types.
type eventFilter struct {
	session string
	// sess, when set, is the live session the filter is about, and events
	// are matched against the name it has now rather than session. A
	// subscriber then follows a rename: events after it carry the new name,
	// and the session-closed a rename publishes for the old name, which is
	// not the end of this session, does not reach it.
	sess   *Session
	window string
	ptyID  string
	types  map[string]bool
	// hosts admits the events relayed from linked hosts, and lets the session
	// and window filters match events of other machines. Without it an event
	// about another machine reaches only a subscriber that names no session,
	// window or pane, and only when this daemon produced it (an Inbox item
	// mirrored from a host, or host-changed), because every other subscriber
	// reads session and window as names on this machine.
	hosts bool
	// surface admits only the tml-event events of one TML surface: the
	// stream a tml-open with events holds on its connection.
	surface string
}

func (f eventFilter) match(ev streamEvent) bool {
	if ev.Host != "" && !f.hosts {
		if ev.relayed || f.session != "" || f.window != "" || f.ptyID != "" {
			return false
		}
	}
	// A filter that names a window or a pane follows it to another session:
	// window and PTY ids are unique on this machine, and a pane moved with
	// move-window's to_session goes on running there.
	follows := ev.Host == "" && ((f.window != "" && ev.Window == f.window) || (f.ptyID != "" && ev.PTYID == f.ptyID))
	if f.sess != nil {
		if ev.Session != f.sess.Name() && !follows {
			return false
		}
	} else if f.session != "" && ev.Session != f.session && !follows {
		return false
	}
	if f.window != "" && ev.Window != f.window {
		return false
	}
	if f.ptyID != "" && ev.PTYID != f.ptyID {
		return false
	}
	if len(f.types) > 0 && !f.types[ev.Type] {
		return false
	}
	if f.surface != "" && (ev.TML == nil || ev.TML.Surface != f.surface) {
		return false
	}
	// An opt-in type reaches only a filter that names it, so a subscriber
	// written before it existed, which names no types, never sees it.
	if len(f.types) == 0 && optInEventTypes[ev.Type] {
		return false
	}
	return true
}

// optInEventTypes are the event types a subscription receives only when its
// types filter names them. They arrive at the speed an agent works rather
// than the speed a person does.
var optInEventTypes = map[string]bool{EventLayoutChanged: true, EventWindowForeground: true, EventWindowCwd: true, EventAgentActivity: true, EventTranscript: true, EventTransferProgress: true, EventTransferFile: true, EventTML: true, EventTMLSurface: true, EventOptionSet: true, EventTheme: true}

// admitsOutput reports whether the filter lets output events through, which
// decides whether a resume can be exact: output events are not kept for replay.
func (f eventFilter) admitsOutput() bool {
	return len(f.types) == 0 || f.types[EventOutput]
}

// eventSub is one subscription: a bounded delivery channel, its filter, and a
// dropped-since-last-delivered counter driving the gap marker. stop lets an
// explicit unsubscribe wake the streamer.
type eventSub struct {
	ch       chan streamEvent
	filter   eventFilter
	dropped  atomic.Uint64
	stop     chan struct{}
	stopOnce sync.Once

	// preface holds what a resumed subscription must write before any live
	// event: a gap marker when the resume could not be exact, then the replayed
	// events. It is filled once at subscribe time, under the hub lock, so every
	// replayed seq is at or below the seq the subscription went live at and no
	// event can be both replayed and delivered live.
	preface []streamEvent
}

// close signals the subscription's streamer (if any) to exit. Safe to call more
// than once.
func (s *eventSub) close() {
	s.stopOnce.Do(func() { close(s.stop) })
}

// eventHub fans typed events out to every matching subscriber, assigning each a
// daemon-global monotonic sequence number.
type eventHub struct {
	mu     sync.Mutex
	seq    uint64
	bootID string
	subs   map[*eventSub]struct{}

	// ring is a circular buffer of the most recent retained events, oldest at
	// ringStart. evictedSeq is the seq of the newest event pushed out of it, so
	// the ring holds every retained event after evictedSeq. lastOutputSeq is
	// the seq of the newest output event, which the ring does not keep, and
	// lastActivitySeq the same for agent-activity events. The ring grows to
	// ringCap as events arrive: lifecycle events come at human speed, and an
	// idle daemon kept 1.8 MB of empty slots allocated up front. Every slot of
	// ring holds an event. While it grows, ringStart is 0.
	ring            []streamEvent
	ringCap         int
	ringStart       int
	evictedSeq      uint64
	lastOutputSeq   uint64
	lastActivitySeq uint64
	// lastTranscriptSeq is the same for transcript events, which a reader
	// replaces with one agent-transcript call from its cursor.
	lastTranscriptSeq uint64
	// lastProgressSeq is the same for transfer-progress events, which the
	// next one replaces.
	lastProgressSeq uint64
	// lastFileSeq is the same for transfer-file events.
	lastFileSeq uint64
	// lastLayoutSeq is the same for layout-changed events.
	lastLayoutSeq uint64
	// lastTMLSeq is the same for tml-event events, whose values can be
	// large and are the person's input: they go live to the owner and to
	// subscribers, and are not kept for a later reader.
	lastTMLSeq uint64
	// lastTMLSurfaceSeq is the same for tml-surface events. A client that
	// missed one reads the surface with tml-get.
	lastTMLSurfaceSeq uint64
}

func newEventHub() *eventHub {
	return newEventHubSize(defaultEventRing)
}

// newEventHubSize is newEventHub with a replay ring of ringSize events, so a
// test can reach eviction without publishing thousands of events.
func newEventHubSize(ringSize int) *eventHub {
	if ringSize < 1 {
		ringSize = 1
	}
	return &eventHub{
		subs:    make(map[*eventSub]struct{}),
		bootID:  newBootID(),
		ringCap: ringSize,
	}
}

// newBootID returns a random id for one daemon start. It only has to differ
// between starts, so 64 random bits written as hex is plenty.
func newBootID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}

// resumePoint is where a reconnecting subscriber left off: the last seq it saw
// and the boot id that seq belongs to. An empty bootID means the caller did not
// say, and only a seq this daemon has not reached can then be recognised as
// coming from another start.
type resumePoint struct {
	afterSeq uint64
	bootID   string
}

// errResumeAhead is returned by subscribeFrom when the caller names this
// daemon's boot id with a seq it has not assigned yet.
type errResumeAhead struct{ afterSeq, current uint64 }

func (e errResumeAhead) Error() string {
	return "after_seq " + strconv.FormatUint(e.afterSeq, 10) +
		" is ahead of this daemon's seq " + strconv.FormatUint(e.current, 10)
}

// subscribe registers a new subscription with the given filter and queue size
// (bufSize <= 0 uses the default, and a size above maxEventQueue is
// lowered to it). The returned sub must be released with
// unsubscribe.
func (h *eventHub) subscribe(filter eventFilter, bufSize int) *eventSub {
	sub, _, _ := h.subscribeFrom(filter, bufSize, nil)
	return sub
}

// subscribeFrom is subscribe with an optional resume point. It returns the
// subscription and the seq it went live at (the ack's baseline). With a resume
// point, sub.preface carries the events after it that the ring still holds,
// preceded by a gap marker when that is not every event the caller missed.
//
// Registration and the ring read happen under one lock, so an event is either
// in the preface (seq at or below the baseline) or delivered live (above it),
// never both and never neither.
func (h *eventHub) subscribeFrom(filter eventFilter, bufSize int, from *resumePoint) (*eventSub, uint64, error) {
	if bufSize <= 0 {
		bufSize = defaultEventQueue
	}
	bufSize = min(bufSize, maxEventQueue)
	sub := &eventSub{
		ch:     make(chan streamEvent, bufSize),
		filter: filter,
		stop:   make(chan struct{}),
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if from != nil {
		if from.bootID == h.bootID && from.afterSeq > h.seq {
			return nil, 0, errResumeAhead{afterSeq: from.afterSeq, current: h.seq}
		}
		sub.preface = h.replayLocked(filter, *from)
	}
	h.subs[sub] = struct{}{}
	return sub, h.seq, nil
}

// replayLocked builds the preface for a resume. The caller holds h.mu.
func (h *eventHub) replayLocked(filter eventFilter, from resumePoint) []streamEvent {
	gap := func(reason string) streamEvent {
		return streamEvent{Type: EventGap, Reason: reason, BootID: h.bootID}
	}
	if (from.bootID != "" && from.bootID != h.bootID) || from.afterSeq > h.seq {
		// Another start numbered that seq. Nothing here lines up with it.
		return []streamEvent{gap(GapBootChanged)}
	}
	var out []streamEvent
	switch {
	case from.afterSeq < h.evictedSeq:
		out = append(out, gap(GapEvicted))
	case filter.admitsOutput() && h.lastOutputSeq > from.afterSeq,
		filter.types[EventAgentActivity] && h.lastActivitySeq > from.afterSeq,
		filter.types[EventTranscript] && h.lastTranscriptSeq > from.afterSeq,
		filter.types[EventTransferProgress] && h.lastProgressSeq > from.afterSeq,
		filter.types[EventTransferFile] && h.lastFileSeq > from.afterSeq,
		filter.types[EventLayoutChanged] && h.lastLayoutSeq > from.afterSeq,
		filter.types[EventTML] && h.lastTMLSeq > from.afterSeq,
		filter.types[EventTMLSurface] && h.lastTMLSurfaceSeq > from.afterSeq:
		out = append(out, gap(GapNotRetained))
	}
	for i := range len(h.ring) {
		ev := h.ring[(h.ringStart+i)%len(h.ring)]
		if ev.Seq > from.afterSeq && filter.match(ev) {
			out = append(out, ev)
		}
	}
	return out
}

// retain records ev in the replay ring. The caller holds h.mu. Output events
// are only counted: they fire on every PTY read, so keeping them would push the
// agent and lifecycle events a reconnecting subscriber actually needs out of a
// bounded ring within seconds. Agent-activity events are counted the same way:
// one fires on every tool call of every agent, and a subscriber that missed
// some reads the pane's ring with agent-activity instead. Transcript events
// are counted too: a reader that missed some reads from its cursor.
func (h *eventHub) retain(ev streamEvent) {
	switch ev.Type {
	case EventOutput:
		h.lastOutputSeq = ev.Seq
		return
	case EventAgentActivity:
		h.lastActivitySeq = ev.Seq
		return
	case EventTranscript:
		h.lastTranscriptSeq = ev.Seq
		return
	case EventTransferProgress:
		h.lastProgressSeq = ev.Seq
		return
	case EventTransferFile:
		h.lastFileSeq = ev.Seq
		return
	case EventLayoutChanged:
		// One fires on every step of a dragged split. A subscriber that
		// missed some reads list-windows, which is the layout they described.
		// Counted, so a resume over one is marked with a gap.
		h.lastLayoutSeq = ev.Seq
		return
	case EventTML:
		h.lastTMLSeq = ev.Seq
		return
	case EventTMLSurface:
		h.lastTMLSurfaceSeq = ev.Seq
		return
	}
	if len(h.ring) == h.ringCap {
		h.evictedSeq = h.ring[h.ringStart].Seq
		h.ring[h.ringStart] = ev
		h.ringStart = (h.ringStart + 1) % len(h.ring)
		return
	}
	if len(h.ring) == cap(h.ring) {
		grown := make([]streamEvent, len(h.ring), min(max(2*cap(h.ring), 16), h.ringCap))
		copy(grown, h.ring)
		h.ring = grown
	}
	h.ring = append(h.ring, ev)
}

// bootIdentity returns this daemon start's boot id.
func (h *eventHub) bootIdentity() string {
	return h.bootID
}

// unsubscribe removes a subscription and signals its streamer to stop. Idempotent.
func (h *eventHub) unsubscribe(sub *eventSub) {
	if sub == nil {
		return
	}
	h.mu.Lock()
	delete(h.subs, sub)
	h.mu.Unlock()
	sub.close()
}

// currentSeq returns the last assigned sequence number, so a fresh subscriber can
// learn the baseline from which its stream begins.
func (h *eventHub) currentSeq() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.seq
}

// publish stamps ev with the next global sequence number and a timestamp, then
// delivers it to every matching subscriber. Delivery is non-blocking: a
// subscriber whose queue is full has the event dropped and its drop counter
// incremented (surfaced later as a gap marker), so one slow subscriber can never
// stall the publisher or any other subscriber.
func (h *eventHub) publish(ev streamEvent) {
	h.mu.Lock()
	h.seq++
	ev.Seq = h.seq
	ev.BootID = h.bootID
	if ev.Time == 0 {
		ev.Time = time.Now().UnixNano()
	}
	h.retain(ev)
	for sub := range h.subs {
		if !sub.filter.match(ev) {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
			sub.dropped.Add(1)
		}
	}
	h.mu.Unlock()
}
