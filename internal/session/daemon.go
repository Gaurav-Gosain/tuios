package session

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/herdrcli"
	"github.com/Gaurav-Gosain/tuios/internal/hooks"
	"github.com/Gaurav-Gosain/tuios/internal/memtrim"
	"github.com/Gaurav-Gosain/tuios/internal/openedcopy"
	"github.com/Gaurav-Gosain/tuios/internal/pastebuf"
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
	"github.com/Gaurav-Gosain/tuios/internal/scrollclear"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
	"github.com/google/uuid"
)

// Daemon manages the persistent TUIOS server process.
// It owns PTYs and stores session state. Clients run the TUI.
type Daemon struct {
	// sigCh gets the signals catchSignals caught, for handleSignals.
	sigCh chan os.Signal
	// execRunning counts the exec verbs running now, held to execMaxRunning.
	execRunning atomic.Int32

	manager *Manager
	// tml holds the open TML surfaces. See tml_surface.go.
	tml tmlHost
	// artifacts is what each pane has shown the person. See artifacts.go.
	artifacts artifactLog
	// recordings are the panes being written to asciicast files. See
	// pane_record.go.
	recordings recordings
	// instance names this daemon run, fresh on every start. hello reports
	// it, and a hub records it for each host, so a client attached to a
	// session on another machine can tell which of that machine's hosts is
	// the daemon it came from. A host name cannot: each machine names the
	// others in its own [hosts] table.
	instance string
	listener net.Listener
	// linkListener is the second socket, the one `tuios stdio-proxy` dials
	// for a connection that arrived over another machine's link. Every
	// connection accepted on it is marked viaLink; see LinkSocketPath.
	linkListener net.Listener
	// linkHumanListener is the third socket, the one the proxy dials for a
	// stream the hub vouched for. See LinkHumanSocketPath.
	linkHumanListener net.Listener
	// herdrListener is the socket harnesses that speak herdr's pane state
	// protocol report to. See herdr_compat.go.
	herdrListener net.Listener
	// acceptWG counts the accept loops, and acceptPaused tells them to
	// return on the error a deadline gives Accept. See pauseAccepting.
	acceptWG     sync.WaitGroup
	acceptPaused atomic.Bool
	// handoffArgs builds the command line a handoff execs the next image
	// with, given the manifest's descriptor. Nil for a daemon inside another
	// program, which cannot hand off. handoffMu is held by the handoff in
	// progress. See handoff.go.
	handoffArgs func(manifestFD int) []string
	handoffMu   sync.Mutex
	// sessionOrderMu holds one set-session-order from start to end, so two
	// clients' orders cannot interleave, and a restore from reading the ranks
	// to making the session. See verb_session_order.go.
	sessionOrderMu sync.Mutex
	// adopting is set while a new daemon image rebuilds the sessions its
	// predecessor handed over. See handoff_adopt.go.
	adopting atomic.Bool
	// pipes are the pipes the daemon reads that a handoff would close. See
	// handoff_refuse.go.
	pipes pipeHolds
	// prev is the running binary, kept for a handoff to fall back to. See
	// handoff_prev.go.
	prevMu sync.Mutex
	prev   *prevBinary
	// keeper holds a copy of the panes' descriptors from before a handoff's
	// exec until the image it made is up. See handoff_keeper.go.
	keeperMu sync.Mutex
	keeper   *handoffKeeper
	// lastHandoff is what the handoff that made this image measured, nil
	// for an image that started fresh.
	lastHandoff atomic.Pointer[HandoffStats]
	// herdrSeqs is the highest seq each pane's herdr reporter has sent.
	herdrSeqs herdrSeqs
	// herdrWorkspaceMeta holds the tokens tools report on a session with
	// herdr's workspace.report_metadata. See herdr_more.go.
	herdrWorkspaceMeta herdrWsMeta
	// herdrEvents limits the notifications and metadata each pane sends
	// over the herdr protocol socket.
	herdrEvents paneBuckets
	// activityReports limits the report-agent-activity calls each pane
	// makes. See verbReportAgentActivity.
	activityReports paneBuckets
	// herdrConns counts each caller's open connections on the herdr
	// protocol socket. See herdrConnLimits.
	herdrConns herdrConnCount
	ctx        context.Context
	cancel     context.CancelFunc

	// Connection tracking
	clients   map[string]*connState
	clientsMu sync.RWMutex
	// hostFocusMu serializes host focus reports, so two clients that change
	// focus at once cannot both see the session's focus flip. See
	// handleClientFocus.
	hostFocusMu sync.Mutex

	// The read budgets large frames and large verb request lines are
	// charged to, and the connections served now on the main socket and the
	// link sockets. See frame_budget.go.
	readBudgetOnce sync.Once
	personBudget   *memBudget
	peerBudget     *memBudget
	openConns      atomic.Int64
	openLinkConns  atomic.Int64
	// openPeerConns counts the connections on the daemon's own socket from
	// callers that may not act as the person, and peerConns the same per
	// pane. See admitPeer.
	openPeerConns atomic.Int64
	peerConnsMu   sync.Mutex
	peerConns     map[peerConnKey]int
	// refusalsTold counts the refused connections being told why now.
	refusalsTold atomic.Int64
	// connRefusals counts the connections refused over maxConnections since
	// the last log line about them, and connRefusedLog is when that line was
	// written, in unix nanoseconds.
	connRefusals   atomic.Int64
	connRefusedLog atomic.Int64

	// layoutMu serialises the recalculation of what a session measures (its
	// effective size and its chrome reserve) so that a read over every client
	// and the write that follows it cannot interleave with another one. See
	// recalculateAndBroadcastSize.
	layoutMu sync.Mutex
	// windowSize is [daemon] window_size, resolved. A session's own override
	// from set-option wins over it. See window_size.go.
	windowSize string
	// singleClient is [daemon] single_client: every attach takes the other
	// clients off its session. See detach_client.go.
	singleClient atomic.Bool
	// worktreePath is [worktree] path, read on every create so a config
	// reload applies to the next one. See SetWorktreePath.
	worktreePath atomic.Pointer[string]
	// sshAgent keeps each session's ssh agent link. See ssh_agent_follow.go.
	sshAgent agentFollow
	// display keeps each session's Wayland link and the display of its
	// newest local client. See display_follow.go.
	display displayFollow
	// latest is each session's latest client, for the latest policy.
	latest latestState
	// viewerLead is each session's viewer contender for latest. See
	// viewer_latest.go.
	viewerLead viewerLeadState
	// attachCount hands out connState.attachSeq.
	attachCount atomic.Uint64

	// Pending requests: maps requestID to the client that made the request
	// Used to route command results back to the original requester
	pendingRequests   map[string]*pendingRequest
	pendingRequestsMu sync.RWMutex

	// events is the control-plane event hub backing the subscribe verb's event
	// stream and the wait-for verb's blocking waits.
	events *eventHub

	// hooks is the session-side hook table: the commands the daemon runs when a
	// window, a workspace or an agent state changes. loadHooks sets it once and
	// a reload refills it in place (reloadHooks), so readers need no lock; it
	// is nil only on a daemon a test builds by hand. See daemon_hooks.go.
	hooks *hooks.Manager
	// agentAlerts is the [notifications.agent] policy the after-agent-state hook
	// is gated by. It is the same policy the client applies to the dock message
	// and the sound, read from the same config table. A reload swaps it.
	agentAlerts atomic.Pointer[config.AgentAlertPolicy]
	// agentHooks holds the settle timers for after-agent-state. Nil when hooks
	// are not loaded.
	agentHooks *agentHookGate
	// hooksWaiting is true while config.toml holds a hook the daemon does not
	// run yet: a file change may only remove hooks (reloadHooks).
	hooksWaiting atomic.Bool

	// federation holds the outbound links to the hosts named in config. It is
	// nil when no hosts are configured, which is the default, and every reader
	// checks. Links are outbound only: a remote daemon never dials this one and
	// never gets a channel into it (federation package, section 1 of the design
	// document).
	federation *federation.Manager
	// remoteHolds are the task cards this daemon's panes hold on other
	// machines (task_project.go).
	remoteHolds remoteHoldSet
	// dispatch holds the boards' dispatch modes and the switches that stop
	// dispatch (task_dispatch.go).
	dispatch dispatchStore
	// auto starts agents for the cards of auto boards
	// (task_dispatch_auto.go).
	auto autoState
	// hostDial is DaemonConfig.HostDial, kept for setupFederation.
	hostDial federation.Dialer
	// fleet follows the agents and the Inbox of every linked host over the
	// links, so the Inbox and the host listings cover every machine. See
	// host_fleet.go.
	fleet *hostFleet
	// federationMu guards federationProblems and the hosts watcher, both of
	// which a config reload rewrites while a verb is reading them.
	federationMu sync.Mutex
	// federationProblems are the config entries that were dropped, kept so the
	// list-hosts verb can report them instead of leaving the user to wonder
	// where a host went.
	federationProblems []string
	// hostsWatcher follows the config file so an edit to the [hosts] table
	// reaches the links without a restart. Nil when no config path is set,
	// which is every test that builds a DaemonConfig by hand.
	hostsWatcher *config.Watcher
	// configPath is the file hostsWatcher follows.
	configPath string
	// plugins runs the enabled herdr plugins. See plugin_host.go.
	plugins *pluginHost
	// pluginsWaiting is true while config.toml enables a plugin the person
	// has not applied.
	pluginsWaiting atomic.Bool
	// pluginAsks are the native plugins that wait for the person's
	// approval, as the attached clients were last told. See
	// plugin_approval.go.
	pluginAsksMu sync.Mutex
	pluginAsks   []PluginApprovalAsk
	// prompts holds the open prompt. See prompt.go.
	prompts promptStore
	// notify sends the Inbox's push notifications ([notify]). See
	// daemon_notify.go.
	notify *pushNotifier
	// approvalsWaiting is true while config.toml drops a risk rule or sets
	// panes_may_allow, and the person has not applied it
	// (narrowApprovalPolicy).
	approvalsWaiting atomic.Bool
	// hostsWaiting is set when a config reload changed [hosts] in a way that
	// dials more or gives a linked machine more, and only what narrows was
	// applied (reloadHosts, reloadLinkPolicies).
	hostsWaiting atomic.Bool
	// grantsWidenedAtStart is set when panes on the default hold more at
	// this start than at the last run (checkGrantsSinceLastRun).
	grantsWidenedAtStart atomic.Bool

	// hostedPanes are the panes this daemon runs on another machine's behalf,
	// keyed by the id open-pane returned. They are held here rather than on a
	// Session because a hosted pane belongs to no session on this machine: the
	// session it is a window of is on the daemon that asked for it. See
	// hosted_pane.go.
	hostedPanes   map[string]*hostedPane
	hostedPanesMu sync.Mutex
	// hostedPanesShut refuses a new hosted pane while a live upgrade runs,
	// whose exec would close its terminal. See shutHostedPanes.
	hostedPanesShut bool

	// outbox holds mail for machines whose link is down, and delivers it when
	// the link comes back. See host_outbox.go.
	outbox *hostOutbox

	// linkPolicies is the [hosts] table the policy for a machine linked to
	// this one is resolved from. Nil means no table: every link gets the
	// built-in default. See link_policy.go.
	linkPolicies linkPolicyPointer
	// linkTableNames is the names with a [hosts] table of their own in the
	// config file, so a pinned name whose table is gone gets nothing. See
	// pinnedWithoutTable.
	linkTableNames linkTableNamesPointer

	// agents is the cross-agent mailbox: the bounded per-session message rings
	// and the in-flight ask graph. It is held here rather than on a Session
	// because it must never reach disk: SessionState is what resurrection
	// serialises, and a message that outlived the daemon would be addressed to a
	// pane whose shell is new. See verb_mailbox.go.
	agents *agentBus

	// attention is the Inbox: every approval, question, message to the person,
	// error and unseen finished turn in every session. It is fed from the
	// session event sinks and the mailbox, and saved beside the session state.
	// See attention.go.
	attention *attentionStore
	// pluginConfirm holds the Yes answers to plugin changes asked from
	// panes. See plugin_confirm.go.
	pluginConfirm pluginConfirms
	// awake holds the machine awake as [daemon] keep_awake says. See
	// keep_awake.go.
	awake *awakeKeeper
	// holds are the named holds panes and scripts take. See holds.go.
	holds holdTable

	// queueDedup answers a queue-prompt sent again with the same client_id.
	queueDedup queueDedup

	// responds serialises the respond verb per window and remembers the last
	// prompt each window was answered on, so two clients answering the same
	// prompt get one answer through and the other refused. See verb_respond.go.
	responds respondSlots
	// fanReserved holds the names of the fans being made now, so two calls
	// cannot both take one as new. See reserveFan.
	fanReserved fanReservations
	// fanVerifies holds the verify-fan checks running now, one per fan
	// session. See verb_fan_compare.go.
	fanVerifies fanVerifyRuns
	// setups holds the worktree setups running now, one per session, and
	// the setup config in force. See verb_worktree_setup.go.
	setups worktreeSetups
	// respondFromShell is the [daemon] respond_from_shell grant: a caller
	// outside every pane may call respond without an attach nonce.
	respondFromShell bool

	// approvals is the [agents.approvals] policy: which harnesses may hold a
	// permission prompt for an answer from the Inbox, and for how long. It is
	// swapped whole when the config file changes. See approvals.go.
	approvals atomic.Pointer[ApprovalPolicy]
	// activity holds each agent pane's ring of hook events, and recapTests
	// the [agents.recap] test_patterns its recap reads a test run by. See
	// agent_activity.go.
	activity   *activityStore
	recapTests atomic.Pointer[[]string]
	// approvalPeer places the process on a connection in a pane, for
	// request-approval, restrict-connection and fan's launched_from. Unset
	// uses peerPaneWindow; a test sets it to stand in for a process table.
	//
	// It is atomic because a test swaps it while the daemon runs, and the
	// connection goroutines read it with nothing else ordering the two: the
	// reply a test waits on is written with writev, which gives the race
	// detector no happens-before edge.
	approvalPeer atomic.Pointer[peerPlacer]
	// hostedPeer names the hosted pane a caller runs in, for pane grants.
	// Nil walks the process table (hostedPaneOfPeer); a test sets it.
	hostedPeer func(cs *connState) string
	// hookStarts reports whether a pid is a daemon hook's shell running now,
	// and the start time it had, for hookOfPeer. Nil asks d.hooks
	// (hooks.Manager.HookStart); a test sets it.
	hookStarts func(pid int) (uint64, bool)
	// hookProc reads a process's parent and start time for the walk to a
	// spawn root (spawn_trust.go). Nil reads the process table; a test sets
	// it.
	hookProc func(pid int) (ppid int, start uint64, ok bool)
	// selfPID is this process, and sharedProcess is DaemonConfig.SharedProcess:
	// when it is false, selfPID is a spawn root. See spawn_trust.go.
	selfPID       int
	sharedProcess bool

	// protocolPanes holds the windows start-agent --protocol opened, window
	// id to protocol. See agent_protocol.go.
	protocolPanes sync.Map
	// acpVersion is [agents] acp_version, the ACP version a protocol pane
	// asks for; 0 leaves it to the pane program.
	acpVersion atomic.Int32
	// agentProtoExe finds the binary a protocol pane runs. Nil is
	// os.Executable; a test points it at a built tuios.
	agentProtoExe func() (string, error)

	// stash is the per-session file store the stash verbs write into. It is held
	// beside agents for the same reason: it must never reach disk as state, and
	// its lifetime is the session's. Unlike the ring it does put bytes on disk,
	// which is why the daemon deletes them on session deletion, on shutdown, and
	// again on the next start. See stash.go.
	stash *stashStore
	// transfers holds the copies this daemon runs. See transfer.go.
	transfers *transferManager
	// linkFiles counts the write streams and part files each linked machine
	// has open here. See verb_files_limits.go.
	linkFiles linkFileUsage
	// pastes holds the images the person pasted into panes. See
	// paste_image.go.
	pastes *pasteStore
	// replyHistory is what the person sent to each agent, in memory only.
	// See reply_history.go.
	replyHistory replyHistory
	// conversations are the agent conversations that ended
	// (conversations.go).
	conversations conversationLog
	// buffers holds the paste buffers every client and session shares. See
	// verb_buffers.go.
	buffers     *pastebuf.Store
	buffersOnce sync.Once
	// uploads are the buffers being sent in parts. See verb_buffers.go.
	uploadsMu sync.Mutex
	uploads   map[*connState]*bufferUpload

	// bundles holds the worktree transfers bundle-worktree has open. Its zero
	// value is ready. See verb_bundle_worktree.go.
	bundles bundleStore

	// queue holds the messages waiting to be typed to an agent when it comes
	// to rest. Its zero value is ready. See agent_queue.go.
	queue agentQueues
	// mailWake types the one-line wake prompt into an agent at rest that has
	// mail. Its zero value is ready, and off until SetMailWake. See
	// mail_wake.go.
	mailWake mailWaker
	// delegates are the delegated children the daemon waits on, for their
	// answer or their question. See verb_delegate.go.
	delegates delegates
	// childAsks are the questions of start-agent children already mailed to
	// their parents (child_questions.go).
	childAsks childAskTable
	// askTurns keeps one ask-agent typing at a pane at a time. See
	// ask_turns.go.
	askTurns askTurns

	// reviewNotes holds the review notes left on panes' changes. Its zero
	// value is ready; Start loads what the last daemon saved. See
	// review_notes.go.
	reviewNotes reviewNoteStore
	// reviewReverts keeps the patches of review-revert for undo. Its zero
	// value is ready. See verb_review_revert.go.
	reviewReverts reviewRevertStore

	// checkpoints saves a pane's work tree when its agent finishes a turn.
	// Its zero value is on. See checkpoints.go.
	checkpoints checkpointer
	// reviewOriginCache keeps the step diffs review-diff's origins read.
	reviewOriginCache reviewOriginCache
	// turnMarks are the work trees' stamps and turn starts (turn_starts.go).
	turnMarks turnMarks
	// reviewEditCache keeps the agents' tool calls the review reads
	// (review_edits.go).
	reviewEditCache reviewEditCache

	// agentPresets is [agents.presets], the named start-agent params, nil
	// for none. See agent_presets.go.
	agentPresets atomic.Pointer[map[string]config.AgentPreset]

	// replyMarkers is [agents] reply_markers: start-agent passes the reply
	// marker guidance to the agents it starts. See reply_markers.go.
	replyMarkers atomic.Bool

	// shipMu runs one commit, merge or push of the ship verbs at a time,
	// shipAsks remembers the Inbox questions the outbound ones put, and prs
	// polls the open pull requests. All three zero values are ready. See
	// verb_ship.go and pr_poll.go.
	shipMu   sync.Mutex
	shipAsks shipAsks
	prs      prPoller

	// promptStallOverride replaces promptStallDefault when set. Only tests set
	// it, to keep a stall test from waiting five seconds. See prompt_gate.go.
	promptStallOverride time.Duration

	// Goroutine tracking for clean shutdown. Start a tracked goroutine with
	// goTracked, never with wg.Add or wg.Go directly: see goTracked.
	wg sync.WaitGroup
	// wgMu guards wgClosed. shutdown sets wgClosed before it waits on wg, and
	// goTracked refuses to register once it is set.
	wgMu     sync.Mutex
	wgClosed bool

	// shutdownOnce makes shutdown idempotent (Run and Stop can both call it).
	shutdownOnce sync.Once

	// startLock is the exclusive lock that serialises daemon startup. It is held
	// open for the daemon's life, since releasing it early would let a second
	// starter reach the stale-socket recovery while this one is still listening.
	startLock *os.File

	// Configuration
	version string

	// disableAutoRestore, when true, skips cold-start resurrection of saved
	// sessions on daemon start. Sessions can still be brought back on demand
	// with the resurrect verb.
	disableAutoRestore bool

	// foreground and logFile are the logging settings this daemon was started
	// with. Run installs them; see logsink.go.
	foreground bool
	logFile    string

	// agentStallTimeout is how long a pane may report working while producing no
	// output before the stall heuristic demotes it to idle. Zero disables the
	// heuristic. It is resolved once in NewDaemon from
	// daemon.agent_stall_seconds.
	agentStallTimeout time.Duration

	// cleanupEvery is how often cleanupLoop runs, prPollEvery how often the
	// pull request poll runs, and dispatchReady how long a dispatched task
	// waits for its agent (0 is start-agent's own wait). NewDaemon sets them
	// once from the [daemon] options.
	cleanupEvery  time.Duration
	prPollEvery   time.Duration
	dispatchReady time.Duration
	// execTimeout is daemon.exec_timeout_seconds, askWait
	// agents.ask_wait_seconds, and dropKeepAge and dropKeepBytes the
	// files.drop_keep_* options. NewDaemon sets them once.
	execTimeout   time.Duration
	askWait       time.Duration
	dropKeepAge   time.Duration
	dropKeepBytes int64
	// hostHeartbeat, hostHeartbeatTimeout and hostCallTimeout are the
	// daemon.host_* options, handed to the link layer. Zero is its default.
	hostHeartbeat        time.Duration
	hostHeartbeatTimeout time.Duration
	hostCallTimeout      time.Duration

	// silent is [agents] silent_after: how long a pane whose hooks reported
	// working may go without a report before it shows as silent. See
	// agent_silent.go.
	silent silentAfter

	// agentDetectInterval is how often the foreground-process auto-detector polls
	// each pane to mark or clear a running agent. Zero disables auto-detection. It
	// is resolved once in NewDaemon from daemon.agent_autodetect and
	// daemon.agent_detect_seconds.
	agentDetectInterval time.Duration

	// agentMatcher decides whether a pane's foreground process is a known agent
	// CLI. It merges the built-in agent binary names with any the user added.
	agentMatcher agentMatcher
	// goneHooks tells a shared server's hooks for a closed pane from a pane that
	// has just closed. See shared_server_hook.go.
	goneHooks goneHookNotes

	// agentsOff is [agents] enabled = false: every agent feature is off. See
	// agents_switch.go. It is read on every tick, verb and output event, and
	// written by a config reload, so it is atomic.
	agentsOff atomic.Bool

	// machineOfferOff is notifications.machine_offer = false: no pane's login
	// is checked for the offer to add a machine. See ssh_offer.go.
	machineOfferOff atomic.Bool

	// taskAutoOff is [tasks] auto_stage = false: no card moves on its own.
	// See task_auto.go. It is read under session state locks and written by
	// a config reload, so it is atomic.
	taskAutoOff atomic.Bool
	// lifecycleOff is DaemonConfig.TaskLifecycleOff, and verifies the
	// verify commands running now. See task_verify.go.
	lifecycleOff atomic.Bool
	verifies     taskVerifies
	// verifyPeers maps the name a far holder's machine gives itself to its
	// [hosts] name here, as verifyHost found it.
	verifyPeers sync.Map
	// agentMaxDepth is agents.max_depth, 0 for no cap (agent_depth.go).
	agentMaxDepth atomic.Int32
	// machineCap is [tasks] machine_cap, and pool the placement state:
	// picks reserved and agents started that are not working yet. See
	// pool_place.go.
	machineCap atomic.Int64
	pool       poolState
	// attachLimit is the [tasks] attachment limits, and attachSweep runs
	// one sweep of the stored files at a time. See task_attach.go.
	attachLimit atomic.Pointer[attachLimits]
	attachSweep attachSweeper
	// prLinks keeps the state of the pull request links on cards.
	prLinks prLinkCache
	// openedKeep is DaemonConfig.OpenedCopyKeep.
	openedKeep time.Duration

	// wakes are the latches the background loops sleep on at idle. See
	// idle_wakes.go.
	wakes idleWakes
	// agentsSwitchMu orders a switch with the clear a racing detection pass
	// makes after it. See noteSessionScanned.
	agentsSwitchMu sync.Mutex
	// paneCreators maps a window id to the window of the pane that opened
	// it, for the typing rule with the agent features off.
	paneCreators sync.Map
	// ports is list-ports' last reading of the system. See verb_ports.go.
	ports portsCache
	// usage is pane-usage's last reading. See verb_usage.go.
	usage usageCache

	// evidenceClock is the time the detection verbs measure evidence_age_ms
	// against. Nil means time.Now; tests replace it. See agent_evidence.go.
	evidenceClock func() time.Time

	// transcriptWatcher is the one filesystem notification the transcript source
	// runs on, shared by every session. It opens on the first join. When the
	// kernel will not give the daemon one, every join reads on its pane's own
	// output instead and nothing else changes.
	transcriptWatcher *lazyTranscriptWatcher

	// programOffers are the program records a restore offered and nobody
	// answered yet. See program_resume_restore.go.
	programOffers programOffers
	// resumeAgents is the resolved daemon.resume_agents mode: one of the
	// resumeMode values. See agent_resume.go.
	resumeAgents string

	// pendingResumes holds the resume offers the start-up restore found, until
	// the Inbox has loaded its saved items and they can be opened without
	// taking ids the saved items already hold. See agent_resume.go.
	pendingResumes []resumeOffer
	// rig is set at start for a docs rig. See rig.go.
	rig bool
}

