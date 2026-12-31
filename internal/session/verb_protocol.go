package session

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"

	"github.com/Gaurav-Gosain/tuios/internal/guestenv"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/logingroups"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

// VerbProtocolVersion is the version of the JSON verb protocol. It is reported
// by the list-verbs introspection verb so a client can gate on it. Bump it only
// on an incompatible change to the envelope or to an existing verb's contract;
// adding a new verb is backward compatible and does not require a bump.
const VerbProtocolVersion = daemonclient.VerbProtocolVersion

// Stable string error codes returned in the response error envelope. These are
// part of the public protocol surface; keep the string values stable.
const (
	ErrVerbInvalidRequest  = "invalid_request"               // line was not a valid request envelope
	ErrVerbUnknownVerb     = daemonclient.ErrVerbUnknownVerb // no such verb
	ErrVerbInvalidParams   = "invalid_params"                // params failed to decode or a required field was missing
	ErrVerbSessionNotFound = "session_not_found"             // named session does not exist
	ErrVerbSessionExists   = "session_exists"                // new-session was given a name the daemon already holds
	ErrVerbFanExists       = "fan_exists"                    // fan was given the name of a fan that exists, with no join
	ErrVerbBranchExists    = "branch_exists"                 // new-worktree with new_branch named a branch, folder or session that exists
	ErrVerbWindowNotFound  = "window_not_found"              // window target did not resolve
	ErrVerbNoWindows       = "no_windows"                    // session has no windows to act on
	ErrVerbPTYNotFound     = "pty_not_found"                 // the target window has no live PTY
	ErrVerbLeaseExpired    = "lease_expired"                 // a stream-pane client did not renew its lease (an E frame)
	ErrVerbNeedsClient     = "needs_client"                  // verb needs a live renderer that is not attached
	ErrVerbOptionNotFound  = "option_not_found"              // get-option key was never set
	ErrVerbCommandFailed   = "command_failed"                // a verb routed to the attached client came back failed
	ErrVerbTimeout         = "timeout"                       // a wait-for condition did not match before its timeout
	ErrVerbInternal        = "internal"                      // unexpected server-side failure

	// ErrVerbUpgradeRefused reports a daemon-upgrade that did not start:
	// the binary failed the preflight, the daemon holds something that
	// cannot be handed over, or this platform cannot hand off. Nothing was
	// changed. The message says which.
	ErrVerbUpgradeRefused = "upgrade_refused"
	// ErrVerbUpgradeNotAnswered reports a daemon-upgrade from a pane that
	// nobody answered: the dialog at the attached clients timed out, or
	// closed with no answer. Nothing was changed. Calling again opens the
	// dialog again.
	ErrVerbUpgradeNotAnswered = "upgrade_not_answered"
	// ErrVerbDaemonUpgrading ends a call the daemon was still working on, or
	// waiting in, when a live upgrade replaced its image. The connection
	// closes after it. A call that reads or waits can be made again, and the
	// new image answers it. A call that changes something may have partly
	// run, so its caller checks what it did before making it again.
	ErrVerbDaemonUpgrading = "daemon_upgrading"
	// ErrVerbUpgradeTryAgain refuses a call that came while a live upgrade
	// was under way. The daemon did not run it, so it may go again on a new
	// connection. A VerbClient that knows how to dial does that by itself.
	ErrVerbUpgradeTryAgain = daemonclient.ErrVerbUpgradeTryAgain

	// ErrVerbNotReady reports that a cross-agent verb declined to act because
	// the target agent was mid-turn. It is distinct from timeout: nothing was
	// waited for in vain, the daemon refused to type over a working agent.
	ErrVerbNotReady = "not_ready"
	// ErrVerbAgentBlocked reports that ask-agent declined to type at an agent on
	// needs_input. Such an agent is waiting on a prompt, most often a permission
	// menu, and text typed there is read as the answer. Nothing was written. It
	// is distinct from not_ready because waiting does not clear it: somebody has
	// to read the prompt and answer it.
	ErrVerbAgentBlocked = "agent_blocked"
	// ErrVerbLoopRefused reports a call refused because it would loop: a pane
	// addressing itself, or an ask that would close a cycle with one already in
	// flight. Its remedy is to restructure, which is why it does not share a
	// code with the rate cap, whose remedy is to wait.
	ErrVerbLoopRefused = "loop_refused"
	// ErrVerbNoKeyboard reports an ask addressed to the person, who has an
	// inbox and no pane. The remedy is a message, which the hint spells out.
	ErrVerbNoKeyboard = "no_keyboard"
	// ErrVerbRateLimited reports a sender over the message rate cap.
	ErrVerbRateLimited = "rate_limited"
	// ErrVerbPromptStalled reports a prompt that was pasted and submitted, after
	// which the pane showed no sign of taking it within the stall window: its
	// agent state did not turn working or needs_input, and for a harness that
	// cannot show working, it printed nothing either. The text was typed, so the
	// remedy is to look at the pane, not to send it again. See prompt_gate.go.
	ErrVerbPromptStalled = "prompt_stalled"
	// ErrVerbForbidden reports a call refused because the caller may not do
	// what it asked. Today that is a process running inside a pane of this
	// daemon asking to act as the person: sending from human, or asking from
	// human. Nothing was done. See human_origin.go.
	ErrVerbForbidden = "forbidden"
	// ErrVerbNotHuman reports a call only the person at an attached client
	// may make, made without the nonce that attach issued. dismiss-attention
	// and reply-approval raise it: an agent cannot clear what is waiting for
	// the person, or answer a permission prompt for them.
	ErrVerbNotHuman = "not_human"
	// ErrVerbPromptChanged reports a respond that pressed nothing because the
	// prompt it would answer is not the one the caller meant: the pane left
	// needs_input, no rule reads a prompt on it now, the prompt differs from
	// the prompt_id the caller read, or another client answered it first. The
	// remedy is to read the prompt again.
	ErrVerbPromptChanged = "prompt_changed"
	// ErrVerbConditionFailed reports a call with an if_ parameter or with
	// expect whose condition does not hold when the daemon would make the
	// change: another session has the name, another pane holds the card, the
	// card moved, another agent is in the pane, or the agent works or asks a
	// question. Nothing was changed.
	ErrVerbConditionFailed = "condition_failed"
	// ErrVerbNotResumable reports a resume-agent call for a pane with no
	// conversation it can resume: none was recorded, the harness has no
	// resume command, the recorded id cannot be typed safely, or the pane is
	// on another machine. Nothing was typed.
	ErrVerbNotResumable = "not_resumable"
	// ErrVerbNoShellIntegration reports a call that needs the pane's shell to
	// mark its commands with OSC 133, made on a pane whose shell never has:
	// run, and capture-pane with source last-command-output. Nothing was
	// typed.
	ErrVerbNoShellIntegration = "no_shell_integration"
	// ErrVerbNotAtPrompt reports a run refused because the pane's shell is
	// not at its prompt: a command is running there, and text typed now would
	// go to it. Nothing was typed.
	ErrVerbNotAtPrompt = "not_at_prompt"
	// ErrVerbConfirmRequired reports a write addressed by selector that was
	// not sent: it named no confirm token, or a token for a different set of
	// panes than the selector matches now. The hint lists the set and carries
	// its token. See selector.go.
	ErrVerbConfirmRequired = "confirm_required"
	// ErrVerbNoTranscript reports an agent-transcript call for a pane that is
	// not joined to a transcript, or whose transcript is gone.
	ErrVerbNoTranscript = "no_transcript"
	// ErrVerbUnsupportedHarness reports an agent-transcript call for a pane
	// whose harness keeps no transcript this daemon can read.
	ErrVerbUnsupportedHarness = "unsupported_harness"

	// ErrVerbProtocolMismatch reports that the caller's protocol version is
	// outside the range this daemon accepts. It is only ever produced by the
	// hello verb, which exists so a mismatch is reported in this shape rather
	// than surfacing later as a framing or decode failure.
	ErrVerbProtocolMismatch = daemonclient.ErrVerbProtocolMismatch
)

