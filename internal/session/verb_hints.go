package session

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"

	"github.com/Gaurav-Gosain/tuios/internal/shquote"

	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
)

// The closed value sets the protocol accepts. They are the single source of
// truth for both the list-verbs parameter schema and the "accepted" field on an
// invalid_params hint, so the two can never drift apart.
var (
	captureSources = []string{"visible", "recent", captureLastCommand}
	// retiredCaptureSources maps a capture source that was once accepted to the
	// reason it no longer is, so the rejection can say what happened rather than
	// only listing what is allowed. "recent-unwrapped" was documented as reserved
	// and behaved as a silent alias for "recent"; the emulator does not record
	// which rows are soft wrapped (the scrollback wrap flag is written as a
	// constant and the live screen carries none), so unwrapping cannot be
	// implemented without guessing at row boundaries.
	// WaitConditionNames are the conditions wait-for understands. It is exported
	// so the CLI offers exactly this set and cannot drift from the daemon's.
	WaitConditionNames = []string{"session-exists", "window-output", "window-exit", "window-idle", "agent-state", "agent-message", waitCommandFinished, "hold-released", waitPid, waitFile, waitChanged, "any"}

	retiredCaptureSources = map[string]string{
		"recent-unwrapped": "unwrapped capture is not implemented. It returned the same physical rows as \"recent\" without unwrapping them",
	}
	waitConditions = WaitConditionNames
	// EventTypeNames are the event types a subscribe filter can name. It is
	// exported so the CLI completes exactly this set.
	EventTypeNames = []string{
		EventWindowCreated, EventWindowClosed, EventWindowExit, EventWindowRetitled,
		EventWindowFocused, EventWindowForeground, EventWindowCwd, EventWindowMoved, EventWindowMinimized, EventWindowRestored,
		EventWorkspaceSwitched, EventWorkspaceRenamed, EventLayoutChanged, EventAgentState, EventAgentSeen, EventAgentMeta, EventAgentMessage,
		EventOutput, EventBell, EventNotification, EventModeChanged,
		EventSessionCreated, EventSessionClosed, EventSessionLabelled, EventClientSessionChanged, EventGap, EventAttention,
		EventHostChanged, EventPrompt, EventCommandStarted, EventCommandFinished,
		EventAgentActivity, EventTranscript, EventTransfer, EventTransferProgress, EventTransferFile,
		EventDaemonUpgraded,
		EventTML, EventTMLSurface, EventTaskClaimed, EventTaskFinished, EventTaskChanged, EventTaskDispatch, EventFanVerdict, EventOptionSet,
		EventKeepAwake, EventWorktreeRemoved, EventTheme, EventHoldChanged, EventPluginUI,
	}
	knownEventTypes = EventTypeNames
)