// defaultAgentStallTimeout is the conservative default silence window before a
// pane that reported working but never reported anything after is assumed idle.
// It is long on purpose: the heuristic is a fallback for agents that do not
// report, and demoting a genuinely-busy-but-quiet pane too eagerly is worse than
// leaving it looking busy a little longer.
const defaultAgentStallTimeout = 30 * time.Second

// defaultAgentDetectInterval is how often the foreground-process auto-detector
// polls each pane. It is modest on purpose: agent presence changes on a human
// timescale, and a per-pane /proc read every couple of seconds is cheap.
const defaultAgentDetectInterval = 2 * time.Second

// agentDetectQuietBound is the longest a quiet pane goes between two reads of
// its foreground process. A pane that has printed nothing since it was last
// read, and holds no agent, is read only every few ticks: nothing a person
// starts in it goes unechoed, so output is what says it is worth reading
// again, and this bound covers a program started with no output at all. At the
// default two-second tick it is every fifth tick. See PTY.detectScanDue.
//
// It is also how long the monitor keeps looking after the last activity before
// it sleeps, so the bound holds for a program started within it. One started
// with no output and no input later than that is found when the pane next
// prints. See agentMonitor.
//
// A variable so the idle budget test can shorten it.
var agentDetectQuietBound = 10 * time.Second

// detectQuietTicks is how many ticks a quiet pane waits between reads at the
// given poll interval: agentDetectQuietBound in ticks, and never less than one,
// so a poll slower than the bound reads every pane every tick.
func detectQuietTicks(interval time.Duration) int32 {
	if interval <= 0 {
		return 1
	}
	n := int32(agentDetectQuietBound / interval)
	if n < 1 {
		return 1
	}
	return n
}

// detectScanDue reports whether the detection poll should read this pane's
// foreground process on this tick, and records the read if so. A pane that has
// produced output since its last read is due at once: typing a command echoes
// it, a program starting or exiting prints, a title change is output. A pane
// never read before is due at once, since a pane opened on a silent program
// has no output to flag it. A pane that has been silent is due every
// quietTicks ticks. now is taken before the read, so output that lands while
// the read runs makes the next tick due.
func (p *PTY) detectScanDue(now int64, quietTicks int32) bool {
	last := p.lastDetectScan.Load()
	if last == 0 || p.lastOutput.Load() > last || p.detectSkips.Add(1) >= quietTicks {
		p.lastDetectScan.Store(now)
		p.detectSkips.Store(0)
		return true
	}
	return false
}

// pendingRequest tracks a routed command awaiting its result, with the time it
// was created so cleanupLoop can expire stale entries.
//
// A request is delivered one of two ways when the TUI replies:
//   - requester != nil: the result is forwarded to that connection as a normal
//     MsgCommandResult (the binary control path).
//   - resultCh != nil: the result is handed to a goroutine blocked in
//     routeToTUISync (the JSON verb path), which then writes the JSON response.
type pendingRequest struct {
	requester *connState
	resultCh  chan *CommandResultPayload
	created   time.Time
	// ttl, when set, replaces pendingRequestTTL for this request. A tape
	// answers when it ends, which can be long after two minutes.
	ttl time.Duration
}