// MinVerbProtocolVersion is the oldest protocol version this daemon still
// serves. A caller announcing anything older is told to upgrade rather than
// being allowed to proceed into undefined behavior.
const MinVerbProtocolVersion = daemonclient.MinVerbProtocolVersion

type verbRequest struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Verb   string          `json:"verb"`
	Params json.RawMessage `json:"params,omitempty"`
}

type verbError struct {
	Code     string    `json:"code"`
	Message  string    `json:"message"`
	Hint     *VerbHint `json:"hint,omitempty"`
	Problems any       `json:"problems,omitempty"`
}

func (e *verbError) Error() string { return e.Code + ": " + e.Message }

//go:noinline
func newVerbError(code, message string) *verbError {
	return &verbError{Code: code, Message: message}
}

type verbResponse struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Result any             `json:"result,omitempty"`
	Error  *verbError      `json:"error,omitempty"`
}

type verbHandler func(d *Daemon, cs *connState, params json.RawMessage) (any, *verbError)

type verbParam struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Required    bool     `json:"required,omitempty"`
	Description string   `json:"description"`
	Accepted    []string `json:"accepted,omitempty"`
	Default     string   `json:"default,omitempty"`
	Nullable    bool     `json:"nullable,omitempty"`
}

type verbEntry struct {
	params  []verbParam
	returns []verbParam
	handler verbHandler
	scope   scopeKind
	grant   scopeKind
	link    linkNeed
	rules   verbRule
	hosted  string
	keeps   string
	stream  *verbStream
	render  string
}

type verbStream struct {
	Param  string   `json:"param,omitempty"`
	Values []string `json:"values,omitempty"`
}

type verbDoc struct {
	Verb        string      `json:"verb"`
	Description string      `json:"description"`
	Params      []verbParam `json:"params"`
	Returns     []verbParam `json:"returns,omitempty"`
	Examples    []string    `json:"examples,omitempty"`
	Stream      *verbStream `json:"stream,omitempty"`
	Render      *verbRender `json:"render,omitempty"`
}

func (doc verbDoc) HoldsConnection(params map[string]any) bool {
	st := doc.Stream
	if st == nil {
		return false
	}
	if st.Param == "" {
		return true
	}
	v, ok := params[st.Param]
	if !ok {
		return false
	}
	var got string
	switch v := v.(type) {
	case string:
		got = v
	case bool:
		got = strconv.FormatBool(v)
	default:
		return false
	}
	return slices.Contains(st.Values, got)
}

var sessionParam = verbParam{
	Name: "session",
	Type: "string",
}

var windowParam = verbParam{
	Name: "window",
	Type: "string",
}

func verbRegistry() map[string]verbEntry {
	verbRegistryOnce.Do(func() { verbRegistryMap = buildVerbRegistry() })
	return verbRegistryMap
}

var (
	verbRegistryOnce sync.Once
	verbRegistryMap  map[string]verbEntry
)