var errorCodeCatalog = []struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}{
	{ErrVerbInvalidRequest, "The line was not a valid request envelope, or the connection is in the wrong state for the verb."},
	{ErrVerbUnknownVerb, "No such verb. The hint carries the closest match and the full verb list."},
	{ErrVerbInvalidParams, "A parameter was missing, malformed, or outside its accepted set. The hint names the parameter."},
	{ErrVerbSessionNotFound, "The named session does not exist. The hint lists the sessions that do."},
	{ErrVerbSessionExists, "new-session was given a name the daemon already holds. Choose another name or omit it to have one generated."},
	{ErrVerbFanExists, "fan was given the name of a fan that exists in the repository. Choose another name, or pass join with a session of that fan to add attempts to it on purpose."},
	{ErrVerbWindowNotFound, "The window target did not resolve. The hint lists the addressable windows."},
	{ErrVerbNoWindows, "The session exists but holds no windows to act on."},
	{ErrVerbLeaseExpired, "On a stream-pane connection, as an E frame: the client sent no L frame within the lease time, so its lease on the pane's size was released. Send an L frame to hold the pane again."},
	{herdrplugin.ErrPluginNeedsApproval, "In a plugin's error, as tuios plugins list and plugins info report it: the plugin waits for the person's approval on this machine, so it does not run. tuios plugins approve ID gives it."},
	{herdrplugin.ErrPluginAdminNotApproved, "In a plugin's error: the plugin asks for the admin grant, and the approval on this machine does not cover it or the files its commands name changed. tuios plugins approve ID --grant admin, from a terminal outside tuios, gives it."},
	{herdrplugin.ErrPluginIDShadowed, "In a plugin's error: another plugin with the same id was found first, so this copy does not run."},
	{ErrVerbPTYNotFound, "The target window has no live PTY. Its shell has already exited."},
	{ErrVerbNeedsClient, "The verb needs an attached client to render it, and none is attached."},
	{ErrVerbOptionNotFound, "No option by that path exists. The hint carries the closest match and the full path list. list-options describes them."},
	{ErrVerbCommandFailed, "The verb was routed to the attached client and came back failed."},
	{ErrVerbTimeout, "A wait-for condition did not match before its timeout elapsed."},
	{ErrVerbNotReady, "The target agent was mid-turn, so the call declined to type at it. Nothing was typed. Wait for it, queue the text with queue-prompt, or leave a message with send-agent-message. resume-agent raises it for a pane whose shell is not at its prompt."},
	{ErrVerbAgentBlocked, "The target agent is on needs_input, waiting on an approval or a question, and text typed now would answer it. Nothing was typed. Read the prompt with peek-prompt. Do not type at it: only the person answers another agent's prompt. Tell the person which pane waits and on what. allow_blocked overrides it, for a prompt that takes free text."},
	{ErrVerbLoopRefused, "The call was refused because it would loop: a pane addressing itself, or an ask that closes a cycle with one in flight."},
	{ErrVerbRateLimited, "The sender is over the cross-agent message rate cap."},
	{ErrVerbPromptStalled, "The prompt was pasted and Enter was sent, and within the stall window the pane did not turn working or needs_input, or, for an agent that cannot show working, print anything. The text was typed. Look at the pane with capture-pane before doing anything else: if the prompt sits in the input box, press Enter there with send-keys; if the agent is still starting, wait for it and ask again. Sending the prompt again without looking can type it twice."},
	{ErrVerbForbidden, "The caller may not do what it asked. A process inside a pane of this daemon cannot send or ask as human, because only the person at an attached client can. Nothing was done. Send as your own pane instead, and ask the person with send-agent-message -w human."},
	{ErrVerbNotHuman, "Only the person at an attached client may make this call, and it carried no nonce from a live attach. dismiss-attention, respond and reply-approval raise it."},
	{ErrVerbPromptChanged, "respond pressed nothing: the pane is not on needs_input, no rule reads its prompt now, the prompt is not the one prompt_id names, or another client already answered it. Read it again with peek-prompt."},
	{ErrVerbConditionFailed, "An if_ parameter of the call names a condition that does not hold now: another session has the name, another pane holds the card, the card moved, or the agent asks a question. Nothing was changed. The hint names the parameter. Read the state again, then decide."},
	{ErrVerbNotResumable, "resume-agent found no conversation it can resume in the pane: none was recorded by a hook, the harness has no resume command, the recorded id is not one plain shell token, or the pane runs on another machine. Nothing was typed."},
	{ErrVerbConfirmRequired, "A write addressed by selector, or a ship-push or ship-pr, was not sent, because it carried no confirm token or the token names something other than what would be sent now. Nothing was sent. The hint lists the panes the selector matches, or what the push would send, and carries the token in confirm: check the list, then call again with that token."},
	{ErrVerbNoTranscript, "agent-transcript found no transcript for the pane: it is not joined to one, or the file is gone. Nothing was read."},
	{ErrVerbUnsupportedHarness, "agent-transcript cannot read the transcript of the pane's harness. Read the pane with capture-pane or stream-pane."},
	{ErrVerbNoKeyboard, "The target is the person's inbox, human, which has no pane to type into. Leave a message with send-agent-message -w human and wait for the reply on your own inbox."},
	{ErrVerbNoShellIntegration, "The pane's shell has not sent the OSC 133 marks that say where a command starts and ends, so the daemon cannot run a command in it and report its exit code, or say what the last command printed. Nothing was typed. Enable the shell's prompt integration, or use send-text and wait-for window-output."},
	{ErrVerbNotAtPrompt, "run typed nothing because the pane's shell is not at its prompt: a command is running in it. The message names the command. Wait for it with wait-for command-finished, or run in another pane."},
	{ErrVerbFullScreen, "clear-history cleared nothing because a full-screen program, such as an editor or a pager, uses the pane's alternate screen. Quit the program, then call again."},
	{ErrVerbProtocolMismatch, "The caller's protocol version is outside the range this daemon accepts."},
	{ErrVerbUnknownHost, "No host by that name is configured. The hint lists the hosts that are. A host name is matched exactly, so nothing is guessed."},
	{ErrVerbHostUnreachable, "The host is configured and is not answering. Nothing was queued. Read the host's status with list-hosts."},
	{ErrVerbPaneEnded, "The window's pane ran on another machine and cannot come back: that machine's daemon no longer has it, or the link stayed down past the time it was kept for. Nothing was sent. list-windows shows it as ended with the reason; close the window, or open a new one there."},
	{ErrVerbHostRefused, "The host's link is up and cannot take another connection. Close one of the connections to it and try again."},
	{ErrVerbPortClosed, "port-connect found nothing that listens on the port on this machine's loopback. Start the program that serves the port, or check the port number."},
	{ErrVerbPortUnreachable, "port-connect could not reach the port for another reason: the connection timed out, or a firewall or security policy refused it. The message has the system's error."},
	{ErrVerbUnknownPane, "This daemon is not running a pane with that id. The pane was real and is gone, so drop it rather than correct it."},
	{ErrVerbNotWorktree, "The session is not in a git worktree, so there is nothing to remove or diff."},
	{ErrVerbWorktreeDirty, "remove-worktree refused: the worktree holds uncommitted changes and neither stash nor force was passed. Nothing was removed."},
	{ErrVerbWorktreeDetached, "remove-worktree refused: the worktree sits on a detached HEAD holding commits no branch has. Nothing was removed."},
	{ErrVerbWorktreeNotLocked, "unlock-worktree refused: git does not hold the worktree locked. Nothing was changed."},
	{ErrVerbWorktreeLockLive, "unlock-worktree refused: a live process holds the lock and force was not passed. Nothing was changed."},
	{ErrVerbWorktreeNested, "remove-worktree refused: an ignored or untracked path in the worktree holds a nested git repository, whose history no stash can save. Nothing was removed."},
	{ErrVerbGitFailed, "A git command failed. The message is git's own. The repository is as it was."},
	{ErrVerbBranchExists, "new-worktree with new_branch: the branch, its worktree folder or its session exists already. Nothing was made. Choose another branch."},
	{ErrVerbNoMachine, "No machine can start the agent now. The message gives each machine's reason. Nothing was started."},
	{ErrVerbRepoNotFound, "No checkout on this machine has the origin repo_url names, and clone was not passed. Pass clone to clone it, repos_root to look somewhere else, or repo to name the directory."},
	{ErrVerbNotRepo, "No git repository is under the pane or session named, so there is nothing to review. Nothing was read."},
	{ErrVerbNothingToCommit, "ship-commit found no change in the work tree, so nothing was committed. ship-push and ship-pr raise it for a branch with no commit."},
	{ErrVerbMergeConflict, "ship-merge stopped on conflicts and aborted the merge. The main checkout is as it was. The hint lists the conflicting files. Rebase the branch in the worktree, resolve them there, and merge again."},
	{ErrVerbCheckoutDirty, "ship-merge refused: the main checkout has uncommitted changes, a merge or rebase in progress, or is not on the branch to merge into. Nothing was merged."},
	{ErrVerbNoRemote, "ship-push or ship-pr found no remote to push to, or not the one named. Nothing was pushed. Add a remote, or name one with remote."},
	{ErrVerbGhUnavailable, "ship-pr or ship-status needs the gh CLI, and it is not installed or not logged in. Nothing was pushed or opened. Install gh and run gh auth login."},
	{ErrVerbNoCheckpoint, "The pane has no checkpoint by that number, or none at all. Nothing was read or changed. The hint lists the checkpoints it has. list-checkpoints lists them too."},
	{ErrVerbHunkChanged, "review-stage or review-revert did not find the file or the hunk in the diff now, as it was read. Nothing was changed. Read the diff again with review-diff and the same index, base and context."},
	{ErrVerbIndexChanged, "review-stage did not undo the call: the index changed after it. Nothing was changed. Read the diff again with review-diff."},
	{ErrVerbWholeFileOnly, "review-stage stages a rename, a binary file or a very large file only whole, and review-revert does not revert one. Nothing was changed. Leave hunk and lines out to stage it."},
	{ErrVerbAgentWriting, "review-revert refused: an agent that made a line of the hunk works now, and a revert would race its next edit. Nothing was changed. Revert it once the agent is at rest, or send it a note."},
	{ErrVerbRevertChanged, "review-revert did not undo the revert: the file changed since, or the daemon no longer keeps that revert. Nothing was changed. Read the diff again with review-diff."},
	{ErrVerbNoNotes, "send-review found no unsent review notes for the pane, so nothing was sent. Add one with review-note first."},
	{ErrVerbNoPipe, "stop-pipe-pane named a pane that has no pipe, or whose pipe ended. Nothing changed. list-pipe-panes shows the pipes that run."},
	{ErrVerbNoRecording, "stop-recording or mark-recording named a pane that is not being recorded, or whose recording ended. Nothing changed. list-recordings shows the recordings that run."},
	{ErrVerbNoBuffer, "No paste buffer has the name given, or there are no paste buffers when none was named. Nothing was read, pasted or deleted. list-buffers shows the names."},
	{ErrVerbTaskHeld, "claim-task named a card another pane holds. Nothing changed. Claim another with next, or wait for task-changed released."},
	{ErrVerbCannotRender, "The verb has to draw, and this daemon was built without the drawing code (tuios-server). Run the daemon with tuios. list-verbs marks such a verb with render.available false."},
	{ErrVerbHeld, "Another holder has the hold: take-hold or check-hold named a held hold, or release-hold named another holder's hold without force. Nothing changed. The message names the holder, the reason and the age. Wait with wait-for hold-released, or ask the holder."},
	{ErrVerbTaskDone, "block-task named a card that is done. Nothing changed. Move the card to another stage first."},
	{ErrVerbAttachmentTooLarge, "attach-task refused a file over [tasks] attachment_max_mib, or one that would take the session's card files over attachment_session_mib. Nothing was attached. The message names the size and the limit."},
	{ErrVerbAttachmentLimit, "attach-task refused: the card holds [tasks] attachments_per_card attachments already. Nothing was attached. Detach one with detach-task first."},
	{ErrVerbNoAttachment, "The task card has no attachment by the name given. Nothing was read or changed. get-task lists the card's attachments."},
	{ErrVerbNoTask, "The task card named does not exist in the session, or claim-task next found no card to take: every open card is held or blocked. The hint points at tuios task ls."},
	{ErrVerbQueueFull, "The pane's delivery queue holds as many messages as [agents.queue] max allows. Nothing was queued. Wait for the agent to take one, or drop one with cancel-queued."},
	{ErrVerbEditUnreviewed, "An allow for a held edit was refused because edit_sha did not name the digest of the body the hold serves. Nothing was answered and the hold runs on. Read the body with get-approval, or answer in the pane."},
	{ErrVerbRiskUnacknowledged, "An allow for an approval that matches a risk rule was refused because risk_ack did not name exactly the rules it matched. Nothing was answered. Read the rules with get-approval, or answer in the pane."},
	{ErrVerbAgentsDisabled, "The verb is an agent feature, and the agent features are off: [agents] enabled = false. Nothing was done. Set agents.enabled = true in the config to use it."},
	{ErrVerbBusy, "The daemon had no room for the request now: other large requests held its memory, the pane has not read the last large input, or another copy writes the path a transfer-start names. Nothing was done. Try again when the other work ends."},
	{ErrVerbTooManyConnections, "The daemon already serves as many connections as it takes, and closed this one. Nothing was done. Close some clients or commands, then try again."},
	{ErrVerbNoFile, "A file verb was given a path that does not exist on that machine. Nothing was read or changed. file-list shows what is there."},
	{ErrVerbFileExists, "The destination exists, and the call was not told to replace it. Nothing was changed. Say what to do with conflict or replace."},
	{ErrVerbNoPermission, "The user the daemon runs as may not read or change that path. Nothing was changed."},
	{ErrVerbHashMismatch, "A copy's bytes did not match the original's sha256, so the copy was removed and nothing was put in place. The transfer starts that file again once by itself."},
	{ErrVerbCrossDevice, "file-rename cannot move a path to another disk. Nothing was moved. Copy it with transfer-start and move set."},
	{ErrVerbDiskFull, "The disk had no room for the write. What was written stays in the part file. Free space, then resume the transfer."},
	{ErrVerbNoTrash, "file-trash on a machine with no trash tuios can use, such as Windows. Nothing was moved. Remove the path with file-remove to delete it for good."},
	{ErrVerbSourceChanged, "A file changed on its machine while it was copied: its size or time is not what the copy started from. Nothing was put in place for it. Copy it again when it is not being written."},
	{ErrVerbNoTransfer, "No transfer has that id. Finished transfers leave the list after 30 minutes. transfer-list shows the ids."},
	{ErrVerbSameSession, "move-window was given to_session, and the window is already in that session. Nothing moved. Name another session, or leave out to_session and give workspace."},
	{ErrVerbPaneNotMovable, "move-window cannot move the window to another session: it is a popup, a scratch pane, a TML pane, or a pane that runs on another machine. Nothing moved."},
	{ErrVerbUpgradeRefused, "daemon-upgrade did not start: the new binary failed the preflight, the daemon holds something a live upgrade cannot hand over (a pane on another machine, a running fan check), or this platform cannot hand off. Nothing was changed. The message says which."},
	{ErrVerbUpgradeNotAnswered, "daemon-upgrade from a pane waited for the person, and nobody answered the dialog at an attached client within 60 seconds, or it closed with no answer. Nothing was changed. Call again and ask the person to choose Yes, or ask them to run tuios daemon upgrade from a terminal outside tuios."},
	{ErrVerbDaemonUpgrading, "A live upgrade replaced the daemon's image while it worked on, or waited in, this call. The connection closes after it. A call that reads or waits can be made again: the new image answers, with the same panes. A call that changes something, such as fan or send-text, may have partly run, so check what it did before calling again."},
	{ErrVerbUpgradeTryAgain, "A live upgrade was under way when this call came, and the daemon did not run it. Nothing was done. The connection closes after it. Make the call again on a new connection: the upgraded daemon answers it. A tuios command does this by itself."},
	{ErrVerbInvalidTML, "The TML document does not parse or does not validate. Nothing was opened or changed. The error lists each problem with a JSON Pointer to the node and the fix. Check a document with tuios tml validate."},
	{ErrVerbNoSurface, "No open TML surface has that id. It closed, or the id is wrong. list-windows names the surface of each TML window."},
	{ErrVerbTooManySurfaces, "The caller holds as many open TML surfaces as it may: one caller holds 8, and the person 32 per session. Nothing was opened. Close one with tml-close."},
	{ErrVerbNoRowIDs, "pane-history was asked of a pane whose emulator gives its history rows no ids. Nothing was read."},
	{ErrVerbInternal, "Unexpected server-side failure."},
}