// connState tracks state for a connected client.
type connState struct {
	// dirWatch is the one folder watch MsgWatchDir keeps for this
	// connection. See daemon_dirwatch.go.
	dirWatch dirWatchSlot

	conn     net.Conn
	clientID string
	hello    *HelloPayload
	// features is what this client and this daemon both listed in the
	// handshake. See features.go.
	features FeatureSet
	done     chan struct{}
	doneOnce sync.Once // gates close(done) so shutdown is safe to call twice
	// sendMu is taken by every write to the connection, in the order it
	// was asked for. See send_lock.go.
	sendMu sendLock

	// Broadcasts to this client are written in the order they were made.
	// broadcastToSession hands each one a ticket while it still holds the
	// clients lock, so the tickets are in broadcast order, and the goroutine
	// that writes a broadcast waits for its turn. The write itself stays off
	// the broadcaster's goroutine, so a slow client still stalls nobody but
	// its own queue. Without the tickets two pushes from one client could
	// reach a peer swapped, and a peer adopting the older tree last kept a
	// layout the session had moved on from.
	bcastMu   sync.Mutex
	bcastCond *sync.Cond // built on first use, under bcastMu
	bcastNext uint64     // the next ticket handed out
	bcastDone uint64     // broadcasts written so far

	// pushOrigin is the name this connection's state pushes carry (see
	// SessionState.PushOrigin), guarded by mu. It is remembered so the
	// session's push table can drop the entry when the client leaves.
	pushOrigin string

	// mu guards the mutable per-connection fields below (sessionID, width,
	// height, isTUIClient, ptySubscriptions). These are written on this
	// connection's own goroutine and read from other goroutines (PTY exit
	// callbacks, size recalculation, command routing). Lock ordering: readers
	// that also hold d.clientsMu always take d.clientsMu first, then cs.mu; no
	// path takes cs.mu then d.clientsMu.
	mu        sync.Mutex
	sessionID string // Session they're attached to
	// sessionName is the name of the session sessionID names. The leave
	// event carries it, and a session killed under its clients is already
	// gone from the manager when they leave it, so the name cannot be
	// looked up by ID then. onSessionRenamed keeps it current.
	sessionName string
	// ptySubscriptions holds, for each PTY this client streams, the
	// subscriber its stream goroutine owns. The entry is nil from the moment
	// the subscribe handler claims the PTY until it has the subscriber. A
	// stream goroutine that ends clears the entry only while it still names
	// that goroutine's subscriber, so a goroutine outliving a quick
	// unsubscribe and subscribe leaves the new stream's entry alone.
	ptySubscriptions map[string]*ptySubscriber
	// ptyResume is where each PTY's stream had got to when this client last
	// unsubscribed, so hiding and showing a pane resumes rather than replays.
	// It lives on the connection because that is what owns its lifetime: the
	// positions go away with the client instead of accumulating on the PTY.
	ptyResume map[string]int64

	// Event stream state (JSON verb protocol). eventSub is the hub subscription
	// once this connection has issued a subscribe verb; streaming guards against a
	// second subscribe on the same connection; pendingStream hands the fresh
	// subscription from the subscribe handler to the dispatch loop, which starts
	// the streamer only after the ack response has been written.
	eventSub      *eventSub
	pendingStream *eventSub
	streaming     bool

	// listingPush says the client's hello set ListingPush: it reads
	// MsgSessionsChanged. Guarded by mu. See daemon_listing_push.go.
	listingPush bool
	// paneMarks says the client's hello set PaneMarks: it reads MsgPaneMark.
	// Guarded by mu. See pane_marks.go.
	paneMarks bool
	// goodbye says the client's hello set Goodbye: it reads MsgGoodbye.
	// Guarded by mu. See daemon_goodbye.go.
	goodbye bool
	// tmlSurfaces says the client's hello set TMLSurfaces: it draws TML
	// surfaces and reads MsgTMLSurface. Guarded by mu. See tml_surface.go.
	tmlSurfaces bool
	// pluginAsks says the client's hello set PluginApprovals: it reads
	// MsgPluginApprovals. Guarded by mu. See plugin_approval.go.
	pluginAsks bool
	// prompts says the client's hello set Prompts: it shows prompts in its
	// palette and reads MsgPrompt. Guarded by mu. See prompt.go.
	prompts bool
	// promptShown is the id of the prompt this client was sent the open of
	// and not yet the close. A detach clears it. Guarded by mu. See
	// pushPrompt.
	promptShown string
	// tmlOut holds the TML pushes not yet written to this client: one per
	// surface, the newest. See tml_surface.go.
	tmlOut tmlOutbox
	// isTUIClient indicates this is a full TUI client (vs a control client)
	// TUI clients can receive and execute remote commands
	isTUIClient bool
	// daemonActions says the client's hello offered DaemonActions. Read
	// under mu. See daemon_actions.go.
	daemonActions bool
	// intents runs this client's action intents in order, off its read loop
	// (runIntent), started by intentOnce.
	intents    chan func()
	intentOnce sync.Once
	// scrollOps says the client's hello offered ScrollColumnOps: its pushes
	// do not move the scrolling columns. Read under mu. See
	// scroll_columns.go.
	scrollOps bool
	// holdOptions says the client's hello offered HoldOptions: it applies a
	// set_config with ConfigNoSave without saving it. Guarded by mu.
	holdOptions bool
	// machine is the host name the client's hello gave, a label for the
	// leftover hint, and kind its ClientKind. Guarded by mu. See
	// Daemon.clientLabel.
	machine string
	kind    string
	// lastActivity is when the person at this client last gave input, from
	// MsgClientActivity. Guarded by mu.
	lastActivity time.Time
	// lastInput is when this client last sent a key to a pane, in unix
	// nanoseconds. An atomic, since it is written on every keystroke. The
	// push notifier reads it to tell whether the person is at the desk.
	lastInput atomic.Int64
	// attachSeq orders the clients by when they attached, for the latest
	// policy when no client has had input. Guarded by mu.
	attachSeq uint64
	// repliedSession is the session whose attach reply this client was sent,
	// "" while an attach is on its way or the client is detached. Only a
	// client fully attached is detached by another: one that has not read
	// its reply would read the notice as the answer. See detach_client.go.
	repliedSession string
	// agentRefused says this connection's ssh agent socket was refused and
	// the refusal logged, so it is not logged again. See ssh_agent_follow.go.
	agentRefused atomic.Bool
	// forwardedHook is set while an agent-hook-event call from a hook
	// forwarder runs (see verb_agent_hook.go). Such a caller closes its
	// sending half once its call is sent, so an EOF on the connection does
	// not mean it left; its process ending does.
	forwardedHook atomic.Bool
	// displayRefused is agentRefused for the display the client sent. See
	// display_follow.go.
	displayRefused atomic.Bool
	// viewOnly says the client's attach marked it as sending no input. Under
	// largest and latest it does not count toward the session's size.
	// Guarded by mu.
	viewOnly bool
	// upgradeDialog says the client's attach marked it as one that shows a
	// live upgrade's dialog and answers it only with a key the person
	// pressed. Guarded by mu. See upgrade_confirm.go.
	upgradeDialog bool
	// pluginDialog says the attach marked the client as one that shows a
	// plugin change's dialog the same way. Guarded by mu. See
	// plugin_confirm.go.
	pluginDialog bool
	// passive is a pane viewer without a full renderer command executor.
	// It does not size the session, but may write to its subscribed PTY. Guarded by mu.
	passive bool

	// verbCall is the JSON verb this connection is running, so a live
	// upgrade can answer it before closing the connection. See
	// handoff_clients.go.
	verbCall inflightVerb

	// takeover, when a verb sets it, runs after that verb's reply line has been
	// written and owns the connection from then on; the JSON loop returns
	// when it does. open-host-connection sets it to relay the connection to
	// another machine's daemon.
	takeover func(br *bufio.Reader)
	// abandon, when set with takeover, undoes what the verb prepared for the
	// takeover when the reply could not be written and the takeover will not
	// run, such as a TCP connection port-connect dialed.
	abandon func()

	// replyFailed, when a verb sets it, runs if writing that verb's reply
	// fails, which is how a call that waited learns its caller is gone.
	// ask-human sets it so an answer is mailed rather than lost. It is
	// cleared after every reply.
	replyFailed func()

	// viaLink says this connection was accepted on the link socket, which
	// only the proxy on this machine dials, for a stream that came in over a
	// hub's link. It is a fact about the connection, not a claim in any
	// message: whatever arrives on it was written on another machine, and
	// the mailbox marks what it stores from it as such.
	viaLink bool

	// linkHuman says this connection was accepted on the link-human socket:
	// it came over a hub's link, and the hub vouched that the process that
	// opened it on the hub's machine is not inside one of the hub's panes. It
	// implies viaLink. See human_origin.go.
	linkHuman bool

	// linkPeer is the machine a link connection came from, as the link-peer
	// handshake named it; empty when it named none. linkPeerSet says the
	// handshake ran, linkPinned that the name was pinned on this machine with
	// stdio-proxy --as, and linkServed that something other than the
	// handshake has run, after which the peer can no longer be named. All
	// four are guarded by mu. See link_policy.go.
	linkPeer    string
	linkPeerSet bool
	linkPinned  bool
	// linkAgentSock is the agent socket stdio-proxy reported in the
	// link-peer handshake, "" when the link forwards none.
	linkAgentSock string
	linkServed    bool
	// linkCloseToken is the token the link-peer reply gave stdio-proxy for
	// this connection. The proxy sends it back on a connection of its own,
	// as link-peer's closes, when the far side closed the stream on purpose,
	// and linkClosedOnPurpose records that. A stream that ends without it
	// ended because the link dropped. Guarded by mu. See paneStream.close.
	linkCloseToken      string
	linkClosedOnPurpose bool

	// peerPID is the pid of the process on the other end, as the kernel
	// recorded it at connect time, or 0 where the platform does not say. For
	// a link connection it is the pid of this machine's stdio-proxy.
	peerPID int
	// peerUID is the uid of that process, and peerUIDOK says the kernel gave
	// it. Read at accept. The display follow takes a display only from a
	// client of this daemon's own uid. See display_follow.go.
	peerUID   int
	peerUIDOK bool
	// fromPane caches paneOrigin for peerPID, computed the first time a call
	// needs it. See mayActAsHuman.
	fromPaneOnce sync.Once
	fromPane     bool
	// placedIn and placedWhy cache placeClient: the session
	// whose pane shows this client, by ID, and which test said so. Guarded by
	// mu. See nested_attach.go.
	placedIn  string
	placedWhy string
	// fromPaneWhy is the paneOrigin reason for fromPane.
	fromPaneWhy string
	// peerStart is when the process peerPID named started, read at accept,
	// and peerStartOK whether it could be read. Together with peerPID they
	// pin one process: a pid reused after that process exits has another
	// start time (peerChanged).
	peerStart   uint64
	peerStartOK bool
	// peerEnv is the peer's environment, read once at accept (pinPeer)
	// for paneOrigin and the plugin token. peerEnvOK is false when it
	// could not be read.
	peerEnv   procinfo.Env
	peerEnvOK bool
	// paneOnly marks a call a pane on another machine sent through its report
	// channel (hosted_calls.go). It is a pane by construction, whatever the
	// pid says, so it can never act as the person.
	paneOnly bool
	// scope is what restrict-connection narrowed this connection to, nil for
	// a connection that never called it. It only ever narrows. See
	// conn_scope.go.
	scope atomic.Pointer[connScope]
	// paneBound is the pane this connection presented the token of with
	// pane-grants, nil when it presented none. panePlaced caches the pane the
	// kernel placed the caller in, once it named one. paneView is the pane
	// and grants the last checked call ran under, which the event stream is
	// filtered by. See pane_grants.go.
	paneBound  atomic.Pointer[string]
	panePlaced atomic.Pointer[string]
	paneView   atomic.Pointer[paneAuth]
	// outsideKey caches the TML owner key of a caller in no pane that is a
	// herdr plugin or a daemon hook, once found. Only a found key is kept,
	// and it is used only while the process that connected is still the
	// same one (peerChanged). See tmlKeyOf.
	outsideKey atomic.Pointer[string]
	// pluginBound is the native plugin this connection presented the
	// token of with pane-grants, nil when it presented none. See
	// plugin_token.go.
	pluginBound atomic.Pointer[string]
	// hostedEnded, on a paneOnly call, is closed when the report channel the
	// call came on ends. A wait-for stops on it, so a wait does not outlive
	// the channel that would carry its answer. nil means it never ends.
	hostedEnded <-chan struct{}
	// hostedWindow, on a paneOnly call, is the window of the pane on another
	// machine the call is run as (runHostedCall). Its reports are the pane's
	// own.
	hostedWindow string

	// attached says the attach reply has been written to this connection, and
	// it is what broadcastToSession requires before it will send anything.
	//
	// sessionID is set at the top of handleAttach, because everything that
	// measures the session (the client count, the effective size, the chrome
	// reserve) has to include the joining client from that moment. But a
	// client is not ready to be spoken to until it has been told it is
	// attached: it is still inside its attach call reading the one reply it
	// asked for, with no read loop yet, so an unsolicited message arriving
	// first is read as that reply and fails the attach.
	//
	// The window between the two is short and was harmless for as long as
	// nothing broadcast into it. It is not the sort of thing to leave resting
	// on that.
	attached bool

	// missedStateSync says a state sync was broadcast to this client's session
	// while the client was in that window, so the broadcast skipped it. The
	// attach handler reads it after the reply and sends the current state when
	// it is set. Guarded by mu, and cleared at the top of every attach.
	//
	// A change that reaches the client by broadcast does not set it. The
	// handler used to compare the state before and after the reply instead,
	// and that also counted every change made after the reply, which the
	// client was already being sent: a peer pushing the moment the attach
	// returned had its first pushes sent to this client twice, and the second
	// copy went outside the broadcast order and could arrive ahead of the
	// pushes before it.
	missedStateSync bool

	// humanNonce is the secret handed to this client in its attach reply, and
	// replaced on every attach. A mail reply signed with it, from=human, is
	// stored as verified_human; see verifyHumanNonce. Guarded by mu.
	humanNonce string

	// presenceNonce is the secret attach-presence handed this connection,
	// "" when it has not called it, and presenceSession the session it is
	// for, by ID, "" for every session. A presence counts as the person for
	// the nonce checks only: it is not attached, so it does not size a
	// session, focus or view a pane, or receive broadcasts. It ends with the
	// connection. Both guarded by mu. See verb_presence.go.
	presenceNonce   string
	presenceSession string

	// hostFocus is what this client last said about its host terminal's
	// focus: focusUnknown until it says anything. Guarded by mu. See
	// client_focus.go.
	hostFocus hostFocus

	// Client terminal dimensions (for multi-client size calculation)
	width  int
	height int
	// reserve is the chrome this client draws around the panes. The session's
	// reserve is the largest any of its clients asks for, so that the box the
	// panes are partitioned into is the same on every client. See
	// LayoutReserve.
	reserve LayoutReserve

	// Client's terminal graphics capabilities (pixel dimensions, etc.)
	// Used to set proper PTY pixel sizes for tools like kitty icat
	pixelWidth    int
	pixelHeight   int
	cellWidth     int
	cellHeight    int
	kittyGraphics bool
	sixelGraphics bool
	// symbolImages says the client draws images as block glyphs on a
	// terminal without graphics. See HelloPayload.SymbolImages.
	symbolImages bool
	// kittyAnimation is HelloPayload.KittyAnimation.
	kittyAnimation bool
	terminalName   string
}

// DaemonConfig holds configuration for starting the daemon.
type DaemonConfig struct {
	Version    string
	SocketPath string
	// HandoffArgs is the command line, after the program, that runs this
	// daemon again adopting the panes a handoff wrote to the descriptor
	// manifestFD. The tuios binary sets it. A daemon run inside another
	// program leaves it nil, and refuses to hand off. See handoff.go.
	HandoffArgs func(manifestFD int) []string
	// SharedProcess says the daemon runs in a process that also runs other
	// code which starts processes of its own: the in-process test backend.
	// The daemon then places a caller by the processes it recorded starting
	// (pane shells, hosted panes, hooks), and not by the daemon's own pid,
	// which is the host's. It writes no pid file, so kill-server cannot
	// signal the host. A program that embeds the daemon as its server
	// (tuios-web, the ssh server) leaves it false. See spawn_trust.go.
	SharedProcess bool
	// Foreground is true for `tuios daemon`, which owns a terminal. A foreground
	// daemon echoes its log to stderr; a background one does not, because its
	// stderr belongs to the process that spawned it.
	Foreground bool
	// LogFile is the file the daemon appends its log to. Empty, the default,
	// means DefaultDaemonLogPath.
	LogFile string
	// DisableAutoRestore skips restoring saved sessions on daemon start.
	DisableAutoRestore bool
	// ScrollbackLines is how many lines of history every pane the daemon makes
	// keeps, from appearance.scrollback_lines. Zero means the default. A pane
	// takes it when it is made and keeps it, so a change applies to panes made
	// after the daemon next reads its config.
	ScrollbackLines int
	// ScrollbackDropOnClear lets ED 3, which clear sends, drop a pane's
	// history, from appearance.scrollback_keep_on_clear = false. The zero
	// value keeps it, the default. See internal/scrollclear.
	ScrollbackDropOnClear bool
	// NewWindowInheritCwd starts a new window in the focused pane's working
	// directory, from appearance.new_window_inherit_cwd. The daemon is the side
	// that spawns the shell, so it is the side that has to know.
	NewWindowInheritCwd bool
	// PreferredShell is appearance.preferred_shell: the shell a pane runs when
	// the client that made its session named none. Empty falls back to $SHELL
	// and then the platform default, the same order a standalone pane uses.
	PreferredShell string
	// ShellIntegration is [shell] integration: auto or off.
	ShellIntegration string
	// ShellLogin is [shell] login: new panes start a login shell.
	ShellLogin bool
	// HerdrProtocol is [agents] herdr_protocol: which panes are told about
	// the herdr protocol socket. See Manager.HerdrEnv.
	HerdrProtocol string
	// Askpass is [agents] askpass: whether panes get tuios's SSH_ASKPASS.
	// See Manager.AskpassEnv.
	Askpass string
	// ACPVersion is [agents] acp_version. See Daemon.acpVersion.
	ACPVersion int
	// StayOnEmptyWorkspace is workspaces.return_when_empty turned off: the
	// session stays on a workspace that loses its last pane. The zero value
	// is the default, which returns. See empty_workspace.go.
	StayOnEmptyWorkspace bool
	// PasteBufferLimit and PasteBufferMaxBytes are [paste_buffers]: how many
	// paste buffers the daemon keeps and how many bytes they hold together.
	// Zero takes the default, so a daemon made from a hand-built config keeps
	// buffers. PasteBuffersOff is limit = 0 in the file. See verb_buffers.go.
	PasteBufferLimit    int
	PasteBufferMaxBytes int
	PasteBuffersOff     bool
	// DragAndDrop is [panes] drag_and_drop: the daemon records what a pane's
	// program says about drag and drop and answers its query only when on.
	// See dnd_registration.go.
	DragAndDrop bool
	// WorktreePath is [worktree] path: the template the worktrees new-worktree
	// and fan make are placed by. Empty is the default layout. See
	// worktree.PathFor.
	WorktreePath string
	// WorktreeSetup and WorktreeSetupAsync are [worktree] setup and
	// setup_async: the command every new worktree runs before its agent, and
	// whether the agent waits for it. See verb_worktree_setup.go.
	WorktreeSetup      string
	WorktreeSetupAsync bool
	// AgentStallTimeout overrides how long a pane may report working with no
	// output before the stall heuristic demotes it to idle. Zero uses the
	// default; a negative value disables the heuristic.
	AgentStallTimeout time.Duration
	// CleanupEvery, PRPollEvery, SubagentFade and TransferKeep are the
	// [daemon] timings of the same names. Zero or less uses the default.
	CleanupEvery time.Duration
	PRPollEvery  time.Duration
	SubagentFade time.Duration
	TransferKeep time.Duration
	// DispatchReady is how long a dispatched task waits for its agent to be
	// ready, at most 600 seconds. Zero uses start-agent's own wait.
	DispatchReady time.Duration
	// SaveEvery, ExecTimeout, AskWait, UndoWindow, DropKeepAge,
	// DropKeepBytes, HostHeartbeat, HostHeartbeatTimeout and HostCallTimeout
	// are the options of the same names. Zero or less uses the default.
	SaveEvery            time.Duration
	ExecTimeout          time.Duration
	AskWait              time.Duration
	UndoWindow           time.Duration
	DropKeepAge          time.Duration
	DropKeepBytes        int64
	HostHeartbeat        time.Duration
	HostHeartbeatTimeout time.Duration
	HostCallTimeout      time.Duration
	// AgentSilentAfter is [agents] silent_after. Zero means
	// config.DefaultSilentAfter and a negative value turns it off.
	AgentSilentAfter time.Duration
	// AgentAutoDetect toggles the foreground-process agent auto-detector. Nil
	// means enabled. A non-nil false disables it.
	AgentAutoDetect *bool
	// AgentDetectInterval overrides the auto-detector's poll interval. Zero
	// uses the default; a negative value disables auto-detection.
	AgentDetectInterval time.Duration
	// AgentBinaries are extra binary names to treat as agents, merged with the
	// built-in defaults. It also picks up the TUIOS_AGENT_BINARIES environment
	// override (comma-separated).
	AgentBinaries []string
	// ResumeAgents is daemon.resume_agents: what a restore does with the agent
	// conversations its panes were running. "ask" and anything unrecognised,
	// including empty, opens a resume item in the Inbox for each; "auto" types
	// the resume command into each restored shell; "off" does neither. See
	// agent_resume.go.
	ResumeAgents string
	// ResumePrograms is daemon.resume_programs: each local pane's first
	// process gets an OSC 7577 token, and a restore offers what a program
	// reported, as ResumeAgents says. The zero value is off; a real starter
	// fills it through DaemonConfigFromUser. See program_resume.go.
	ResumePrograms bool
	// History is daemon.persist_scrollback and its bounds, resolved: whether
	// each pane's history is saved with its session and shown again when a
	// restart restores it. The zero value saves nothing; a real starter fills
	// it through DaemonConfigFromUser.
	History HistoryPolicy
	// Hosts are the federated peers from the [hosts] config table. Empty, the
	// default, means the daemon holds no links and every federation verb reports
	// an empty table.
	Hosts []federation.Host
	// Hooks is the [hooks] table from the user config. Empty, the default, means
	// the daemon fires no hooks and a detached session runs no commands.
	Hooks map[string]any
	// AgentAlerts is the [notifications.agent] table. The after-agent-state hook
	// is gated by it, exactly as it is in the client.
	AgentAlerts *config.AgentAlertsConfig
	// AgentHookCommand is [notifications.agent].command, the shorthand spelling
	// of an after-agent-state hook.
	AgentHookCommand string
	// ConfigPath is the user config file the daemon follows for changes to the
	// [hosts] table. DaemonConfigFromUser fills it, so every real starter has
	// it and a hand-built config in a test does not.
	ConfigPath string
	// HostDial opens the transport to a host. Nil, the default, runs ssh. A
	// test sets it to reach a second daemon in the same process without an ssh
	// server.
	HostDial federation.Dialer
	// RespondFromShell is [daemon] respond_from_shell: let a caller whose
	// process the kernel names, and which runs outside every pane, answer a
	// prompt with respond without an attach nonce. False, the default, leaves
	// respond to a client attached right now. See verb_respond.go.
	RespondFromShell bool
	// Approvals is the [agents.approvals] table. The zero value is the
	// default: no harness holds a prompt for the Inbox.
	Approvals ApprovalPolicy
	// LinkPolicies is the [hosts] table as the machine a link arrives at reads
	// it: what each machine linked to this one may do here. Nil gives every
	// link the built-in default. See link_policy.go.
	LinkPolicies map[string]config.HostConfig
	// RecapTestPatterns is [agents.recap] test_patterns: the commands an
	// agent-activity recap reads as a test run. Nil means the defaults.
	RecapTestPatterns []string
	// Permissions is [agents.permissions]: what a pane started with no
	// grants of its own may do through tuios. The zero value is mode open,
	// under which such a pane holds admin, what every pane held before
	// grants existed. See pane_grants.go.
	Permissions config.ResolvedPermissions
	// WindowSize is [daemon] window_size: smallest, largest or latest. An
	// empty or unknown value is latest, the default. See window_size.go.
	WindowSize string
	// SingleClient is [daemon] single_client: one client per session, and
	// the newest attach wins. See detach_client.go.
	SingleClient bool
	// Display is [daemon] display: "follow", the default, gives a daemon
	// with no display of its own the display of the session's newest local
	// client. See display_follow.go.
	Display string
	// KeepAwake is [daemon] keep_awake: "on" holds the machine awake while
	// the daemon runs, "agents" while an agent pane on this machine works,
	// and "off", the default, never. See keep_awake.go.
	KeepAwake string
	// SSHAgent is [daemon] ssh_agent: "follow" keeps a link per session to
	// the agent socket of the client that attached or used it last, and
	// gives new panes SSH_AUTH_SOCK naming it. See ssh_agent_follow.go.
	SSHAgent string
	// QueueMax is [agents.queue] max: how many messages one pane's delivery
	// queue holds. Zero means the default. See agent_queue.go.
	QueueMax int
	// MailWakeOff is [agents.mail] wake = false: an agent at rest is not
	// told about its mail by a typed prompt. See mail_wake.go.
	MailWakeOff bool
	// MailArchiveOff is [agents.mail] archive = false: the mail a ring
	// drops is not kept on disk (mail_archive.go).
	MailArchiveOff bool
	// ChildQuestionsToPerson is [agents.mail] questions_to_parent = false:
	// a delegated child's question goes to the person's Inbox at once, and
	// not to its parent agent first. See attention_children.go.
	ChildQuestionsToPerson bool
	// TaskAutoStageOff is [tasks] auto_stage = false: the daemon moves no
	// card on its own. See task_auto.go.
	TaskAutoStageOff bool
	// TaskLifecycleOff keeps an agent's finished card going to done rather
	// than to verify and review: [tasks] auto_stage = false, or [tasks]
	// stages without review. See task_verify.go.
	TaskLifecycleOff bool
	// MachineCap is [tasks] machine_cap: how many agents may work here
	// before placement looks elsewhere. Zero is no cap. See pool_place.go.
	MachineCap int
	// Tasks is [tasks], for the attachment limits. See task_attach.go.
	Tasks config.TasksConfig
	// OpenedCopyKeep is [files] open_copy_keep_days: how long a copy the
	// rail's o made of a far file stays when it is not opened again. Zero
	// keeps them all. See internal/openedcopy.
	OpenedCopyKeep time.Duration
	// Checkpoints is [agents.checkpoints]: whether a pane's work tree is
	// saved when its agent finishes a turn, and how many are kept. The zero
	// value is on with the default keep. See checkpoints.go.
	Checkpoints config.CheckpointsConfig
	// AgentPresets is [agents.presets]: named start-agent params. See
	// agent_presets.go.
	AgentPresets map[string]config.AgentPreset
	// AgentMaxDepth is agents.max_depth: the deepest pane an agent start
	// may make. Zero or less sets no cap. See agent_depth.go.
	AgentMaxDepth int
	// ReplyMarkers is [agents] reply_markers. See reply_markers.go.
	ReplyMarkers bool
	// AgentsOff is [agents] enabled = false: the daemon starts with every
	// agent feature off. See agents_switch.go.
	AgentsOff bool
	// MachineOfferOff is notifications.machine_offer = false. See
	// ssh_offer.go.
	MachineOfferOff bool
	// Notify is the [notify] table: where the Inbox's push notifications go.
	// The zero value has no provider and sends nothing. See daemon_notify.go.
	Notify config.NotifyConfig
	// Plugins is the [plugins] table: the herdr plugins the daemon runs.
	// See plugin_host.go.
	Plugins config.PluginsConfig
}