func buildVerbRegistry() map[string]verbEntry {
	table := buildVerbMap([]verbDef{
		{name: "hello", scope: scopeOpen, link: needNothing, handler: (*Daemon).verbHello},
		{name: "daemon-upgrade", scope: scopeDeny, link: needRelay, handler: (*Daemon).verbDaemonUpgrade,
			keeps: "the reply starts the handoff, and it returns only what the upgrade does"},
		{name: "daemon-upgrade-check", scope: scopeDeny, link: needRelay, handler: (*Daemon).verbDaemonUpgradeCheck},
		{name: "restrict-connection", scope: scopeOpen, link: needNothing, handler: (*Daemon).verbRestrictConnection,
			keeps: "it changes the rights, so it can take its own caller's, and it returns only the new reach"},
		{name: "pane-grants", scope: scopeOpen, link: needNothing, handler: (*Daemon).verbPaneGrants},
		{name: "set-pane-grants", scope: scopeDeny, grant: scopeOpen, link: needRelay, handler: (*Daemon).verbSetPaneGrants,
			keeps: "it changes the rights, so it can take its own caller's, and it returns only the new rights"},
		{name: "set-lead-answers", scope: scopeDeny, grant: scopeOpen, link: needRelay, handler: (*Daemon).verbSetLeadAnswers,
			keeps: "it changes the rights, so it can take its own caller's, and it returns only the new rights"},
		{name: "let-lead-answer", scope: scopeDeny, grant: scopeOpen, link: needRelay, handler: (*Daemon).verbLetLeadAnswer,
			keeps: "it changes the rights, and it returns only IDs"},
		{name: "request-access", scope: scopeOpen, link: needNothing, rules: ruleAgent, handler: (*Daemon).verbRequestAccess},
		{name: "access-question", scope: scopeDeny, link: needRelay, handler: (*Daemon).verbAccessQuestion},
		{name: "list-access", scope: scopeDeny, grant: scopeOpen, link: needRelay, handler: (*Daemon).verbListAccess},
		{name: "remove-access", scope: scopeDeny, grant: scopeOpen, link: needRelay, handler: (*Daemon).verbRemoveAccess,
			keeps: "it changes the rights, so it can take its own caller's, and it returns only the list of rights"},
		{name: "trusted-repos", scope: scopeDeny, grant: scopeOpen, link: needRelay, handler: (*Daemon).verbTrustedRepos},
		{name: "get-keep-awake", scope: scopeGlobal, link: needList, handler: (*Daemon).verbGetKeepAwake},
		{name: "set-keep-awake", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetKeepAwake},
		{name: "apply-config", scope: scopeDeny, link: needRelay, handler: (*Daemon).verbApplyConfig,
			keeps: "it changes the rights, so it can take its own caller's, and it returns only what the config changed"},
		{name: "apply-pairing", scope: scopeDeny, link: needRelay, handler: (*Daemon).verbApplyPairing,
			keeps: "it changes the rights of one paired device, and it returns only those rights"},
		{name: "list-verbs", scope: scopeOpen, link: needNothing, handler: (*Daemon).verbListVerbs},
		{name: "list-keys", scope: scopeOpen, link: needNothing, handler: (*Daemon).verbListKeys},
		{name: "list-hooks", scope: scopeGlobal, link: needList, handler: (*Daemon).verbListHooks},
		{name: "list-dock-components", scope: scopeDeny, link: needList, handler: (*Daemon).verbListDockComponents},
		{name: "plugin-cell", scope: scopeDeny, link: needWrite, rules: rulePluginUI, handler: (*Daemon).verbPluginCell},
		{name: "plugin-notify", scope: scopeDeny, link: needWrite, rules: rulePluginUI, handler: (*Daemon).verbPluginNotify},
		{name: "refresh-dock", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbRefreshDock},
		{name: "pip", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbPiP},
		{name: "list-sessions", scope: scopeGlobal, link: needList, handler: (*Daemon).verbListSessions},
		{name: "list-clients", scope: scopeGlobal, link: needList, handler: (*Daemon).verbListClients},
		{name: "new-session", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbNewSession},
		{name: "switch-session", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSwitchSession},
		{name: "detach-client", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbDetachClient},
		{name: "ssh-agent-path", scope: scopeRead, link: needList, handler: (*Daemon).verbSSHAgentPath},
		{name: "display-env", scope: scopeRead, link: needList, handler: (*Daemon).verbDisplayEnv},
		{name: "new-worktree", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbNewWorktree},
		{name: "list-worktrees", scope: scopeGlobal, link: needList, handler: (*Daemon).verbListWorktrees},
		{name: "remove-worktree", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbRemoveWorktree,
			keeps: "it can end the caller's own session, and it returns only what it removed"},
		{name: "unlock-worktree", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbUnlockWorktree},
		{name: "fan", scope: scopeLaunch, link: needOpen, rules: ruleAgent, handler: (*Daemon).verbFan},
		{name: "bundle-worktree", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbBundleWorktree},
		{name: "start-agent", scope: scopeLaunch, link: needOpen, rules: ruleAgent, handler: (*Daemon).verbStartAgent},
		{name: "agent-preset", scope: scopeLaunch, link: needOpen, rules: ruleAgent, handler: (*Daemon).verbAgentPreset},
		{name: "agent-readiness", scope: scopeLaunch, link: needOpen, rules: ruleAgent, handler: (*Daemon).verbAgentReadiness},
		{name: "place-agent", scope: scopeLaunch, link: needOpen, rules: ruleAgent, handler: (*Daemon).verbPlaceAgent},
		{name: "delegate", scope: scopeLaunch, link: needOpen, rules: ruleAgent, handler: (*Daemon).verbDelegate},
		{name: "list-routes", scope: scopeGlobal, link: needList, handler: (*Daemon).verbListRoutes},
		{name: "list-hosts", scope: scopeGlobal, link: needList, handler: (*Daemon).verbListHosts},
		{name: "retry-host", scope: scopeDeny, link: needRelay, handler: (*Daemon).verbRetryHost},
		{name: "open-host-connection", scope: scopeDeny, link: needRelay, handler: (*Daemon).verbOpenHostConnection},
		{name: "open-pane", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbOpenPane},
		{name: "close-pane", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbClosePane},
		{name: "link-peer", scope: scopeDeny, link: needNothing, handler: (*Daemon).verbLinkPeer,
			keeps: "it names the machine, and the policy of that machine starts after it"},
		{name: "resize-pane", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbResizePane},
		{name: "pane-cwd", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbPaneCwd},
		{name: "pane-ports", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbPanePorts},
		{name: "pane-agent", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbPaneAgent},
		{name: "paste-image", scope: scopeDeny, link: needWrite | needFiles, handler: (*Daemon).verbPasteImage},
		{name: "paste-pane-image", scope: scopeDeny, link: needOpen | needFiles, handler: (*Daemon).verbPastePaneImage},
		{name: "pane-calls", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbPaneCalls},
		{name: "pane-kitty-medium", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbPaneKittyMedium},
		{name: "read-dir", scope: scopeDeny, link: needList, handler: (*Daemon).verbReadDir},
		{name: "wait-dir", scope: scopeDeny, link: needList, handler: (*Daemon).verbWaitDir},
		{name: "list-host-sessions", scope: scopeGlobal, link: needList, handler: (*Daemon).verbListHostSessions},
		{name: "list-host-agents", scope: scopeGlobal, link: needList, rules: ruleAgent, handler: (*Daemon).verbListHostAgents},
		{name: "session-info", scope: scopeRead, link: needList, handler: (*Daemon).verbSessionInfo},
		{name: "list-windows", scope: scopeRead, link: needList, rules: ruleJudgeReads, handler: (*Daemon).verbListWindows},
		{name: "rail-pane", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbRailPane},
		{name: "get-window", scope: scopeRead, link: needList, handler: (*Daemon).verbGetWindow},
		{name: "new-window", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbNewWindow},
		{name: "popup", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbPopup},
		{name: "tml-open", scope: scopeWrite, link: needRelay, rules: rulePluginUI, handler: (*Daemon).verbTMLOpen},
		{name: "tml-close", scope: scopeWrite, link: needRelay, rules: rulePluginUI, handler: (*Daemon).verbTMLClose},
		{name: "tml-input", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbTMLInput},
		{name: "tml-patch", scope: scopeWrite, link: needRelay, rules: rulePluginUI, handler: (*Daemon).verbTMLPatch},
		{name: "tml-replace", scope: scopeWrite, link: needRelay, rules: rulePluginUI, handler: (*Daemon).verbTMLReplace},
		{name: "tml-get", scope: scopeOpen, link: needList, handler: (*Daemon).verbTMLGet},
		{name: "tml-list", scope: scopeRead, link: needList, handler: (*Daemon).verbTMLList},
		{name: "tml-place", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbTMLPlace},
		{name: "artifact-list", scope: scopeOpen, link: needRelay, handler: (*Daemon).verbArtifactList},
		{name: "tml-validate", scope: scopeOpen, link: needNothing, handler: (*Daemon).verbTMLValidate},
		{name: "split-window", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbSplitWindow},
		{name: "layout-template", scope: scopeDeny, link: needOpen, handler: (*Daemon).verbLayoutTemplate},
		{name: "zoom-window", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbZoomWindow},
		{name: "swap-window", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSwapWindow},
		{name: "resize-window", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbResizeWindow},
		{name: "focus-window", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbFocusWindow},
		{name: "move-window", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbMoveWindow,
			keeps: "it can move the pane out of the caller's reach, and it returns only where the pane is"},
		{name: "set-window", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetWindow},
		{name: "select-workspace", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSelectWorkspace},
		{name: "list-workspaces", scope: scopeRead, link: needList, handler: (*Daemon).verbListWorkspaces},
		{name: "set-layout", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetLayout},
		{name: "layout-tree", scope: scopeRead, link: needList, handler: (*Daemon).verbLayoutTree},
		{name: "arrange", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbArrange},
		{name: "set-layout-tree", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetLayoutTree},
		{name: "set-layout-state", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetLayoutState},
		{name: "run-command", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbRunCommand},
		{name: "close-window", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbCloseWindow,
			keeps: "it ends its target, and it returns only the ID"},
		{name: "close-workspace", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbCloseWorkspace,
			keeps: "it ends its targets, and it returns only their IDs"},
		{name: "send-keys", scope: scopeWrite, link: needWrite, rules: ruleTypes | ruleTypesNow, handler: (*Daemon).verbSendKeys},
		{name: "send-text", scope: scopeWrite, link: needWrite, rules: ruleTypes | ruleTypesNow, handler: (*Daemon).verbSendText},
		{name: "run", scope: scopeWrite, link: needWrite, rules: ruleTypes, handler: (*Daemon).verbRun},
		{name: "stream-pane", scope: scopeRead, link: needList, handler: (*Daemon).verbStreamPane},
		{name: "report-viewer", scope: scopeRead, link: needList, handler: (*Daemon).verbReportViewer},
		{name: "pane-history", scope: scopeRead, link: needList, handler: (*Daemon).verbPaneHistory},
		{name: "plugin-confirm", scope: scopeDeny, link: needRelay, handler: (*Daemon).verbPluginConfirm},
		{name: "attach-presence", scope: scopeDeny, link: needList, handler: (*Daemon).verbAttachPresence},
		{name: "register-push", scope: scopeDeny, link: needRespond, handler: (*Daemon).verbRegisterPush},
		{name: "list-push", scope: scopeDeny, link: needRespond, handler: (*Daemon).verbListPush},
		{name: "remove-push", scope: scopeDeny, link: needRespond, handler: (*Daemon).verbRemovePush},
		{name: "capture-pane", scope: scopeRead, link: needList, rules: ruleJudgeReads, handler: (*Daemon).verbCapturePane},
		{name: "clear-history", scope: scopeWrite, link: needWrite, handler: (*Daemon).verbClearHistory},
		{name: "screenshot", scope: scopeDeny, link: needList, handler: (*Daemon).verbScreenshot},
		{name: "resize", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbResize},
		{name: "kill-session", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbKillSession,
			keeps: "it can end the caller's own session, and it returns only the name"},
		{name: "list-options", scope: scopeRead, link: needList, handler: (*Daemon).verbListOptions},
		{name: "set-option", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetOption},
		{name: "list-themes", scope: scopeGlobal, link: needList, handler: (*Daemon).verbListThemes},
		{name: "list-glyphs", scope: scopeGlobal, link: needList, handler: (*Daemon).verbListGlyphs},
		{name: "get-option", scope: scopeRead, link: needList, handler: (*Daemon).verbGetOption},
		{name: "subscribe", scope: scopeRead, link: needList, handler: (*Daemon).verbSubscribe},
		{name: "unsubscribe", scope: scopeOpen, link: needList, handler: (*Daemon).verbUnsubscribe},
		{name: "rename-session", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbRenameSession,
			keeps: "it can rename the caller's own session, and it returns only the names"},
		{name: "set-session-name", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetSessionName},
		{name: "set-session-accent", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetSessionAccent},
		{name: "set-note", scope: scopeWrite, link: needWrite, handler: (*Daemon).verbSetNote},
		{name: "get-note", scope: scopeRead, link: needList, handler: (*Daemon).verbGetNote},
		{name: "set-session-space", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetSessionSpace},
		{name: "set-workspace-name", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetWorkspaceName},
		{name: "set-workspace-accent", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetWorkspaceAccent},
		{name: "set-session-order", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetSessionOrder},
		{name: "set-workspace-order", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbSetWorkspaceOrder},
		{name: "set-agent-state", scope: scopeSelf, link: needWrite, rules: ruleAgent, hosted: "window", handler: (*Daemon).verbSetAgentState},
		{name: "set-agent-session", scope: scopeSelf, link: needWrite, rules: ruleAgent, hosted: "window", handler: (*Daemon).verbSetAgentSession},
		{name: "report-agent-activity", scope: scopeSelf, link: needWrite, rules: ruleAgent, hosted: "window", handler: (*Daemon).verbReportAgentActivity},
		{name: "resume-agent", scope: scopeDeny, link: needWrite, rules: ruleAgent, handler: (*Daemon).verbResumeAgent},
		{name: "list-conversations", scope: scopeGlobal, link: needList, rules: ruleAgent, handler: (*Daemon).verbListConversations},
		{name: "forget-conversation", scope: scopeDeny, link: needWrite, rules: ruleAgent, handler: (*Daemon).verbForgetConversation},
		{name: "get-agent-state", scope: scopeRead, link: needList, rules: ruleAgent | ruleJudgeReads, handler: (*Daemon).verbGetAgentState},
		{name: "resolve-pane", scope: scopeDeny, grant: scopeOpen, link: needList, handler: (*Daemon).verbResolvePane},
		{name: "set-agent-quiet", scope: scopeDeny, link: needWrite | needRespond, rules: ruleAgent, handler: (*Daemon).verbSetAgentQuiet},
		{name: "set-agent-meta", scope: scopeSelf, link: needWrite, rules: ruleAgent, hosted: "window", handler: (*Daemon).verbSetAgentMeta},
		{name: "report-result", scope: scopeSelf, link: needWrite, handler: (*Daemon).verbReportResult},
		{name: "preview-result", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbPreviewResult},
		{name: "report-program-status", scope: scopeSelf, link: needWrite, hosted: "window", handler: (*Daemon).verbReportProgramStatus},
		{name: "explain-agent-detect", scope: scopeDeny, link: needList, rules: ruleAgent, handler: (*Daemon).verbExplainAgentDetect},
		{name: "explain-agent-screen", scope: scopeRead, link: needList, rules: ruleAgent, handler: (*Daemon).verbExplainAgentScreen},
		{name: "wait-for", scope: scopeRead, link: needList, hosted: "window", handler: (*Daemon).verbWaitFor},
		{name: "crew-map", scope: scopeRead, link: needList, rules: ruleAgent, handler: (*Daemon).verbCrewMap},
		{name: "list-agents", scope: scopeRead, link: needList, rules: ruleAgent, handler: (*Daemon).verbListAgents},
		{name: "send-agent-message", scope: scopeMail, link: needMail, rules: ruleAgent | ruleSaves, hosted: "from", handler: (*Daemon).verbSendAgentMessage,
			keeps: "the message is sent, and it returns only IDs and counts"},
		{name: "release-agent-message", scope: scopeDeny, link: needRespond, rules: ruleAgent | ruleSaves, handler: (*Daemon).verbReleaseAgentMessage},
		{name: "list-attention", scope: scopeGlobal, link: needList, rules: ruleAgent, handler: (*Daemon).verbListAttention},
		{name: "list-slow-commands", scope: scopeGlobal, link: needList, handler: (*Daemon).verbListSlowCommands},
		{name: "dismiss-attention", scope: scopeDeny, link: needWrite, rules: ruleAgent, handler: (*Daemon).verbDismissAttention},
		{name: "peek-prompt", scope: scopeRead, link: needList, rules: ruleAgent, handler: (*Daemon).verbPeekPrompt},
		{name: "respond", scope: scopeWrite, link: needRespond, rules: ruleAgent, handler: (*Daemon).verbRespond,
			keeps: "the answer uses up the right to answer that prompt, and it returns only what became of the answer"},
		{name: "request-approval", scope: scopeDeny, grant: scopeSelf, link: needWrite, rules: ruleAgent, handler: (*Daemon).verbRequestApproval},
		{name: "reply-approval", scope: scopeDeny, link: needRespond, rules: ruleAgent, handler: (*Daemon).verbReplyApproval},
		{name: "ask-human", scope: scopeSelf, link: needWrite, rules: ruleAgent, handler: (*Daemon).verbAskHuman},
		{name: "answer-ask", scope: scopeDeny, link: needRespond, rules: ruleAgent | ruleSaves, handler: (*Daemon).verbAnswerAsk},
		{name: "askpass", scope: scopeSelf, link: needWrite, rules: ruleAgent, handler: (*Daemon).verbAskpass},
		{name: "prompt", scope: scopeSelf, link: needWrite, rules: rulePluginUI, handler: (*Daemon).verbPrompt},
		{name: "answer-prompt", scope: scopeDeny, link: needRespond, handler: (*Daemon).verbAnswerPrompt},
		{name: "read-agent-messages", scope: scopeRead, link: needMail, rules: ruleAgent | ruleSaves, hosted: "to", handler: (*Daemon).verbReadAgentMessages},
		{name: "agent-mail-notice", scope: scopeSelf, link: needMail, rules: ruleAgent, hosted: "window", handler: (*Daemon).verbAgentMailNotice},
		{name: "ask-agent", scope: scopeWrite, link: needWrite, rules: ruleAgent | ruleTypes, handler: (*Daemon).verbAskAgent},
		{name: "stash-put", scope: scopeMail, link: needMail, handler: (*Daemon).verbStashPut},
		{name: "stash-list", scope: scopeRead, link: needMail, handler: (*Daemon).verbStashList},
		{name: "stash-get", scope: scopeRead, link: needMail, handler: (*Daemon).verbStashGet},
	})
	maps.Copy(table, agentWorkVerbs())
	maps.Copy(table, taskVerbs())
	maps.Copy(table, execVerbs())
	maps.Copy(table, portVerbs())
	maps.Copy(table, receiptVerbs())
	maps.Copy(table, holdVerbs())
	maps.Copy(table, dirEnvVerbs())
	maps.Copy(table, hostSwitchVerbs())
	maps.Copy(table, trpVerbs())
	maps.Copy(table, trpTokenVerbs())
	maps.Copy(table, rexVerbs())
	maps.Copy(table, taskVerifyVerbs())
	maps.Copy(table, taskDispatchVerbs(verbParam{Name: "human_nonce", Type: "string"}))
	maps.Copy(table, checkpointVerbs())
	maps.Copy(table, shipVerbs())
	maps.Copy(table, bufferVerbs())
	maps.Copy(table, programVerbs())
	maps.Copy(table, fileVerbs())
	maps.Copy(table, transferVerbs())
	maps.Copy(table, dropVerbs())
	maps.Copy(table, previewVerbs())
	maps.Copy(table, previewRunVerbs())
	maps.Copy(table, treeVerbs())
	maps.Copy(table, speedVerbs())
	maps.Copy(table, findVerbs())
	maps.Copy(table, recordVerbs())
	maps.Copy(table, pipeVerbs())
	return table
}

