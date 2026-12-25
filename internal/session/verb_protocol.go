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
	// ErrVerbConditionFailed reports a call with an if_ parameter whose
	// condition does not hold when the daemon would make the change: another
	// session has the name, another pane holds the card, the card moved, or
	// the agent asks a question. Nothing was changed.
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
	link    linkNeed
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
		{name: "hello", scope: scopeOpen, link: needNothing, params: "client;version;protocol:int;term;color_term", handler: (*Daemon).verbHello},
		{name: "daemon-upgrade", scope: scopeDeny, link: needRelay, params: "binary", returns: "pid:int;instance;from;to;binary;handoff:int;panes:int;manifest_bytes:int;clients:int;preflight_ms:int", handler: (*Daemon).verbDaemonUpgrade},
		{name: "daemon-upgrade-check", scope: scopeDeny, link: needRelay, returns: "live:bool;reason;blocked:[]string;close_exited:[]string;panes:int;from;handoff:int", handler: (*Daemon).verbDaemonUpgradeCheck},
		{name: "restrict-connection", scope: scopeOpen, link: needNothing, params: "scope=own@scope_names;read_only:bool=false;pane_id;pane_token", returns: "scope@scope_names;read_only:bool;window;session;via{pid|token};sessions:[]string", handler: (*Daemon).verbRestrictConnection},
		{name: "pane-grants", scope: scopeOpen, link: needNothing, params: "pane_id;pane_token;peer_pid:int;peer_start:int;plugin_id;plugin_token", returns: "pane:bool;restart_needed:bool;window;session;via{pid|env|token};grants:[]string@pane_grants;explicit:bool;mode@pane_modes;default_grants:[]string;lead_answers:[]string@lead_answers", handler: (*Daemon).verbPaneGrants},
		{name: "set-pane-grants", scope: scopeDeny, link: needRelay, params: "session;window;grants:[]string@grant_accepted;reset:bool=false", returns: "session;window;grants:[]string;explicit:bool;previous:[]string;previous_explicit:bool;warning", handler: (*Daemon).verbSetPaneGrants},
		{name: "set-lead-answers", scope: scopeDeny, link: needRelay, params: "session;window;*allow:[]string@lead_answer_accepted;add:bool=false;human_nonce", returns: "session;panes:[]object;warning", handler: (*Daemon).verbSetLeadAnswers},
		{name: "let-lead-answer", scope: scopeDeny, link: needRelay, params: "session;*window;*prompt_id;human_nonce", returns: "session;window;lead;lead_name;prompt_id", handler: (*Daemon).verbLetLeadAnswer},
		{name: "request-access", scope: scopeOpen, link: needNothing, params: "*access@request_access;reason;wait:bool=true;timeout:int=120000;human_nonce;instance", returns: "access;status{open|allowed|refused};request_id;question_id;note", handler: (*Daemon).verbRequestAccess},
		{name: "access-question", scope: scopeDeny, link: needRelay, params: "*id;here", returns: "request_id;question;here;item:object", handler: (*Daemon).verbAccessQuestion},
		{name: "list-access", scope: scopeDeny, link: needRelay, params: "session;human_nonce", returns: "entries:[]object", handler: (*Daemon).verbListAccess},
		{name: "remove-access", scope: scopeDeny, link: needRelay, params: "*id;session;human_nonce", returns: "removed:object;entries:[]object;warning", handler: (*Daemon).verbRemoveAccess},
		{name: "trusted-repos", scope: scopeDeny, link: needRelay, params: "action=list{list|add|remove};repo;session;window;human_nonce", returns: "repos:[]object;repo;answered:bool", handler: (*Daemon).verbTrustedRepos},
		{name: "get-keep-awake", scope: scopeGlobal, link: needList, returns: "mode{off|busy|agents|on};held:bool;working:int;busy:int;method;error;power;since", handler: (*Daemon).verbGetKeepAwake},
		{name: "set-keep-awake", scope: scopeDeny, link: needWrite, params: "*mode{off|busy|agents|on}", returns: "mode;held:bool;working:int;busy:int;method;error;power;since;saved:bool;save_error", handler: (*Daemon).verbSetKeepAwake},
		{name: "apply-config", scope: scopeDeny, link: needRelay, params: "host", returns: "mode;default_grants:[]string;changes:[]string;still_waiting:bool", handler: (*Daemon).verbApplyConfig},
		{name: "apply-pairing", scope: scopeDeny, link: needRelay, params: "*device;*pair;*allow:[]string;check:bool=false;replaces:[]string", returns: "device;allow:[]string;waits:bool;still_waiting:bool", handler: (*Daemon).verbApplyPairing},
		{name: "list-verbs", scope: scopeOpen, link: needNothing, params: "verb", handler: (*Daemon).verbListVerbs},
		{name: "list-keys", scope: scopeOpen, link: needNothing, returns: "keys:[]object;modifiers:[]object;ctrl_characters:[]string;escape_prefixes:[]string;prefix_token;separators:[]string;max_repeat:int;leader;prefix_keys:object", handler: (*Daemon).verbListKeys},
		{name: "list-hooks", scope: scopeGlobal, link: needList, params: "session;event", returns: "hooks:[]object;total:int;events:[]string;client_attached:bool", handler: (*Daemon).verbListHooks},
		{name: "list-dock-components", scope: scopeDeny, link: needList, params: "session", returns: "components:[]string", handler: (*Daemon).verbListDockComponents},
		{name: "plugin-cell", scope: scopeDeny, link: needWrite, params: "*id;text;action;pane;clear:bool", returns: "id", handler: (*Daemon).verbPluginCell},
		{name: "plugin-notify", scope: scopeDeny, link: needWrite, params: "*text;level{info|warning|error}", returns: "type", handler: (*Daemon).verbPluginNotify},
		{name: "refresh-dock", scope: scopeDeny, link: needWrite, params: "session;component", returns: "component", handler: (*Daemon).verbRefreshDock},
		{name: "pip", scope: scopeDeny, link: needWrite, params: "session;window;off:bool=false", returns: "pinned:bool;window_id", handler: (*Daemon).verbPiP},
		{name: "list-sessions", scope: scopeGlobal, link: needList, handler: (*Daemon).verbListSessions},
		{name: "list-clients", scope: scopeGlobal, link: needList, returns: "clients:[]object", handler: (*Daemon).verbListClients},
		{name: "new-session", scope: scopeDeny, link: needOpen, params: "name;width:int=80;height:int=24;window:bool=true;window_name;cwd;command:[]string;space;env:object", returns: "session;space;session_id;width:int;height:int;windows:int;window_id;window_name;pty_id", handler: (*Daemon).verbNewSession},
		{name: "switch-session", scope: scopeDeny, link: needWrite, params: "name;host;create:bool=false;cwd;session;client;window", returns: "session;host;client_id;created:bool;already:bool;asked:bool", handler: (*Daemon).verbSwitchSession},
		{name: "detach-client", scope: scopeDeny, link: needWrite, params: "client;session;all_other:bool=false", returns: "detached:array", handler: (*Daemon).verbDetachClient},
		{name: "ssh-agent-path", scope: scopeRead, link: needList, params: "session", returns: "session;path;follow:bool;target", handler: (*Daemon).verbSSHAgentPath},
		{name: "display-env", scope: scopeRead, link: needList, params: "session", returns: "session;follow:bool;own:bool;link;target;env:object", handler: (*Daemon).verbDisplayEnv},
		{name: "new-worktree", scope: scopeDeny, link: needOpen, params: "repo;branch;base;name;command:[]string;new_branch:bool;prompt;setup;setup_async:bool;repo_url;repos_root;clone:bool=false", returns: "session;session_id;repo;repo_root;branch;created_branch:bool;path;window_id;pty_id;cloned:bool;hook_error;prompt_status;prompt_note;setup:object;setup_window_id;setup_error;agent_pending:bool", handler: (*Daemon).verbNewWorktree},
		{name: "list-worktrees", scope: scopeGlobal, link: needList, params: "repo;group;session;changes:bool=false", returns: "worktrees:[]object;total:int", handler: (*Daemon).verbListWorktrees},
		{name: "remove-worktree", scope: scopeDeny, link: needWrite, params: "session;stash:bool=false;force:bool=false;keep_session:bool=false", returns: "session;branch;path;changes:int;stashed:bool;discarded:bool;session_killed:bool;clients_switched:int;branch_kept:bool", handler: (*Daemon).verbRemoveWorktree},
		{name: "unlock-worktree", scope: scopeDeny, link: needWrite, params: "session;force:bool=false", returns: "session;branch;path;reason;stale:bool", handler: (*Daemon).verbUnlockWorktree},
		{name: "fan", scope: scopeLaunch, link: needOpen, params: "count:int;agent;agents:[]string;prompt;prompts:[]string;repo;base;name;join;ready_timeout:int=600000;env:object;task;task_session;human_nonce;model;effort;permission_mode;low_memory:bool=false;grants:[]string@grant_accepted;setup;setup_async:bool;repo_url;repos_root;clone:bool=false", returns: "group;repo;repo_root;cloned:bool;agent;command;prompt;sessions:[]object;total:int;task:object;task_note", handler: (*Daemon).verbFan},
		{name: "bundle-worktree", scope: scopeDeny, link: needWrite, params: "session;full:bool=false;token;offset:int=0;release:bool=false", returns: "token;content;offset:int;next:int;done:bool;repo;origin_url;branch;base;base_commit;head;full:bool;bundle_bytes:int;patch_bytes:int;changes:int;size:int;sha256", handler: (*Daemon).verbBundleWorktree},
		{name: "start-agent", scope: scopeLaunch, link: needOpen, params: "session;agent;args:[]string;name;cwd;repo;workspace:int;focus:bool=false;prompt;ready_timeout:int=120000;force:bool=false;no_wait:bool=false;env:object;protocol{acp|codex};task;task_host;task_session;task_mail:bool;human_nonce;parent;model;effort;permission_mode;preset;add_dirs:[]string;after_ready:[]string;low_memory:bool=false;news{parent|root|off};link_lead:object;grants:[]string@grant_accepted;repo_url;repos_root;clone:bool=false", returns: "session;session_id;created_session:bool;pty_id;workspace:int;cwd;cloned:bool;parent:object;root:object;news_note;window_id;name;agent;command;protocol;ready:bool;ready_by;state;outcome{ready|blocked|timeout|window_closed|session_closed|shutdown|started|exited};path_from{caller|daemon};blocked_by;reason;prompt_status;prompt_note;after_ready_status;after_ready_note;task:object;task_note", handler: (*Daemon).verbStartAgent},
		{name: "agent-preset", scope: scopeLaunch, link: needOpen, params: "preset;params:object", returns: "params:object", handler: (*Daemon).verbAgentPreset},
		{name: "agent-readiness", scope: scopeLaunch, link: needOpen, params: "harnesses:[]string;env:object;repo_url;repos_root;peer_instance", returns: "agents:[]object;repo;load:object;cap:int;back", handler: (*Daemon).verbAgentReadiness},
		{name: "place-agent", scope: scopeLaunch, link: needOpen, params: "agent;repo_url;repos_root;clone:bool=false;local_origin;task;task_session;reserve:bool=true;exclude:[]string;env:object", returns: "host;name;why;task_host;clone:bool;machines:[]object", handler: (*Daemon).verbPlaceAgent},
		{name: "delegate", scope: scopeLaunch, link: needOpen, params: "*prompt;agent;args:[]string;role=general{implementation|research|review|design|test|general};isolation=shared{shared|worktree};name;session;cwd;parent;wait:int;ready_timeout:int=120000;env:object;low_memory:bool=false;grants:[]string@grant_accepted", returns: "delegated:bool;window_id;role;isolation;mode;next;worktree;outcome{done|errored|question|approval|closed|timeout};answer;question:object;wait_note", handler: (*Daemon).verbDelegate},
		{name: "list-routes", scope: scopeGlobal, link: needList, returns: "routes:[]object", handler: (*Daemon).verbListRoutes},
		{name: "list-hosts", scope: scopeGlobal, link: needList, params: "route:bool", returns: "hosts:[]string;total:int;events_push:bool;config_problems:[]string", handler: (*Daemon).verbListHosts},
		{name: "retry-host", scope: scopeDeny, link: needRelay, params: "host", returns: "host;status;approval_url;approval_refused:bool", handler: (*Daemon).verbRetryHost},
		{name: "open-host-connection", scope: scopeDeny, link: needRelay, params: "host;ssh_auth_sock;half_close:bool;attach:bool", returns: "host;daemon_version;protocol:int", stream: "*", handler: (*Daemon).verbOpenHostConnection},
		{name: "open-pane", scope: scopeDeny, link: needOpen, params: "width:int;height:int;cwd;command:[]string;term;color_term;shell;session;window;resumable:bool;resume:object;kitty_media:bool", returns: "pane;calls_token;resume_token;grace:int;resumed:bool;pixels:bool;kitty_media_token;gap:bool", stream: "*", handler: (*Daemon).verbOpenPane},
		{name: "close-pane", scope: scopeDeny, link: needOpen, params: "pane", returns: "pane;closed:bool", handler: (*Daemon).verbClosePane},
		{name: "link-peer", scope: scopeDeny, link: needNothing, params: "peer;pinned:bool;pair;link;ssh_auth_sock;closes;x11_display;x11_authority;x11_hold:bool", returns: "peer;close_token;x11:bool;x11_number:int", stream: "*", handler: (*Daemon).verbLinkPeer},
		{name: "resize-pane", scope: scopeDeny, link: needOpen, params: "pane;width:int;height:int;xpixel:int;ypixel:int", returns: "pane;width:int;height:int", handler: (*Daemon).verbResizePane},
		{name: "pane-cwd", scope: scopeDeny, link: needOpen, params: "pane", returns: "pane;cwd", handler: (*Daemon).verbPaneCwd},
		{name: "pane-ports", scope: scopeDeny, link: needOpen, params: "pane", returns: "pane;ports:array", handler: (*Daemon).verbPanePorts},
		{name: "pane-agent", scope: scopeDeny, link: needOpen, params: "pane", returns: "pane;running:bool;comm;argv:array;exe;pid:int;shell_pid:int", handler: (*Daemon).verbPaneAgent},
		{name: "paste-image", scope: scopeDeny, link: needWrite | needFiles, params: "session;window;content;human_nonce", returns: "path;host;window;bytes:int", handler: (*Daemon).verbPasteImage},
		{name: "paste-pane-image", scope: scopeDeny, link: needOpen | needFiles, params: "pane;token;content", returns: "pane;path;bytes:int", handler: (*Daemon).verbPastePaneImage},
		{name: "pane-calls", scope: scopeDeny, link: needOpen, params: "pane;token", returns: "pane", stream: "*", handler: (*Daemon).verbPaneCalls},
		{name: "pane-kitty-medium", scope: scopeDeny, link: needFiles, params: "pane;token;id", returns: "pane;size:int;compressed:bool", stream: "*", handler: (*Daemon).verbPaneKittyMedium},
		{name: "read-dir", scope: scopeDeny, link: needList, params: "dir;max:int", returns: "dir;entries:[]string;capped:bool;err", handler: (*Daemon).verbReadDir},
		{name: "wait-dir", scope: scopeDeny, link: needList, params: "dir;timeout:int;after", returns: "dir;changed:bool;names", handler: (*Daemon).verbWaitDir},
		{name: "list-host-sessions", scope: scopeGlobal, link: needList, params: "host", returns: "hosts:[]string", handler: (*Daemon).verbListHostSessions},
		{name: "list-host-agents", scope: scopeGlobal, link: needList, params: "host;all:bool;select", returns: "hosts:[]string;select", handler: (*Daemon).verbListHostAgents},
		{name: "session-info", scope: scopeRead, link: needList, params: "session", returns: "start_dir", handler: (*Daemon).verbSessionInfo},
		{name: "list-windows", scope: scopeRead, link: needList, params: "session;rail:bool=false;foreground:bool=false", handler: (*Daemon).verbListWindows},
		{name: "rail-pane", scope: scopeDeny, link: needOpen, params: "session;key;command:string[];cwd;width:int;height:int;off:bool=false", returns: "window_id;created:bool", handler: (*Daemon).verbRailPane},
		{name: "get-window", scope: scopeRead, link: needList, params: "session;window", returns: "window_id;display_name;agent_state", handler: (*Daemon).verbGetWindow},
		{name: "new-window", scope: scopeDeny, link: needOpen, params: "session;name;workspace:int;cwd;focus:bool=true;command:[]string;host;grants:[]string@grant_accepted;close_on_exit:bool=false;keep_open:bool=false;wait:bool=false;timeout:int=0;kind=terminal{terminal|view|web|app};uri;env:object;cols:int=0;rows:int=0;shell_integration{auto|off}", returns: "window_id;host;name;workspace:int;pty_id;focused:bool;unplaced:bool;keep_open:bool;exit_code:int;signal:int", handler: (*Daemon).verbNewWindow},
		{name: "popup", scope: scopeDeny, link: needOpen, params: "session;*command:[]string;width=80%;height=60%;dim:int;name;cwd;cwd_from;workspace:int;wait:bool=false;capture_stdout:bool=false;timeout:int=0;scratch_name;scratch:bool=false", returns: "exit_code:int;stdout;stdout_truncated:bool;window_id;name;workspace:int;pty_id;width;height", handler: (*Daemon).verbPopup},
		{name: "tml-open", scope: scopeWrite, link: needRelay, params: "session;doc;target=popup{popup|pane};name;width=80%;height=60%;workspace:int;wait:bool=false;timeout:int=0;events:bool=false", returns: "surface;seq:int;boot_id;window_id;target;workspace:int;value:any;reason", stream: "events=true", handler: (*Daemon).verbTMLOpen},
		{name: "tml-close", scope: scopeWrite, link: needRelay, params: "surface;value:any", returns: "surface", handler: (*Daemon).verbTMLClose},
		{name: "tml-input", scope: scopeDeny, link: needWrite, params: "surface;human_nonce;ops:[]object;close:bool=false;value:any;events:[]object;actions:[]object;view:object", returns: "version:int;actions:[]object", handler: (*Daemon).verbTMLInput},
		{name: "tml-patch", scope: scopeWrite, link: needRelay, params: "surface;*ops:[]object", returns: "version:int;changed:[]string", handler: (*Daemon).verbTMLPatch},
		{name: "tml-replace", scope: scopeWrite, link: needRelay, params: "surface;doc;keep_state:bool=false", returns: "version:int", handler: (*Daemon).verbTMLReplace},
		{name: "tml-get", scope: scopeOpen, link: needList, params: "surface", returns: "doc:object;state:object;version:int;window_id;title;owner", handler: (*Daemon).verbTMLGet},
		{name: "tml-list", scope: scopeRead, link: needList, params: "session", returns: "surfaces:[]object", handler: (*Daemon).verbTMLList},
		{name: "tml-place", scope: scopeDeny, link: needWrite, params: "surface;target{popup|pane};human_nonce", returns: "window_id;target", handler: (*Daemon).verbTMLPlace},
		{name: "artifact-list", scope: scopeOpen, link: needRelay, params: "window", returns: "artifacts:[]object", handler: (*Daemon).verbArtifactList},
		{name: "tml-validate", scope: scopeOpen, link: needNothing, params: "doc", returns: "warnings:[]object", handler: (*Daemon).verbTMLValidate},
		{name: "split-window", scope: scopeDeny, link: needOpen, params: "session;window;direction{horizontal|vertical};side{left|right|up|down};ratio:int;name;command:[]string;cwd;focus:bool=true;keep_open:bool=false;close_on_exit:bool=false;env:object;host;shell_integration{auto|off};grants:[]string@grant_accepted", returns: "window_id;direction;side;name;workspace:int;unplaced:bool", handler: (*Daemon).verbSplitWindow},
		{name: "layout-template", scope: scopeDeny, link: needOpen, params: "*action{list|save|load|delete};session;name;workspace:int", returns: "layouts:[]object;dir;name;panes:int;mode;workspace:int;path;focus;opened:int;reused:int;minimized:int;deleted:bool", handler: (*Daemon).verbLayoutTemplate},
		{name: "zoom-window", scope: scopeDeny, link: needWrite, params: "session;window;zoom:bool", returns: "window_id;zoomed:bool;changed:bool", handler: (*Daemon).verbZoomWindow},
		{name: "swap-window", scope: scopeDeny, link: needWrite, params: "session;window;*with", returns: "window_id;with", handler: (*Daemon).verbSwapWindow},
		{name: "resize-window", scope: scopeDeny, link: needWrite, params: "session;window;*direction{left|right|up|down};amount:int=5", returns: "window_id;changed:bool", handler: (*Daemon).verbResizeWindow},
		{name: "focus-window", scope: scopeDeny, link: needWrite, params: "session;window;relative{next|prev};direction{left|right|up|down}", returns: "focused_window_id;current_workspace:int;window:object", handler: (*Daemon).verbFocusWindow},
		{name: "move-window", scope: scopeDeny, link: needWrite, params: "session;window;workspace:int;follow:bool=false;to_session;beside;side=right{left|right|up|down};ratio:int", returns: "window_id;session;from_session;from_workspace:int;workspace:int;current_workspace:int", handler: (*Daemon).verbMoveWindow},
		{name: "set-window", scope: scopeDeny, link: needWrite, params: "session;window;name;minimized:bool;uri", returns: "window_id;display_name;minimized:bool", handler: (*Daemon).verbSetWindow},
		{name: "select-workspace", scope: scopeDeny, link: needWrite, params: "session;*workspace:int;return_to:int=0", returns: "current_workspace:int;focused_window_id;window_count:int", handler: (*Daemon).verbSelectWorkspace},
		{name: "list-workspaces", scope: scopeRead, link: needList, params: "session", returns: "workspaces:[]object;current_workspace:int;order:[]int", handler: (*Daemon).verbListWorkspaces},
		{name: "set-layout", scope: scopeDeny, link: needWrite, params: "session;tiling:bool;equalize:bool=false;rotate:bool=false;master_position;master_count:int", returns: "tiling_mode;layout_mode;master_ratio:float;master_position;master_count:int", handler: (*Daemon).verbSetLayout},
		{name: "layout-tree", scope: scopeRead, link: needList, params: "session;workspace:int", returns: "workspace:int;version:int;tree:object;leaves:object;workspaces:object;mode;tiling:bool;box:object;gap:int;master:object;scroll:object;z:object;unplaced:[]string", handler: (*Daemon).verbLayoutTree},
		{name: "arrange", scope: scopeDeny, link: needWrite, params: "session;workspace:int;op;mode;pane;target;rect:object;at:object;ratio:float;delta:int;asked:bool;slot:object;cols:int;rows:int", returns: "workspace:int;focus", handler: (*Daemon).verbArrange},
		{name: "set-layout-tree", scope: scopeDeny, link: needWrite, params: "session;workspace:int;tree:object;leaves:object", returns: "workspace:int;changed:bool", handler: (*Daemon).verbSetLayoutTree},
		{name: "set-layout-state", scope: scopeDeny, link: needWrite, params: "session;workspace:int;mode;tiling:bool;master_ratio:float;stack_ratio:float;master_splits:object;master_position;master_count:int;scroll_columns:array;viewport_x:int;order:[]string;windows:array", returns: "workspace:int;changed:bool", handler: (*Daemon).verbSetLayoutState},
		{name: "run-command", scope: scopeDeny, link: needWrite, params: "session;command;args:[]string", returns: "command;routed:bool", handler: (*Daemon).verbRunCommand},
		{name: "close-window", scope: scopeDeny, link: needWrite, params: "session;window", handler: (*Daemon).verbCloseWindow},
		{name: "close-workspace", scope: scopeDeny, link: needWrite, params: "session;workspace:int", returns: "workspace:int;closed:[]string", handler: (*Daemon).verbCloseWorkspace},
		{name: "send-keys", scope: scopeWrite, link: needWrite, params: "session;window;keys;literal:bool=false;raw:bool=false;repeat:int=1;allow_blocked:bool=false", returns: "sent_to;window_id;window;keys:int", handler: (*Daemon).verbSendKeys},
		{name: "send-text", scope: scopeWrite, link: needWrite, params: "session;window;text;paste:bool=false;submit:bool=false;allow_blocked:bool=false", returns: "id;window", handler: (*Daemon).verbSendText},
		{name: "run", scope: scopeWrite, link: needWrite, params: "session;window;command;args:[]string;timeout:int=30000;lines:int", returns: "exit_code:int;output;truncated:bool;cmdline;duration_ms:int;command_seq:int;window;session", handler: (*Daemon).verbRun},
		{name: "stream-pane", scope: scopeRead, link: needList, params: "session;window;from_seq:int;boot_id;lease_cols:int;lease_rows:int;session_id;fit:bool;yield:bool;repaint_on_resize:bool=false;row_ids:bool=false;images:bool=false;cell_width:int;cell_height:int;viewer:object", returns: "mode{resume|snapshot};seq:int;cols:int;rows:int;boot_id;session;session_id;window;title", stream: "*", handler: (*Daemon).verbStreamPane},
		{name: "report-viewer", scope: scopeRead, link: needList, params: "session;window;viewer:object", returns: "session;window", handler: (*Daemon).verbReportViewer},
		{name: "pane-history", scope: scopeRead, link: needList, params: "session;window;before:int;count:int=500", returns: "rows;first:int;count:int;oldest:int", handler: (*Daemon).verbPaneHistory},
		{name: "plugin-confirm", scope: scopeDeny, link: needRelay, params: "*change;plugin_id;path;source", returns: "needed:bool;token;plugin_id", handler: (*Daemon).verbPluginConfirm},
		{name: "attach-presence", scope: scopeDeny, link: needList, params: "session;dialogs:bool;draws_popups:bool", returns: "human_nonce;client_id;session", handler: (*Daemon).verbAttachPresence},
		{name: "register-push", scope: scopeDeny, link: needRespond, params: "endpoint;p256dh;auth;device;kinds:string[];human_nonce", returns: "device;kinds:string[];replaced:bool;vapid_public_key;machine", handler: (*Daemon).verbRegisterPush},
		{name: "list-push", scope: scopeDeny, link: needRespond, params: "human_nonce", returns: "devices:object[];vapid_public_key;machine", handler: (*Daemon).verbListPush},
		{name: "remove-push", scope: scopeDeny, link: needRespond, params: "device;human_nonce", returns: "device;removed:bool", handler: (*Daemon).verbRemovePush},
		{name: "capture-pane", scope: scopeRead, link: needList, params: "session;window;source=visible{visible|recent|last-command-output};styled:bool=false;scrollback:bool=false;ansi:bool=false;resolved:bool=false;palette:[]string=xterm defaults;lines:int;commands:int;start:int;end:int;unwrap:bool=false;trim:bool=false", returns: "content;unwrapped:bool;trimmed:bool;lines_omitted:int;command_marks:bool;commands:[]object;commands_available:int;source{visible|recent|last-command-output};styled:bool;resolved:bool;history_rows:int;revision:int;boot_id", render: "tml_pane", handler: (*Daemon).verbCapturePane},
		{name: "clear-history", scope: scopeWrite, link: needWrite, params: "session;window;screen:bool=false", returns: "window;screen:bool", handler: (*Daemon).verbClearHistory},
		{name: "screenshot", scope: scopeDeny, link: needList, params: "session;window;format=png{png|svg|ansi|html|txt};frame=window{window|plain|none};theme;scrollback:bool=false;lines:int;cursor:bool=false;out", returns: "path;host;format;cols:int;rows:int;bytes:int;warnings:[]string", handler: (*Daemon).verbScreenshot},
		{name: "resize", scope: scopeDeny, link: needWrite, params: "session;window;*width:int;*height:int", handler: (*Daemon).verbResize},
		{name: "kill-session", scope: scopeDeny, link: needWrite, params: "session;if_session_id", handler: (*Daemon).verbKillSession},
		{name: "list-options", scope: scopeRead, link: needList, params: "session;section;prefix", returns: "options:[]object;sections:[]string;total:int", handler: (*Daemon).verbListOptions},
		{name: "set-option", scope: scopeDeny, link: needWrite, params: "session;key;value;no_save:bool", returns: "key;value;applied:bool;no_save:bool;reason;deprecated", handler: (*Daemon).verbSetOption},
		{name: "list-themes", scope: scopeGlobal, link: needList, params: "session;theme;filter", returns: "themes:[]string;total:int;matched:int;active;active_source{session|config|default};themes_dir;problems:[]string;palette:object", handler: (*Daemon).verbListThemes},
		{name: "list-glyphs", scope: scopeGlobal, link: needList, params: "session;glyphs", returns: "sets:[]string;roles:[]string;total:int;glyphs_dir;active;problems:[]string;set:object", handler: (*Daemon).verbListGlyphs},
		{name: "get-option", scope: scopeRead, link: needList, params: "session;key", returns: "key;value;source{session|config|default};default;option_type", handler: (*Daemon).verbGetOption},
		{name: "subscribe", scope: scopeRead, link: needList, params: "session;window;types:[]string@events;queue:int=256;after_seq:int;boot_id;hosts:bool=false", returns: "seq:int;boot_id;replayed:int", stream: "*", handler: (*Daemon).verbSubscribe},
		{name: "unsubscribe", scope: scopeOpen, link: needList, handler: (*Daemon).verbUnsubscribe},
		{name: "rename-session", scope: scopeDeny, link: needWrite, params: "session;name;if_session_id", returns: "type;session;old_name", handler: (*Daemon).verbRenameSession},
		{name: "set-session-name", scope: scopeDeny, link: needWrite, params: "session;name", handler: (*Daemon).verbSetSessionName},
		{name: "set-session-accent", scope: scopeDeny, link: needWrite, params: "session;accent", handler: (*Daemon).verbSetSessionAccent},
		{name: "set-note", scope: scopeWrite, link: needWrite, params: "session;window;note", returns: "type;session;window;note", handler: (*Daemon).verbSetNote},
		{name: "get-note", scope: scopeRead, link: needList, params: "session;window", returns: "type;session;window;note", handler: (*Daemon).verbGetNote},
		{name: "set-session-space", scope: scopeDeny, link: needWrite, params: "session;space;global:bool", returns: "type;session;space;global:bool", handler: (*Daemon).verbSetSessionSpace},
		{name: "set-workspace-name", scope: scopeDeny, link: needWrite, params: "session;*workspace:int;name", handler: (*Daemon).verbSetWorkspaceName},
		{name: "set-workspace-accent", scope: scopeDeny, link: needWrite, params: "session;*workspace:int;accent", returns: "type;workspace:int;accent", handler: (*Daemon).verbSetWorkspaceAccent},
		{name: "set-session-order", scope: scopeDeny, link: needWrite, params: "*order:[]string;skip_missing:bool", returns: "type;order:[]string;missing:[]string", handler: (*Daemon).verbSetSessionOrder},
		{name: "set-workspace-order", scope: scopeDeny, link: needWrite, params: "session;*order:[]int", handler: (*Daemon).verbSetWorkspaceOrder},
		{name: "set-agent-state", scope: scopeSelf, link: needWrite, params: "session;window;state@agent_states;message;source=report{report|osc|screen|stall};harness;kind{approval|question|auth|usage_limit};agent_session_id;transcript_path;transcript_leaf;if_state@agent_states;subagent_id;if_subagent_id;notification:bool;harness_pid:int;session_start:bool;agent_cwd;activity:object", returns: "state;applied:bool;reason{outranked|if_state|foreign_session|foreign_harness|foreign_pane};activity_recorded:bool;transcript_refused;session;window", handler: (*Daemon).verbSetAgentState},
		{name: "set-agent-session", scope: scopeSelf, link: needWrite, params: "session;window;harness;agent_session_id;transcript_path;transcript_leaf;harness_pid:int", returns: "agent_session_id;transcript_refused;applied:bool;reason{foreign_session|foreign_harness|foreign_pane}", handler: (*Daemon).verbSetAgentSession},
		{name: "report-agent-activity", scope: scopeSelf, link: needWrite, params: "session;window;*activity:object@report_activity;harness;agent_session_id;harness_pid:int", returns: "window_id;state@agent_states;recorded:bool;reason{foreign_session|foreign_harness|foreign_pane};subagents:int", handler: (*Daemon).verbReportAgentActivity},
		{name: "resume-agent", scope: scopeDeny, link: needWrite, params: "session;window;dry_run:bool;conversation;harness;workspace:int;all:bool", returns: "window_id;harness;agent_session_id;argv:[]string;command;typed:bool;left_out:[]string;new_pane:bool;waits_for{memory|turn};memory;scope{all|session|children};agents:[]object", handler: (*Daemon).verbResumeAgent},
		{name: "list-conversations", scope: scopeGlobal, link: needList, params: "harness", returns: "conversations:[]object", handler: (*Daemon).verbListConversations},
		{name: "forget-conversation", scope: scopeDeny, link: needWrite, params: "id;harness", returns: "forgotten:bool", handler: (*Daemon).verbForgetConversation},
		{name: "get-agent-state", scope: scopeRead, link: needList, params: "session;window", returns: "window_id;state@agent_states;reason;message;agent_state_at:int;source;harness_id;identity{report|manifest|list|hint|};confidence{certain|strong|none};?evidence_age_ms:int;needs_you:bool;activity;ready:bool;blocked_by;waits_on;agent_session_id;meta:object;queued:int;settled:bool;subagents:int;subagent_list:[]object", handler: (*Daemon).verbGetAgentState},
		{name: "resolve-pane", scope: scopeDeny, link: needList, params: "sid:int;pids:[]int", returns: "session;window_id;by{tty|pid};pid:int", handler: (*Daemon).verbResolvePane},
		{name: "set-agent-quiet", scope: scopeDeny, link: needWrite | needRespond, params: "session;window;quiet:bool=true", returns: "session;window_id;quiet:bool;closed:int", handler: (*Daemon).verbSetAgentQuiet},
		{name: "set-agent-meta", scope: scopeSelf, link: needWrite, params: "session;window;tokens:object;source;ttl_ms:int=0;clear:bool=false", returns: "window_id;meta:object;truncated:[]string", handler: (*Daemon).verbSetAgentMeta},
		{name: "report-program-status", scope: scopeSelf, link: needWrite, params: "session;window;*report", returns: "window_id;program_status:[]object", handler: (*Daemon).verbReportProgramStatus},
		{name: "explain-agent-detect", scope: scopeDeny, link: needList, params: "session;window", returns: "window_id;verdict;evidence:[]string;state@agent_states;source;harness_id;auto_detected:bool;identity{report|manifest|list|hint|};confidence{certain|strong|none};?evidence_age_ms:int;running:bool;matched:bool;matched_rule;matched_harness;matched_via:[]string;name_list;note;reason;group:[]object;process:object;manifests:[]object;ignored:[]string", handler: (*Daemon).verbExplainAgentDetect},
		{name: "explain-agent-screen", scope: scopeRead, link: needList, params: "session;window;harness;lines:int", handler: (*Daemon).verbExplainAgentScreen},
		{name: "wait-for", scope: scopeRead, link: needList, params: "condition@wait_conditions;session;window;any_session:bool=false;pattern;source=recent{visible|recent};new:bool=false;idle:int=500;until@agent_states;thread:int;command_seq:int;timeout:int=30000;select;under;every:bool=false;name;pid:int;path;conditions:object[];after", returns: "condition;window;exit_code:int;signal:int;new:bool;index:int;name", handler: (*Daemon).verbWaitFor},
		{name: "list-agents", scope: scopeRead, link: needList, params: "session;all:bool=false;all_sessions:bool=false;select", returns: "agents:[]object;total:int;select;confirm;holds:[]object;memory", handler: (*Daemon).verbListAgents},
		{name: "send-agent-message", scope: scopeMail, link: needMail, params: "session;to;from;from_host;delivery_id;subject;text;parts:[]object;reply_to:int;attachments:[]string;human_nonce;host;select;confirm", returns: "results:[]object;sent:int;failed:int;message_id:int;queued:bool;saved:bool;warning;queue_id:int;waiting:int;kind{message|notice};to;to_name;from;sent_at:int;reply_to:int;thread_id:int;reply_to_missing:bool;origin;origin_host;verified_human:bool;claimed_human:bool;held:bool;held_for", handler: (*Daemon).verbSendAgentMessage},
		{name: "release-agent-message", scope: scopeDeny, link: needRespond, params: "session;*id:int;human_nonce", returns: "held_id:int;message_id:int;to;to_name;thread_id:int", handler: (*Daemon).verbReleaseAgentMessage},
		{name: "list-attention", scope: scopeGlobal, link: needList, params: "session;kinds:[]string@attention_kinds;host;select;include_snoozed:bool=false", returns: "items:[]object;counts:object;total:int;seq:int;boot_id;human_input_at:int", handler: (*Daemon).verbListAttention},
		{name: "list-slow-commands", scope: scopeGlobal, link: needList, params: "session", returns: "commands:[]object;after_seconds:int", handler: (*Daemon).verbListSlowCommands},
		{name: "dismiss-attention", scope: scopeDeny, link: needWrite, params: "id;human_nonce", returns: "id;kind@attention_kinds;session;host;dismissed:bool", handler: (*Daemon).verbDismissAttention},
		{name: "peek-prompt", scope: scopeRead, link: needList, params: "session;window", returns: "window;name;harness;state;state_at:int;waiting_ms:int;blocked:bool;found:bool;answerable:bool;partial:bool;reason;source{screen|title};kind;message;prompt_id;lines:[]string;options:[]object;actions:[]string{approve|approve_always|deny|choose|text|skip};lead;untrusted:bool", handler: (*Daemon).verbPeekPrompt},
		{name: "respond", scope: scopeWrite, link: needRespond, params: "session;window;action{approve|approve_always|deny|choose|text|skip};value;prompt_id;human_nonce;timeout:int=5000;risk_ack:[]string", returns: "window;action;sent;prompt_id;settled_by{state|prompt|gone|timeout};state;message;by_pane", handler: (*Daemon).verbRespond},
		{name: "request-approval", scope: scopeDeny, link: needWrite, params: "session;window;harness;options:[]string{once|always|deny};summary;always_scope:[]string;kind=approval{approval|plan};plan;tool;target;deny_message:bool=false;cwd;edit:object", returns: "request_id;decision{once|always|deny};message;reason;answered_by", handler: (*Daemon).verbRequestApproval},
		{name: "reply-approval", scope: scopeDeny, link: needRespond, params: "request_id;session;window;decision{once|always|deny|ask};message;human_nonce;summary;risk_ack:[]string;plan_sha;edit_sha", returns: "request_id;decision;applied:bool;reason;summary;answered_by;session;window", handler: (*Daemon).verbReplyApproval},
		{name: "ask-human", scope: scopeSelf, link: needWrite, params: "session;window;question;options:[]string;timeout:int=120000;wait:bool=true;request_id", returns: "request_id;status;answer;answer_index:int;answered_by;verified_human:bool", handler: (*Daemon).verbAskHuman},
		{name: "answer-ask", scope: scopeDeny, link: needRespond, params: "request_id;answer;human_nonce;question;upgrade_dialog:bool;prompts:[]string;secret;cancel:bool", returns: "request_id;answer;applied:bool;reason;answered_by", handler: (*Daemon).verbAnswerAsk},
		{name: "askpass", scope: scopeSelf, link: needWrite, params: "prompt;timeout:int=300000;terminal:bool;no_inbox:bool", returns: "request_id;status;secret", handler: (*Daemon).verbAskpass},
		{name: "prompt", scope: scopeSelf, link: needWrite, params: "kind;title;placeholder;default;items:[]object;multiple:bool=false;allow_other:bool=false;timeout:int=120000", returns: "status;request_id;value;ids:[]string;other;answered_by", handler: (*Daemon).verbPrompt},
		{name: "answer-prompt", scope: scopeDeny, link: needRespond, params: "request_id;human_nonce;cancel:bool;value;ids:[]string;other", returns: "request_id;applied:bool;status", handler: (*Daemon).verbAnswerPrompt},
		{name: "read-agent-messages", scope: scopeRead, link: needMail, params: "session;to;unread:bool=false;notices:bool=false;peek:bool=false;thread:int;limit:int=20;archive:bool=false", returns: "messages:[]object;thread:int;untrusted:bool;unread:int;seen:int;marked_read:int;marked_seen:int;total:int;evicted:int;evicted_unread:int;peek_forced:bool;archive:bool", handler: (*Daemon).verbReadAgentMessages},
		{name: "agent-mail-notice", scope: scopeSelf, link: needMail, params: "session;window;reset:bool=false;lease:bool=false;commit:int;harness;agent_session_id;harness_pid:int", returns: "window_id;unread:int;notice;lease:int;committed:bool;reason{foreign_session|foreign_harness|foreign_pane}", handler: (*Daemon).verbAgentMailNotice},
		{name: "ask-agent", scope: scopeWrite, link: needWrite, params: "session;window;from;from_host;text;ready_timeout:int=30000;settle:int=2000;timeout:int=300000;lines:int=200;force:bool=false;allow_blocked:bool=false;stall_timeout:int=5000;select;confirm", returns: "replies:[]object;answered:int;failed:int;id;window;waited_for;queued_behind:int;waited_turn_ms:int;settled_by{agent-state|idle|timeout|window-closed|session-closed|shutdown};state;untrusted:bool;reply;lines:int;truncated:bool", handler: (*Daemon).verbAskAgent},
		{name: "stash-put", scope: scopeMail, link: needMail, params: "session;path;content", returns: "path;hash;bytes:int;media_type;kind{image|file};stored_at:int;deduped:bool;evicted:int;evictions:int;session_bytes:int;session_entries:int;max_file_bytes:int;max_bytes:int", handler: (*Daemon).verbStashPut},
		{name: "stash-list", scope: scopeRead, link: needMail, params: "session", returns: "dir;entries:[]object;total:int;bytes:int;evicted:int;max_file_bytes:int;max_bytes:int", handler: (*Daemon).verbStashList},
		{name: "stash-get", scope: scopeRead, link: needMail, params: "session;path", returns: "path;name;hash;bytes:int;media_type;kind{image|file};content", handler: (*Daemon).verbStashGet},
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
	d.wakes.listing.Set()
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
		if slices.ContainsFunc(entry.params, func(p verbParam) bool { return p.Name == name }) {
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
			"error_codes":    errorCodeCatalog,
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
		"error_codes":    errorCodeCatalog,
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

// VerbHoldsConnection reports whether a call of verb with params keeps the
// connection after its reply, as the verb's doc's HoldsConnection does. It
// reads only the registry, so a caller that checks every call does not load
// the verb docs.
func VerbHoldsConnection(verb string, params map[string]any) bool {
	entry, ok := verbRegistry()[verb]
	return ok && verbDoc{Stream: entry.stream}.HoldsConnection(params)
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
		return nil, hintedVerbError(ErrVerbProtocolMismatch,
			fmt.Sprintf("client speaks protocol %d but this daemon only speaks up to %d", p.Protocol, VerbProtocolVersion),
			&VerbHint{
				Command: "tuios kill-server",
				Detail: fmt.Sprintf("The daemon (version %s) is older than the client (version %s) and was left running across an upgrade. Restarting it lets the newer client connect.",
					d.version, p.Version),
			})
	}
	if p.Protocol > 0 && p.Protocol < MinVerbProtocolVersion {
		return nil, hintedVerbError(ErrVerbProtocolMismatch,
			fmt.Sprintf("client speaks protocol %d but this daemon no longer serves anything below %d", p.Protocol, MinVerbProtocolVersion),
			&VerbHint{
				Detail: fmt.Sprintf("The client (version %s) is older than the daemon (version %s). Upgrade the client.", p.Version, d.version),
			})
	}

	if p.Client != "" {
		LogBasic("Client %s identified as %s %s (protocol %d)", cs.clientID, p.Client, p.Version, p.Protocol)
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