// NewDaemon creates a new daemon instance.
func NewDaemon(cfg *DaemonConfig) *Daemon {
	// Before anything is started: every process the daemon starts takes its
	// environment from the daemon's. See program_resume.go.
	stripInheritedResumeToken()
	registerHandoffTestVerbs()
	ctx, cancel := context.WithCancel(context.Background())

	d := &Daemon{
		manager:              NewManager(),
		instance:             uuid.NewString(),
		ctx:                  ctx,
		cancel:               cancel,
		clients:              make(map[string]*connState),
		pendingRequests:      make(map[string]*pendingRequest),
		events:               newEventHub(),
		agents:               newAgentBus(),
		version:              cfg.Version,
		selfPID:              os.Getpid(),
		sharedProcess:        cfg.SharedProcess,
		disableAutoRestore:   cfg.DisableAutoRestore,
		foreground:           cfg.Foreground,
		logFile:              cfg.LogFile,
		agentStallTimeout:    resolveAgentStallTimeout(cfg.AgentStallTimeout),
		cleanupEvery:         positiveOr(cfg.CleanupEvery, defaultCleanupEvery),
		prPollEvery:          positiveOr(cfg.PRPollEvery, prPollInterval),
		dispatchReady:        min(max(cfg.DispatchReady, 0), dispatchReadyMax),
		execTimeout:          positiveOr(cfg.ExecTimeout, execDefaultTimeout),
		askWait:              min(positiveOr(cfg.AskWait, defaultAskWait), MaxAskWait),
		dropKeepAge:          positiveOr(cfg.DropKeepAge, dropKeepAge),
		dropKeepBytes:        cmp.Or(max(cfg.DropKeepBytes, 0), dropKeepBytes),
		hostHeartbeat:        cfg.HostHeartbeat,
		hostHeartbeatTimeout: cfg.HostHeartbeatTimeout,
		hostCallTimeout:      cfg.HostCallTimeout,
		agentMatcher:         newAgentMatcher(resolveAgentBinaries(cfg.AgentBinaries)),
		respondFromShell:     cfg.RespondFromShell,
		resumeAgents:         resolveResumeMode(cfg.ResumeAgents),
		windowSize:           windowSizePolicy(cfg.WindowSize),
		handoffArgs:          cfg.HandoffArgs,
	}
	d.singleClient.Store(cfg.SingleClient)
	d.SetSSHAgent(cfg.SSHAgent)
	displaySource := d.displayVars
	d.manager.displaySource.Store(&displaySource)
	cellSource := d.newPaneCellSize
	d.manager.cellSource.Store(&cellSource)
	d.SetDisplay(cfg.Display)
	d.attention = newAttentionStore(d.events.publish, d.events.currentSeq)
	d.awake = newAwakeKeeper(d.workingAgents, d.events.publish)
	d.awake.setMode(cfg.KeepAwake)
	d.SetApprovalPolicy(cfg.Approvals)
	d.activity = newActivityStore(d.events.publish)
	d.SetRecapTestPatterns(cfg.RecapTestPatterns)
	d.SetLinkPolicies(cfg.LinkPolicies)
	d.manager.SetPanePermissions(cfg.Permissions)
	d.SetQueueMax(cfg.QueueMax)
	// Stored, not set: the wake latches are made below.
	d.silent.ns.Store(int64(resolveSilentAfter(cfg.AgentSilentAfter)))
	d.SetMailWake(!cfg.MailWakeOff)
	d.SetMailArchive(!cfg.MailArchiveOff)
	d.SetChildQuestionsToParent(!cfg.ChildQuestionsToPerson)
	d.taskAutoOff.Store(cfg.TaskAutoStageOff)
	d.lifecycleOff.Store(cfg.TaskLifecycleOff)
	d.machineCap.Store(int64(max(cfg.MachineCap, 0)))
	d.setAttachLimits(cfg.Tasks)
	d.openedKeep = cfg.OpenedCopyKeep
	d.SetCheckpoints(cfg.Checkpoints)
	d.SetAgentPresets(cfg.AgentPresets)
	d.setAgentMaxDepth(cfg.AgentMaxDepth)
	d.replyMarkers.Store(cfg.ReplyMarkers)
	d.outbox = newHostOutbox(d)
	// The socket path is read through a closure rather than copied, because the
	// line below may still change it and the stash root is derived from it.
	d.stash = newStashStore(func() string { return d.manager.SocketPath() })
	d.transfers = newTransferManager(d, positiveOr(cfg.TransferKeep, transferKeepDone))
	d.manager.SetSubagentFade(positiveOr(cfg.SubagentFade, defaultSubagentFade))
	d.manager.SetSaveEvery(positiveOr(cfg.SaveEvery, resurrectionInterval))
	d.attention.undoWindow = positiveOr(cfg.UndoWindow, attentionUndoWindow)
	d.pastes = newPasteStore(func() string { return d.manager.SocketPath() })
	d.buffers = pastebuf.New(cfg.pasteBufferLimit(), cfg.PasteBufferMaxBytes)
	d.manager.SetScrollbackLines(cfg.ScrollbackLines)
	scrollclear.SetKeep(!cfg.ScrollbackDropOnClear)
	d.manager.SetHistoryPolicy(cfg.History)
	d.manager.SetNewWindowInheritCwd(cfg.NewWindowInheritCwd)
	d.manager.SetPreferredShell(cfg.PreferredShell)
	d.manager.SetShellIntegration(cfg.ShellIntegration)
	d.manager.SetShellLogin(cfg.ShellLogin)
	d.manager.SetHerdrProtocol(cfg.HerdrProtocol)
	d.manager.SetAskpass(cfg.Askpass)
	d.acpVersion.Store(int32(cfg.ACPVersion))
	d.manager.SetReturnWhenEmpty(!cfg.StayOnEmptyWorkspace)
	d.manager.SetDragAndDrop(cfg.DragAndDrop)
	d.manager.SetProgramResume(cfg.ResumePrograms)
	d.SetWorktreePath(cfg.WorktreePath)
	d.setups.setConfig(cfg.WorktreeSetup, cfg.WorktreeSetupAsync)
	d.agentDetectInterval = resolveAgentDetectInterval(cfg.AgentAutoDetect, cfg.AgentDetectInterval)
	d.agentsOff.Store(cfg.AgentsOff)
	d.machineOfferOff.Store(cfg.MachineOfferOff)
	d.wakes.init()
	d.loadHooks(cfg)
	d.notify = newPushNotifier(d, cfg.Notify)

	// The watcher opens on the first transcript join, not here: it is an
	// inotify instance on Linux, and a daemon that is built and never run,
	// as the tests build them, would hold it for nothing.
	d.transcriptWatcher = &lazyTranscriptWatcher{}

	if cfg.SocketPath != "" {
		d.manager.SetSocketPath(cfg.SocketPath)
	}

	// Wire session lifecycle to the event hub: every session created through the
	// manager gets an event sink that publishes to the hub, and creation/deletion
	// raise session lifecycle events.
	d.manager.SetSessionHooks(d.onSessionCreated, d.onSessionDeleted)
	d.manager.SetRenameHook(d.onSessionRenamed)

	d.configPath = cfg.ConfigPath
	d.plugins = newPluginHost(d, cfg.Plugins)
	d.hostDial = cfg.HostDial
	d.fleet = newHostFleet(d)
	d.setupFederation(cfg.Hosts)

	return d
}

// setupFederation builds the host table and the link manager. Nothing is dialed
// here; Start launches the supervisors.
//
// The manager is built even with no hosts configured, which is the default. It
// costs a struct and no goroutine, and it is what lets a host added later reach
// a running daemon: a nil manager would have to be built from the config
// reload, and the verbs read the pointer without a lock.
func (d *Daemon) setupFederation(hosts []federation.Host) {
	table, problems := federation.NewTable(hosts)
	for _, p := range problems {
		d.federationProblems = append(d.federationProblems, p.Error())
		log.Printf("[FEDERATION] %v", p)
	}
	dial := d.hostDial
	if dial == nil {
		// TUIOS_SSH names the ssh program to run. It exists for a machine where
		// ssh is not on the daemon's PATH, and it is what lets the link layer be
		// exercised end to end without an ssh server.
		dial = federation.SSHDialerEnv(os.Getenv("TUIOS_SSH"), d.linkSSHEnv)
	}
	d.federation = federation.New(table, federation.Options{
		Dial:            dial,
		ClientName:      "tuios-daemon",
		ClientVersion:   d.version,
		VerbProtocol:    VerbProtocolVersion,
		MinVerbProtocol: MinVerbProtocolVersion,
		// The name every host this one links to resolves its policy for this
		// machine from. See link_policy.go.
		Self: linkSelfName(d.hostedPaneHostName()),
		Log: func(format string, args ...any) {
			log.Printf("[FEDERATION] "+format, args...)
		},
		OnStatus:         d.fleet.onStatus,
		OnMailHeld:       d.onMailHeld,
		Heartbeat:        d.hostHeartbeat,
		HeartbeatTimeout: d.hostHeartbeatTimeout,
		CallTimeout:      d.hostCallTimeout,
	})
}