func (d *Daemon) detectJSONClient(cs *connState, br *bufio.Reader) (bool, error) {
	select {
	case <-d.ctx.Done():
		return false, nil
	case <-cs.done:
		return false, nil
	default:
	}
	_ = cs.conn.SetReadDeadline(time.Now().Add(firstByteDeadline))
	peeked, err := br.Peek(1)
	_ = cs.conn.SetReadDeadline(time.Time{})
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return false, errFirstByteTimeout
		}
		return false, nil
	}
	return isJSONStart(peeked[0]), nil
}

func (d *Daemon) handleJSONConnection(cs *connState, br *bufio.Reader) {
	_ = cs.conn.SetReadDeadline(time.Time{})

	LogBasic("Client %s using JSON verb protocol", cs.clientID)
	defer d.dropUploads(cs)

	lr := &verbLineReader{d: d, cs: cs, br: br}
	defer lr.done()

	for {
		raw, err := lr.next()
		if err != nil {
			switch {
			case errors.Is(err, errVerbLineBusy):
				_ = d.writeVerbError(cs, nil, "", newVerbError(ErrVerbBusy, err.Error()+". Nothing was done. Try again."))
			case errors.Is(err, errVerbLineTooLong):
				_ = d.writeVerbError(cs, nil, "", newVerbError(ErrVerbInvalidRequest, err.Error()+". Nothing was done"))
			}
			lr.skipRest()
			return
		}
		select {
		case <-d.ctx.Done():
			return
		case <-cs.done:
			return
		default:
		}

		line := bytes.TrimSpace(raw)
		if len(line) == 0 {
			continue
		}
		err = d.dispatchVerbLine(cs, line, lr.done)
		if err != nil {
			if cs.abandon != nil {
				cs.abandon()
			}
			cs.takeover, cs.abandon = nil, nil
			return
		}
		if cs.takeover != nil {
			take := cs.takeover
			cs.takeover, cs.abandon = nil, nil
			take(br)
			return
		}
	}
}