// VerbHint is the structured remedy attached to an error envelope. See
// daemonclient.VerbHint.
type VerbHint = daemonclient.VerbHint

func hintEmpty(h *VerbHint) bool {
	return h == nil || (h.Verb == "" && h.Command == "" && h.Param == "" &&
		len(h.Accepted) == 0 && h.DidYouMean == "" && len(h.Available) == 0 && h.Detail == "" && h.Confirm == "" &&
		len(h.Missing) == 0 && h.Table == "" && h.Host == "")
}

//go:noinline
func hintedVerbError(code, message string, hint *VerbHint) *verbError {
	e := newVerbError(code, message)
	if !hintEmpty(hint) {
		e.Hint = hint
	}
	return e
}

func verbErrDetail(code, message, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Detail: detail})
}

func verbErrParam(code, message, param, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Param: param, Detail: detail})
}

func verbErrParamOnly(code, message, param string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Param: param})
}

func verbErrCmd(code, message, command, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Command: command, Detail: detail})
}

func verbErrParamCmd(code, message, param, command, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Param: param, Command: command, Detail: detail})
}

func verbErrVerb(code, message, verb, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Verb: verb, Detail: detail})
}

func verbErrParamVerb(code, message, param, verb, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Param: param, Verb: verb, Detail: detail})
}