// onSessionCreated installs a session's event and state sinks and publishes a
// session-created event. It runs on the manager's create hook.
func (d *Daemon) onSessionCreated(s *Session) {
	// A new or restored session's panes start with the link, so it has to
	// point somewhere from the start. See ssh_agent_follow.go.
	d.agentEnsureSession(s.ID)
	s.setIdleWakes(&d.wakes)
	s.setSSHOfferProbe(d.sshOfferFor)
	d.wakes.sessionsChanged()
	name := s.Name()
	// Every daemon-side mutation reaches the attached clients from here, so a
	// change the daemon made itself shows up in a live TUI without the verb that
	// made it knowing a client exists. Source is empty because the daemon, not a
	// client, is the origin: every attached client needs to hear it.
	sessionID := s.ID
	if d.transcriptWatcher != nil {
		s.SetTranscriptWatcher(d.transcriptWatcher)
	}
	// The links a window on another machine is opened over. The nil check is
	// not defensive noise: d.federation is a typed pointer, and handing a nil
	// one to an interface parameter makes an interface that is not nil and
	// panics on first use, so the session would think it had links.
	if d.federation != nil {
		s.SetFederation(d.federation)
	}
	// A window opened on another machine gets a report channel, so an agent
	// in it can report its state and read its mail. See hosted_calls.go.
	s.SetRemotePaneHook(func(windowID string, p *remotePane) {
		if d.ctx.Err() != nil {
			return
		}
		d.goTracked(func() {
			d.serveHostedCalls(s, windowID, p)
		})
	})
	s.SetStateSink(func(state *SessionState) {
		d.broadcastStateSync(sessionID, state, "update", "")
	})
	s.SetHostShownProbe(func() bool { return d.sessionShown(sessionID) })
	s.SetTaskAutoProbe(func() bool { return !d.taskAutoOff.Load() })
	// A dispatched card's outcome counts in the state change that ends it
	// (task_move.go). It runs under the session's state lock: the store's
	// own lock is taken inside it, and the event goes off the lock.
	s.SetTaskOutcomeSink(func(board string, finished bool) {
		if d.dispatch.noteOutcome(board, finished) {
			LogBasic("Task dispatch stopped on board %s: %s", board, dispatchStopFailures)
			go d.publishDispatch("stopped", dispatchStopFailures)
		}
	})
	// A pane's first output or bell since its subscriptions changed. See
	// pane_marks.go.
	s.SetPaneMarkSink(func(ptyID, windowID string, mark uint32) {
		d.goTracked(func() { d.sendPaneMark(sessionID, ptyID, windowID, mark) })
	})
	s.SetEventSink(func(ev SessionEvent) {
		// Read per event, not once at creation: a rename changes it, and
		// every record made from here must carry the name the session has now.
		name := s.Name()
		// A pane's own output is the signal that its agent quit: when the agent
		// leaves the foreground the shell prompt returns as output, so probe that
		// pane and clear an auto-detected glyph at once rather than waiting for the
		// next detection poll. Throttled per PTY so a busy pane pays no cost.
		if ev.Type == EventWindowClosed {
			d.paneCreators.Delete(ev.Window)
			forgetMovedWindow(ev.Window)
		}
		if ev.Type == EventWindowCreated && ev.PTYID != "" {
			// The pane's process starts before its window is in the state,
			// so a program that reports at once is parsed while there is no
			// window to put the records on. Apply them now. Off the state
			// lock, which is held while this event is raised.
			ptyID := ev.PTYID
			d.goTracked(func() { s.replayProgramStatus(ptyID) })
		}
		if ev.Type == eventProgramStatus {
			if s.applyProgramStatus(ev.Window, ev.PTYID, !d.agentsOff.Load(), d.agentMatcher.isHarnessID) {
				// The program let go of the pane. What is true of it now
				// comes from a fresh look: the foreground detector, then the
				// screen tier.
				if d.agentDetectInterval > 0 {
					s.scanAgentDetection(d.foregroundResolver(s), d.agentMatcher.identifyKept, nil)
				}
				if reg := d.agentMatcher.registry; reg != nil {
					s.scanPaneForAgent(ev.PTYID, reg)
				}
			}
			return
		}
		if ev.Type == EventOutput && d.agentsOff.Load() {
			// The agent features are off: the pane's directory is still
			// followed, and nothing on it is read for an agent. A report the
			// emulator parked is dropped, so an old one cannot apply when the
			// features come back on.
			if pty := s.GetPTY(ev.PTYID); pty != nil {
				pty.takeAgentProgress()
				pty.takeAgentNotify()
				s.noteCwdOnOutput(pty)
				pty.remoteForeground()
			}
		} else if ev.Type == EventOutput {
			if pty := s.GetPTY(ev.PTYID); pty != nil {
				// An OSC 9;4 the emulator parked while writing these same bytes. It
				// is applied before the probe and is not throttled: the sequence
				// only arrives when the harness has something to say, and it is a
				// better answer than anything the probe can work out.
				// Not once the pane has spoken OSC 7501: a mapped progress
				// report would wipe out the kind and message of the program's
				// own report. That holds until the next full reset.
				if state, ok := pty.takeAgentProgress(); ok && !pty.ProgramStatusSeen() {
					s.applyPaneProgress(ev.PTYID, ev.Window, state, d.agentMatcher.registry)
				}
				// A desktop notification the emulator parked while writing these
				// bytes, on the same terms: the harness speaking about itself.
				if n, ok := pty.takeAgentNotify(); ok {
					s.applyAgentNotify(ev.PTYID, n, d.agentMatcher.registry)
				}
				// Where the pane is.
				//
				// A shell that does not announce over OSC 7 tells nobody when
				// it changes directory, and a pane on another machine has no
				// process here to read either. The only hint is that the pane
				// printed something, which is what a prompt after a cd is.
				//
				// So the look is made here. It is paced to once a second, with
				// one more look after the pane goes quiet, and only made for a
				// pane whose bytes are arriving, so a session sitting idle pays
				// nothing. See pane_cwd_check.go.
				s.noteCwdOnOutput(pty)
				// And what it is running, on the same terms and its own
				// slower clock. A pane that has just written is a pane where
				// something may have started or finished.
				pty.remoteForeground()
				if d.agentDetectInterval > 0 && pty.probeAgentExitDue(time.Now().UnixNano()) {
					s.reconcileAgentOnOutput(ev.PTYID, d.foregroundResolver(s), d.agentMatcher.identifyDetail)
				}
				// The screen tier. Throttled like the probe, and armed to run once
				// more after the pane goes quiet: a harness waiting on a human
				// paints the prompt in its last chunk and then says nothing at
				// all, so the scan the throttle swallowed is the only one that
				// would have seen it.
				reg := d.agentMatcher.registry
				if reg != nil {
					ptyID := ev.PTYID
					// The transcript read goes first so the screen gets the last
					// word in a single pass: the file can only say working or
					// done, and a rule that can see a prompt on the pane right
					// now must be able to write over that. Running them the
					// other way round would let a read of a file the agent wrote
					// a moment ago undo a blocker the screen just matched.
					// Installed on first use, not at construction: the registry
					// belongs to the daemon and a PTY is built before the daemon
					// wires this sink. Guarded so a flooding pane does not build
					// an identical closure again on every chunk just to store it;
					// the matcher is fixed for the daemon's life, so the first
					// one stays correct.
					if !pty.hasScreenLook() {
						pty.setScreenLook(func() {
							// The output event can run before the emulator
							// has parsed its bytes, so a notification sent in
							// a pane's last chunk is picked up here, on the
							// settle look, rather than waiting for output
							// that may never come.
							if n, ok := pty.takeAgentNotify(); ok {
								s.applyAgentNotify(ptyID, n, reg)
							}
							s.readTranscriptOnOutput(ptyID)
							s.scanPaneForAgent(ptyID, reg)
						})
					}
					if pty.screenScanDue(time.Now().UnixNano()) {
						pty.runScreenLook()
					}
					pty.armScreenSettle()
				}
			}
		}
		// A transcript growing is news for the subscribers who read the
		// conversation, and for nothing else here.
		if ev.Type == EventTranscript {
			if !d.agentsOff.Load() {
				d.events.publish(streamEvent{Type: EventTranscript, Session: name, Window: ev.Window, Cursor: ev.Cursor})
			}
			return
		}
		// A pane seen, or a new kind or message on a pane whose state did not
		// change, is news for the Inbox only: it is not a stream event and
		// raises no hook.
		// An approval line is marked against the pane's fixed root, from the
		// folder the pane runs in now. Both take no session lock: this sink
		// runs under the state lock. They read the file system, so only a
		// pane that waits on an approval pays for it.
		if (ev.Type == EventAgentState || ev.Type == eventAttentionDetail) && ev.hookKind == "approval" {
			ev.hookRoot = s.windowApprovalRoot(ev.hookWorktree, ev.Window, ev.hookAgentSession)
			ev.hookRunDir = resolvedRunDir(s.paneRunDir(ev.PTYID))
		}
		// An ended conversation goes on the list, off this path, since the
		// list is saved to disk.
		if ev.Type == eventConversationEnded {
			if !d.agentsOff.Load() {
				go d.conversations.add(*ev.conversation)
			}
			return
		}
		// A new layout is news for the stream only: no hook, Inbox, queue or
		// activity ring reads it, and it fires on every step of a drag.
		if ev.Type == EventLayoutChanged {
			d.events.publish(streamEvent{Type: EventLayoutChanged, Session: name, Workspace: ev.Workspace})
			return
		}
		if ev.Type == eventCompletionSeen || ev.Type == eventAttentionDetail || ev.Type == eventPaneFocused {
			d.attention.noteSessionEvent(name, ev)
			if ev.Type == eventCompletionSeen {
				d.events.publish(streamEvent{Type: EventAgentSeen, Session: name, Window: ev.Window, Action: "seen"})
			}
			return
		}
		if ev.Type == eventCompletionUnseen {
			d.events.publish(streamEvent{Type: EventAgentSeen, Session: name, Window: ev.Window, Action: "unread"})
			return
		}
		// A task card the change let go, with its pane or its agent.
		if ev.Type == eventTaskReleased {
			d.publishReleased(s, []TaskRow{*ev.taskRow}, ev.taskReason)
			return
		}
		// A pane that closed, or whose agent left, lets go of the cards it
		// held on other machines (task_project.go).
		switch {
		case ev.Type == EventWindowClosed:
			d.releaseRemoteHolds(ev.Window, taskReleasePaneClosed)
			d.noteHoldPaneClosed(ev.Window)
		case ev.Type == EventAgentState && ev.State == AgentStateNone.Name():
			d.releaseRemoteHolds(ev.Window, taskReleaseAgentLeft)
		}
		// A pane with an activity ring gets its shell's commands and its
		// state changes added to it. A pane without one costs a map lookup.
		d.activity.noteSessionEvent(s, ev)
		// A pane whose agent errored blocks the cards dispatch gave it, and
		// one that works again lifts that block (task_dispatch.go).
		if ev.Type == EventAgentState {
			d.noteDispatchAgentState(s, ev.Window, ev.State)
		}
		// A finished turn in a git work tree gets a checkpoint, taken off
		// this path. With the agent features off no turn finishes.
		if !d.agentsOff.Load() {
			d.noteCheckpointEvent(s, ev)
			// A turn that starts after the work tree changed gets a
			// snapshot too, for who made each line (turn_starts.go).
			d.noteTurnStart(s, ev)
		}
		// A pane that starts or stops working, or closes, can move the
		// machine's keep awake hold. It only wakes the keeper's goroutine,
		// and only when keep_awake is agents.
		if ev.Type == EventAgentState || ev.Type == EventWindowClosed {
			d.awake.agentEvent()
		}
		// Hooks run before the fan-out because a hook is a side effect of the
		// fact and a subscriber is a reader of it. Fire itself only starts
		// goroutines, so nothing here waits on a command.
		d.fireSessionHooks(s, ev)
		// The event goes out before the Inbox change it causes, so a
		// subscriber sees the transition and then the item it opened.
		// With the agent features off an agent event opens no Inbox item
		// and delivers no queued message. Turning them off closed the
		// session's items, and the clear it made must not open new ones.
		if !d.agentsOff.Load() || !isAgentEvent(ev.Type) {
			defer d.attention.noteSessionEvent(name, ev)
			d.noteQueueEvent(name, ev)
		}
		d.reviewNotes.noteSessionEvent(ev)
		if ev.Type == EventWindowClosed {
			d.agents.forgetNotices(name, ev.Window)
			d.agents.forgetInbox(name, ev.Window)
		}
		d.noteMailWakeEvent(ev)
		d.noteDelegateEvent(ev)
		d.noteChildQuestionEvent(ev)
		d.events.publish(streamEvent{
			Type:       ev.Type,
			Session:    name,
			Window:     ev.Window,
			PTYID:      ev.PTYID,
			Title:      ev.Title,
			Body:       ev.Body,
			Bytes:      ev.Bytes,
			Mode:       ev.Mode,
			Enabled:    ev.Enabled,
			State:      ev.State,
			Reason:     ev.Reason,
			Workspace:  ev.Workspace,
			Cmdline:    ev.Cmdline,
			ExitCode:   ev.ExitCode,
			DurationMS: ev.DurationMS,
			CommandSeq: ev.CommandSeq,
		})
	})
	// A session a new daemon image adopts was created long ago, as far as
	// anyone watching the stream knows.
	if !d.adopting.Load() {
		d.events.publish(streamEvent{Type: EventSessionCreated, Session: name})
	}
}

// onSessionRenamed moves what the daemon keeps by session name to the new
// name, and tells every event reader and linked machine to list again. It runs on
// the manager's rename hook, after the session and its state carry the name.
func (d *Daemon) onSessionRenamed(s *Session, old string) {
	name := s.Name()
	d.agents.rename(old, name)
	d.attention.renameSession(old, name)
	d.renameQueuedSession(old, name)
	d.manager.grants.renameSession(old, name)
	// A listing reader has no event for a rename. The old name closes and the
	// new one opens, which is what every reader, a linked machine's fleet
	// cache included, already handles by listing again.
	d.events.publish(streamEvent{Type: EventSessionClosed, Session: old})
	d.events.publish(streamEvent{Type: EventSessionCreated, Session: name})
	// A client in the session stays in it under the new name, which changes
	// the session list-clients reports for it.
	d.clientsMu.RLock()
	var moved []streamEvent
	for _, cs := range d.clients {
		cs.mu.Lock()
		if cs.sessionID == s.ID {
			cs.sessionName = name
			moved = append(moved, streamEvent{Type: EventClientSessionChanged, ClientID: cs.clientID, PID: cs.peerPID, Session: name, Attached: ptr(true)})
		}
		cs.mu.Unlock()
	}
	d.clientsMu.RUnlock()
	for _, ev := range moved {
		d.events.publish(ev)
	}
}

// onSessionDeleted publishes a session-closed event and tells every client
// attached to the session that it is gone. It runs on the manager's delete hook,
// so every deletion path (the kill-session verb, the legacy kill message, and
// any internal teardown) notifies clients through one place.
//
// Without this a killed session leaves its clients attached to nothing: their
// PTYs are closed and their windows are gone, but the socket stays open, so the
// client sits in a dead session with no way to learn what happened.
func (d *Daemon) onSessionDeleted(s *Session) {
	d.wakes.sessionsChanged()
	// The session's ssh agent link goes with it.
	d.agentForgetSession(s.ID)
	d.displayForgetSession(s.ID)
	d.forgetLatest(s.ID)
	d.herdrWorkspaceMeta.forget(s.ID)
	d.events.publish(streamEvent{Type: EventSessionClosed, Session: s.Name()})
	// Its working agents no longer keep the machine awake.
	d.awake.agentEvent()
	// A session with no windows has no inboxes, so its ring is dropped with it.
	d.agents.forget(s.Name())
	// And so are its panes' activity rings.
	d.activity.forgetSession(s.ID)
	// And nothing in it is waiting for anybody any more.
	d.attention.closeSession(s.Name())
	// And no message waits for an agent in it.
	d.forgetQueuedSession(s.Name())
	// And its stashed files go with it. This is the lifetime the stash promises,
	// and it runs on the manager's delete hook, so every path that kills a
	// session takes the files with it.
	d.stash.forget(s.ID)
	// And the sessions it started no longer name it.
	d.forgetLauncher(s)
	// And the attempts it judged no longer name it.
	d.forgetFanJudge(s.ID)
	d.broadcastToSession(s.ID, MsgSessionEnded, &SessionEndedPayload{
		SessionName: s.Name(),
		Reason:      "the session was terminated",
	}, "")
}