func (d *Daemon) dispatchVerbLine(cs *connState, line []byte, release func()) error {
	var req verbRequest
	err := jsonx.Unmarshal(line, &req)
	if release != nil {
		release()
	}
	if err != nil {
		return d.writeVerbError(cs, nil, "", newVerbError(ErrVerbInvalidRequest, "malformed JSON request: "+err.Error()))
	}

	if req.Verb == "" {
		return d.writeVerbError(cs, req.ID, "",
			hintedVerbError(ErrVerbInvalidRequest, "request is missing the \"verb\" field", &VerbHint{
				Param:     "verb",
				Verb:      "list-verbs",
				Available: knownVerbNames(),
				Detail:    `Every request line is an object of the form {"id":1,"verb":"list-verbs","params":{}}.`,
			}))
	}

	gated := !outsideRequestGate(req.Verb)
	if gated {
		if !d.requests.enter(cs.done) {
			defer d.requests.turnedAway()
			return d.writeVerbError(cs, req.ID, req.Verb, errUpgradeTryAgain())
		}
		defer d.requests.leave()
	}

	cs.verbCall.begin(req.ID, req.Verb)
	result, verr := d.runVerb(cs, req.Verb, req.Params)
	if verr == nil {
		if verbMayChangeListing(req.Verb) {
			d.wakes.listing.Set()
		}
		result = d.confirmReported(req.Verb, result)
	}
	if gated && !d.requests.mayAnswer(cs.done) {
		return errVerbAnswered
	}
	if !cs.verbCall.end() {
		return errVerbAnswered
	}
	replyFailed := cs.replyFailed
	cs.replyFailed = nil
	if verr != nil {
		if err := d.writeVerbError(cs, req.ID, req.Verb, verr); err != nil || cs.takeover == nil {
			return err
		}
		return errVerbAnswered
	}
	if err := d.writeVerbResponse(cs, &verbResponse{ID: req.ID, Result: result}); err != nil {
		if replyFailed != nil {
			replyFailed()
		}
		return err
	}
	d.startPendingStream(cs)
	return nil
}