func verbErrCmdVerb(code, message, command, verb, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Command: command, Verb: verb, Detail: detail})
}

//go:noinline
func invalidParam(param, message string, accepted ...string) *verbError {
	return hintedVerbError(ErrVerbInvalidParams, message, &VerbHint{
		Param:    param,
		Accepted: accepted,
		Verb:     "list-verbs",
	})
}

func validateCaptureSource(source string) *verbError {
	if source == "" || slices.Contains(captureSources, source) {
		return nil
	}
	msg := "unknown capture source " + strconv.Quote(source)
	hint := &VerbHint{
		Param:    "source",
		Accepted: captureSources,
		Verb:     "list-verbs",
	}
	if reason, retired := retiredCaptureSources[source]; retired {
		hint.DidYouMean = "recent"
		hint.Detail = reason
	} else {
		hint.DidYouMean = closestMatch(source, captureSources)
	}
	return hintedVerbError(ErrVerbInvalidParams, msg, hint)
}

const maxEchoedName = 128

//go:noinline
func echoName(name string) string {
	if name == "" {
		return `""`
	}
	if len(name) <= maxEchoedName {
		return name
	}
	return name[:maxEchoedName] + "... (" + strconv.Itoa(len(name)) + " bytes)"
}

// ClosestMatch is closestMatch for the CLI, so a misspelled name gets the
// same suggestion whether the daemon or the command line is the one refusing
// it.
func ClosestMatch(target string, candidates []string) string {
	return closestMatch(target, candidates)
}