// Start starts the daemon.
func (d *Daemon) Start() error {
	// First, before any pane starts. See catchSignals.
	d.catchSignals()
	socketPath := d.manager.SocketPath()
	d.startRig(socketPath)
	// Pinned: the path is resolved once. Resolved again at shutdown, it can
	// name another folder (/run/user/<uid> made after this daemon started in
	// /tmp), and the stop would then clean that folder and leave this one.
	d.manager.SetSocketPath(socketPath)

	// Held until shutdown so the stale-socket recovery below can never run
	// against a daemon that is itself between bind and listen.
	startLock, err := acquireStartLock(socketPath)
	if err != nil {
		return err
	}
	d.startLock = startLock
	defer func() {
		if d.listener == nil {
			d.releaseStartLock()
		}
	}()

	if _, err := os.Stat(socketPath); err == nil {
		if isDaemonRunningAt(socketPath) {
			return errfmt.Errorf("daemon already running at %s", socketPath)
		}
		if err := os.Remove(socketPath); err != nil {
			return errfmt.Errorf("failed to remove stale socket: %w", err)
		}
	}

	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return errfmt.Errorf("failed to listen on socket: %w", err)
	}
	// A *net.UnixListener unlinks its socket file on Close by default, and
	// shutdown closes the listener first, which silently unlinked the socket
	// at the top of shutdown, while every session's state was still unsaved.
	// The socket file is the signal WaitForDaemonShutdown and 'tuios
	// kill-server' rely on, and the whole contract is that it disappears last,
	// in shutdown's own explicit Remove. Under load the early unlink was
	// observable: the wait returned mid-shutdown and read state that was not
	// yet on disk.
	if ul, ok := listener.(*net.UnixListener); ok {
		ul.SetUnlinkOnClose(false)
	}
	d.listener = listener

	if err := os.Chmod(socketPath, 0700); err != nil { //nolint:gosec // a socket, owner only; the execute bit means nothing on it
		_ = listener.Close()
		_ = os.Remove(socketPath) // Close no longer unlinks; a failed start must not leave a stale socket
		return errfmt.Errorf("failed to set socket permissions: %w", err)
	}

	// The link socket. It is optional: a daemon that cannot bind it still
	// serves, and the proxy falls back to the main socket, at the cost of a
	// message from another machine not being marked as one. The start lock
	// is held, so a stale file here is a dead daemon's and is removed.
	d.linkListener = listenLinkSocket(LinkSocketPath(socketPath), "Mail from other machines is not marked.")
	// The link-human socket is optional in the same way. Without it a proxy
	// falls back to the plain link socket, and no attach through a link can
	// verify a reply from human, which is the safe way to lose it.
	d.linkHumanListener = listenLinkSocket(LinkHumanSocketPath(socketPath), "A reply from human over a link is not verified.")
	// The herdr protocol socket is optional in the same way. Without it no
	// pane is told it may report there, and the screen rules carry those
	// harnesses as before.
	if l := listenHerdrSocket(HerdrSocketPath(socketPath)); l != nil {
		d.serveHerdrOn(l, socketPath)
	}
	d.installAskpassLink(socketPath)

	if err := d.writePidFile(); err != nil {
		_ = listener.Close()
		_ = os.Remove(socketPath) // Close no longer unlinks; a failed start must not leave a stale socket
		return errfmt.Errorf("failed to write PID file: %w", err)
	}

	log.Printf("TUIOS daemon started on %s (PID %d)", socketPath, os.Getpid())

	// On Windows the daemon starts in a process group of its own, which turns
	// Ctrl+C off for it and for every pane it starts. Turn it back on before
	// any pane starts, so Ctrl+C in a pane reaches the pane's program.
	if err := ptyspawn.AllowCtrlC(); err != nil {
		log.Printf("Warning: Ctrl+C could not be turned on for the panes, so a pane's program may ignore it: %v", err)
	}

	// The binary this image runs, kept for a live upgrade to fall back to,
	// before an installer can put another in its place. A daemon inside
	// another program never hands off, nor one on a platform without it.
	if d.handoffArgs != nil && handoffSupported() {
		d.keepPrevBinary()
	}

	// Sweep the previous daemon's leftovers before reading the directory. Runs
	// whether or not auto-restore is on, since the residue is there either way.
	CleanResurrectionDir()

	// The stash root is cleared before anything is served. A daemon that was
	// killed rather than stopped could not delete its own stashed files, so this
	// is where they go. A restored session does not get its old stash back, for
	// the same reason it does not get its old mail: its panes are new processes.
	d.stash.sweep()
	// ssh agent links a killed daemon left go before a session is restored.
	// See ssh_agent_follow.go.
	d.startSSHAgent()
	d.startDisplayFollow()
	// Pasted images a killed daemon left behind go once they are past their
	// TTL. A standalone client may share the directory, so only expired
	// ones are taken.
	d.pastes.sweep()

	// Restore sessions saved before the previous shutdown/crash before we start
	// accepting clients, so an attach immediately after start finds them. Runs
	// synchronously; a single corrupt file is archived and skipped, never fatal.
	d.dropHistoryWhenOff()
	if !d.disableAutoRestore {
		d.restoreAllSessions()
	}

	// The Inbox comes back after the sessions do, since what it keeps is
	// decided by which sessions and panes came back.
	d.loadStores(false)

	// The resume offers the restore found are opened only now, after the saved
	// Inbox items took their ids, so an offer never shares an id with one.
	d.applyResumeOffers(d.pendingResumes)
	d.pendingResumes = nil

	d.serve()
	return nil
}

// loadStores reads the daemon's own stores, after the sessions are in
// place, and resumes the work they record. A cold start and a live upgrade
// both call it, so a store one start path reads is never missing from the
// other: adopted is set for the image a live upgrade execs.
func (d *Daemon) loadStores(adopted bool) {
	if adopted {
		d.attention.loadHandoff(attentionPath(), d.attentionLive, d.attentionWaiting)
	} else {
		d.attention.load(attentionPath(), d.attentionLive)
		// A default that widened while the daemon was down is said now,
		// when the Inbox can show it.
		d.checkGrantsSinceLastRun()
	}
	// A host entry dropped at start is said now, when the Inbox can show it.
	d.noteHostProblems(d.configProblems())
	// Mail still waiting for another machine comes back with its Inbox
	// items, and goes when that machine's link comes up.
	d.outbox.load(outboxPath())
	d.dispatch.load(dispatchPath())
	// The verifies a restart or an upgrade ended run again, now that the
	// boards' verify commands are read (task_verify.go).
	for _, s := range d.manager.AllSessions() {
		d.resumeVerifies(s)
	}
	// What only memory held beside the cards, after the boards are read
	// and before auto runs.
	d.rebuildTaskHolds()
	d.kickAuto()
	// Stored card files no card names any more, after the sessions are
	// back (task_attach.go).
	d.sweepAttachments()
	// Review notes come back for the panes that came back.
	d.reviewNotes.load(reviewNotesPath(), func(window string) bool { return d.sessionOfWindow(window) != "" })
}

// serveHerdrOn takes l as the herdr protocol socket and points the panes at
// it. A daemon image adopting its predecessor's socket runs it too, so the
// link it makes is to the binary that now answers.
func (d *Daemon) serveHerdrOn(l net.Listener, socketPath string) {
	d.herdrListener = l
	d.manager.SetHerdrSocket(HerdrSocketPath(socketPath))
	// herdr's command line, for a tool that runs "$HERDR_BIN_PATH"
	// pane split and the rest, is this binary run as herdr: a link
	// named herdr beside the daemon socket, as the tmux shim's is.
	// Where the link cannot be made, the binary itself answers
	// herdr's pane and notification commands. See internal/herdrcli.
	if exe, err := d.agentProtoExecutable(); err == nil {
		bin := exe
		if link, err := herdrcli.InstallLink(HerdrLinkDir(socketPath), exe); err == nil {
			bin = link
		} else {
			log.Printf("The herdr link could not be made: %v. Panes get the tuios binary as HERDR_BIN_PATH, which answers herdr's pane and notification commands only.", err)
		}
		d.manager.SetHerdrBin(bin)
	}
}

// serve starts everything that runs once the sessions are in place: the
// links, the watchers, the plugins and the accept loops. Start runs it after a
// restore, and adopt after taking over a predecessor's panes.
func (d *Daemon) serve() {
	// The links come up in the background. Start returns at once whatever the
	// remote machines are doing, so a host that is powered off cannot delay the
	// daemon's own socket by one millisecond.
	if d.federation != nil {
		d.federation.Start(d.ctx)
	}
	// The copies the previous daemon did not finish go on from their parts,
	// once the links are on their way up. See transfer_journal.go.
	d.transfers.load()
	// The temporary git folders a crashed daemon left, or a live upgrade's
	// old image, go. Off the start path: the temp dir can be large.
	d.goTracked(func() {
		if n := worktree.SweepTemp(); n > 0 {
			LogBasic("Removed %d temporary git folders an earlier daemon left", n)
		}
	})
	// Each linked host's agents are followed from here on. See host_fleet.go.
	d.fleet.start(d.ctx)
	// The config file is followed from here on, so a host added while the daemon
	// runs reaches the links without a restart.
	d.startHostsWatch()
	// The Inbox's push notifications follow the event stream from here on.
	d.notify.start()
	// The enabled plugins' startup commands run once the daemon is up, and
	// their event hooks follow the stream from here on.
	d.plugins.start()
	// The machine is held awake from here on when keep_awake asks for it.
	// After a live upgrade this is the new image taking the hold its
	// predecessor dropped before the exec.
	d.awake.start(d.ctx)

	go d.handleSignals()
	d.startAccepting()
	go d.cleanupLoop()
	go d.stallMonitor()
	go d.silentMonitor()
	go d.agentMonitor()
	go d.listingNotifier()
	// The copies o made of far files that nobody opened for a while go,
	// once per start. The client sweeps too, each time it makes one. No
	// timer: a daemon that sits idle does no work for them.
	d.goTracked(func() { sweepOpenedCopies(d.openedKeep) })
}

// sweepOpenedCopies removes the old copies of far files under the user cache.
func sweepOpenedCopies(keep time.Duration) {
	root, err := openedcopy.Root()
	if err != nil {
		return
	}
	if n, err := openedcopy.Sweep(root, keep, time.Now()); err != nil {
		LogBasic("Could not remove the old copies of far files: %v", err)
	} else if n > 0 {
		LogBasic("Removed %d old copies of far files from %s", n, root)
	}
}

// startAccepting starts a loop on each listening socket. pauseAccepting
// stops them without closing a socket.
func (d *Daemon) startAccepting() {
	d.acceptWG.Go(d.acceptLoop)
	if d.linkListener != nil {
		d.acceptWG.Go(d.acceptLinkLoop)
	}
	if d.linkHumanListener != nil {
		d.acceptWG.Go(func() { d.acceptLinkOn(d.linkHumanListener, true) })
	}
	if d.herdrListener != nil {
		d.acceptWG.Go(func() { d.acceptHerdrLoop(d.herdrListener) })
	}
}

// pauseAccepting stops every accept loop and returns once they have
// returned. The sockets stay open, so a caller dialling meanwhile waits in
// the kernel's backlog and is accepted by whoever accepts next: this image
// after resumeAccepting, or the image a handoff execs.
func (d *Daemon) pauseAccepting() {
	d.acceptPaused.Store(true)
	for _, l := range d.listeners() {
		if dl, ok := l.(interface{ SetDeadline(time.Time) error }); ok {
			_ = dl.SetDeadline(time.Now())
		}
	}
	d.acceptWG.Wait()
}

// resumeAccepting undoes pauseAccepting.
func (d *Daemon) resumeAccepting() {
	for _, l := range d.listeners() {
		if dl, ok := l.(interface{ SetDeadline(time.Time) error }); ok {
			_ = dl.SetDeadline(time.Time{})
		}
	}
	d.acceptPaused.Store(false)
	d.startAccepting()
}

// listeners is every socket the daemon accepts on.
func (d *Daemon) listeners() []net.Listener {
	var out []net.Listener
	for _, l := range []net.Listener{d.listener, d.linkListener, d.linkHumanListener, d.herdrListener} {
		if l != nil {
			out = append(out, l)
		}
	}
	return out
}

// Run starts the daemon and blocks until shutdown.
func (d *Daemon) Run() error {
	// The daemon process installs this before it builds the daemon, so this
	// call is normally a no-op. It stays as the backstop for a Run reached any
	// other way. Only Run installs it: an in-process daemon inside a client
	// calls Start, and must not take over that client's standard logger.
	InstallDaemonLogging(d.foreground, d.logFile)
	LogBasic("Daemon %s starting (pid %d, log level %s)", d.version, os.Getpid(), GetDebugLevel())

	if err := d.Start(); err != nil {
		return err
	}
	<-d.ctx.Done()
	return d.shutdown()
}

// goTracked runs f on a new goroutine that shutdown waits for. It returns
// false, and does not run f, once shutdown has started waiting: the
// sync.WaitGroup rules forbid an Add that starts at a zero count from running
// concurrently with Wait. Work refused here belongs to a daemon that is going
// away, so callers drop it.
func (d *Daemon) goTracked(f func()) bool {
	d.wgMu.Lock()
	defer d.wgMu.Unlock()
	if d.wgClosed {
		return false
	}
	d.wg.Go(f)
	return true
}

// Stop signals the daemon to stop and performs cleanup.
func (d *Daemon) Stop() {
	d.cancel()
	_ = d.shutdown()
}

// closeDone closes cs.done exactly once, even if shutdown races the connection
// goroutine.
func (cs *connState) closeDone() {
	cs.doneOnce.Do(func() { close(cs.done) })
}

// takeBroadcastTicket reserves this client's next place in the broadcast
// order. It is called by the broadcaster, so the tickets are handed out in
// the order the broadcasts were made.
func (cs *connState) takeBroadcastTicket() uint64 {
	cs.bcastMu.Lock()
	defer cs.bcastMu.Unlock()
	ticket := cs.bcastNext
	cs.bcastNext++
	return ticket
}

// awaitBroadcastTurn blocks until every broadcast with an earlier ticket has
// been written.
func (cs *connState) awaitBroadcastTurn(ticket uint64) {
	cs.bcastMu.Lock()
	defer cs.bcastMu.Unlock()
	if cs.bcastCond == nil {
		cs.bcastCond = sync.NewCond(&cs.bcastMu)
	}
	for cs.bcastDone != ticket {
		cs.bcastCond.Wait()
	}
}

// finishBroadcast releases the next ticket. It runs whether the write
// succeeded or not, so a dropped client cannot wedge the broadcasts behind it.
func (cs *connState) finishBroadcast() {
	cs.bcastMu.Lock()
	defer cs.bcastMu.Unlock()
	cs.bcastDone++
	if cs.bcastCond != nil {
		cs.bcastCond.Broadcast()
	}
}

// drop tears a client down after an unrecoverable send failure. A write that
// fails mid-frame (e.g. a slow client hitting the write deadline) leaves a
// partial frame on the wire and permanently desyncs framing, so the only
// coherent recovery is to close done and the connection: that unblocks the read
// loop, whose deferred cleanup then unsubscribes every PTY, removes the client,
// and purges its pending requests. Safe to call from any goroutine and more than
// once (closeDone is once-guarded and Close is idempotent).
func (cs *connState) drop() {
	cs.closeDone()
	_ = cs.conn.Close()
}

func (d *Daemon) shutdown() error {
	d.shutdownOnce.Do(func() {
		log.Println("Shutting down daemon...")
		// The clients hear why before anything closes under them.
		d.sayGoodbye()

		// A recording's last second is in its file before the panes close.
		d.stopRecordings("daemon stopped")

		// The machine may sleep once the daemon has gone.
		d.awake.stop()

		// A daemon stopped on purpose before a handoff's new image was up is
		// not a crash: the keeper stands down rather than bring it back.
		d.releaseKeeper()

		// The Inbox is saved first and not again. Everything below closes
		// panes, and a pane closing on shutdown is not the person dealing
		// with what was waiting in it.
		d.attention.saveNowAndFreeze()
		d.reviewNotes.saveNowAndFreeze()

		if d.listener != nil {
			_ = d.listener.Close()
		}
		if d.linkListener != nil {
			_ = d.linkListener.Close()
			_ = os.Remove(LinkSocketPath(d.manager.SocketPath()))
		}
		if d.linkHumanListener != nil {
			_ = d.linkHumanListener.Close()
			_ = os.Remove(LinkHumanSocketPath(d.manager.SocketPath()))
		}
		// The plugins' processes stop with the daemon that started them.
		d.plugins.stop()
		if d.herdrListener != nil {
			d.manager.SetHerdrSocket("")
			_ = d.herdrListener.Close()
			_ = os.Remove(HerdrSocketPath(d.manager.SocketPath()))
		}

		// Closing the watcher ends its goroutine and returns every inotify watch
		// to the kernel, which matters on a machine where several daemons have
		// come and gone.
		_ = d.transcriptWatcher.Close()

		// The config watch ends before the links do, so a save landing during
		// shutdown cannot dial a host the daemon is about to drop.
		d.stopHostsWatch()
		d.notify.stop()

		// Panes running here on another machine's behalf end with the daemon
		// that was relaying them. Their owner is on the far side of a link
		// that is about to go, so a survivor would be a shell on a pty nobody
		// can reach.
		d.closeHostedPanes()

		// The streams that follow the linked hosts end before the links do,
		// so none of them reads a closing link as a host going away.
		d.fleet.stop()

		// Every ssh child is killed here. A link left running would outlive the
		// daemon that owns it.
		if d.federation != nil {
			d.federation.Stop()
		}

		// Parked agent-state firings are dropped and the hooks already running
		// are given a moment to finish. Hooks run in their own goroutines, which
		// the process exit would otherwise discard unrun, and the timeout is
		// what keeps a hook that never returns from holding the daemon open.
		if d.agentHooks != nil {
			d.agentHooks.stop()
		}
		if d.hooks != nil {
			d.hooks.WaitTimeout(hookDrainTimeout)
		}

		d.clientsMu.Lock()
		for _, cs := range d.clients {
			cs.closeDone()
			_ = cs.conn.Close()
		}
		d.clients = make(map[string]*connState)
		d.clientsMu.Unlock()

		// No goroutine registers with wg from here on. An Add that starts at a
		// zero count must happen before Wait, and a connection handler that
		// was still finishing a verb could otherwise start one during it.
		d.wgMu.Lock()
		d.wgClosed = true
		d.wgMu.Unlock()

		// Wait for goroutines with timeout
		done := make(chan struct{})
		go func() {
			d.wg.Wait()
			close(done)
		}()

		select {
		case <-done:
			log.Println("All goroutines exited cleanly")
		case <-time.After(5 * time.Second):
			log.Println("Warning: goroutine shutdown timed out after 5s, forcing shutdown")
		}

		// Stopping the manager stops every session, and each session's Stop
		// writes its final resurrection state synchronously. When this returns,
		// everything that will be persisted has been persisted.
		d.manager.Shutdown()
		// A pane's program that is still in its grace is killed before the
		// daemon goes. Every pane closed above at once, so this is one grace
		// at most. See killPaneTree.
		waitPaneGraces()

		// Every stashed file goes now. Sessions are stopped above, so nothing is
		// still writing, and the promise the stash makes is that its files do not
		// outlive the daemon that owns them.
		d.stash.sweep()
		d.pastes.removeWritten()
		// The work trees' stamps are temporary folders too (turn_starts.go).
		d.turnMarks.close()

		// The ssh agent links go once every client has dropped, since a
		// client leaving moves a link, and no pane outlives the daemon to
		// use one. See ssh_agent_follow.go.
		d.stopSSHAgent()
		d.stopDisplayFollow()

		// Unlinking the socket is deliberately the last thing the daemon does,
		// after the final resurrection saves and after the pid file. It is the
		// signal 'tuios kill-server' waits on, so anything ordered after it
		// would make that signal a lie: a caller could observe the socket gone,
		// start a new daemon, and race a write from the old one. Closing the
		// listener is not a usable signal for the same reason, since it happens
		// at the top of shutdown while state is still unsaved.
		_ = os.Remove(d.manager.SocketPath() + ".pid")

		_ = os.Remove(d.manager.SocketPath())

		// After the socket is gone, so the next daemon can only take the lock
		// once there is nothing left of this one to race.
		d.releaseStartLock()

		log.Println("Daemon shutdown complete")
	})
	return nil
}

