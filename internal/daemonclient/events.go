package daemonclient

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
	// EventAgentMeta: what a pane reported about its agent changed, through
	// set-agent-meta, the transcript or a key that ran out. Window names the
	// pane. It carries no keys: a client reads list-agents again. It is
	// opt-in.
	EventAgentMeta = "agent-meta"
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
	// EventSessionLabelled: a session's display name, accent or space was
	// set, changed or cleared. Title is the display name, absent when there is
	// none. A rename raises session-closed and session-created instead.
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
	EventTheme = "theme"
	// EventPluginUI is what the native plugins of this machine ask of the
	// person and show (plugin_ui.go): PluginUI carries every plugin that
	// waits for approval and every dock cell, in full on each change, or one
	// notice from a plugin. A subscription that names it gets the state at
	// once. It is for the person's client (guios), which gets no attach
	// pushes: it reaches only a subscriber outside every pane and not over a
	// link, and only one that names it in types.
	EventPluginUI   = "plugin-ui"
	EventSubscribed = "subscribed" // subscribe ack result type
	// EventSubscriptionEnded is the last line of a stream whose caller may not
	// subscribe any more. Reason is a code and Body is the sentence for the
	// person. The daemon closes the connection after it. It always comes when
	// it applies, so types does not take it.
	EventSubscriptionEnded = "subscription-ended"
)