func closestMatch(target string, candidates []string) string {
	if target == "" || len(candidates) == 0 {
		return ""
	}
	limit := min(len(target)/4+1, 3)

	targetLen := utf8.RuneCountInString(target)

	if slices.Contains(candidates, target) {
		return ""
	}

	best := ""
	bestDist := limit + 1
	for _, c := range candidates {
		if diff := targetLen - utf8.RuneCountInString(c); diff > limit || diff < -limit {
			continue
		}
		d := editDistance(strings.ToLower(target), strings.ToLower(c))
		if d < bestDist || (d == bestDist && c < best) {
			bestDist = d
			best = c
		}
	}
	if bestDist > limit {
		return ""
	}
	return best
}

func editDistance(a, b string) int {
	ar := []rune(a)
	br := []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}

	prev := make([]int, len(br)+1)
	cur := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}

	for i := 1; i <= len(ar); i++ {
		cur[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			cur[j] = min(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(br)]
}

func knownVerbNames() []string {
	names := make([]string, 0, len(verbRegistry()))
	for name := range verbRegistry() {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (d *Daemon) sessionNames() []string {
	infos := d.manager.ListSessions()
	names := make([]string, 0, len(infos))
	for _, info := range infos {
		names = append(names, info.Name)
	}
	sort.Strings(names)
	return names
}

func windowTargets(state *SessionState) []string {
	if state == nil {
		return nil
	}
	targets := make([]string, 0, len(state.Windows)*2)
	for _, w := range state.Windows {
		if w.ID != "" {
			targets = append(targets, w.ID)
		}
		name := w.CustomName
		if name == "" {
			name = w.Title
		}
		if name != "" && name != w.ID {
			targets = append(targets, name)
		}
	}
	sort.Strings(targets)
	return targets
}

func windowChoices(state *SessionState) []string {
	if state == nil {
		return nil
	}
	out := make([]string, 0, len(state.Windows))
	for _, w := range state.Windows {
		short := shortWindowID(w.ID)
		name := w.CustomName
		if name == "" {
			name = w.Title
		}
		switch {
		case name == "" || name == w.ID:
			out = append(out, short)
		case strings.Contains(name, short):
			out = append(out, name)
		default:
			out = append(out, name+" ("+short+")")
		}
	}
	sort.Strings(out)
	return out
}

func sessionArg(sess *Session) string {
	if sess == nil {
		return ""
	}
	return "-s " + shquote.Word(sess.Name())
}

//go:noinline
func paneArgs(sess *Session, windowID string) string {
	window := shortWindowID(windowID)
	if sess != nil {
		windows := sess.GetState().Windows
		if i, err := findWindowStateIndex(windows, windowID); err == nil {
			if name := windows[i].CustomName; name != "" {
				if j, err := findWindowStateIndex(windows, name); err == nil && j == i {
					window = name
				}
			}
		}
	}
	args := "-w " + shquote.Word(window)
	if s := sessionArg(sess); s != "" {
		args = s + " " + args
	}
	return args
}

// VerbErrorCodes returns every stable error code in the protocol's catalogue,
// in the order list-verbs publishes them. It is exported so a caller matching on
// codes, and the skill's own test, can check against the set rather than a copy
// of it that goes stale.
func VerbErrorCodes() []string {
	out := make([]string, 0, len(errorCodeCatalog))
	for _, e := range errorCodeCatalog {
		out = append(out, e.Code)
	}
	return out
}