// handleSignals is defined in platform-specific files:
// - daemon_unix.go for Unix/Linux/macOS
// - daemon_windows.go for Windows

func (d *Daemon) acceptLoop() {
	for {
		conn, err := d.listener.Accept()
		if err != nil {
			if d.acceptPaused.Load() {
				return
			}
			select {
			case <-d.ctx.Done():
				return
			default:
				log.Printf("Accept error: %v", err)
				continue
			}
		}
		if !d.admitConnection(conn, &d.openConns, maxConnections) {
			continue
		}
		go func() {
			defer d.openConns.Add(-1)
			d.handleConnection(conn)
		}()
	}
}

// acceptLinkLoop is acceptLoop for the link socket. A connection from it is
// served exactly like any other, with one difference: it is marked as having
// come over a link before a byte of it is read.
func (d *Daemon) acceptLinkLoop() {
	d.acceptLinkOn(d.linkListener, false)
}

// acceptLinkOn accepts on one of the two link sockets. human marks every
// connection from it as one the hub vouched for; see LinkHumanSocketPath.
func (d *Daemon) acceptLinkOn(l net.Listener, human bool) {
	for {
		conn, err := l.Accept()
		if err != nil {
			if d.acceptPaused.Load() {
				return
			}
			select {
			case <-d.ctx.Done():
				return
			default:
				log.Printf("Accept error on a link socket: %v", err)
				continue
			}
		}
		if !d.admitConnection(conn, &d.openLinkConns, maxLinkConnections) {
			continue
		}
		go func() {
			defer d.openLinkConns.Add(-1)
			d.handleConnectionOn(conn, true, human)
		}()
	}
}

// LinkSocketPath is the socket the local proxy dials for a connection that
// arrived over a hub's link, beside the daemon's own socket. The daemon marks
// everything accepted on it as from another machine. A proxy that finds no
// such socket dials the main one, which is what an older daemon has, so the
// two builds still link; the mark is then simply absent.
func LinkSocketPath(socketPath string) string {
	return socketPath + ".link"
}

// LinkHumanSocketPath is the socket the local proxy dials, instead of
// LinkSocketPath, for a stream the hub opened on behalf of a process it
// checked was not inside one of its own panes. A client attached through it
// can be issued the attach nonce that verifies a reply from human; one attached
// through the plain link socket cannot. The daemon still checks the process on
// this end, which is the proxy: a process inside one of this machine's panes
// that dials the socket itself is refused the same way. See human_origin.go.
//
// A proxy that finds no such socket dials the plain link socket, which is what
// a daemon from before it has. That daemon trusts every link attach as it
// always did.
func LinkHumanSocketPath(socketPath string) string {
	return socketPath + ".link-human"
}

// listenLinkSocket opens one of the optional link sockets, owner only, and
// returns nil after logging what is lost when it cannot. The start lock is
// held, so a stale file at path is a dead daemon's and is removed.
func listenLinkSocket(path, lost string) net.Listener {
	_ = os.Remove(path)
	ll, err := net.Listen("unix", path)
	if err != nil {
		log.Printf("The link socket %s could not be opened: %v. %s", path, err, lost)
		return nil
	}
	if ul, ok := ll.(*net.UnixListener); ok {
		ul.SetUnlinkOnClose(false)
	}
	if err := os.Chmod(path, 0700); err != nil { //nolint:gosec // a socket, owner only; the execute bit means nothing on it
		_ = ll.Close()
		_ = os.Remove(path)
		log.Printf("The link socket %s could not be secured: %v. %s", path, err, lost)
		return nil
	}
	return ll
}

// shortID returns the first 8 bytes of s, or all of s if it is shorter. IDs
// reaching the daemon can be client-controlled and arbitrarily short, so a
// plain s[:8] slice would panic; this makes ID truncation for logs safe.
func shortID(s string) string {
	if len(s) < 8 {
		return s
	}
	return s[:8]
}

func (d *Daemon) handleConnection(conn net.Conn) {
	d.handleConnectionFrom(conn, false)
}

// lastClientID is the number in the last client id handed out.
var lastClientID atomic.Int64

// newClientID returns an id no other connection in this process has had. It
// is the time in nanoseconds, as ids always were, moved past the last one
// handed out: the clock on macOS only moves in microseconds, so two
// connections accepted in the same microsecond used to get the same id, and
// the second replaced the first in the client table.
func newClientID() string {
	for {
		last := lastClientID.Load()
		next := max(time.Now().UnixNano(), last+1)
		if lastClientID.CompareAndSwap(last, next) {
			return fmt.Sprintf("client-%d", next)
		}
	}
}

// handleConnectionFrom serves one connection. viaLink marks it as accepted on
// the link socket.
func (d *Daemon) handleConnectionFrom(conn net.Conn, viaLink bool) {
	d.handleConnectionOn(conn, viaLink, false)
}

// handleConnectionOn is handleConnectionFrom with the link-human mark.
func (d *Daemon) handleConnectionOn(conn net.Conn, viaLink, linkHuman bool) {
	// A panic on the untrusted client-parsed message surface must not take down
	// the daemon and every other session. Recover, log, and drop just this
	// client. Registered before the cleanup defer below so cleanup (which closes
	// the connection and unsubscribes) runs first on unwind; conn.Close here is
	// a defensive backstop for a panic before that defer is installed.
	defer func() {
		if r := recover(); r != nil {
			log.Printf("PANIC in handleConnection: %v\n%s", r, debug.Stack())
			_ = conn.Close()
		}
	}()

	clientID := newClientID()

	cs := &connState{
		conn:             conn,
		clientID:         clientID,
		done:             make(chan struct{}),
		ptySubscriptions: make(map[string]*ptySubscriber),
		ptyResume:        make(map[string]int64),
		viaLink:          viaLink,
		linkHuman:        viaLink && linkHuman,
		// Read before a byte is served: the kernel's record of who connected,
		// which nothing the peer sends can change. See human_origin.go.
		peerPID: peerPID(conn),
	}
	cs.peerUID, cs.peerUIDOK = peerUID(conn)
	// Placed now, while the process that connected is the one the pid
	// names. A process that hands the connection to another and exits
	// leaves its pid free for reuse; see peerChanged.
	d.pinPeer(cs)
	// A link has its own cap at accept. On the daemon's own socket, a caller
	// that may not act as the person is held to the pane caps here.
	if !viaLink {
		release, ok := d.admitPeer(cs)
		if !ok {
			return
		}
		defer release()
	}

	if viaLink {
		LogBasic("Client %s connected over a link", clientID)
	} else {
		LogBasic("Client %s connected", clientID)
	}

	d.clientsMu.Lock()
	d.clients[clientID] = cs
	d.clientsMu.Unlock()

	defer func() {
		LogBasic("Client %s disconnected", clientID)

		// Wake any per-connection background goroutines (the event streamer) so
		// they observe the disconnect and unwind, and release a lingering event
		// subscription if the streamer never started (e.g. the ack write failed).
		cs.closeDone()
		cs.stopDirWatch()
		cs.mu.Lock()
		sub := cs.eventSub
		cs.eventSub = nil
		cs.mu.Unlock()
		if sub != nil {
			d.events.unsubscribe(sub)
		}

		d.clientsMu.Lock()
		delete(d.clients, clientID)
		d.clientsMu.Unlock()
		// The listing says which sessions have a client.
		d.wakes.listing.Set()
		// A connection to a host carries the person's agent for that
		// host's link, with no session here, so it is forgotten on close.
		d.agentForgetHosts(clientID)

		// Snapshot subscriptions and session under cs.mu before unsubscribing.
		cs.mu.Lock()
		sessionID := cs.sessionID
		sessionName := cs.sessionName
		input := cs.lastActivity
		subs := make([]string, 0, len(cs.ptySubscriptions))
		for ptyID := range cs.ptySubscriptions {
			subs = append(subs, ptyID)
		}
		cs.mu.Unlock()

		// Unsubscribe from all PTYs
		if sessionID != "" {
			d.events.publish(streamEvent{
				Type:     EventClientSessionChanged,
				ClientID: clientID,
				PID:      cs.peerPID,
				Session:  sessionName,
				Attached: ptr(false),
			})
			d.forgetPushes(cs, sessionID)
			if session := d.manager.GetSessionByID(sessionID); session != nil {
				for _, ptyID := range subs {
					if pty := session.GetPTY(ptyID); pty != nil {
						pty.Unsubscribe(clientID)
					}
				}
			}
		}

		// Purge any pending requests this client was waiting on so its
		// connState is not pinned forever.
		d.pendingRequestsMu.Lock()
		for id, pr := range d.pendingRequests {
			if pr.requester == cs {
				delete(d.pendingRequests, id)
			}
		}
		d.pendingRequestsMu.Unlock()

		// A client that drops without detaching has still left, and the effective
		// session size is the minimum over the clients that are here. Nothing
		// recomputed it on this path, so a browser tab closed on a phone left
		// every other client boxed into the phone's columns for good. Runs after
		// the client is out of d.clients, so the size is taken over the ones that
		// remain; a clean detach cleared sessionID above and does not come here.
		if sessionID != "" {
			d.notifyClientLeft(sessionID, clientID, input)
		}

		_ = conn.Close()
	}()

	// Wrap the connection so the first byte can be inspected without consuming
	// it from the binary read path. A JSON verb-protocol client sends a line
	// starting with '{' (or leading whitespace); a binary client's first byte is
	// the high byte of a big-endian length prefix, which is 0x00 or 0x01 for any
	// frame under the 16MB cap and so never collides with '{' or whitespace.
	//
	// The buffer is small because every connection holds one for its life,
	// idle or not. A frame body larger than it is read past it, straight
	// from the connection.
	br := bufio.NewReaderSize(conn, connReadBuffer)
	d.serveConnection(cs, br)
}

// serveConnection reads a connection from its next byte as JSON or binary and
// serves it until it ends. The link-peer handshake calls it again after its
// reply, so a connection that named its peer is served from scratch.
func (d *Daemon) serveConnection(cs *connState, br *bufio.Reader) {
	clientID := cs.clientID
	isJSON, err := d.detectJSONClient(cs, br)
	if errors.Is(err, errFirstByteTimeout) {
		LogBasic("Client %s sent nothing for %v and was closed", clientID, firstByteDeadline)
		return
	}
	if isJSON {
		d.handleJSONConnection(cs, br)
		return
	}

	for {
		select {
		case <-d.ctx.Done():
			return
		case <-cs.done:
			return
		default:
		}

		// See frame_budget.go: the frame's type is checked and its memory
		// charged before its body is read.
		msg, release, err := d.readClientFrame(cs, br)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			// A refused frame was skipped unread, so the stream is still in
			// step: tell the sender and go on serving it. See wire_bounds.go
			// and frame_budget.go.
			if tooLarge, ok := errors.AsType[*FrameTooLargeError](err); ok {
				LogError("Refused a message from %s: %v", clientID, err)
				_ = d.replyError(cs, &Message{ReqID: tooLarge.ReqID}, ErrCodeInvalidMessage, "refused: "+err.Error())
				continue
			}
			if busy, ok := errors.AsType[*FrameBusyError](err); ok {
				LogError("Refused a message from %s: %v", clientID, err)
				_ = d.replyError(cs, &Message{ReqID: busy.ReqID}, ErrCodeBusy, "refused: "+err.Error()+". Try again.")
				continue
			}
			if forbidden, ok := errors.AsType[*FrameForbiddenError](err); ok {
				text := forbidden.Err.Message
				if forbidden.Err.Hint != nil {
					text += " " + forbidden.Err.Hint.Detail
				}
				_ = d.replyError(cs, &Message{ReqID: forbidden.ReqID}, ErrCodeForbidden, text)
				continue
			}
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				// A body that stalled past its deadline. The frame is now cut
				// in the middle, so the stream cannot be resumed.
				LogError("Read timeout from %s mid-frame", clientID)
				return
			}
			LogError("Read error from %s: %v", clientID, err)
			return
		}

		d.serveMessage(cs, msg, release)
	}
}

// serveMessage handles one binary message whose frame readClientFrame has
// checked, and gives back the read budget the frame holds. An input is given
// back before it is handled: its write blocks while the pane does not read,
// and the budget must not wait with it. See frame_budget.go.
func (d *Daemon) serveMessage(cs *connState, msg *Message, release func()) {
	if msg.Type == MsgInput {
		release()
	} else {
		defer release()
	}
	markLinkServed(cs)
	if err := d.handleMessage(cs, msg); err != nil {
		LogError("Error handling message from %s: %v", cs.clientID, err)
		_ = d.replyError(cs, msg, ErrCodeInternal, err.Error())
	}
}

func (d *Daemon) handleMessage(cs *connState, msg *Message) error {
	// A request can change what the listing shows: an attach, a rename, a
	// new session. Asking for the listing changes nothing.
	if msg.Type != MsgList {
		d.wakes.listing.Set()
	}
	switch msg.Type {
	case MsgHello:
		return d.handleHello(cs, msg)
	case MsgAttach:
		return d.handleAttach(cs, msg)
	case MsgDetach:
		return d.handleDetach(cs, msg)
	case MsgNew:
		return d.handleNew(cs, msg)
	case MsgList:
		return d.handleList(cs, msg)
	case MsgKill:
		return d.handleKill(cs, msg)
	case MsgResurrect:
		return d.handleResurrect(cs, msg)
	case MsgInput:
		return d.handleInput(cs, msg)
	case MsgResize:
		return d.handleResize(cs, msg)
	case MsgCreatePTY:
		return d.handleCreatePTY(cs, msg)
	case MsgReadDir:
		return d.handleReadDir(cs, msg)
	case MsgWatchDir:
		return d.handleWatchDir(cs, msg)
	case MsgClientFocus:
		return d.handleClientFocus(cs, msg)
	case MsgClientGraphics:
		return d.handleClientGraphics(cs, msg)
	case MsgClientActivity:
		return d.handleClientActivity(cs)
	case MsgClientTheme:
		return d.handleClientTheme(cs, msg)
	case MsgTypeAtPrompt:
		return d.handleTypeAtPrompt(cs, msg)
	case MsgClosePTY:
		return d.handleClosePTY(cs, msg)
	case MsgUpdateState:
		return d.handleUpdateState(cs, msg)
	case MsgLayoutTree:
		return d.handleLayoutTree(cs, msg)
	case MsgMasterLayout:
		return d.handleMasterLayout(cs, msg)
	case MsgScrollColumns:
		return d.handleScrollColumns(cs, msg)
	case MsgSidebarVisibility:
		return d.handleSidebarVisibility(cs, msg)
	case MsgSessionUsed:
		return d.handleSessionUsed(cs)
	case MsgSubscribePTY:
		return d.handleSubscribePTY(cs, msg)
	case MsgUnsubscribePTY:
		return d.handleUnsubscribePTY(cs, msg)
	case MsgGetTerminalState:
		return d.handleGetTerminalState(cs, msg)
	case MsgReadHistory:
		return d.handleReadHistory(cs, msg)
	case MsgPTYLag:
		return d.handlePTYLag(cs, msg)
	case MsgPTYFrameDrawn:
		return d.handlePTYFrameDrawn(cs, msg)
	case MsgPTYGraphicsTaken:
		return d.handlePTYGraphicsTaken(cs, msg)
	case MsgExecuteCommand:
		if d.tuiActionIntent(cs, msg) {
			// Off this connection's read loop. See daemon_actions.go.
			cs.runIntent(func() {
				if err := d.handleExecuteCommand(cs, msg); err != nil {
					LogError("An action from %s failed: %v", cs.clientID, err)
				}
			})
			return nil
		}
		return d.handleExecuteCommand(cs, msg)
	case MsgCommandResult:
		return d.handleCommandResult(cs, msg)
	case MsgGetLogs:
		return d.handleGetLogs(cs, msg)
	case MsgPing:
		// Frames on a connection are handled in order, so the pong says
		// every frame before the ping has been. See paste_retry.go.
		return d.reply(cs, msg, MsgPong, nil)
	default:
		return errfmt.Errorf("unknown message type: %d", msg.Type)
	}
}