func (d *Daemon) runVerb(cs *connState, verb string, params json.RawMessage) (any, *verbError) {
	a := d.admission(verb)
	entry, params, verr := d.admitVerb(cs, verb, params)
	if verr != nil {
		return nil, verr
	}
	if result, verr, handled := d.forwardHostedCall(cs, verb, params); handled {
		return result, verr
	}
	return d.answerVerb(cs, a, entry, params)
}

func (d *Daemon) admitVerb(cs *connState, verb string, params json.RawMessage) (verbEntry, json.RawMessage, *verbError) {
	entry, ok := verbRegistry()[verb]
	if !ok {
		known := knownVerbNames()
		return verbEntry{}, nil, hintedVerbError(ErrVerbUnknownVerb, "unknown verb "+echoName(verb), &VerbHint{
			Verb:       "list-verbs",
			Command:    "tuios list-verbs",
			DidYouMean: closestMatch(verb, known),
			Available:  known,
			Detail:     "Call list-verbs for every verb with its parameter schema and examples.",
		})
	}

	if verr := checkParamNames(verb, entry, params); verr != nil {
		return verbEntry{}, nil, verr
	}

	if verr := d.agentsOffRefusal(verb, params); verr != nil {
		return verbEntry{}, nil, verr
	}

	admitted, verr := d.admitAccess(cs, verb, params, false)
	if verr != nil {
		return verbEntry{}, nil, verr
	}
	if verr := d.checkAccessCaller(cs, verb, admitted); verr != nil {
		return verbEntry{}, nil, verr
	}
	return entry, admitted, nil
}