// defaultCleanupEvery is how often cleanupLoop runs when
// daemon.cleanup_seconds is not set.
const defaultCleanupEvery = 30 * time.Second

// dispatchReadyMax is the longest daemon.dispatch_ready_seconds wait.
const dispatchReadyMax = 600 * time.Second

// optionSeconds is the int option at path of uc, in seconds, as a duration.
func optionSeconds(uc *config.UserConfig, path string) time.Duration {
	return time.Duration(config.IntValue(uc, path)) * time.Second
}

// CleanupEvery is the cleanup interval a client releases its own emulators'
// buffers at: daemon.cleanup_seconds as the environment sets it
// (TUIOS_CLEANUP_SECONDS), else the default. The client does not read the
// daemon's config file, so a test gives the client and the daemon their own
// interval through the environment.
func CleanupEvery() time.Duration {
	return positiveOr(optionSeconds(config.WithEnv(nil), "daemon.cleanup_seconds"), defaultCleanupEvery)
}

// positiveOr is d, or def when d is zero or less.
func positiveOr(d, def time.Duration) time.Duration {
	if d <= 0 {
		return def
	}
	return d
}

// cleanupLoop releases what activity leaves behind and expires routed
// requests whose result never came, every cleanupEvery.
//
// It sleeps while nothing happens. What it releases (alternate screens, reflow
// scratch, the heap a flood left behind) is left by output, input and
// resizes, and what it expires is a routed request. Each of those raises the
// cleanup latch. A run that finds the latch down and no request waiting is
// the last one until the latch goes up again, so the loop runs at most twice
// after the last activity and then arms no timer.
func (d *Daemon) cleanupLoop() {
	every := d.cleanupEvery
	timer := time.NewTimer(every)
	defer timer.Stop()
	asleep := false

	for {
		select {
		case <-d.ctx.Done():
			return
		case <-d.wakes.cleanup.C():
			// The token can outlive the flag: a run took the flag before this
			// token was read.
			if asleep && d.wakes.cleanup.Up() {
				asleep = false
				timer.Reset(every)
			}
		case <-timer.C:
			d.wakes.cleanupTicks.Add(1)
			active := d.wakes.cleanup.Take()
			if !d.cleanupOnce() && !active {
				asleep = true
				continue
			}
			timer.Reset(every)
		}
	}
}

// cleanupOnce is one run of cleanupLoop. It reports whether a routed request
// is still waiting, which needs another run to expire it.
func (d *Daemon) cleanupOnce() bool {
	const pendingRequestTTL = 2 * time.Minute

	d.releaseEmulatorBuffers()
	// Expire stale pending requests whose TUI result never arrived so
	// they do not pin the requester's connState forever.
	now := time.Now()
	d.pendingRequestsMu.Lock()
	for id, pr := range d.pendingRequests {
		ttl := pendingRequestTTL
		if pr.ttl > 0 {
			ttl = pr.ttl
		}
		if now.Sub(pr.created) > ttl {
			delete(d.pendingRequests, id)
		}
	}
	waiting := len(d.pendingRequests) > 0
	d.pendingRequestsMu.Unlock()
	// A flood of output that has ended leaves its garbage and its
	// peak heap goal behind, and an idle daemon runs no collection to
	// lower either. memtrim trims only when the daemon is quiet and the
	// trim gives back enough, so a pane that prints now and then does not
	// hold the heap, and a steady stream does not trim each run.
	memtrim.Request()
	return waiting
}

// resolveAgentStallTimeout picks the stall heuristic's silence window: a
// positive config wins, a negative one disables the heuristic, and zero is the
// default.
func resolveAgentStallTimeout(cfg time.Duration) time.Duration {
	if cfg < 0 {
		return 0
	}
	return positiveOr(cfg, defaultAgentStallTimeout)
}

// resolveAgentBinaries returns the extra agent binary names to merge with the
// built-in defaults: the config list, plus the comma-separated
// TUIOS_AGENT_BINARIES environment override.
func resolveAgentBinaries(cfg []string) []string {
	extra := append([]string(nil), cfg...)
	if s := os.Getenv("TUIOS_AGENT_BINARIES"); s != "" {
		for name := range strings.SplitSeq(s, ",") {
			if name = strings.TrimSpace(name); name != "" {
				extra = append(extra, name)
			}
		}
	}
	return extra
}

// resolveAgentDetectInterval picks the auto-detector's poll interval and, with
// it, whether auto-detection runs at all. A false enabled turns it off, a
// positive interval wins, a negative one turns it off, and zero is the
// default. A returned zero means auto-detection is off.
func resolveAgentDetectInterval(enabled *bool, cfg time.Duration) time.Duration {
	if (enabled != nil && !*enabled) || cfg < 0 {
		return 0
	}
	return positiveOr(cfg, defaultAgentDetectInterval)
}

// agentMonitor periodically resolves the foreground process of every pane and
// marks or clears a running agent, so the status glyph appears without the user
// running set-agent-state. It is strictly subordinate to explicit reports and to
// the stall heuristic (see Session.scanAgentDetection). It exits when the daemon
// context is cancelled, and does nothing at all when auto-detection is disabled.
//
// It sleeps while nothing happens. A program starts or stops in a pane that
// takes input, prints, or was just made, and each of those raises the detect
// latch. After quietTicks looks with the latch down, which is the quiet bound
// in which every pane is read once more, the monitor stops its timer and waits
// for the latch. It keeps looking while an agent it owns is out of the
// foreground, because the misses that clear it take consecutive looks. Output
// also runs the exit probe on its own (reconcileAgentOnOutput), so a sleeping
// monitor misses no exit.
func (d *Daemon) agentMonitor() {
	if d.agentDetectInterval <= 0 {
		return
	}
	timer := time.NewTimer(d.agentDetectInterval)
	defer timer.Stop()
	quietTicks := detectQuietTicks(d.agentDetectInterval)
	quiet := int32(0)
	asleep := false

	for {
		select {
		case <-d.ctx.Done():
			return
		case <-d.wakes.detect.C():
			// The token can outlive the flag: a look took the flag before
			// this token was read.
			if asleep && d.wakes.detect.Up() {
				asleep, quiet = false, 0
				timer.Reset(d.agentDetectInterval)
			}
		case <-timer.C:
			d.wakes.detectTicks.Add(1)
			active := d.wakes.detect.Take()
			// With the agent features off the tick reads nothing: no
			// process table, no transcript. See agents_switch.go. Turning
			// them on raises the latch.
			var pending bool
			if d.agentsOff.Load() {
				// The offer to add a machine is not an agent feature, and
				// reads the foreground alone. Off as well, the tick reads
				// nothing.
				if d.machineOfferOff.Load() {
					asleep = true
					continue
				}
				pending = d.sshOfferScan()
			} else {
				pending = d.agentDetectScan()
			}
			if active {
				quiet = 0
			} else {
				quiet++
			}
			if quiet >= quietTicks && !pending {
				asleep = true
				continue
			}
			timer.Reset(d.agentDetectInterval)
		}
	}
}

// agentDetectScan is one look of agentMonitor at every session. It reports
// whether a session needs another look with nothing new happening.
func (d *Daemon) agentDetectScan() bool {
	quietTicks := detectQuietTicks(d.agentDetectInterval)
	reg := d.agentMatcher.registry
	now := time.Now().UnixNano()
	pending := false
	sessions := d.manager.AllSessions()
	// The files every window is joined to, across sessions: a search never
	// gives one of them to another pane (transcriptOwner).
	taken := map[string]string{}
	for _, sess := range sessions {
		sess.addJoinedTranscripts(taken)
	}
	for _, sess := range sessions {
		due := func(ptyID string) bool {
			pty := sess.GetPTY(ptyID)
			return pty == nil || pty.sshOffer.waiting() || pty.detectScanDue(now, quietTicks)
		}
		sess.scanAgentDetection(d.foregroundResolver(sess), d.agentMatcher.identifyKept, due)
		for _, ptyID := range sess.takeHarnessNamed() {
			sess.scanPaneForAgent(ptyID, reg)
		}
		// The transcript joins ride this tick rather than one of their
		// own. It runs only for a pane already known to be running a
		// harness that has a transcript and that has no join yet, so a
		// session that is fully joined, or that runs no agent at all,
		// does nothing here.
		sess.maintainAgentTranscripts(reg, d.paneAgentIdentifier(sess), taken)
		if d.noteSessionScanned(sess) {
			break
		}
		if sess.detectPending() || sess.sshOfferWaiting() {
			pending = true
		}
	}
	// The view-only transcripts are searched across sessions, since two
	// agents in one folder may sit in two of them. A search on its backoff
	// keeps the tick running until it is done.
	if d.searchViewTranscripts(reg) {
		pending = true
	}
	return pending
}

// sshOfferScan is one look of agentMonitor while the agent features are off:
// the foreground of each pane that printed, for the offer to add a machine
// and nothing else. It reports whether a login waits to be old enough.
func (d *Daemon) sshOfferScan() bool {
	quietTicks := detectQuietTicks(d.agentDetectInterval)
	now := time.Now().UnixNano()
	pending := false
	for _, sess := range d.manager.AllSessions() {
		due := func(ptyID string) bool {
			pty := sess.GetPTY(ptyID)
			return pty == nil || pty.sshOffer.waiting() || pty.detectScanDue(now, quietTicks)
		}
		sess.scanSSHOffers(d.foregroundResolver(sess), due)
		if sess.sshOfferWaiting() {
			pending = true
		}
	}
	return pending
}

// paneAgentIdentifier reports the working directory and build version of the
// agent in a pane, which is what a searched transcript candidate is checked
// against before it is believed.
func (d *Daemon) paneAgentIdentifier(sess *Session) func(ptyID string) agentIdentity {
	resolve := d.foregroundResolver(sess)
	return func(ptyID string) agentIdentity {
		info, running := resolve(ptyID)
		if !running {
			return agentIdentity{}
		}
		// The agent's own process, not the wrapper above it: a transcript is
		// checked against the agent's directory and build, and a shell that
		// launched it has neither.
		det, ok := d.agentMatcher.identifyDetail(info)
		if ok {
			info = det.proc
		}
		id := paneAgentIdentity(info)
		id.agent = ok
		if ok && d.agentMatcher.registry != nil {
			id.resumed, _ = d.agentMatcher.registry.ResumedSessionID(det.harness, info.argv)
			id.continued = id.resumed == "" && d.agentMatcher.registry.Continues(det.harness, info.argv)
		}
		return id
	}
}

// foregroundResolver returns the resolve function the agent detector and the
// output-driven exit probe share: the foreground process of a pane's controlling
// terminal, or not-running when the PTY is gone or has exited.
func (d *Daemon) foregroundResolver(sess *Session) func(ptyID string) (foregroundInfo, bool) {
	return func(ptyID string) (foregroundInfo, bool) {
		pty := sess.GetPTY(ptyID)
		if pty == nil || pty.IsExited() {
			return foregroundInfo{}, false
		}
		// A pane whose process is on another machine is asked about there.
		// Reading a pid here would read nothing, because there is no process
		// on this machine, and every tier that starts from the foreground
		// process would give up.
		//
		// The answer arrives in the same struct the local read produces, so
		// nothing downstream knows or cares which machine looked: the rules,
		// the manifests and the user's configuration stay here, with the
		// window. See remotePane.Foreground.
		if info, running, remote := pty.remoteForeground(); remote {
			return info, running
		}
		shellPID := pty.ShellPID()
		info, running := foregroundProcess(shellPID)
		// Stamped after the resolve, and outside the running check, because the
		// shell pid is a fact about the pane rather than about what the pane is
		// running: foregroundProcess reports not-running whenever it cannot read
		// the foreground group, and the shell is alive either way. See
		// WindowState.ShellPID.
		info.shellPID = shellPID
		return info, running
	}
}

// stallMonitor applies the agent-state output-stall heuristic to every live
// session, demoting panes that reported working but have gone quiet to idle
// after the screen tier has had a last look at them. It is the fallback for
// agents that never report their own state and is strictly secondary to
// explicit reports (see Session.applyStallHeuristic). It exits when the daemon
// context is cancelled, and does nothing at all when the heuristic is disabled.
//
// It sleeps until the earliest working pane could stall, and arms no timer
// while no pane is working. A pane starts working through a change to its
// session's state, which raises the stall latch and makes the monitor work
// out its deadline again. Output only moves a deadline later, so the timer
// firing early costs one look and a new deadline. A pane the screen tier kept
// working has a deadline in the past, and is looked at again every interval,
// as every pane was before.
func (d *Daemon) stallMonitor() {
	if d.agentStallTimeout <= 0 {
		return
	}
	// Look again at a pane kept working often enough to demote within a
	// fraction of the timeout, but never spin: at least once a second, at most
	// once every ten.
	interval := min(max(d.agentStallTimeout/4, time.Second), 10*time.Second)
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()

	for {
		if at, ok := d.nextStallCheck(interval); ok {
			timer.Reset(time.Until(at))
		} else {
			timer.Stop()
		}
		select {
		case <-d.ctx.Done():
			return
		case <-d.wakes.stall.C():
			d.wakes.stall.Take()
		case <-timer.C:
			d.wakes.stallTicks.Add(1)
			d.stallScan(time.Now())
		}
	}
}

// nextStallCheck is when stallMonitor next looks, and false when no pane is
// working. A deadline already past is a pane the last look kept working: it is
// looked at again after interval.
func (d *Daemon) nextStallCheck(interval time.Duration) (time.Time, bool) {
	if d.agentsOff.Load() {
		return time.Time{}, false
	}
	var next int64
	found := false
	for _, sess := range d.manager.AllSessions() {
		at, ok := sess.nextStallAt(d.agentStallTimeout, func(ptyID string) int64 {
			if pty := sess.GetPTY(ptyID); pty != nil {
				return pty.LastOutput()
			}
			return 0
		})
		if ok && (!found || at < next) {
			next, found = at, true
		}
	}
	if !found {
		return time.Time{}, false
	}
	now := time.Now()
	at := time.Unix(0, next)
	if !at.After(now) {
		at = now.Add(interval)
	}
	return at, true
}

// stallScan is one look of stallMonitor at every session.
func (d *Daemon) stallScan(now time.Time) {
	if d.agentsOff.Load() {
		return
	}
	reg := d.agentMatcher.registry
	for _, sess := range d.manager.AllSessions() {
		sess.applyStallHeuristic(now, d.agentStallTimeout, func(ptyID string) int64 {
			if pty := sess.GetPTY(ptyID); pty != nil {
				return pty.LastOutput()
			}
			return 0
		}, func(ptyID string) bool {
			// The last look before the pane is called idle. A stalled pane
			// emits nothing, so the scan the output path would have run is
			// the one that never happens.
			return sess.scanStalledPane(ptyID, reg)
		})
	}
}

// isDaemonRunningAt checks if a daemon is listening on the given socket path.
func isDaemonRunningAt(socketPath string) bool {
	conn, err := net.DialTimeout("unix", socketPath, time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func (d *Daemon) writePidFile() error {
	if d.sharedProcess {
		// The pid is the host's. kill-server signals the pid in this file.
		return nil
	}
	pidPath := d.manager.SocketPath() + ".pid"
	return os.WriteFile(pidPath, []byte(strconv.Itoa(os.Getpid())), 0600)
}

// IsDaemonRunning checks if a daemon is already running.
func IsDaemonRunning() bool {
	socketPath, err := GetSocketPath()
	if err != nil {
		return false
	}
	return isDaemonRunningAt(socketPath)
}

// GetDaemonPID is defined in platform-specific files:
// - daemon_unix.go for Unix/Linux/macOS
// - daemon_windows.go for Windows