func (d *Daemon) admitAccess(cs *connState, verb string, params json.RawMessage, again bool) (json.RawMessage, *verbError) {
	if verr := d.checkLinkVerb(cs, verb); verr != nil {
		return nil, verr
	}
	if verb != linkPolicyVerb {
		markLinkServed(cs)
	}

	params = d.followOwnPane(cs, verb, params)
	params = d.followRenamedSession(verb, params)
	params = d.followMovedWindow(params)
	granted, verr := d.checkGrantsAt(cs, verb, params, again)
	if verr != nil {
		return nil, verr
	}
	return d.checkScope(cs, verb, granted)
}

func (d *Daemon) callVerb(cs *connState, verb string, params any) (any, *verbError) {
	raw, err := jsonx.Marshal(params)
	if err != nil {
		return nil, newVerbError(ErrVerbInternal, "could not encode params")
	}
	a := d.admission(verb)
	entry, admitted, verr := d.admitVerb(cs, verb, raw)
	if verr != nil {
		return nil, verr
	}
	if result, verr, handled := d.forwardHostedCall(cs, verb, admitted); handled {
		return result, verr
	}
	result, verr := d.answerVerb(cs, a, entry, admitted)
	cs.replyFailed = nil
	return result, verr
}

func checkParamNames(verb string, entry verbEntry, params json.RawMessage) *verbError {
	if len(bytes.TrimSpace(params)) == 0 {
		return nil
	}
	var got map[string]json.RawMessage
	if err := jsonx.Unmarshal(params, &got); err != nil {
		return nil
	}

	accepted := make([]string, 0, len(entry.params))
	for _, p := range entry.params {
		accepted = append(accepted, p.Name)
	}

	for name := range got {
		found := false
		for _, p := range entry.params {
			if p.Name == name {
				found = true
				break
			}
		}
		if found {
			continue
		}
		return hintedVerbError(ErrVerbInvalidParams,
			"verb "+verb+" has no parameter "+echoName(name),
			&VerbHint{
				Param:      name,
				Verb:       "list-verbs",
				Command:    "tuios list-verbs " + verb,
				DidYouMean: closestMatch(name, accepted),
				Accepted:   accepted,
				Detail:     "An unknown parameter is refused rather than silently ignored. Fix the name and retry.",
			})
	}
	return nil
}

func (d *Daemon) writeVerbError(cs *connState, id json.RawMessage, verb string, verr *verbError) error {
	name := verb
	if name == "" {
		name = "<none>"
	}
	client := "<unknown>"
	if cs != nil {
		client = cs.clientID
	}
	LogBasic("Verb %s refused for client %s: %s", name, client, verr.Code)

	return d.writeVerbResponse(cs, &verbResponse{ID: id, Error: verr})
}

func (d *Daemon) writeVerbResponse(cs *connState, resp *verbResponse) error {
	data, err := jsonx.Marshal(resp)
	if err != nil {
		data = []byte(`{"error":{"code":"internal","message":"failed to encode response"}}`)
	}
	data = append(escapeC1(data), '\n')

	cs.sendMu.Lock()
	defer cs.sendMu.Unlock()
	_ = cs.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, werr := cs.conn.Write(data)
	return werr
}

func (d *Daemon) verbListKeys(cs *connState, _ json.RawMessage) (any, *verbError) {
	out := keyList()
	if cs == nil || !cs.viaLink || cs.linkHuman {
		out["leader"], out["prefix_keys"] = d.prefixKeys()
	}
	return out, nil
}

func (d *Daemon) prefixKeys() (leader string, keys map[string][]string) {
	o := d.optionsFor(nil, nil)
	cfg := o.file
	if cfg == nil {
		cfg = config.DefaultConfig()
	} else {
		config.DropUnreadableKeys(cfg, o.lc)
	}
	keys = map[string][]string{}
	for action, bound := range cfg.Keybindings.PrefixMode {
		if spec, ok := config.LookupAction(action); ok && len(bound) > 0 {
			keys[string(spec.Name)] = append(keys[string(spec.Name)], bound...)
		}
	}
	return cmp.Or(cfg.Keybindings.LeaderKey, config.DefaultLeaderKey), keys
}

func (d *Daemon) verbListVerbs(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Verb string `json:"verb"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}

	if p.Verb != "" {
		entry, ok := verbRegistry()[p.Verb]
		if !ok {
			known := knownVerbNames()
			return nil, hintedVerbError(ErrVerbUnknownVerb, "unknown verb "+echoName(p.Verb), &VerbHint{
				Param:      "verb",
				DidYouMean: closestMatch(p.Verb, known),
				Available:  known,
			})
		}
		return map[string]any{
			"type":           "verb_list",
			"version":        VerbProtocolVersion,
			"min_version":    MinVerbProtocolVersion,
			"daemon_version": d.version,
			"verbs":          []verbDoc{describeVerbWith(p.Verb, entry, verbDocTextFor(p.Verb))},
			"error_codes":    errorCodeCatalog(),
			"envelope":       verbEnvelopeDoc,
		}, nil
	}

	docs := verbDocTexts()
	names := knownVerbNames()
	verbs := make([]verbDoc, 0, len(names))
	for _, name := range names {
		verbs = append(verbs, describeVerbWith(name, verbRegistry()[name], docs[name]))
	}
	return map[string]any{
		"type":           "verb_list",
		"version":        VerbProtocolVersion,
		"min_version":    MinVerbProtocolVersion,
		"daemon_version": d.version,
		"verbs":          verbs,
		"error_codes":    errorCodeCatalog(),
		"envelope":       verbEnvelopeDoc,
	}, nil
}

var verbEnvelopeDoc = map[string]any{
	"transport": "One JSON object per line on the daemon socket. One response line per request line.",
	"request":   `{"id":<any>,"verb":"<name>","params":{...}}`,
	"success":   `{"id":<echoed>,"result":{"type":"<result type>",...}}`,
	"failure":   `{"id":<echoed>,"error":{"code":"<stable code>","message":"...","hint":{...}}}`,
	"hint":      "Present on most failures. Names the verb or CLI command that fixes it, the bad parameter and its accepted values, the closest matching name, and the values that do exist.",
}

// VerbDoc is one verb as list-verbs describes it.
type VerbDoc = verbDoc

// VerbDocs returns every verb as list-verbs describes it, sorted by name. It
// is read from the table the daemon dispatches from, so a program in this
// binary that builds a schema from it (tuios mcp) describes the same verbs,
// with the same parameters, as the daemon of the same build serves.
func VerbDocs() []VerbDoc {
	docs := verbDocTexts()
	names := knownVerbNames()
	out := make([]VerbDoc, 0, len(names))
	for _, name := range names {
		out = append(out, describeVerbWith(name, verbRegistry()[name], docs[name]))
	}
	return out
}

func describeVerb(name string, entry verbEntry) verbDoc {
	return describeVerbWith(name, entry, verbDocTextFor(name))
}

func describeVerbWith(name string, entry verbEntry, text verbDocText) verbDoc {
	params := withDescriptions(entry.params, text.Params)
	if params == nil {
		params = []verbParam{}
	}
	return verbDoc{
		Verb:        name,
		Description: text.Description,
		Params:      params,
		Returns:     withDescriptions(entry.returns, text.Returns),
		Examples:    text.Examples,
		Stream:      entry.stream,
		Render:      describeRender(entry.render),
	}
}

func verbMayChangeListing(verb string) bool {
	e, ok := verbRegistry()[verb]
	if !ok {
		return false
	}
	if e.link == needList {
		return false
	}
	switch verb {
	case "hello", "list-verbs", "list-keys", "pane-grants", "tml-validate":
		return false
	}
	return true
}

// VerbHoldsConnection reports whether a call of verb with params keeps the
// connection after its reply, as the verb's doc's HoldsConnection does. It
// reads only the registry, so a caller that checks every call does not load
// the verb docs.
func VerbHoldsConnection(verb string, params map[string]any) bool {
	entry, ok := verbRegistry()[verb]
	return ok && verbDoc{Stream: entry.stream}.HoldsConnection(params)
}

// VerbHoldsConnectionRaw reports whether verb with raw JSON params holds the
// connection open after its reply, without parsing params when the verb's
// streaming rule does not depend on them.
func VerbHoldsConnectionRaw(verb string, raw []byte) bool {
	entry, ok := verbRegistry()[verb]
	if !ok || entry.stream == nil {
		return false
	}
	if entry.stream.Param == "" {
		return true
	}
	params := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		_ = jsonx.Unmarshal(raw, &params)
	}
	return verbDoc{Stream: entry.stream}.HoldsConnection(params)
}

func (d *Daemon) verbHello(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Client    string `json:"client"`
		Version   string `json:"version"`
		Protocol  int    `json:"protocol"`
		Term      string `json:"term"`
		ColorTerm string `json:"color_term"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}

	cs.mu.Lock()
	cs.hello = &HelloPayload{Term: helloTermValue(p.Term), ColorTerm: helloTermValue(p.ColorTerm)}
	cs.mu.Unlock()

	if p.Protocol > VerbProtocolVersion {
		return nil, verbErrCmd(ErrVerbProtocolMismatch, fmt.Sprintf("client speaks protocol %d but this daemon only speaks up to %d", p.Protocol, VerbProtocolVersion), "tuios kill-server", fmt.Sprintf("The daemon (version %s) is older than the client (version %s) and was left running across an upgrade. Restarting it lets the newer client connect.",
			d.version, p.Version))
	}
	if p.Protocol > 0 && p.Protocol < MinVerbProtocolVersion {
		return nil, verbErrDetail(ErrVerbProtocolMismatch, fmt.Sprintf("client speaks protocol %d but this daemon no longer serves anything below %d", p.Protocol, MinVerbProtocolVersion), fmt.Sprintf("The client (version %s) is older than the daemon (version %s). Upgrade the client.", p.Version, d.version))
	}

	if p.Client != "" {
		LogBasic("Client %s identified as %s %s (protocol %d)", cs.clientID, p.Client, p.Version, p.Protocol)
	}
	if cs.viaLink && !cs.linkHuman && len(params) == 0 {
		if path := testknob.String("link_ping_client"); path != "" {
			_ = os.WriteFile(path, []byte(cs.clientID+"\n"), 0o600)
		}
	}

	infos := d.manager.ListSessions()
	res := map[string]any{
		"type":           "hello",
		"protocol":       VerbProtocolVersion,
		"min_protocol":   MinVerbProtocolVersion,
		"daemon_version": d.version,
		"pid":            os.Getpid(),
		"instance":       d.instance,
		"render":         renderer != nil,
		"highlight":      highlights(),
		"sessions":       len(infos),
		"load":           machineLoad(infos),
		"link_policy":    true,
		"pane_grants":    true,
		"expect":         true,
		"os":             runtime.GOOS,
		"handoff":        HandoffVersion,
	}
	if cs.viaLink {
		policy := d.linkPolicy(cs)
		res["link_allow"], res["link_table"], res["link_name"] = allowedOnLink(policy), linkTable(policy), policy.Peer
	}
	if held := d.mailWaitingFor(cs); held != nil {
		res["mail_waiting"] = held
	}
	if st := d.lastHandoff.Load(); st != nil {
		if cs.viaLink && st.Binary != "" {
			far := *st
			far.Binary = ""
			st = &far
		}
		res["upgrade"] = st
	}
	if missing := logingroups.Missing(); len(missing) > 0 {
		res["groups_missing"] = missing
	}
	return res, nil
}

const maxHelloTermLen = 64

func helloTermValue(v string) string {
	if len(v) > maxHelloTermLen || !guestenv.ValidTermName(v) {
		return ""
	}
	for i := range len(v) {
		if v[i] > '~' {
			return ""
		}
	}
	return v
}
