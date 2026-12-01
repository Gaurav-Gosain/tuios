package session

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"

	"tuios.dev/vt/dnd"

	"github.com/Gaurav-Gosain/tuios/internal/debuglog"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"

	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/google/uuid"

	"tuios.dev/progresume"
	"tuios.dev/progstatus"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guestenv"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/memtrim"
	"github.com/Gaurav-Gosain/tuios/internal/panescope"
	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
	"github.com/Gaurav-Gosain/tuios/internal/scrollclear"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/Gaurav-Gosain/tuios/internal/shellinteg"
)

// debugEnabled returns true if debug logging is enabled via TUIOS_DEBUG_INTERNAL env var
func debugEnabled() bool {
	return debuglog.Enabled()
}

// debugLog logs a message only if debug mode is enabled
func debugLog(format string, args ...any) {
	if debugEnabled() {
		log.Printf(format, args...)
	}
}

// KeptFlags are the flags of an agent's command line that its manifest keeps
// across a resume (harness.Resume.KeepFlags and KeepOptions), such as
// --model opus, and the harness they were read from: a resume of any other
// harness ignores them. The detector reads them on the poll that already
// reads the agent's process, and replaces them each time it sees the harness
// again, so an agent started with no kept flags clears them. A value is
// replaced whole and never changed in place, since copies of a window share
// it.
type KeptFlags struct {
	Harness string   `json:"harness"`
	Flags   []string `json:"flags,omitempty"`
}

// WindowState represents the serializable state of a window.
type WindowState struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	CustomName string `json:"custom_name,omitempty"`
	X          int    `json:"x"`
	Y          int    `json:"y"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Z          int    `json:"z"`
	Workspace  int    `json:"workspace"`
	Minimized  bool   `json:"minimized,omitempty"`
	// MinimizedAt is when the window was minimized, in Unix nanoseconds, and
	// 0 while it is not. The daemon stamps it on every write that minimizes
	// a window and clears it on restore (stampMinimizedLocked), so every
	// client lists the minimized windows in one order, the order they were
	// minimized in, and a client push never sets it.
	MinimizedAt  int64  `json:"minimized_at,omitempty"`
	PreMinimizeX int    `json:"pre_minimize_x,omitempty"`
	PreMinimizeY int    `json:"pre_minimize_y,omitempty"`
	PreMinimizeW int    `json:"pre_minimize_w,omitempty"`
	PreMinimizeH int    `json:"pre_minimize_h,omitempty"`
	PTYID        string `json:"pty_id"`                  // Reference to daemon-managed PTY
	IsAltScreen  bool   `json:"is_alt_screen,omitempty"` // Alternate screen buffer active (for mouse forwarding)
	// IsFloating marks a window the user lifted out of the tiling. It is synced
	// because it is an input to every peer's layout arithmetic: a peer that does
	// not know a pane floats still counts it among the tiled panes, tiles it
	// back into the box, and pushes the result, which destroys the float on the
	// client that made it and moves every shared PTY twice. The zero value is a
	// tiled window, which is what every older client and older state reads as.
	IsFloating bool `json:"is_floating,omitempty"`
	// Zoomed marks a pane the user blew up to fill the content region. It is
	// synced for the reason IsFloating is, and for a second one that is not a
	// matter of taste: zooming resizes the shared PTY. toggleZoom routes the
	// zoomed rectangle through Window.Resize, and a PTY has one size, so a peer
	// that does not know a pane is zoomed counts it among the tiled panes,
	// tiles it back into the box and pushes that, which drops the zoom on the
	// client that asked for it and leaves every client drawing a guest grid the
	// shell is not running in. tmux shares resize-pane -Z across attached
	// clients for the same arithmetic.
	//
	// The flag travels; the rectangle does not. A zoomed pane covers the
	// content region of the client that zoomed it, and that box is that
	// client's own render size less the agreed reserve. A peer recomputes it
	// against its own bounds, the way it recomputes a tiled layout. See
	// applyZoomState. The zero value is an unzoomed window, which is what every
	// older client and older state reads as.
	Zoomed bool `json:"zoomed,omitempty"`
	// PreZoomX/Y/W/H are the rectangle the pane had before it was zoomed, and
	// they travel with the flag for the same reason the PreMinimize four do: any
	// client may be the one that unzooms, and under a floating or untiled layout
	// nothing else will ever put the pane back. Without them a peer's unzoom
	// restored a pane to 0x0.
	PreZoomX int `json:"pre_zoom_x,omitempty"`
	PreZoomY int `json:"pre_zoom_y,omitempty"`
	PreZoomW int `json:"pre_zoom_w,omitempty"`
	PreZoomH int `json:"pre_zoom_h,omitempty"`
	// Host names the machine this window's process runs on, and it is empty for
	// every window whose process is on the daemon that owns the session, which
	// is every window unless someone asked otherwise.
	//
	// A session holding one of these is what a global session is. There is no
	// second kind of session and no flag that says so: the field is on the
	// window because the machine is a property of the process, not of the
	// session it is grouped under, and that is what lets `tuios ls`, the verbs,
	// the mailbox and hooks keep working on such a session with no special
	// case. The zero value is a window on this machine, which is what every
	// older client and every older state file reads as.
	Host string `json:"host,omitempty"`
	// HostLink is the state of the link a window on another machine runs
	// over, empty while it is up: "reconnecting" while the link is lost and
	// the far machine keeps the process for its grace. HostLinkUntil is when
	// that grace ends, in unix seconds. Both are live facts, filled into every
	// snapshot and never stored. See remote_pane.go.
	HostLink      string `json:"host_link,omitempty"`
	HostLinkUntil int64  `json:"host_link_until,omitempty"`
	// HostEnded is why a pane on another machine cannot come back, set with
	// HostLink "ended". Like HostLink it is true only while it is true and
	// is filled from the live pane on every snapshot.
	HostEnded string `json:"host_ended,omitempty"`
	// HostKeysLost counts the times input typed into a pane on another
	// machine was dropped because the link dropped before it was sent. A live
	// fact like HostLink. A client tells the person when it goes up.
	HostKeysLost int `json:"host_keys_lost,omitempty"`
	// ScreenStopped is set while the daemon has stopped feeding the pane's
	// terminal emulator after it failed again and again: the program runs
	// and the clients draw its output, but a new client, capture-pane and
	// find see the screen from before. A live fact, like HostLink. See
	// pane_vt_fault.go.
	ScreenStopped bool `json:"screen_stopped,omitempty"`
	// Recording is set while record-pane writes the pane to an asciicast
	// file. The rail marks the pane, so a person sees that what it prints
	// goes to a file. A live fact, like ScreenStopped. See pane_record.go.
	Recording bool `json:"recording,omitempty"`
	// Cwd is the working directory of the window's shell process, captured on the
	// daemon side when saving resurrection state. On cold-start restore a fresh
	// shell is respawned here. Empty for live state syncs (clients do not set it).
	Cwd string `json:"cwd,omitempty"`
	// StartDir is the folder the window's first process started in. The
	// daemon fixes it when it makes the window, and the shell's cd and OSC 7
	// never move it, so a grant can be held to it. Clients never set it.
	StartDir string `json:"start_dir,omitempty"`
	// Note is the pane's return note: one short line that says what the pane
	// is for or what comes next. Only the set-note verb writes it, so a client
	// sync never moves it, and it is saved with the session. Empty for none.
	Note string `json:"note,omitempty"`
	// CwdHost names the machine the pane's shell last reported its folder on,
	// when that is not the machine the pane runs on: the pane is running ssh.
	// Empty otherwise. A live fact, filled into every snapshot and never
	// stored. A client lists no files for such a pane, because Cwd is not a
	// folder on any disk it can reach.
	CwdHost string `json:"cwd_host,omitempty"`
	// DnDAccepts and DnDOffers say the pane's program registered for drag
	// and drop (OSC 72): it takes drops, or offers drags. DnDID is the
	// multiplexer id it used. A live fact like CwdHost: a client that
	// attached after the program started never saw the registration. See
	// dnd_registration.go.
	DnDAccepts bool `json:"dnd_accepts,omitempty"`
	DnDOffers  bool `json:"dnd_offers,omitempty"`
	DnDID      int  `json:"dnd_id,omitempty"`
	// DnDOwner is the process group the registration is bound to, which a
	// client on this machine checks as the daemon does.
	DnDOwner int `json:"dnd_owner,omitempty"`
	// Unplaced marks a window the daemon created whose X/Y/Width/Height are a
	// nominal box rather than a position anyone chose. The daemon has no viewport
	// and cannot place a window; a client that receives an unplaced window puts it
	// where it would have put one of its own and clears the flag on its next sync.
	//
	// The default is the safe one: a state without the field (an older client, or
	// resurrection state written before this existed) reads as placed, which is
	// exactly the pre-existing behavior of trusting the geometry as sent.
	Unplaced bool `json:"unplaced,omitempty"`
	// AgentState is the semantic state of an agent running in this pane
	// (working, needs_input, idle, done, errored). It is daemon-owned: a pane
	// reports it through the set-agent-state verb and clients never set it, so it
	// is retained across a client sync the same way Cwd and Options are. The zero
	// value (empty) is AgentStateNone and is omitted from serialized state, so
	// older state and older clients read back as "no agent", the pre-existing
	// behavior.
	AgentState AgentState `json:"agent_state,omitempty"`
	// AgentMessage is an optional short note the pane reported alongside its
	// state, e.g. what it is waiting for. Daemon-owned, like AgentState.
	AgentMessage string `json:"agent_message,omitempty"`
	// AgentKind is what sort of block a needs_input state is: "approval" for a
	// yes or no on something the agent proposed, "question" for one that wants
	// an answer in words, empty when the source did not say. It is taken from
	// the rule that matched, or guessed from the reported message, and is
	// meaningless in any other state. Daemon-owned like AgentState, and empty in
	// older state, which reads as "not said".
	AgentKind string `json:"agent_kind,omitempty"`
	// AgentWaitsOn is what the pane's screen says its agent still runs after
	// its turn, such as "1 background shell" (harness waits_on). It is read
	// on each screen look and shown only beside done and idle; see
	// agentWaitsOn.
	AgentWaitsOn string `json:"agent_waits_on,omitempty"`
	// AgentReason is why the state a reader is shown differs from AgentState,
	// empty when it does not. The one value is AgentReasonSilent: a pane whose
	// hooks reported working and then stopped reporting, shown as unknown
	// while AgentState stays working underneath (see agent_silent.go). The
	// next state the daemon sets clears it. Daemon-owned like AgentState.
	// Additive: an older peer drops it and keeps drawing working.
	AgentReason string `json:"agent_reason,omitempty"`
	// AgentStateAt is the unix-nano time AgentState was last set. It is stamped
	// daemon-side and drives the output-stall heuristic (see applyStallHeuristic).
	// A title or screen look that reads back its own claim unchanged does not
	// restamp it (see lookRepeatsClaim).
	AgentStateAt int64 `json:"agent_state_at,omitempty"`
	// AgentHarness is the harness id the reporting source named, empty when
	// nothing named one (the foreground detector never does). It is synced
	// because a client-side alert has to be able to say which harness stopped;
	// the ranked source that won stays daemon-side, where get-agent-state reads
	// it from the claim.
	AgentHarness string `json:"agent_harness,omitempty"`
	// CompletionSeq counts the turns this pane has finished: it goes up by one
	// each time the agent goes from working to idle, done or unknown after
	// working for a few seconds (see agent_turns.go). A client compares it with
	// the value it saw when its user last focused the pane to tell a finished
	// turn nobody has looked at. Daemon-owned like AgentState. Zero, which is
	// what an older daemon sends, means no turn has been counted.
	CompletionSeq uint64 `json:"completion_seq,omitempty"`
	// AgentSessionID is the harness's own id for the conversation running in
	// the pane, as a hook reported it (Claude Code's session_id, for one). It
	// is what a later resume names, and it is how a hook event from a nested
	// or foreign session is told apart from the pane's own. It is kept when the
	// agent exits, so the last conversation a pane ran can still be resumed,
	// and it is replaced when another session reports into the pane. It is
	// daemon-owned and never set by a client.
	AgentSessionID string `json:"agent_session_id,omitempty"`
	// AgentSessionHarness is the harness AgentSessionID belongs to, as the
	// report that set the id named it. It is kept with the id rather than read
	// from AgentHarness, because the harness attribution is cleared when the
	// agent leaves the pane and the id is not: a resume after a restart needs
	// both, and by then the agent is long gone. Daemon-owned like
	// AgentSessionID. Empty in state written before it existed, and a resume
	// then falls back to AgentHarness.
	AgentSessionHarness string `json:"agent_session_harness,omitempty"`
	// AgentFlags are the flags the pane's agent was started with that its
	// manifest keeps across a resume. Kept when the agent exits, like
	// AgentSessionID. Daemon-owned. A pointer, because WindowState is copied
	// by value all over the daemon and this is rarely set.
	AgentFlags *KeptFlags `json:"agent_flags,omitempty"`
	// AgentMeta is what the pane reported about its agent through
	// set-agent-meta (model, context, cost, a summary), in the order the keys
	// first arrived. Daemon-owned like AgentState, display only, and cleared
	// when the agent leaves the pane. Additive: an older peer drops it and a
	// state without it reads as "the pane said nothing". See agent_meta.go.
	AgentMeta []AgentMetaToken `json:"agent_meta,omitempty"`
	// AgentQueued is how many messages wait in the pane's delivery queue to be
	// typed when its agent comes to rest (queue-prompt). Daemon-owned like
	// AgentMeta and never set by a client. Additive: zero, which is what an
	// older daemon sends, means nothing is queued. See verb_queue.go.
	AgentQueued int `json:"agent_queued,omitempty"`
	// AgentDraftHeld is true while the person's draft in the agent's input
	// box holds the next queued message (agent_queue_draft.go). Daemon-owned
	// like AgentQueued. Additive: false, which is what an older daemon sends,
	// means nothing is held.
	AgentDraftHeld bool `json:"agent_draft_held,omitempty"`
	// AgentSettled marks an agent the person put away: the agents view draws
	// it on the Settled shelf until it needs the person again. Only
	// mark-attention settle and unsettle set it, and the daemon clears it when
	// the agent asks, errors, finishes a turn, sends the person mail or leaves
	// the pane (see agent_settle.go). Daemon-owned like AgentQueued and never
	// set by a client. Additive: false, which is what an older daemon sends,
	// means not settled.
	AgentSettled bool `json:"agent_settled,omitempty"`
	// AgentQuiet marks a pane whose finished turns, questions and failures do
	// not reach the person's Inbox or the client's alerts. The agent state and
	// its events do not change, and an approval still reaches the person. Only
	// set-agent-quiet sets it (see agent_quiet.go). Daemon-owned like
	// AgentQueued and never set by a client. Additive: false, which is what an
	// older daemon sends, means not quiet.
	AgentQuiet bool `json:"agent_quiet,omitempty"`
	// AgentSubagents is how many subagents the pane's agent is running, as its
	// hooks reported them (see agent_subagents.go). Daemon-owned like
	// AgentQueued and never set by a client. Additive: zero, which is what an
	// older daemon sends, means none.
	AgentSubagents int `json:"agent_subagents,omitzero"`
	// AgentSubagentList is the subagents themselves, running and finished a
	// moment ago, in start order: what each was asked to do, the tool it
	// runs, and how it ended (see agent_subagents.go). At most
	// subagentListMax, with bounded strings. Daemon-owned like
	// AgentSubagents and never set by a client: a push's copy is replaced
	// with the daemon's. Additive: an older peer drops it on decode, and an
	// empty list beside a count, which is what an older daemon sends, means
	// the daemon did not say, so a client draws the count alone.
	AgentSubagentList []SubagentInfo `json:"agent_subagent_list,omitempty"`
	// ProgramStatus is the pane's OSC 7501 records (the Program Status
	// Protocol), the root first, with title and msg already made safe to
	// draw. Daemon-owned like AgentMeta and never set by a client. Additive:
	// an older peer drops it on decode, and nil, which is what an older
	// daemon sends, means the pane reported nothing. See program_status.go.
	ProgramStatus []ProgramStatusRecord `json:"program_status,omitempty"`
	// ProgramResume is the pane's OSC 7577 record, in the state file only.
	// Session.ResurrectionState reads it from the pane for each save, and a
	// restore takes it off before the state goes live, so no client and no
	// other machine ever gets it. See program_resume.go.
	ProgramResume *SavedProgram `json:"program_resume,omitempty"`
	// Popup marks a transient floating pane that runs one command and closes
	// when the command exits. It is session state, not a client's own, for the
	// two reasons IsFloating and Zoomed are: a peer that does not know the pane
	// is a popup counts it among the tiled panes and tiles it back into the box,
	// which destroys the popup on the client that opened it; and the box sizes
	// the shared PTY, so two clients disagreeing about it hand one shell two
	// sizes. A popup is always floating, so both flags travel together.
	//
	// The flag travels; the rectangle does not. See PopupWidth below. The zero
	// value is an ordinary window, which is what every older client and older
	// state reads as.
	Popup bool `json:"popup,omitempty"`
	// PopupWidth and PopupHeight are the size the caller asked for, as the
	// caller wrote it: "60" for cells, "60%" for a share of the content region.
	// The request travels rather than the resolved box because the box is
	// measured against one client's content region, and a peer of another size
	// measures the same request against its own. This is the split zoom makes
	// between its flag and its rectangle, applied to a size the user chose.
	//
	// Empty means the caller named no size and the client uses
	// PopupDefaultWidth or PopupDefaultHeight.
	PopupWidth  string `json:"popup_width,omitempty"`
	PopupHeight string `json:"popup_height,omitempty"`
	// PopupDim is daemon-owned: nil inherits the client's popup or modal dim;
	// a present zero disables it. The struct pointer preserves zero over gob.
	PopupDim *config.PopupDim `json:"popup_dim,omitempty"`
	// Scratch marks the session's scratch terminal: the one shell the
	// toggle_scratch key shows as a popup and hides again. A hidden scratch
	// terminal is Minimized, and every list a user reads leaves it out, the
	// dock's minimized entries above all. There is at most one per session.
	// It is set at creation by the popup verb and, like Popup, is the
	// daemon's: a push cannot set or clear it.
	Scratch bool `json:"scratch,omitempty"`
	// ScratchName keys a scratch pane: empty or "scratch" for the built-in
	// scratch terminal, the entry's name for a [[keybindings.command]] entry
	// of type scratch. A session has at most one scratch pane per name. It is
	// the daemon's, like Scratch.
	ScratchName string `json:"scratch_name,omitempty"`
	// Rail marks the pane a client draws in its rail's pane section, and
	// holds the command line the client's config gave it, which is how a
	// client tells its own pane from one another config asked for. Empty for
	// every other window. The pane sits on a scratch-range workspace that no
	// client shows, so no layout, tiler or workspace list reaches it, and
	// the lists a user reads leave it out. It is set at creation by the
	// rail-pane verb and is the daemon's, like Scratch: a push cannot set or
	// clear it. See verb_rail_pane.go.
	Rail string `json:"rail,omitempty"`
	// Stack and StackIndex put the window in a stack: panes that share one
	// tile of the split tree, one open and the others as title rows. Every
	// client lays the stack out from them, as from IsFloating, so a client
	// pushes them. The zero values are a window in no stack, which is what
	// every older client and state reads as.
	Stack      string `json:"stack,omitempty"`
	StackIndex int    `json:"stack_index,omitempty"`
	// Kind says what draws the window: "terminal" (empty), or for a window
	// a renderer draws natively, "view", "web" or "app" (plan 5.1). URI names
	// what such a window shows, such as tuios://review/<pane> or a page. Both
	// are set when the window is made and are the daemon's, like Scratch: a
	// push can neither set nor clear them. Such a window still has a PTY, and
	// its program prints a one-line placeholder for a terminal client.
	Kind string `json:"kind,omitempty"`
	URI  string `json:"uri,omitempty"`
	// ForegroundCmd is the base name of the program running in the pane's
	// foreground, empty while the pane sits at its login shell. It is what lets a
	// row say "nvim" instead of repeating a title every pane in one directory
	// shares. Daemon-owned and refreshed by the agent detector's existing poll,
	// so it costs no extra process reads and may be one poll out of date, which
	// is fine for a label.
	ForegroundCmd string `json:"foreground_cmd,omitempty"`
	// SSHOffer is set while the pane's foreground program is an interactive
	// ssh or mosh login to a machine that no [hosts] entry reaches, so the
	// client can offer to add it. Nil otherwise. Daemon-owned and refreshed
	// by the detection poll, like ForegroundCmd. See ssh_offer.go.
	SSHOffer *SSHOffer `json:"ssh_offer,omitempty"`
	// ShellPID is the process id of the pane's shell, as the daemon that spawned
	// it knows it. Zero means the daemon has no live process for the pane, which
	// is every window with no PTY and every window on a build that predates the
	// field.
	//
	// It is here so the client can corroborate the directory the pane reports
	// over OSC 7 against the one the kernel holds for its shell (see
	// app.cwdIsSpoofed). The pane writes the OSC 7 string, so it is the pane's
	// word; the shell's working directory is the kernel's, and it is the only
	// second source there is. Without this a daemon-backed pane, which is every
	// pane in the default deployment, had nothing to check against and a pane
	// could steer the rail's delete at a folder it is not in.
	//
	// The pid rather than a daemon-resolved path, for two reasons. A path stamped
	// on the detector's poll is up to one poll old, so every `cd` would read as a
	// disagreement for two seconds and blink the file actions off; the pid does
	// not go stale, because the client reads /proc at the moment it lists. And
	// the pid costs nothing to collect: it is a field on the PTY, not a read.
	//
	// The client process always runs on the pane machine, in every deployment
	// tuios has, including `tuios ssh` and `tuios-web` (see app/link_open.go), so
	// a pid from the daemon names a process the client can read.
	//
	// json:"-" keeps it off disk. Resurrection state is JSON and outlives the
	// processes it describes, so a pid saved there would name whatever process
	// later reused the number, and the client would corroborate against a
	// stranger. The wire is gob, which ignores the json tag, so the field still
	// travels. It is stamped where the PTY is created, so a new pane is checkable
	// at once, and refreshed on the agent detector's poll, like ForegroundCmd.
	// The poll is the authority: it corrects the stamp and clears it when the
	// shell goes.
	ShellPID int `json:"-"`
	// Grants is what the pane's process may do through tuios, by grant name,
	// when it was given grants of its own: at start (start-agent, fan and
	// new-window take grants) or later with set-pane-grants. Nil means it
	// holds the default of [agents.permissions]; ["none"] means it holds
	// nothing. Daemon-owned: the daemon enforces the grants from its
	// own table (pane_grants.go), a client sync can neither set nor clear
	// this copy, and it is saved so a restored pane holds what it held.
	// Older peers and older state read it as absent, which is the default.
	Grants []string `json:"grants,omitempty"`
	// StartedBy names the pane whose call created this one: a process in
	// that pane ran new-window, split-window, start-agent, fan or
	// new-worktree. Nil when the call came from outside every pane or over a
	// link. Daemon-owned like Grants: a client sync can neither set nor clear
	// it, and it is saved so a restored pane keeps it. Older peers and older
	// state read it as absent.
	StartedBy *PaneRef `json:"started_by,omitempty"`
	// AgentLink is set on an agent pane another agent started: StartedBy is
	// then its parent, and this is the rest of the chain. Nil for every other
	// pane. Daemon-owned like StartedBy, and saved, so a restored or handed
	// over pane keeps it. See agent_parent.go.
	AgentLink *AgentLink `json:"agent_link,omitempty"`
	// ChainDepth is how many panes lead from a pane nobody started to this
	// one, along StartedBy: 1 for a pane that such a pane started. Every
	// pane a pane made counts, a shell too, so a shell in between does not
	// start the count again. Zero for a pane with no StartedBy. Daemon-owned
	// like StartedBy, and saved, so the depth holds after the panes above
	// close. agents.max_depth is held to it (agent_depth.go).
	ChainDepth int `json:"chain_depth,omitempty"`
	// Delegation is set on an agent pane the delegate verb started: the
	// task's role, how it runs, and where it is. Nil for every other pane.
	// Daemon-owned like AgentLink, and saved, so a handed over pane keeps
	// it. See verb_delegate.go.
	Delegation *Delegation `json:"delegation,omitempty"`
}

// Delegation is the record of a task one agent handed to a child agent with
// delegate. It is written when the child gets its prompt and changed only by
// the daemon: when the child asks a question, and once when it finishes.
// The record is replaced on every change, never written in place, because
// older copies of the state share it.
type Delegation struct {
	// Role names the job: implementation, research, review, design, test
	// or general.
	Role string `json:"role"`
	// Isolation is shared, the parent's checkout, or worktree, a worktree
	// made from the parent's commit.
	Isolation string `json:"isolation"`
	// Mode is async, the call returned at once, or wait, the call waited
	// for the outcome.
	Mode string `json:"mode"`
	// By is the pane whose call delegated the task, empty for a call from
	// outside every pane. A wake of the parent is typed with its authority.
	By string `json:"by,omitempty"`
	// Parent is the pane the result is mailed to, nil when there is none: a
	// delegate with wait from outside every pane.
	Parent *PaneRef `json:"parent,omitempty"`
	// Worktree is the worktree the child works in, and Base the commit it
	// was made from, for worktree isolation.
	Worktree string `json:"worktree,omitempty"`
	Base     string `json:"base,omitempty"`
	// StartedAt is the unix-milli time the prompt was typed. A state the
	// child reaches after it is the child's answer to the task.
	StartedAt int64 `json:"started_at"`
	// State is working, asking, done, errored, closed or stopped.
	// FinishedAt is the unix-milli time it became done, errored or stopped,
	// zero before.
	State      string `json:"state"`
	FinishedAt int64  `json:"finished_at,omitempty"`
	// AskedAt is the unix-milli time the child came to a question, zero
	// while it asks none. QuestionMail is the message that told the parent,
	// zero when no message was sent (an approval, or a call that waited).
	AskedAt      int64  `json:"asked_at,omitempty"`
	QuestionMail uint64 `json:"question_mail,omitempty"`
	// ResultMail is the message that carried the answer to the parent, zero
	// when none was sent.
	ResultMail uint64 `json:"result_mail,omitempty"`
}

// AgentLink is what a child agent pane knows of the agent that started it,
// beyond the parent pane itself (WindowState.StartedBy).
type AgentLink struct {
	// Harness is the parent's harness id when the child started, empty when
	// nothing named one.
	Harness string `json:"harness,omitempty"`
	// AgentSessionID is the parent harness's own conversation id when the
	// child started, empty until a hook reported one.
	AgentSessionID string `json:"agent_session_id,omitempty"`
	// Root is the first agent of the chain: the parent's root, or the parent
	// when it has none.
	Root PaneRef `json:"root"`
	// Depth is how many links lead from the root to this pane: 1 for a child
	// of the root. It is at most agentLinkMaxDepth.
	Depth int `json:"depth"`
}

// PaneRef names a pane by its session and window id.
type PaneRef struct {
	Session string `json:"session"`
	Window  string `json:"window"`
}

// SerializedBSPNode represents a BSP tree node for serialization
type SerializedBSPNode struct {
	WindowID   int                `json:"window_id"`
	SplitType  int                `json:"split_type"`
	SplitRatio float64            `json:"split_ratio"`
	Left       *SerializedBSPNode `json:"left,omitempty"`
	Right      *SerializedBSPNode `json:"right,omitempty"`
}

// SerializedBSPTree represents a BSP tree for serialization
type SerializedBSPTree struct {
	Root         *SerializedBSPNode `json:"root,omitempty"`
	AutoScheme   int                `json:"auto_scheme"`
	DefaultRatio float64            `json:"default_ratio"`
}

// SessionState represents the complete serializable state of a session.
type SessionState struct {
	Name string `json:"name"`
	// Tasks are the session's task cards, oldest first, and NextTaskID
	// numbers the next one. Daemon-owned: only the task verbs write them,
	// and retainDaemonExclusive keeps them through a client sync. They are
	// saved, so a card and its history survive a restart. See task.go.
	Tasks      []TaskState `json:"tasks,omitempty"`
	NextTaskID uint64      `json:"next_task_id,omitempty"`
	// DisplayName is an optional user-facing label. Name stays the identity: it
	// keys the session map, names the resurrection file, is exported as
	// TUIOS_SESSION into every pane, and is what every verb's session parameter
	// resolves against. Renaming for display must not disturb any of that, which
	// is why the label is a field of its own rather than a write to Name.
	//
	// Empty means unnamed, and every reader falls back to Name, so a session that
	// was never renamed reads exactly as it did before this field existed.
	DisplayName string `json:"display_name,omitempty"`
	// WindowMoves is the newest windows that moved between this session and
	// another (see window_move_session.go). A client that sees a window leave
	// or arrive in a push looks it up here, and says the window moved rather
	// than that it closed or was made. Daemon-owned and never saved.
	WindowMoves []WindowMove `json:"-"`
	// SidebarWidth and SidebarCollapsed are the rail as the user last left it.
	// They are session state rather than a per-client preference because the
	// rail is chrome, and chrome that differs between two clients of one session
	// is chrome they cannot both draw: the panes' box is settled across every
	// client (see LayoutReserve), so a rail one client folded and another did
	// not costs the wider one a blank band. Sharing them means the usual case is
	// that there is nothing to reconcile.
	//
	// A zero width means the client had no stored preference and is not a
	// request to narrow anyone's rail. Collapsed is a plain flag, and its zero
	// value (an open rail) is what state written before this existed reads as,
	// which is the pre-existing behaviour.
	SidebarWidth     int  `json:"sidebar_width,omitempty"`
	SidebarCollapsed bool `json:"sidebar_collapsed,omitempty"`
	// Sidebar is whether the session shows the rail: SidebarShown,
	// SidebarHidden, or empty when no client has said yet. Only
	// MsgSidebarVisibility writes it (see sidebar_visibility.go); a push never
	// carries it, and retainDaemonExclusive keeps the daemon's copy whatever a
	// push holds. A client too old to read it keeps its own rail, which is
	// what every client did before the field existed.
	Sidebar string `json:"sidebar,omitempty"`
	// LayoutGen is the layout generation the pushing client tiled its
	// windows in: the generation of the last session resize it took. The
	// daemon keeps a push's rectangles out when it is older than the
	// session's, and clears the field. Zero is a client too old to say. See
	// layout_gen.go.
	LayoutGen uint64 `json:"layout_gen,omitempty"`
	// DaemonLayout is the Version at which the daemon last changed a split
	// tree or a zoom itself (split-window, zoom-window, swap-window,
	// resize-window, move-window --beside), zero when it never has. A client
	// that applies a state carrying a newer one than it has seen sends its
	// rectangles of the new layout, which the daemon does not compute while
	// a client shows the session. A tree that another client changed leaves
	// it alone, so that client's push is not answered with a stale one. A
	// push does not carry it.
	DaemonLayout int `json:"daemon_layout,omitempty"`
	// Accent is an optional accent for the session, recorded verbatim the way
	// Options are: the daemon has no palette and does not interpret it. Clients
	// read it as a colour name from the ANSI sixteen or as a hex literal, and an
	// empty or unreadable value means they pick the session's colour themselves.
	// It lives here rather than in a client-side file because it has to survive a
	// reattach and be the same for every client attached to this session.
	Accent string `json:"accent,omitempty"`
	// Note is the session's return note: one short line that says what the
	// session is for or what comes next, shown when a person comes back to
	// it. Only the set-note verb writes it, so canonical state wins over any
	// client sync, and it is saved with the session. Empty for none.
	Note string `json:"note,omitempty"`
	// Restored marks a session the daemon rebuilt from saved state and that no
	// client has attached to since. Nothing else at session level says so: the
	// layout is back but every shell under it is new, and the only evidence was
	// a per-pane banner that scrolls away. The daemon sets it on restore and
	// clears it on the first attach, so it answers "why is this session here"
	// for exactly as long as the question is unanswered.
	//
	// Daemon-owned: clients never send it, and false is what every older client
	// and every pre-existing state file reads back as.
	Restored bool `json:"restored,omitempty"`
	// Global marks a session that is meant to hold panes from more than one
	// machine. Nothing in the daemon behaves differently for one: the panes on
	// other machines work the same way in any session, and a global session
	// with only local panes is an ordinary session. What the mark does is tell
	// the clients where to file it, which is its own group in the rail rather
	// than under the machine whose daemon happens to be holding it.
	//
	// Daemon-owned: it is set when the session is created, or later by
	// set-session-space with global, so a client sync that omits it must not
	// clear it. False is what every
	// older client and every state file written before this reads back as.
	Global bool `json:"global,omitempty"`
	// Space is the name of the group of related sessions this one is filed
	// under, or empty for a session in none. It is only a label: a space has no
	// record of its own and ends when its last session leaves it. A global
	// session is never in one.
	//
	// Daemon-owned: only set-session-space and new-session write it, so a
	// client sync never moves it, and an empty value from a client is not a
	// request to leave. Empty is what every older client and every state file
	// written before it reads back as.
	Space string `json:"space,omitempty"`
	// Rank is the session's place in the session order every client lists:
	// 1 is first. Zero is a session nobody placed, which lists after every
	// placed one, in creation order. One order for the daemon, so a session
	// moved up on one client's rail moves on every rail, the phone's over SSH
	// too, and stays there across a daemon restart.
	//
	// Daemon-owned: only set-session-order writes it, so a client sync never
	// moves it. Zero is what every older client and every state file written
	// before it reads back as.
	Rank int `json:"rank,omitempty"`
	// StartDir is the session's start directory (see Session.startDir), as
	// it was when the state was saved. ResurrectionState stamps it, and a
	// restore sets it again, so the chosen start directory survives a daemon
	// restart. Only the save reads this field:
	// a client push may carry a copy of it into canonical state, and
	// ResurrectionState writes the in-memory value over that copy before
	// every save. Empty in state written before it existed, and such a
	// session starts its new windows where the daemon did.
	StartDir string `json:"start_dir,omitempty"`
	// LastUsed is when the person last used the session, in unix
	// nanoseconds (see Session.lastUsed), as it was when the state was saved.
	// ResurrectionState stamps it and a restore sets it again, so a bare
	// attach after a daemon restart still lands on the session the person
	// used last. Only the save and the restore read it. Zero in state written
	// before it existed, and for a session nobody has used.
	LastUsed int64 `json:"last_used,omitempty"`
	// KittyGraphics and SixelGraphics are the graphics the session's last
	// attached client draws (Session.GraphicsCapabilities), as they were when
	// the state was saved. ResurrectionState stamps them and a restore sets
	// them again before it spawns a shell. The restore runs before any client
	// attaches, so without them every restored shell was told
	// TERM_PROGRAM=TUIOS where it had been told ghostty, and Claude Code
	// resumed in it lost Shift+Enter (see guestenv.TermProgram).
	KittyGraphics bool `json:"kitty_graphics,omitempty"`
	SixelGraphics bool `json:"sixel_graphics,omitempty"`
	// Worktree is the daemon's record of the git worktree this session's
	// directory is, or nil for a session that is not in one. Daemon-owned and
	// omitted when nil, which is what every older client and state file reads.
	// See worktree.go.
	Worktree         *WorktreeInfo  `json:"worktree,omitempty"`
	Windows          []WindowState  `json:"windows"`
	FocusedWindowID  string         `json:"focused_window_id,omitempty"`
	CurrentWorkspace int            `json:"current_workspace"`
	WorkspaceFocus   map[int]string `json:"workspace_focus,omitempty"` // workspace -> focused window ID
	// FocusHistory is newest-first per workspace. Unlike WorkspaceFocus, which
	// names the pane currently selected there, it lets a close return to the
	// pane the user visited immediately before it.
	FocusHistory map[int][]string `json:"focus_history,omitempty"`
	// FocusUnmoved marks a push whose focus is the one its client was last
	// given: nobody at that client moved the focus, the workspace or the
	// strip since. Such a push says nothing about the focus, so the daemon
	// keeps the session's. A client pushes for reasons of its own, such as a
	// new layout generation, and its push could reach the daemon after a
	// peer's focus move it had not seen yet. Taken as sent, it moved the focus
	// back for everyone. False from an older client, whose push is taken as
	// sent. Read and cleared by the daemon, never stored.
	FocusUnmoved bool `json:"focus_unmoved,omitempty"`
	// FocusByCommand marks a push whose focus a command moved, not the
	// person at the client: a routed run-command, or keys sent to the client
	// with send-keys or a tape. Every pane may run run-command by default, so
	// a move like that is an agent's, and it must not end the person's
	// approval hold as if they had turned to the pane (approvals.go,
	// noteFocused). False from an older client. Read and cleared by the
	// daemon, never stored.
	FocusByCommand bool `json:"focus_by_command,omitempty"`
	// TilingUnmoved marks a push whose tiling mode (AutoTiling, LayoutMode
	// and WorkspaceLayoutModes) is the one its client was last given or last
	// pushed:
	// nobody at that client turned tiling on or off or changed the layout
	// since. Such a push says nothing about the tiling mode, so the daemon
	// keeps the session's. It is FocusUnmoved for the tiling mode: a client
	// that pushed for a reason of its own while a peer's tiling switch was
	// on its way turned tiling back for everyone, and it refused the peer's
	// broadcast as older than its own push, so the switch was lost. False
	// from an older client, whose push is taken as sent. Read and cleared by
	// the daemon, never stored.
	TilingUnmoved bool `json:"tiling_unmoved,omitempty"`

	MasterRatio float64 `json:"master_ratio"`
	AutoTiling  bool    `json:"auto_tiling"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	// Input mode (window-management vs terminal) is deliberately absent: it is
	// per-viewer, not per-session. It used to live here, which meant one client
	// entering terminal mode flipped the input mode of every other client
	// attached to the same session. Clients own their own mode.
	//
	// BSP tiling state

	// WorkspaceNames maps a workspace number to its optional label. A workspace
	// with no entry here is unnamed and renders as its number. Naming one is a
	// daemon-owned change so it survives a reattach and every attached client
	// sees it. A workspace's number is its position, and a move renumbers the
	// name with the rest of the workspace (see workspace_renumber.go).
	WorkspaceNames map[int]string `json:"workspace_names,omitempty"`
	// IconNames maps a window ID to the name its program gave with OSC 1, the
	// one an unnamed workspace shows while the window is its active one. OSC 0
	// does not set it (vt.Callbacks.ExplicitIconName). It is a live fact,
	// filled into every snapshot from the daemon's emulators and never stored,
	// so a value a client sends back is dropped. It is a map on the session
	// and not a field of WindowState because the daemon copies WindowState by
	// value in hundreds of places, and a field there grew each one.
	IconNames map[string]string `json:"icon_names,omitempty"`
	// WorkspaceOrder is a display order saved by a build that arranged the
	// workspaces without renumbering them. It is read so such a state still
	// loads, applied once as a renumber when the session is restored, and never
	// written: a move renumbers the workspaces instead.
	WorkspaceOrder []int `json:"workspace_order,omitempty"`
	// WorkspaceTabKeys is, by workspace number, the herdr tab number of the
	// workspace: a number of its own that moves with it through a renumber, so
	// a herdr tab id read before a move names the same tab after it. Nil until
	// a session is first renumbered or a tab closes, and then every
	// workspace's key is its number. Daemon-owned: a client push never sets
	// it. See workspace_renumber.go.
	WorkspaceTabKeys map[int]int `json:"workspace_tab_keys,omitempty"`
	// NextWorkspaceTabKey is the next tab key to hand out. Keys are never
	// reused, as herdr's tab numbers are not.
	NextWorkspaceTabKey int `json:"next_workspace_tab_key,omitempty"`

	WorkspaceTrees  map[int]*SerializedBSPTree `json:"workspace_trees,omitempty"`  // BSP tree per workspace
	WindowToBSPID   map[string]int             `json:"window_to_bsp_id,omitempty"` // Window UUID -> BSP int ID
	NextBSPWindowID int                        `json:"next_bsp_window_id,omitempty"`
	TilingScheme    int                        `json:"tiling_scheme,omitempty"` // Default auto-insertion scheme
	// WorkspaceMasterRatio is the master-stack split, keyed by workspace, the way
	// this state already keys the focus, the names, the order and the BSP trees.
	// The ratio is the session's rather than any one client's (a PTY has one
	// size, which is why MasterRatio was settled here to begin with), and a
	// workspace is what a ratio belongs to: BSP split ratios have been
	// per-workspace state for as long as they were carried at all, and
	// master-stack's single flat value was the odd one out. Each client kept a
	// private per-workspace memory of it and never sent it, so a client that had
	// not visited a workspace laid that workspace out at its own configured ratio
	// and pushed the result back, taking another client's tuned value away from
	// the whole session.
	//
	// Absent means what state written before this field existed meant: MasterRatio
	// alone, which is the ratio in force on the workspace CurrentWorkspace names.
	// A peer too old to send this is read exactly that way and behaves as it
	// always did. MasterRatio stays beside this and keeps that same meaning, so an
	// older peer reading this state still gets the one value it understands. An
	// entry-less map says the same nothing as an absent one and is read the same
	// way, which matters because gob drops a nil map and sends an empty one, so
	// both forms reach a reader.
	WorkspaceMasterRatio map[int]float64 `json:"workspace_master_ratio,omitempty"`
	// WorkspaceStackRatio is the other split of the three pane master-stack
	// layout, keyed by workspace: the top stacked pane's share of the height. It
	// is session state for the reason WorkspaceMasterRatio is, and it follows the
	// same rules. Absent, or with no entry for a workspace, means the stacked
	// panes split the height equally, which is what every client did before the
	// field existed, so an older peer that never sends it changes nothing.
	WorkspaceStackRatio map[int]float64 `json:"workspace_stack_ratio,omitempty"`
	// WorkspaceMasterSplits is the size of every other master-stack pane a
	// user resized, keyed by workspace: the masters' shares, the stack's, and
	// the grid's rows and cells. See layout.MasterSplits. It is session state
	// for the reason WorkspaceMasterRatio is and follows the same rules. A
	// workspace with no entry shares that space equally, which is what every
	// client did before the field existed, so an older peer that never sends
	// it changes nothing.
	WorkspaceMasterSplits map[int]layout.MasterSplits `json:"workspace_master_splits,omitempty"`
	// WorkspaceLayoutModes is which tiling layout each workspace chose, keyed by
	// workspace. A workspace gets an entry when a layout row names it directly,
	// so a session can run stacked in one workspace and scrolling in another.
	// Absent, or with no entry for a workspace, means the workspace follows the
	// session's LayoutMode, which is what every client did before the field
	// existed, so an older peer that never sends it changes nothing.
	WorkspaceLayoutModes map[int]string `json:"workspace_layout_modes,omitempty"`
	// WorkspaceMasterLayout is each workspace's master-stack shape: where the
	// masters go and how many there are. Only MsgMasterLayout writes it (see
	// master_layout.go); a push never carries it, and retainDaemonExclusive
	// keeps the daemon's copy whatever a push holds. A workspace with no entry
	// is laid out with the configured default, which is what every client did
	// before the field existed.
	WorkspaceMasterLayout map[int]MasterLayoutState `json:"workspace_master_layout,omitempty"`
	// WorkspaceHasCustom says, per workspace, whether the panes there sit where a
	// user put them rather than where the tiler would. It is what the retile on a
	// workspace switch is skipped on, and it is the session's answer for the same
	// reason the master ratio above is: a PTY has one size, so two clients showing
	// one workspace have to agree about whether the tiler owns it.
	//
	// It was each client's own before this. A client that had never been to a
	// workspace held no entry for it, read that as "not custom", retiled the
	// workspace on its first visit and pushed the tiler's rectangles, which took
	// away, for every client, the layout another client had arranged by hand.
	//
	// The rectangles themselves are not carried with it. They are already here,
	// on WindowState.X/Y/W/H, for every window on every workspace, and a second
	// copy of them keyed by workspace would be the older of two answers to one
	// question. This says which of the two authorities owns the rectangles that
	// are already on the wire, and nothing more.
	//
	// Absent means what state written before this field existed meant: no
	// workspace is custom, which is how a client with no entries behaved and how
	// an older peer still behaves. An entry-less map says the same nothing and is
	// read the same way, which matters because gob drops a nil map and sends an
	// empty one, so both forms reach a reader. An entry that is present and false
	// is a client saying a workspace stopped being custom, which is not the same
	// as saying nothing, and the merges below keep the two apart.
	WorkspaceHasCustom map[int]bool `json:"workspace_has_custom,omitempty"`
	// LayoutMode is which tiling layout the session uses: "bsp", "master-stack"
	// or "scrolling". It sits beside the BSP topology it selects between, which
	// was already carried here; without it a scrolling session came back as a BSP
	// one on reattach, because the topology survived and the mode that reads it
	// did not.
	//
	// Empty means unstated, and a client that receives it leaves its own mode
	// alone. That is what makes the field additive: state written before it
	// existed, and clients that never send it, behave exactly as they did.
	LayoutMode string `json:"layout_mode,omitempty"`
	// NumWorkspaces is how many workspaces this session has. The daemon-side
	// operations bound workspace indices by it; it used to be a constant 9
	// duplicated here to keep this package free of a config import, which meant
	// the daemon disagreed with a client configured for any other number.
	// Zero means unstated, and the bound falls back to defaultWorkspaces.
	NumWorkspaces int `json:"num_workspaces,omitempty"`
	// SessionID is the session's id, stamped on every save so a restored
	// session keeps it. Empty in state written before it existed, and such a
	// session gets a new id on restore.
	SessionID string `json:"session_id,omitempty"`
	// ResurrectionVersion tags the on-disk state schema. It is stamped by
	// SaveSessionForResurrection (not by clients) and checked on load so that
	// state written by a newer, incompatible tuios is archived rather than
	// misinterpreted. Absent (0) means pre-versioning state, which is a
	// structural subset of the current schema and loads fine.
	ResurrectionVersion int `json:"resurrection_version,omitempty"`
	// Version counts the daemon-side mutations of this state: every headless
	// window operation bumps it, a client sync does not. It is the daemon's
	// answer to "how much have I changed since you last looked", and it is
	// stamped on every state the daemon hands out.
	Version int `json:"version,omitempty"`
	// BaseVersion is the Version a client last saw, echoed back on the state it
	// pushes. It says which daemon state the client's snapshot was built from, so
	// the daemon can tell a current sync from one that predates its own
	// mutations. Zero means a client that predates state versioning; its syncs
	// are taken at face value, as they were before.
	BaseVersion int `json:"base_version,omitempty"`
	// PushOrigin and PushSeq name the push that carries this state: which
	// client connection sent it, and how many pushes that connection had sent
	// to this session counting this one. TUIClient.UpdateState stamps them and
	// the daemon consumes them; a state the daemon hands out never carries
	// them. See PushSeen.
	PushOrigin string `json:"-"`
	PushSeq    uint64 `json:"-"`
	// PushSeen is, for each client connection attached to the session, the
	// newest of its pushes the daemon had merged when it handed this state out.
	// It is what lets a client tell a broadcast built before its own last push
	// from one built after it. Without that a client that pushed while a
	// peer's broadcast was on its way to it applied the broadcast afterwards,
	// took the peer's older view over its own newer one, and was never told
	// otherwise: the daemon held the client's push, sent it to everyone else,
	// and a client is never sent its own push back. Two clients were left
	// showing a pane zoomed and not zoomed for good. See
	// TUIClient.PredatesOwnPush. Wire only: it is about connections, which do
	// not survive a restart, so it is never saved.
	PushSeen map[string]uint64 `json:"-"`
	// PushTable says the daemon keeps the push table. The table is empty
	// until a client of the session pushes, and an empty map does not
	// survive the wire, so PushSeen alone cannot tell "no push merged yet"
	// from a daemon that keeps no table. A client that has pushed refuses
	// a state with the flag and no entry for it. Wire only, like PushSeen.
	PushTable bool `json:"-"`
	// LayoutTreeOps says the session's clients send their BSP trees as ops.
	// Wire only: this daemon always sets it, because a v0.12 client reads it
	// and sends its trees in its pushes without it.
	LayoutTreeOps bool `json:"-"`
	// ScratchWorkspaces says every attached client shows a scratch group
	// from its own workspace. This daemon always sets it, because a v0.12
	// client reads it. Wire only.
	ScratchWorkspaces bool `json:"-"`
	// SnapshotSeq numbers the copies of the state the session hands out, in
	// the order they were taken. A copy is taken under the state lock and sent
	// after it is released, and the daemon sends from more than one goroutine
	// (a client's push is answered from its connection, a daemon-side change
	// from wherever it was made), so two copies can reach a client in the
	// opposite order to the one they were taken in. The client applying the
	// older one last went back to a state the session had left: a window the
	// daemon had just opened disappeared from it. A client drops any copy
	// numbered below one it has already applied. Zero is a daemon that does
	// not number them. Wire only, like PushSeen.
	SnapshotSeq uint64 `json:"-"`
	// changeSeq is the session's change count when this copy was taken. See
	// Session.changeSeq. It is unexported, so it never goes on the wire or to
	// disk: it orders the copies the daemon sends, and only the daemon reads
	// it.
	changeSeq uint64
	// Options is a daemon-owned key/value store for session options set through
	// the JSON verb protocol (set-option / get-option). It is additive: older
	// clients and older on-disk state simply omit it. Keys are advisory names;
	// the daemon records them verbatim so a later get-option can read them back
	// and an attached TUI can apply the ones it understands.
	Options map[string]string `json:"options,omitempty"`
	// PaneReportBg and PaneReportFg are the ground the pushing client paints
	// behind pane content (appearance.pane_background) and the ink it gives
	// default-coloured text there, as #rrggbb. The daemon's emulators answer a
	// program's OSC 11 and OSC 10 queries with them, because it is the daemon's
	// emulator that answers and only the client knows what it draws. Empty
	// means nothing is painted, which keeps the emulator's own answer; an older
	// client never sends them and gets exactly that. The last client to push
	// wins, as it does for the rest of what a client owns here.
	PaneReportBg string `json:"pane_report_bg,omitempty"`
	PaneReportFg string `json:"pane_report_fg,omitempty"`
	// PaneReportPalette is the pushing client's host terminal's own sixteen
	// ANSI colours, as sixteen comma-separated #rrggbb entries with an empty
	// entry for a slot the host did not answer for. The daemon's emulators
	// answer a program's OSC 4 query for a slot nothing else has set with it.
	// Empty keeps the emulator's own answers, which is what an older client
	// gets. A string rather than a list, so there is nothing to bound: the
	// daemon reads the first sixteen well-formed entries and ignores the rest.
	PaneReportPalette string `json:"pane_report_palette,omitempty"`
	// PaneGeometry is the session's agreed intra-box layout arithmetic: the
	// inputs that decide how the panes' box is partitioned and how much of each
	// rectangle a guest may draw in. See PaneGeometryState for why it is session
	// state and not a per-client preference.
	//
	// Nil means unstated (an older peer, or state written before this existed),
	// and a client that receives nil keeps its own configured values, which is
	// the pre-existing behaviour.
	PaneGeometry *PaneGeometryState `json:"pane_geometry,omitempty"`
	// ScrollStrip is the scrolling layout's strip as the session has it, on the
	// workspace this state names. It travels with CurrentWorkspace and means
	// nothing without it: each workspace keeps its own strip.
	//
	// Nil means unstated (a client too old to know the field, or state written
	// before it existed), and a client that receives nil keeps the strip it has,
	// which is the behaviour that predates this. A pointer rather than a plain
	// field because the offset's zero, a strip at its left end, is the commonest
	// position there is, and gob omits a zero-valued field from the wire: a plain
	// int (or a *int, which gob flattens to one) would send "scrolled home" as
	// "nothing to say". A non-nil pointer to a struct survives, which is what
	// makes home a value this can carry.
	ScrollStrip *ScrollStripState `json:"scroll_strip,omitempty"`
	// WorkspaceScrollColumns is the scrolling layout's columns on each
	// workspace: which panes each column holds, top to bottom, and how wide it
	// is.
	//
	// It is layout intent on the same terms as WorkspaceTrees, which carries the
	// BSP layout's splits and ratios. Before it existed the strip kept only its
	// offset, so anything that rebuilt a session from its state brought every
	// column back one pane wide at the default width: a column widened with the
	// width key lost the width and two stacked panes came back side by side. A
	// session switch is exactly such a rebuild, which is how it was reported.
	//
	// A column's width moves rectangles, so it is also the kind of thing two
	// clients have to agree on: a pane's PTY has one size, and two clients
	// holding different widths for its column drag it between them.
	//
	// Nil means unstated, and a client that receives nil keeps the columns it
	// has, which is the behaviour that predates the field.
	WorkspaceScrollColumns map[int][]SerializedScrollColumn `json:"workspace_scroll_columns,omitempty"`
	// columnsByOp marks a push from a client that sends the columns as
	// MsgScrollColumns ops: the merge keeps the session's columns over the
	// push's. Set by the daemon on receipt, never on the wire.
	columnsByOp bool
}

// SerializedScrollColumn is one column of the scrolling layout.
//
// Panes are named by their window ID rather than by the integer a client
// numbers them with. The integers are that client's own, and naming panes by
// them would make the columns mean something only alongside a mapping that has
// to be restored first and kept in step.
type SerializedScrollColumn struct {
	// Windows are the panes in the column, top to bottom.
	Windows []string `json:"windows"`
	// Proportion is the column's width as a share of the screen, and zero is
	// the default width.
	Proportion float64 `json:"proportion,omitempty"`
	// FixedWidth is the column's width in cells, and zero means it goes by
	// Proportion.
	FixedWidth int `json:"fixed_width,omitempty"`
	// Active is the index in Windows the column is focused on.
	Active int `json:"active,omitempty"`
}

// PaneGeometryState carries the appearance settings that change cell geometry.
//
// A pane's PTY has exactly one size, and every client attached to a session is
// looking at the same PTYs, so every input to pane geometry has to be identical
// across attached clients. The outer box is already settled (the session size
// is the minimum over clients, and the chrome reserve is negotiated; see
// LayoutReserve); these are the inputs to the arithmetic inside that box. Two
// clients that disagree on them partition the same box into different
// rectangles, or the same rectangles into different guest grids, and drag the
// shared PTYs back and forth between the two answers on every state push.
//
// The line is deliberate: anything that moves a rectangle is session state,
// anything purely visual (theme, colours, glyphs, border style, title
// position, dimming) stays per-client and riceable. Border style and title
// position are visual because they draw on cells the pane already reserves;
// they never change how many cells it gets.
type PaneGeometryState struct {
	// SharedBorders merges tiled panes' border boxes into single dividers,
	// which changes both the rectangles (a divider column is kept between
	// panes) and the guest grid inside each rectangle (a borderless pane hands
	// its guest the whole rectangle rather than the rectangle less its border).
	SharedBorders bool `json:"shared_borders,omitempty"`
	// PaneGap is the cells of empty ground the tiler keeps between
	// neighbouring panes.
	PaneGap int `json:"pane_gap,omitempty"`
	// ScrollColumnWidth is how wide a column is in the scrolling layout, as a
	// percent of the screen, before anything resizes it. It decides every
	// column's cell width in that layout and so belongs here rather than in a
	// client's own config: two clients disagreeing about it would hand the same
	// pane two different widths.
	//
	// Zero is a peer that has not said, on the same terms as a nil
	// PaneGeometry: an older client, or state written before the field existed.
	// The receiving client keeps its own configured value.
	ScrollColumnWidth int `json:"scroll_column_width,omitempty"`
}

// ScrollStripState is the scrolling layout's strip, shared across the clients
// attached to one session.
//
// The strip is one long row of columns and the viewport is a window onto it, so
// where it is scrolled to is a place in the session rather than a property of a
// screen: two clients holding one offset are looking at the same place, which is
// what a shared session means. That is safe for the same reason it is wanted:
// the panes' box is identical on every client (the session's size is the
// minimum over them and the chrome reserve the maximum, so GetContentWidth
// agrees everywhere), so one offset puts the same columns on every screen.
//
// It is not a rectangle. A pane's rectangle is what one client's size and the
// shared layout came to between them and must never be adopted from a peer; an
// offset is an input to that arithmetic, like the master ratio and the column
// width beside it.
type ScrollStripState struct {
	// ViewportX is how many cells the strip is scrolled by, from its left end.
	ViewportX int `json:"viewport_x"`
}

// paneIO is where a pane's bytes come from and go to.
//
// A pane on this machine gets the pty the daemon spawned, which is what this
// has always been. The type is narrowed to the four operations a PTY actually
// performs on it, out of the nine xpty.Pty carries, because the other five
// cannot be answered honestly by anything that is not a local file: a stream to
// another machine has no file descriptor, no name on this filesystem, and no
// command of its own to start.
//
// Those four are the entire seam between "a pane is a process here" and "a pane
// is a process somewhere else". Nothing else in PTY touches the handle: the
// emulator, the scrollback, the sequenced ring buffer and every subscriber path
// are already indifferent to where the bytes came from, which is why a pane on
// another machine can reuse all of it rather than needing a second
// implementation of it.
type paneIO interface {
	io.ReadWriteCloser
	Resize(width, height int) error
}

// PTY represents a daemon-managed pseudo-terminal.
type PTY struct {
	ID string
	// kittyReplay is the pane's kitty graphics commands, for a client that
	// restores the pane later. See kitty_replay.go.
	kittyReplay kittyReplayLog
	// largeSlot is the pane's one slot for a write of more than largeFrame
	// bytes, and largeSince when the write holding it took it, in unix
	// nanoseconds, or 0. See Write.
	largeSlot     chan struct{}
	largeSlotOnce sync.Once
	largeSince    atomic.Int64
	// deliveryHold keeps other input out while the daemon types a prompt
	// and its Enter. See delivery_hold.go.
	deliveryHold deliveryHold
	// sessionID is the session the pane was made in. home is the session
	// it belongs to now, which move-window with to_session changes. Every
	// callback the pane makes reads home, so its events, focus and place
	// reach the session that shows it. See window_move_session.go.
	sessionID string
	home      atomic.Pointer[Session]
	// windowID is the window the pane was made for, for the line its exit
	// writes to the log. A window keeps its ID when it moves to another
	// session, and a PTY never serves another window.
	windowID string
	// probeTail is the end of the last output chunk, so a probe split across
	// two reads is still seen. Only readOutput touches it.
	probeTail []byte
	// probeJoin is scanNestProbes' scratch for the tail and the start of the
	// next chunk, so a join costs no allocation.
	probeJoin [2 * nestProbeMax]byte
	// host is the machine the process is on, empty for this one. It is what
	// tells the two halves of exit detection apart: a pane here has an
	// exec.Cmd to wait on, and a pane elsewhere has only its stream ending.
	host string
	pty  paneIO
	cmd  *exec.Cmd
	// proc is the pane's process: cmd's for a pane started here, and one
	// found by its pid for a pane adopted across an exec, which has no
	// exec.Cmd. Nil for a pane on another machine. See monitorExit.
	proc *os.Process
	// procStart is proc's start time, read when it was started or adopted,
	// 0 when unknown. It makes the shell a spawn root. See spawn_trust.go.
	procStart uint64
	// reap holds back the reap of a process that has exited while a handoff
	// writes the panes down. See pty_reap.go.
	reap reapGate
	// gate, readMu, quiesced and resumed stop and restart the reader without
	// losing a byte, and respMu and respWake do the same for the replies the
	// emulator sends the program. vtDone closes when vtWriter returns. See
	// pty_quiesce.go.
	gate     *readGate
	readMu   sync.Mutex
	quiesced bool
	resumed  chan struct{}
	respMu   sync.Mutex
	respWake chan struct{}
	vtDone   chan struct{}
	// frozen holds the pane's size and cell size from the quiesce to Resume,
	// so nothing changes the emulator, the kernel's window size or the
	// replies after the pane is written down. frozenW and frozenH (guarded by
	// streamMu) and frozenCellW and frozenCellH (guarded by winsizeMu) are
	// the last asked meanwhile, which Resume applies. See pty_quiesce.go.
	frozen                   atomic.Bool
	frozenW, frozenH         int
	frozenCellW, frozenCellH int
	// rawLog appends every byte the process writes, when TUIOS_PTY_LOG asks
	// for it, and is nil otherwise. See pty_log.go.
	rawLog *ptyLogger
	ctx    context.Context
	cancel context.CancelFunc

	// Terminal emulator: maintains scrollback, screen state, cursor position
	// This persists across client disconnect/reconnect
	terminal vt.Terminal
	// terminalMu guards the daemon-side VT emulator (p.terminal) and the
	// p.width/p.height it is sized to. This is the daemon process; it is a
	// different lock from app.OS.terminalMu and the two never coexist.
	//
	//   LOCK ORDER (within the daemon):
	//       PTY.terminalMu  ->  (nothing)
	//
	//   It is a leaf lock. No holder may take p.outputMu, send on a channel,
	//   or touch p.pty while holding it. Resize deliberately drops it before
	//   calling p.pty.Resize, and vtWriter drops it between queue items, for
	//   exactly that reason: p.pty operations are syscalls that can block, and
	//   the subscriber/capture paths take the read side constantly.
	//
	//   NOT REENTRANT. Size, SetCellSize, Resize, GetTerminalState,
	//   CaptureContent and vtWriter must not call one another
	//   (UpdatePixelDimensions calls SetCellSize and Size in sequence, not
	//   nested, which is why it is written that way).
	terminalMu sync.RWMutex
	width      int
	height     int

	// Output ring buffer that drives resubscribe catch-up.
	// outputSeq is the total number of bytes this PTY has ever produced, so the
	// buffer holds the stream's last outputPos bytes ending at outputSeq. It is
	// what lets a resubscribing client be resumed where it left off instead of
	// being handed the buffer from the top.
	// The ring starts empty and grows with the output, by powers of two from
	// 1 KiB, until it reaches outputRingMax; from there it is a fixed ring that
	// shifts in half steps. It holds what a ring of outputRingMax would hold at
	// every point, so a pane that prints only a prompt keeps a few KiB, not 64.
	// The slice header is written by appendToBuffer under outputMu, and only
	// with streamMu held, which is how broadcast reads its length without
	// outputMu.
	outputMu     sync.RWMutex
	outputBuffer []byte
	outputPos    int
	outputSeq    int64
	// outputTaps get a copy of every chunk appended after they were added.
	// Guarded by outputMu. See output_tap.go.
	outputTaps []*outputTap
	// resizeMarks are the stream positions resizes took effect at, oldest
	// first, kept while the ring still holds bytes either side of them plus
	// the newest one behind the ring, which is the width the ring's first
	// byte was laid out at.
	resizeMarks []resizeMark

	// paneMarks holds the pane marks already reported for the subscriptions
	// of the moment, as paneMark bits. See pane_marks.go.
	paneMarks atomic.Uint32

	// Subscribers for raw output streaming.
	subscribers   map[string]*ptySubscriber
	subscribersMu sync.RWMutex
	// subscriberCount is len(subscribers), kept beside the map so the
	// emulator's callbacks can read it. They run under terminalMu, and
	// subscribeLocked takes terminalMu under subscribersMu, so taking
	// subscribersMu there would be the other order.
	subscriberCount atomic.Int32
	// graphicsAt is when the pane last wrote a kitty graphics command that
	// is not a query, in unix nanoseconds, zero if never. See
	// holdForSlowSubscribers.
	graphicsAt atomic.Int64
	// gfx cuts the output into text and frames for the subscribers. Used
	// by broadcast only, under streamMu. See kitty_frames.go.
	gfx gfxScanner
	// unbroadcast is how many bytes the ring holds that broadcast has not
	// cut yet: readOutput appends a read before it broadcasts it.
	unbroadcast atomic.Int64
	// reads counts the reads broadcast has cut. Used by broadcast only.
	reads uint64
	// framesSkipped counts frames dropped for a client that was behind.
	framesSkipped atomic.Int64
	// streamsCut counts the client streams gapped because their queue filled.
	streamsCut atomic.Int64
	// framed counts the client streams turned to frames, and framedLogAt is
	// when the daemon log last said so. See pty_frames.go.
	framed, framedLogAt atomic.Int64
	// framesSent counts the frames sent to the pane's clients, framesPaced
	// those sent after the client reported the last one drawn, and
	// framesUnpaced those sent when no report came in frameDrawnWait.
	framesSent, framesPaced, framesUnpaced atomic.Int64
	// The pacing state. See graphics_backpressure.go.
	paceWake    chan struct{}
	holding     atomic.Bool
	holdSpent   bool // readOutput only
	holds       atomic.Int64
	holdsRanOut atomic.Int64
	heldNanos   atomic.Int64
	// terminalTook counts the frames pacing clients reported their
	// terminal took, and spentAt is its value when the last hold ran out.
	terminalTook atomic.Uint64
	spentAt      uint64 // readOutput only
	// readOutput only: when reportPacing last wrote, and what.
	pacingReportAt time.Time
	pacingReported pacingCounts

	// debug mirrors TUIOS_DEBUG_INTERNAL, read once when the PTY is built.
	// broadcast runs per chunk per subscriber, and a debugLog there costs an
	// os.Getenv (which takes the process-wide environment lock) plus a boxed
	// argument slice on every call, whether or not the flag is set. The env var
	// is set from the --debug flag before any PTY exists, so a value read here
	// is the value the run was started with.
	debug bool

	exited   bool
	exitedMu sync.RWMutex
	// exitedCh closes with exited. Made on first use: see exitedChan.
	exitedCh chan struct{}
	exitCode int
	// exitSignal is the signal that ended the process, 0 when it exited on
	// its own. See ExitSignal.
	exitSignal atomic.Int32
	// keepOpen is set for a pane that stays after its process exits, and
	// writes the exit status into it. Nil for every other pane. See
	// keep_open.go.
	keepOpen *exitNote
	// closeOnExit is set for a pane whose window closes when its process
	// exits, even with no client attached (new-window's close_on_exit, a
	// plugin's pane). The close itself is the onExit closure; this is what a
	// live handoff writes down so the next image builds the same closure.
	// Set once at creation.
	closeOnExit bool

	// Single-goroutine VT writer channel. Closed by readOutput on exit so
	// vtWriter's range terminates.
	vtWriteChan chan vtChunk
	// screenStopped is set when vtWriter stops feeding the emulator after
	// repeated faults. See pane_vt_fault.go.
	screenStopped atomic.Bool
	// recording is set while record-pane writes the pane to a file. See
	// pane_record.go.
	recording atomic.Bool
	// faultNotices holds the fault notices not yet put into the stream, in
	// the order the faults happened. See pane_vt_fault.go.
	faultNotices faultNoticeQueue
	// focusReporting is whether the guest had focus reporting on after the
	// last write to the emulator. Only vtWriter reads and writes it. See
	// focus_report.go.
	focusReporting bool
	// hasFocus reports whether this pane has focus. Nil for a PTY made
	// outside a session. See Session.paneHasFocus.
	hasFocus func() bool

	// streamMu puts a resize at one position in the pane's stream. readOutput
	// holds it across appending a chunk, broadcasting it and queueing it for
	// the emulator, so a resize taken under it lands between the same two
	// bytes on the daemon's emulator and on every subscriber's. Without that
	// the two sides change width at different bytes and disagree for good
	// about where the line in between wrapped.
	streamMu sync.Mutex
	// vtClosed records that readOutput has closed vtWriteChan, so a resize
	// arriving during teardown does not send on a closed channel. Guarded by
	// streamMu, which readOutput also holds to close.
	vtClosed bool

	// askedW and askedH are the size the session's clients last asked this
	// pane to be, and leases the size leases held on it, by holder. Both are
	// guarded by streamMu. See pane_lease.go.
	askedW, askedH int
	leases         map[string]paneLease
	// noClients is set while no TUI client shows the pane's session. A fit
	// lease sizes the pane only then. See pane_lease.go.
	noClients atomic.Bool
	// leadOwner is the viewer that holds latest in the pane's session, ""
	// when none does. Guarded by streamMu. See viewer_latest.go.
	leadOwner string
	// leaseAt is when a lease last resized the pane, and leaseTimer the
	// resize put off until leaseInterval has passed since. Both guarded by
	// streamMu.
	leaseAt    time.Time
	leaseTimer *time.Timer
	// spawnW and spawnH are the size the pane was made at, which is the
	// size of the stream before its first resize mark. Set once.
	spawnW, spawnH int

	// winsizeMu serializes writes of the real PTY's window size, and guards
	// the cell size in pixels they are computed from. Resize takes it under
	// streamMu; UpdatePixelDimensions takes it alone. It is held across the
	// ioctl, so it must not be taken under terminalMu.
	//
	// The cell size is kept so a resize carries the pixel size in the same
	// ioctl as the cell size. Two ioctls, one without pixels and one with,
	// gave the guest two SIGWINCHes for one resize. Zero means no client has
	// reported a cell size yet, and the pixel size stays zero.
	winsizeMu  sync.Mutex
	cellWidth  int
	cellHeight int

	// The window size writes are coalesced; see pty_winsize.go. spawnedAt is
	// set once at creation. The rest is guarded by winsizeMu, except
	// winsizeHeld, which is also read without it on the input path.
	spawnedAt             time.Time
	winsizeWritten        time.Time
	winsizeHeld           atomic.Bool
	heldWidth, heldHeight int
	winsizeTimer          *time.Timer
	winsizeClosed         bool
	// winsizeKeep finds a window size the pane's shell put back over the
	// last write. See pty_winsize.go.
	winsizeKeep winsizeKeep

	// vtSeq is the stream position the emulator has consumed, guarded by
	// terminalMu. It trails outputSeq by whatever is still queued.
	vtSeq int64
	// vtResizes counts the resizes the emulator has applied, guarded by
	// terminalMu. With vtSeq it makes the pane's revision (see paneMeta).
	vtResizes int64

	// Callback when PTY process exits, used by daemon to notify clients
	onExit func(ptyID string)
	// exitedAlone is told, before onExit, when the process exits without
	// the PTY having been closed and the window will not be kept open. See
	// Session.notePaneExitedAlone.
	exitedAlone func(ptyID string, shell bool, signal int)
	// ownShell is set when the pane runs the daemon's own shell on this
	// machine: it was started with no command and without close_on_exit.
	// That process ends when a person types exit, which is a person's close.
	// A pane given a command (an xpanes run, an agent, a fan) and one that
	// closes on exit end on their own, and a pane on another machine can end
	// with its link.
	ownShell bool

	// emit, when set, raises a control-plane event (output activity, bell, mode
	// change, process exit) already tagged with this PTY's window and PTY ID. It
	// is a no-op when the session has no event sink installed.
	emit func(SessionEvent)

	// lastOutput is the unix-nano time this PTY most recently produced output. It
	// is written on the PTY read goroutine and read by the daemon's output-stall
	// heuristic, so it is an atomic rather than guarded by a lock.
	lastOutput atomic.Int64

	// humanKeyAt is the unix-nano time a person last typed into this pane
	// through a client, focus and mouse reports left out. The delivery queue
	// waits for it to be queueTypingQuiet old. draftWatch, when set, runs on
	// every output chunk and every such key: the queue sets it while a draft
	// holds its next entry, so a change in the box re-arms the look. See
	// agent_queue_draft.go.
	humanKeyAt atomic.Int64
	draftWatch atomic.Pointer[func()]

	// lastAgentProbe is the unix-nano time of the last output-driven agent-exit
	// probe. It throttles the /proc read the probe does so a busy pane does not
	// re-check its foreground on every output chunk.
	lastAgentProbe atomic.Int64

	// lastScreenScan is the unix-nano time of the last output-driven screen scan,
	// throttling it the same way.
	lastScreenScan atomic.Int64

	// lastDetectScan is the unix-nano time the detection poll last read this
	// pane's foreground process, and detectSkips how many ticks have passed
	// over it since. Only the poll's goroutine touches them. See detectScanDue.
	lastDetectScan atomic.Int64
	detectSkips    atomic.Int32

	// sshOffer is the check for the offer to add a machine. See ssh_offer.go.
	sshOffer sshOfferCheck

	// screenSettle is the one-shot that scans the screen after a pane goes quiet.
	// It is a timer rather than a ticker so a silent pane costs nothing, which is
	// the rule the whole daemon is built to.
	//
	// The timer is built once and re-armed with Reset. Arming happens on every
	// chunk a pane emits, and a fresh time.AfterFunc there allocated a runtime
	// timer per chunk. screenLook is what it runs, held separately so the caller
	// does not have to build a closure per chunk either.
	screenSettleMu sync.Mutex
	screenSettle   *time.Timer
	screenLook     func()

	// agentProgress parks the most recent OSC 9;4 progress state the emulator
	// saw, as the state plus one so zero means none pending. The VT callback runs
	// on the vtWriter goroutine with the terminal lock held, where mutating
	// session state would re-enter that lock, so it only stores here and the PTY
	// read goroutine applies it on the output event that carried the sequence.
	agentProgress atomic.Int64
	// lastProgress is the most recent OSC 9;4 report, kept after it is
	// applied so a manifest's osc_progress rules can read it on any look. It
	// packs the state plus one into the high half and the percentage into the
	// low half, so zero means the pane has sent none.
	lastProgress atomic.Int64
	// agentNotify parks the most recent desktop notification (OSC 9, 777 or
	// 99) for the read goroutine, for the reason agentProgress does. See
	// agent_notify.go.
	agentNotify atomic.Pointer[paneNotification]

	// progStatus holds the pane's OSC 7501 records (program_status.go). The
	// emulator callback writes it under the terminal lock; the store has its
	// own leaf lock and calls nothing. progStatusDirty says it changed since
	// the vtWriter last handed it on.
	progStatus      progstatus.Store
	progStatusDirty atomic.Bool
	// resume is the pane's OSC 7577 token and record (program_resume.go),
	// nil for a pane with no token. Set before the pane's goroutines start
	// and not replaced after.
	resume *paneResume
	// chunkGroup is the foreground process group the PTY reader read for the
	// chunk the vtWriter is writing now, plus one, and 0 when it read none.
	// See PTY.reportGroup.
	chunkGroup atomic.Int64
	// progStatusApplyMu orders the copies of the records into the session
	// state. See Session.applyProgramStatus.
	progStatusApplyMu sync.Mutex

	// title is the last title this PTY's application set. The daemon reads every
	// byte of every window, so this is the freshest title anyone holds: a client
	// only sees the windows it is subscribed to, and its copy of the title stops
	// where its subscription did.
	title atomic.Pointer[string]
	// iconName is the name the pane's application last gave with OSC 1, for
	// the label of an unnamed workspace. See WindowState.IconName.
	iconName atomic.Pointer[string]
	// place is where the shell is: its directory from OSC 7 (seeded from the
	// spawn directory) and the git branch there. See session_place.go.
	place placeRecord
	// dnd is what the program said about drag and drop. See
	// dnd_registration.go.
	dnd dndRegistration
	// marks is the emulator's OSC 133 marker list, kept for its origin: a
	// command's prompt row is stored against it. See shell_commands.go.
	marks *vt.SemanticMarkerList
	// cwdCheck paces the read of where the shell is that output drives. See
	// pane_cwd_check.go.
	cwdCheck paneCwdCheck
	// shell follows the shell's commands through its OSC 133 marks. See
	// shell_commands.go.
	shell shellTrack
	// runClaim is held by one run call from its prompt check until the call
	// ends, so two runs cannot both pass the check and type into one line.
	// See verb_run.go.
	runClaim atomic.Bool
}

// owner is the session the pane belongs to now. It is never nil for a pane
// made by a session.
func (p *PTY) owner() *Session { return p.home.Load() }

// ownerID is the ID of the session the pane belongs to now, or the one it
// was made in when it has no owner recorded.
func (p *PTY) ownerID() string {
	if s := p.home.Load(); s != nil {
		return s.ID
	}
	return p.sessionID
}

// Title returns the last title this PTY's application set, or "" if it has set
// none.
func (p *PTY) Title() string {
	if t := p.title.Load(); t != nil {
		return *t
	}
	return ""
}

// IconName returns the name this PTY's application last gave with OSC 1, or
// "" if it has given none.
func (p *PTY) IconName() string {
	if n := p.iconName.Load(); n != nil {
		return *n
	}
	return ""
}

// setIconName records the name OSC 1 gave and reports whether it changed.
func (p *PTY) setIconName(name string) bool {
	old := p.iconName.Swap(&name)
	if old == nil {
		return name != ""
	}
	return *old != name
}

// agentExitProbeInterval bounds how often output drives an agent-exit probe, so a
// pane streaming heavy output probes /proc at most a few times a second while a
// quit agent still clears well inside one detection poll.
const agentExitProbeInterval = 250 * time.Millisecond

// LastOutput returns the unix-nano time this PTY most recently produced output,
// or 0 if it has produced none. It backs the daemon's agent-state stall
// heuristic, which demotes a pane that reported working but has gone quiet.
func (p *PTY) LastOutput() int64 {
	return p.lastOutput.Load()
}

// probeAgentExitDue reports whether enough time has passed since the last
// output-driven agent-exit probe to run another, and claims the slot if so. It is
// only ever called from the single PTY read goroutine, so a plain load/store is
// race-free.
func (p *PTY) probeAgentExitDue(now int64) bool {
	if now-p.lastAgentProbe.Load() < int64(agentExitProbeInterval) {
		return false
	}
	p.lastAgentProbe.Store(now)
	return true
}

// storeAgentProgress parks an OSC 9;4 progress state for the read goroutine to
// apply. Called from the VT callback under the terminal lock, so it must stay a
// single atomic store and nothing more.
func (p *PTY) storeAgentProgress(state vt.ProgressState, percent int) {
	p.agentProgress.Store(int64(state) + 1)
	p.lastProgress.Store((int64(state)+1)<<32 | int64(uint32(int32(percent))))
}

// takeAgentProgress returns the parked OSC 9;4 progress state and clears it,
// reporting whether one was pending. A burst that parked several states between
// two output events collapses to the newest, which is the only one still true.
func (p *PTY) takeAgentProgress() (vt.ProgressState, bool) {
	v := p.agentProgress.Swap(0)
	if v == 0 {
		return 0, false
	}
	return vt.ProgressState(v - 1), true
}

// Session represents a persistent TUIOS session.
// The daemon manages PTYs and stores state; the client runs the TUI.
type Session struct {
	// startDirs is each local window's start folder, by window id: where its
	// first process started, fixed then and never moved by the shell's cd or
	// its OSC 7. See noteStartDir.
	startDirs sync.Map
	// agentDirs is each agent session's start folder, by window id and
	// then agent session id. See noteAgentStartDir.
	agentDirsMu sync.Mutex
	agentDirs   map[string]map[string]string
	// places is each local PTY, by PTY id, kept beside ptys so a reader
	// holding the state lock can see where a pane runs without taking the
	// PTY lock. See paneRunDir.
	places sync.Map
	// attachMu serialises attaches to the session from the moment a client
	// is placed on it through its reply. exclusiveSeq is the attachSeq of the
	// newest attach that detaches the others. See detach_client.go.
	attachMu     sync.Mutex
	exclusiveSeq atomic.Uint64
	// optionApplyMu orders the routes of options to a client, so a value set
	// live while the waiting ones are routed cannot reach the client ahead of
	// an older one and be overwritten by it. optionsWaiting holds the options
	// set while no client was attached, guarded by stateMu. See
	// option_pending.go.
	optionApplyMu  sync.Mutex
	optionsWaiting map[string]waitingOption

	// Identity
	ID string
	// name is the session's one name: what the daemon lists, addresses it by,
	// saves its state file under and exports as TUIOS_SESSION to new panes. It
	// changes only through Manager.RenameSession, and it is read from many
	// goroutines, so it is an atomic pointer rather than a plain string.
	name atomic.Pointer[string]
	// persistMu serializes writes of the state file with a rename, which moves
	// the file. See persist.
	persistMu sync.Mutex
	// startDir is the directory a new local window starts in when nothing
	// else names one: no cwd from the caller and no focused pane to inherit
	// from. A bare local attach creating the default session, tuios new --cwd,
	// and the new-session verb's cwd set it, so later windows start in the
	// session's original directory. Empty keeps the daemon's own directory.
	// Saved as SessionState.StartDir and set again on a restore, so it survives
	// a daemon restart.
	startDir atomic.Pointer[string]

	// PTYs managed by this session
	ptys   map[string]*PTY
	ptysMu sync.RWMutex
	// reportBg and reportFg are the colours every emulator in the session
	// answers OSC 11 and OSC 10 with, from the last client push, and the
	// strings they were read from. Guarded by ptysMu, so a pane created while
	// they change cannot miss them. See applyReportColors.
	reportBgHex, reportFgHex string
	reportBg, reportFg       color.Color
	// reportPalHex and reportPal are the host's sixteen, the same way, for
	// OSC 4.
	reportPalHex string
	reportPal    [16]color.Color
	// reportsHeld keeps a push of the colours from the emulators while a
	// handoff writes the session down, and reportHeld is the last push
	// meanwhile. Both guarded by ptysMu. See holdReportColors.
	reportsHeld bool
	reportHeld  *heldReportColors
	// tuiClients is how many TUI clients show the session, as
	// Daemon.recountTUIClients last counted. viewers are the streams that
	// show a pane on their own. See pane_viewers.go.
	tuiClients atomic.Int32
	viewers    sessionViewers

	// The last directory read out of each PTY's process, and when. See
	// liveCwds: GetState is on the render path and reading a process
	// directory is a syscall per window, so the read is throttled per
	// session rather than taken on every call.
	cwdCache   map[string]string
	cwdReadAt  time.Time
	cwdCacheMu sync.Mutex
	// liveFactsPushQueued coalesces the pushes publishLiveFactsSoon starts.
	liveFactsPushQueued atomic.Bool
	// liveFactsPushedAt is when the last of them started, as time since
	// liveFactsEpoch, and 0 before the first. See liveFactsPushGap.
	liveFactsPushedAt atomic.Int64

	// Session state (serializable)
	state            *SessionState
	stopResurrection func() // Stops periodic resurrection saving
	// history records when each pane's history was last saved. See
	// scrollback_persist.go.
	history historySaver
	// discardHistory is set when the session is killed. The history would be
	// deleted with the state straight after, so the last save skips it.
	discardHistory atomic.Bool

	stateMu sync.RWMutex
	// snapSeq is the last SnapshotSeq handed out.
	snapSeq atomic.Uint64
	// pushSeen is what every snapshot's PushSeen is copied from, guarded by
	// stateMu. It is kept beside the state rather than in it so that nothing
	// that replaces the state wholesale (a restore, a verb) can lose it: a
	// client whose entry went missing would take every broadcast for one that
	// predates its own push until it next pushed.
	pushSeen map[string]uint64
	// refusedOrigin is the push origin whose last dropped push was logged,
	// guarded by stateMu. A client that shows another session's windows pushes
	// them on every keystroke; the line is written for the first drop and not
	// again while that origin keeps being dropped. See foreignPushLocked.
	refusedOrigin string
	// focusMovedVersion is the Version of the last daemon mutation that moved
	// the focus or the workspace, or that a focus verb made, guarded by
	// stateMu. A stale push built at or after it keeps its own focus. See
	// keepClientFocus.
	focusMovedVersion int
	// clientFocusMoved is, by push origin, the Version at which that client's
	// last push moved the focus, guarded by stateMu. A push never advances
	// Version, so a move by one client is invisible to focusMovedVersion, and a
	// stale push from another client built at that version may predate it.
	clientFocusMoved map[string]int
	// askedFocusMoved is, by push origin, the daemon mutations that moved
	// the focus because that client asked for it (a new window with focus)
	// and that the client's pushes have not yet shown it has seen, oldest
	// first, guarded by stateMu. The client sent each request before any
	// push it sends next, so such a push may keep a focus it moved since. See
	// pushOwnsFocusLocked.
	askedFocusMoved map[string]*askedFocusMoves
	// workspaceTrail is the workspaces the session has shown, oldest first,
	// each at most once, guarded by stateMu. When the workspace on screen
	// loses its last pane the session goes back along it. See
	// empty_workspace.go.
	workspaceTrail []int
	// renumberedAt is the version of the last renumber of the workspaces. A
	// push built before it holds the old numbering. See RenumberWorkspaces.
	renumberedAt int
	// tabListed is the workspaces that were herdr tabs at the last change, so
	// one that stops being a tab gives up its tab key, and existed is the
	// workspaces that existed then, so one that stops existing is compacted
	// away. See noteWorkspacesLocked.
	tabListed map[int]bool
	existed   map[int]bool
	// hadPanes is the workspaces that have held a pane since they last came
	// into existence: only such a workspace closes up its place when it goes.
	hadPanes map[int]bool
	// The rest of what decides whether a workspace that goes closes up its
	// place, guarded by stateMu: panesAt is where each pane was at the last
	// change, selfEmptied the workspaces whose last pane exited on its own,
	// gaps the places such workspaces left, which a person's change closes
	// up, and closeUpPending a move that asked for that. See
	// noteWorkspacesLocked.
	panesAt        map[string]paneAt
	selfEmptied    map[int]bool
	gaps           map[int]bool
	closeUpPending bool
	// exitedAlone is the PTYs whose process exited without being closed,
	// each true when it was the pane's own shell, guarded by exitedAloneMu
	// rather than stateMu, because the exit is heard on the PTY's goroutine.
	// See notePaneExitedAlone.
	exitedAloneMu sync.Mutex
	exitedAlone   map[string]bool
	// signalHold is when the last pane killed from outside by a signal
	// stops holding the saved layout, in unix nanoseconds. See
	// holdingCheckpoint.
	signalHold atomic.Int64
	// tabKeys is the state's WorkspaceTabKeys as last written, readable
	// without stateMu, for a shell started while the state is being written.
	// See herdrTabFor.
	tabKeys atomic.Pointer[map[int]int]
	// returnTo is, by workspace, the workspace to show first when that one
	// loses its last pane, guarded by stateMu. tuios xpanes sets it to the
	// workspace that ran it.
	returnTo map[int]int
	// treeOps holds the recent Versions that were tree ops, with the client
	// connection that sent each, at its version modulo the length, guarded by
	// stateMu. A fixed ring, so it never grows. See missedMutationLocked and
	// missedPeerTreeLocked.
	treeOps [1024]treeOpRecord
	// zoomOpAt is the Version of the last zoom the daemon set itself
	// (zoom-window), guarded by stateMu. A push built before it carries the
	// zoom the client had, and the stale merge keeps the daemon's. See
	// keepDaemonZoom.
	zoomOpAt int
	// recountMu is held across counting the session's clients and applying
	// the answer, so two recounts cannot apply their answers in the opposite
	// order to the one they worked them out in. See Daemon.recountTUIClients.
	recountMu sync.Mutex
	// focusIntent is set by a focus verb inside mutateState, so the mutation
	// counts as a focus move even when the focus it names is the one already
	// held: the verb is a later intent than any push in flight.
	focusIntent bool
	// focusNeutral is set by a mutation inside mutateState that must not
	// count as a focus move, so a stale push still keeps its own focus. Only
	// a FocusIfShown window sets it. See ExecuteCommandPayload.FocusIfShown.
	focusNeutral bool
	// focusAskedBy is set inside mutateState to the push origin of the client
	// that asked for the mutation's focus move. The move then goes to
	// askedFocusMoved, not to focusMovedVersion.
	focusAskedBy string
	// movingWindow is set inside mutateState by the half of a move to
	// another session that runs here, guarded by stateMu. The window that
	// leaves raises no window-closed, and the one that arrives raises
	// window-moved rather than window-created, because the pane goes on. See
	// window_move_session.go.
	movingWindow string

	// stateDirty is raised by every change to the session's structure and taken
	// by the resurrection saver, which is how a new window reaches disk in a
	// couple of seconds. It is a latch rather than a field of state because the
	// saver goroutine sleeps on it and holds no lock of this session.
	stateDirty wakeLatch
	// saveStale is raised when a pane prints or the person uses the session:
	// what a save reads may have moved, though the structure did not. The
	// saver writes it within resurrectionInterval. See startPeriodicSaveWith.
	saveStale wakeLatch
	// saverWakes counts the resurrection saver's timer fires.
	saverWakes atomic.Int64
	// wakes are the daemon's idle latches, raised by this session's panes
	// and state. Nil until the daemon adopts the session. See idle_wakes.go.
	wakes atomic.Pointer[idleWakes]
	// offerProbe is the daemon's check for the offer to add a machine. Nil
	// until the daemon adopts the session. See ssh_offer.go.
	offerProbe atomic.Pointer[sshOfferProbe]
	// stateWake is closed by noteStateChangeLocked to wake WaitState. Guarded
	// by stateWakeMu, which is never held with another lock taken after it.
	stateWake   chan struct{}
	stateWakeMu sync.Mutex

	// eventSink, when set, receives control-plane events raised by this session
	// and its PTYs (window lifecycle, output activity, bell, mode changes). The
	// daemon installs it so events reach the event hub; nil for a session with no
	// hub (e.g. bare unit tests).
	eventSink   func(SessionEvent)
	eventSinkMu sync.RWMutex
	// paneMarkSink, when set, is told the first output or bell of a pane
	// since its subscriptions last changed. See pane_marks.go.
	paneMarkSink atomic.Pointer[paneMarkFunc]

	// stateSink, when set, receives the canonical state after every daemon-side
	// mutation, so an attached client can be told what the daemon just did. The
	// daemon installs it and broadcasts the snapshot to the session's clients;
	// nil for a session with no clients (bare unit tests, resurrection loads).
	stateSink   func(*SessionState)
	stateSinkMu sync.RWMutex

	// changeSeq counts every change to the state, guarded by stateMu. It is
	// bumped by noteStateChangeLocked, so a client push counts as well as a
	// daemon-side mutation. Version cannot order the copies sent to clients:
	// a client push keeps it the same, so two different states share it.
	changeSeq uint64

	// pushMu serializes the state deliveries to clients, and deliveredSeq
	// records the changeSeq of the newest state delivered. Snapshots are taken
	// under stateMu but delivered without it, so two changes can reach the
	// clients in either order. pushMu drops the older one rather than let a
	// client see the daemon go backwards. Every delivery goes through it: the
	// state sink, a client push forwarded to its peers, and the attach repair.
	pushMu       sync.Mutex
	deliveredSeq uint64

	// broadcastFP is the fingerprint of the state last forwarded to this
	// session's peers on a client sync, and broadcastFPSet says whether there
	// is one. See deliverPush.
	broadcastFP    uint64
	broadcastFPSet bool

	// Terminal size, and the chrome reserve every client lays its panes out
	// around. Both are guarded by sizeMu.
	width   int
	height  int
	reserve LayoutReserve
	// layoutGen counts settlements of the two above. See
	// SessionResizePayload.Generation.
	layoutGen uint64
	// sizePolicy is the window_size policy the size above was settled under,
	// and sizedBy the client that set it.
	sizePolicy string
	sizedBy    SizeOwner
	sizeMu     sync.RWMutex

	// Lifecycle
	Created time.Time

	// lastActive is when this session was last used, and activeMu guards it. A
	// mutex rather than a bare field because it is written from the connection
	// goroutine on every keystroke and read from whichever goroutine is
	// answering a session listing.
	lastActive time.Time
	// lastUsed is when the person last used this session: a key, a click or a
	// wheel turn at the terminal of a client attached to it (see
	// session_used.go). It is what a bare attach picks by. lastActive is not,
	// because a window an agent opens and keys a script sends bump it, so an
	// orchestrator would pull the person's attach away from the session they
	// were typing in. Zero until the person uses the session. activeMu
	// guards it too.
	lastUsed time.Time
	// usedMarked is when TouchUsed last marked the session for a save.
	usedMarked time.Time
	activeMu   sync.Mutex

	// Configuration
	config *SessionConfig

	// agentClaims records, by window ID, who owns the window's agent state: the
	// ranked source that last set it (see AgentSource) and whether the
	// foreground-process detector promoted the window and so must clear it when
	// the agent exits.
	//
	// It used to be a bool holding only the second half. That was enough while the
	// detector was the only thing competing with an explicit report; it cannot
	// express which of several sources should win, so the value carries the source
	// now. Read and written under stateMu, so it needs no lock of its own.
	agentClaims map[string]agentClaim

	// askShows records, by window ID, the question from ask-human a pane
	// shows as its agent state while its call waits, and the state beneath
	// it. Read and written under stateMu. See askShow.
	askShows map[string]askShow

	// agentHarnessPIDs records, by window ID, the pid of the harness process
	// whose hook last set the window's AgentSessionID, as the hook reported it.
	// sessionGuard reads it to tell a new conversation in the same harness
	// process (/clear or /resume after an interrupted turn) from a nested run
	// in another process, and applyAgentSession reads it for the same reason.
	// The detector reads its start time to tell that the harness has exited
	// (harnessProc). It is kept apart from agentClaims because other sources replace the
	// claim, and the pid must outlive that. The detector forgets it when it sees
	// the agent leave the pane. Daemon memory only, and read and written under
	// stateMu.
	agentHarnessPIDs map[string]harnessProc

	// agentSharedGuards records, by window ID, the conversations the guard of
	// a shared-server harness (Codex) protects on that window: the owner and
	// the owner before it. See sharedGuard. It is kept apart from the stored
	// AgentSessionID, which outlives the agent so a pane can resume its last
	// conversation; the guard must not, so the detector forgets it when the
	// pane goes back to its shell. Daemon memory only, under stateMu.
	agentSharedGuards map[string]sharedGuard
	// harnessNamed are the PTYs whose harness the detector named, waiting for
	// one look at their screen with that harness's rules (takeHarnessNamed).
	harnessNamed   []string
	harnessNamedMu sync.Mutex

	// agentSubagents records, by window ID, the subagents the window's agent
	// is running or ran a moment ago, and the launches whose subagent has not
	// started, as its hooks reported them. The window's AgentSubagents and
	// AgentSubagentList and the reserved metadata key subagents say them, and
	// move in one mutation. See agent_subagents.go. Daemon memory only, and
	// read and written under stateMu.
	agentSubagents map[string]*paneSubagents
	// subagentShownAt is when a subagent change was last put on a window,
	// unix nanoseconds, under stateMu. A tool change within
	// subagentPublishGap of it waits for subagentFlush.
	subagentShownAt int64

	// transcripts binds windows to the record files their harnesses write. It is
	// held here rather than in SessionState because none of it is state: a
	// transcript path names a project directory and a session, so it is kept in
	// daemon memory and never serialised, never versioned, and never pushed to a
	// client. Only the AgentState derived from it is.
	transcripts agentTranscriptState

	// agentHolds records, by window ID, a quieter agent state waiting out the
	// anti-flicker window before it is published (see holdQuieterState). It has a
	// lock of its own rather than riding stateMu because it is read and written
	// around ApplyAgentReport, which takes stateMu itself.
	agentHolds map[string]agentHold
	// agentHoldTimer is the one-shot that publishes a hold whose source then
	// went silent. Nil when nothing is waiting. Guarded by agentHoldMu.
	agentHoldTimer *time.Timer
	agentHoldMu    sync.Mutex

	// idle holds idle readings from the title and screen tiers until they are
	// confirmed (see agent_idle.go). It has its own lock.
	idle idleGate

	// agentTurns records, by window ID, when the window's current working
	// phase began, so a return to rest can be counted as a finished turn (see
	// agent_turns.go). completionSeen is the CompletionSeq each window had when
	// an attached client last pushed state with it focused. Both are guarded by
	// stateMu and neither is serialised.
	agentTurns     map[string]agentTurn
	completionSeen map[string]uint64

	// agentMetaPrune drops expired agent metadata. Idle when no token has a
	// TTL. See agent_meta.go.
	agentMetaPrune pruneTimer

	// subagentPrune drops subagents gone quiet. Idle while no pane has
	// subagents. See agent_subagents.go.
	subagentPrune pruneTimer
	// subagentFlush pushes the subagent tool changes held back. Idle while
	// no subagent runs a tool.
	subagentFlush pruneTimer

	// Graphics capabilities of the attached client's host terminal. The daemon
	// records them on attach so shells spawned afterwards can advertise a
	// terminal identity the guest's image tools recognise.
	graphicsMu    sync.RWMutex
	kittyGraphics bool
	sixelGraphics bool
	// graphicsKnown says SetGraphicsCapabilities was called. Until then
	// GraphicsCapabilities answers with the daemon's most recent client.
	graphicsKnown bool
	// linkedViewer says a client attached over a link, from another machine,
	// is drawing this session. Read from the VT callback, so it is atomic
	// rather than behind a lock that callback could wait on. See
	// kittyQueryResponse.
	linkedViewer atomic.Bool
	// kittyAnimation says the attached client's host edits image frames. Read
	// from the VT callback, so it is atomic. See SetKittyAnimation.
	kittyAnimation atomic.Bool
	// sixelAdvertised says the session's panes are told they can draw
	// sixel. Read from the VT's DA1 handler, so it is atomic. See
	// SetSixelAdvertised.
	sixelAdvertised atomic.Bool
	// kittyAdvertised says a kitty image a pane draws will be shown. Read
	// from the VT callback, so it is atomic. See SetKittyAdvertised.
	kittyAdvertised atomic.Bool
	// fed is the link manager a window on another machine is opened over. It is
	// nil unless the daemon installed one, and every reader checks. See
	// remote_pane.go.
	fed paneFederation
	// onRemotePane is told of every window this session opens on another
	// machine, so the daemon can hold the pane's report channel. Guarded by
	// ptysMu, like fed. See hosted_calls.go.
	onRemotePane func(windowID string, p *remotePane)
	// hostShown reports whether the session is on a screen. See
	// SetHostShownProbe.
	hostShown atomic.Pointer[func() bool]
	// taskAuto reports whether cards move on their own. See
	// SetTaskAutoProbe.
	taskAuto atomic.Pointer[func() bool]
	// taskOutcome counts a dispatched card's outcome on its board. See
	// SetTaskOutcomeSink.
	taskOutcome atomic.Pointer[func(board string, finished bool)]
}

// SetGraphicsCapabilities records the graphics protocols tuios can forward to
// the attached client's host terminal. It is called on every attach, so the
// most recent client wins; PTYs already running keep the environment they were
// started with.
func (s *Session) SetGraphicsCapabilities(kitty, sixel bool) {
	s.graphicsMu.Lock()
	defer s.graphicsMu.Unlock()
	s.kittyGraphics = kitty
	s.sixelGraphics = sixel
	s.graphicsKnown = true
}

// SetKittyAnimation records whether the hosts of the session's attached
// clients make kitty frame edits: true only while every one of them does.
// Daemon.recountTUIClients counts it on every attach, detach and disconnect.
//
// A frame edit the host cannot make is refused by the daemon, from the pane's
// own emulator, so the refusal reaches the guest in the order the guest asked
// its questions. A client used to refuse it, a round trip later: after the
// daemon had answered DA1, which is where a probing guest stops reading. A
// nested tuios then took the refusal for keys and typed it into its pane.
func (s *Session) SetKittyAnimation(ok bool) { s.kittyAnimation.Store(ok) }

// dragAndDrop reports whether [panes] drag_and_drop is on for this session.
func (s *Session) dragAndDrop() bool {
	return s.config != nil && s.config.DragAndDrop != nil && s.config.DragAndDrop()
}

// SetSixelAdvertised records whether a sixel image a pane draws will be shown:
// true while any attached client's terminal draws sixel or kitty graphics,
// since a client with kitty and no sixel is sent the picture as a kitty image.
// Daemon.recountTUIClients counts it with SetKittyAnimation.
//
// It is what the pane's DA1 answer lists. The daemon's emulator is the one that
// answers a guest's queries, so this is where a program such as chafa, lsix or
// yazi learns whether to draw sixel or fall back to text. A client with neither
// protocol is shown a placeholder box where the image is.
func (s *Session) SetSixelAdvertised(ok bool) { s.sixelAdvertised.Store(ok) }

// SetKittyAdvertised records whether a kitty image a pane draws will be
// shown: true while any attached client's terminal draws kitty graphics.
// Daemon.recountTUIClients counts it with SetSixelAdvertised, by the same rule.
//
// It decides whether the daemon answers a guest's kitty graphics query (see
// kittyQueryResponse). A client whose terminal has no kitty graphics drops
// the image, so a guest told OK draws nothing where it would have drawn a
// text fallback.
func (s *Session) SetKittyAdvertised(ok bool) { s.kittyAdvertised.Store(ok) }

// SixelAdvertised reports what SetSixelAdvertised last recorded.
func (s *Session) SixelAdvertised() bool { return s.sixelAdvertised.Load() }

// GraphicsCapabilities returns the recorded kitty and sixel support, or the
// daemon's most recent client's while no client has attached to the session.
func (s *Session) GraphicsCapabilities() (kitty, sixel bool) {
	s.graphicsMu.RLock()
	kitty, sixel, known := s.kittyGraphics, s.sixelGraphics, s.graphicsKnown
	s.graphicsMu.RUnlock()
	if !known && s.config != nil && s.config.HostGraphics != nil {
		return s.config.HostGraphics()
	}
	return kitty, sixel
}

// SessionConfig holds configuration for a session.
type SessionConfig struct {
	Term      string
	ColorTerm string
	Shell     string
	// SocketPath is the daemon socket a shell spawned in this session reports to.
	// The manager stamps it from the daemon's own socket when a session is
	// created, so it is exported into every pane's environment as TUIOS_SOCKET.
	SocketPath string
	// ScrollbackLines is the history depth every pane in this session keeps.
	// The manager stamps it from the daemon's config; zero means the
	// emulator's default.
	ScrollbackLines int
	// HostName is the name of the machine the session runs on, exported into
	// every pane as TUIOS_HOST. The manager stamps it from the daemon's own
	// hostname. Empty leaves the variable unset.
	HostName string
	// InheritCwd starts a new window in the focused pane's working directory
	// rather than the daemon's. The manager stamps it from the daemon's config.
	InheritCwd bool
	// PreferredShell returns appearance.preferred_shell, used when Shell is
	// empty. The manager stamps it with its own getter, so a config reload
	// reaches the next pane. Nil, or an empty answer, means $SHELL and then
	// the platform default.
	PreferredShell func() string
	// ShellIntegration reports whether [shell] integration is on, read at
	// each spawn so a reload reaches the next pane. Nil means on. See
	// internal/shellinteg.
	ShellIntegration func() bool
	// ShellLogin reports whether [shell] login is on, read at each spawn.
	// Nil means off. See shellinteg.Login.
	ShellLogin func() bool
	// ReturnWhenEmpty reports workspaces.return_when_empty. The manager
	// stamps it with its own getter, so a config reload reaches every
	// session. Nil means on.
	ReturnWhenEmpty func() bool
	// DragAndDrop reports whether [panes] drag_and_drop is on, read each
	// time so a reload applies. Off, the daemon neither records what a
	// pane's program says about drag and drop nor answers its query.
	DragAndDrop func() bool
	// ProgramResume reports whether daemon.resume_programs is on, read at
	// each spawn. Off, a new pane gets no OSC 7577 token, so its programs
	// cannot report. Nil means off. See program_resume.go.
	ProgramResume func() bool
	// SubagentFade is how long a finished subagent that was done or stopped
	// stays on the list. Zero is defaultSubagentFade. The manager stamps it
	// from daemon.subagent_fade_seconds.
	SubagentFade time.Duration
	// SaveEvery is the longest the session waits to be saved after its
	// panes printed. Zero is resurrectionInterval. The manager stamps it
	// from daemon.save_seconds.
	SaveEvery time.Duration
	// HerdrEnv returns the herdr protocol variables a pane with the given
	// window id that runs the given command is started with, nil for none.
	// See Manager.HerdrEnv.
	HerdrEnv func(sessionID, windowID string, workspace int, command []string) []string
	// AskpassEnv returns SSH_ASKPASS naming tuios's askpass program, and
	// SSH_ASKPASS_REQUIRE, nil for none. See Manager.AskpassEnv.
	AskpassEnv func() []string
	// AgentEnv returns SSH_AUTH_SOCK naming the session's ssh agent link
	// while [daemon] ssh_agent is follow, nil otherwise. The manager stamps
	// it. See ssh_agent_follow.go.
	AgentEnv func(sessionID string) []string
	// DisplayEnv returns WAYLAND_DISPLAY, DISPLAY and XAUTHORITY of the
	// session's newest local client while [daemon] display follows, nil
	// otherwise. The manager stamps it. See display_follow.go.
	DisplayEnv func(sessionID string) []string
	// HostGraphics returns the graphics of the daemon's most recent client,
	// which a session no client has attached to tells its shells. The
	// manager stamps it. See Manager.noteHostGraphics.
	HostGraphics func() (kitty, sixel bool)
	// CellSize returns the cell, in pixels, a new pane of the session takes,
	// ok false when no client has measured one. The manager stamps it. See
	// Daemon.newPaneCellSize.
	CellSize func(sessionID string) (w, h int, ok bool)
	// PaneToken returns the token a pane with the given window id is started
	// with, exported as TUIOS_PANE_TOKEN. The manager stamps it with its own.
	// Nil, or an empty answer, leaves the variable unset. See pane_token.go.
	PaneToken func(windowID string) string
	// grants is the manager's pane grant table. Every local pane is entered
	// in it before its process starts, and TUIOS_PANE_GRANTS is read from
	// it. Nil for a session made outside a manager, whose panes hold the
	// default. See pane_grants.go.
	grants *paneGrantTable
	// paneLife is the manager's pane lifecycle lock: starting and closing a
	// pane hold it for reading, and a handoff holds it for writing from the
	// moment it writes the panes down to the exec, so the panes it wrote are
	// the panes there are. Nil for a session made outside a manager.
	paneLife *sync.RWMutex
	// history is what the session does with its panes' history across a
	// restart. The manager stamps it from the daemon's config. Nil saves
	// nothing.
	history *HistoryPolicy
	// Global creates the session as a global one. See SessionState.Global.
	Global bool
	// Space creates the session in a space. See SessionState.Space. A restore
	// sets it from the state file, because the client sync the restore goes
	// through keeps the new session's own value.
	Space string
	// Rank is the session's place in the session order, set by a restore
	// from the state file for the reason Space is. See SessionState.Rank.
	Rank int
	// restoreID is the id a restored session had before the daemon
	// restarted, from its state file. A session made with it keeps that id,
	// so a client's ids for it stay valid. Empty, or an id already in use,
	// mints a new one.
	restoreID string
	// restoreCreated and restoreActive are when a session a live handoff
	// carries was made and last active. The session listing is in order of
	// creation, and a call that names no session acts on the one active
	// last, so a session adopted at the handoff's own time would move in
	// both. Zero is now.
	restoreCreated, restoreActive time.Time
}

// SetStartDir sets the directory new local windows start in when nothing
// else names one. See Session.startDir.
func (s *Session) SetStartDir(dir string) {
	s.startDir.Store(&dir)
}

// absStartDir is dir made absolute, for the paths that set a start
// directory from a request. The directory is saved, so a relative one would
// mean another folder after a restart in another directory.
func absStartDir(dir string) string {
	if dir == "" {
		return ""
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// noteStartDir records a window's start folder, once. A later process in the
// same window keeps the first one.
func (s *Session) noteStartDir(windowID, dir string) {
	if windowID == "" || dir == "" {
		return
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	// Resolved once, here. A link in the path that is repointed later must
	// not move the folder a grant is held to, so no check resolves it again.
	s.startDirs.LoadOrStore(windowID, startDirEntry{dir: realPath(filepath.Clean(dir)), at: time.Now()})
}

// windowStartDir is a window's start folder, or "" when none was recorded.
// Nothing the pane does moves it: it is the folder the files grant holds a
// copy to (transfer_grants.go).
func (s *Session) windowStartDir(windowID string) string {
	if v, ok := s.startDirs.Load(windowID); ok {
		return v.(startDirEntry).dir
	}
	return ""
}

// startDirEntry is a window's start folder and when it was recorded.
type startDirEntry struct {
	dir string
	at  time.Time
}

// StartDir is the directory set with SetStartDir, or "".
func (s *Session) StartDir() string {
	if p := s.startDir.Load(); p != nil {
		return *p
	}
	return ""
}

// historyPolicy is the session's HistoryPolicy, off when none was stamped.
func (s *Session) historyPolicy() HistoryPolicy {
	if s.config == nil || s.config.history == nil {
		return HistoryPolicy{}
	}
	return *s.config.history
}

// inheritedCwd is the directory a new window should start in when the caller
// named none, or "" when there is nothing to inherit.
//
// The focused pane's live shell is asked rather than the Cwd on the window
// record: that field is filled when resurrection state is saved, so it says
// where the pane was the last time the daemon wrote state, not where the user
// has since cd'd to. The shell's process comes first, then the record, which a
// snapshot fills with the shell's OSC 7 report; see windowCwd. "" is the
// fallback after that, and the caller then uses the session's start directory.
//
// caller is the folder of the process that asked, when it runs in a pane (see
// Daemon.callerCwd). It wins over the focused pane: an agent in one pane that
// opens another means its own folder, not the one the person is looking at.
func (s *Session) inheritedCwd(caller string) string {
	if s.config == nil || !s.config.InheritCwd {
		return ""
	}
	if caller != "" {
		return caller
	}
	return s.windowCwd(s.GetState().FocusedWindowID)
}

// windowCwd is the directory of the window id's pane, or "" when the window is
// gone or no answer names a folder that exists here. The answers, best first:
//
//   - The folder of the shell's process. It cannot be spoofed. Any program in
//     the pane can print an OSC 7 report, and a shell without OSC 7 hooks
//     never corrects one, so a report must not win over the process.
//   - The folder the window record holds, only when no process can be read
//     (see pickWindowCwd). In a snapshot it is the shell's
//     OSC 7 report when there is one (see fillLiveFacts). On native Windows
//     no process can be read, so this is the only live answer there (#491).
//
// Each answer must be a folder that exists. A shell can report a folder it
// deleted, and a record can hold one from before a restart. A window that
// inherits such a folder starts in the daemon's folder, so it is skipped and
// the caller falls back to the session's start folder.
func (s *Session) windowCwd(id string) string {
	win, ok := findWindowState(s.GetState(), id)
	if !ok {
		return ""
	}
	var procCwd string
	var procOK bool
	if pty := s.GetPTY(win.PTYID); pty != nil {
		procCwd, procOK = pty.ProcessCwd()
	}
	return pickWindowCwd(procCwd, procOK, win.Cwd)
}

// pickWindowCwd is the rule windowCwd applies to what it read: the process
// folder when the process could be read, else the record. The record is only
// for a process that cannot be read at all, as on Windows. A process that can
// be read but sits in a folder that is gone (Linux reads "/x (deleted)")
// gives "", so the caller uses the start folder. Taking the record there
// would let an OSC 7 or OSC 9;9 report, which any program in the pane can
// print, choose the folder in place of the shell.
func pickWindowCwd(procCwd string, procOK bool, record string) string {
	if procOK {
		if isLocalDir(procCwd) {
			return procCwd
		}
		return ""
	}
	if isLocalDir(record) {
		return record
	}
	return ""
}

// isLocalDir reports whether dir is an absolute path to a folder that exists
// on this machine.
func isLocalDir(dir string) bool {
	if dir == "" || !filepath.IsAbs(dir) {
		return false
	}
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

// cwdFrom is the directory a new window named by ExecuteCommandPayload.CwdFrom
// starts in: the window's own, else the session's start directory. An empty
// id, from a switch that left no pane, is the start directory too. A window
// whose process runs on another machine gives the start directory, since
// its paths mean nothing here. It does not fall back to the focused pane,
// which on the workspace the client just switched to is no pane at all.
func (s *Session) cwdFrom(id string) string {
	if win, ok := findWindowState(s.GetState(), id); id != "" && ok && win.Host == "" {
		if cwd := s.windowCwd(id); cwd != "" {
			return cwd
		}
	}
	return s.StartDir()
}

// scrollbackLines is the history depth a new pane in this session keeps.
func (s *Session) scrollbackLines() int {
	if s.config != nil && s.config.ScrollbackLines > 0 {
		return s.config.ScrollbackLines
	}
	return vt.DefaultScrollbackSize
}

// NewSession creates a new persistent session.
func NewSession(name string, cfg *SessionConfig, width, height int) (*Session, error) {
	id := uuid.New().String()
	if cfg != nil && cfg.restoreID != "" {
		id = cfg.restoreID
	}
	if name == "" {
		name = fmt.Sprintf("session-%s", id[:8])
	}

	now := time.Now()

	session := &Session{
		ID:   id,
		ptys: make(map[string]*PTY),
		state: &SessionState{
			Name:             name,
			Windows:          []WindowState{},
			CurrentWorkspace: 1,
			WorkspaceFocus:   make(map[int]string),
			MasterRatio:      0.5,
			Width:            width,
			Height:           height,
			// Versions start at 1 so that a BaseVersion of 0 on an incoming sync
			// means one thing only: a client that predates state versioning and
			// cannot say what it saw. A versioned client always echoes back at
			// least 1, even before the daemon has mutated anything.
			Version: 1,
			Global:  cfg != nil && cfg.Global,
		},
		width:      width,
		height:     height,
		Created:    now,
		lastActive: now,
		config:     cfg,
	}
	if cfg != nil && !cfg.restoreCreated.IsZero() {
		session.Created = cfg.restoreCreated
	}
	if cfg != nil && !cfg.restoreActive.IsZero() {
		session.lastActive = cfg.restoreActive
	}
	if cfg != nil {
		session.state.Space = cfg.Space
		session.state.Rank = cfg.Rank
	}

	session.setName(name)

	// Start periodic resurrection saving
	session.stateDirty.init()
	session.saveStale.init()
	saveEvery := resurrectionInterval
	if cfg != nil && cfg.SaveEvery > 0 {
		saveEvery = cfg.SaveEvery
	}
	session.stopResurrection = startPeriodicSaveWith(saveEvery,
		func() *SessionState { return session.ResurrectionState() },
		&session.stateDirty, &session.saveStale, &session.saverWakes,
		session.persist,
	)

	return session, nil
}

// Name is the session's name. See the name field.
func (s *Session) Name() string {
	if p := s.name.Load(); p != nil {
		return *p
	}
	return ""
}

// setName records the session's name. Only the constructor and
// Manager.RenameSession call it.
func (s *Session) setName(name string) {
	s.name.Store(&name)
}

// persist writes a state snapshot to the session's state file. It holds
// persistMu, which a rename also holds while it moves the file, and it drops a
// snapshot taken under a name the session no longer has: written after the
// rename, it would bring the old name back as a second session on the next
// daemon start.
func (s *Session) persist(state *SessionState) error {
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	if state == nil || state.Name != s.Name() {
		return nil
	}
	if s.holdingCheckpoint() {
		return nil
	}
	state.SessionID = s.ID
	err := SaveSessionForResurrection(state)
	s.saveHistory(state, false)
	return err
}

// SetEventSink installs the control-plane event sink for this session. It is
// safe to call concurrently and may be set after windows already exist; the
// per-PTY emitters read it dynamically.
func (s *Session) SetEventSink(fn func(SessionEvent)) {
	s.eventSinkMu.Lock()
	s.eventSink = fn
	s.eventSinkMu.Unlock()
}

// emit forwards a control-plane event to the installed sink, if any.
func (s *Session) emit(ev SessionEvent) {
	switch ev.Type {
	case EventOutput:
		s.saveStale.Set()
		s.noteActivity()
	case EventWindowRetitled:
		s.noteListingChange()
	}
	s.eventSinkMu.RLock()
	fn := s.eventSink
	s.eventSinkMu.RUnlock()
	if fn != nil {
		fn(ev)
	}
}

// SetStateSink installs the sink that receives the canonical state after every
// daemon-side mutation. It is safe to call concurrently and may be set after the
// session already holds windows.
func (s *Session) SetStateSink(fn func(*SessionState)) {
	s.stateSinkMu.Lock()
	s.stateSink = fn
	s.stateSinkMu.Unlock()
}

// publishState hands a post-mutation snapshot to the state sink, in version
// order and never twice for the same version. It must be called without stateMu
// held: the sink writes to client sockets, and a slow client must be able to
// delay other pushes without also blocking every mutation of the session.
func (s *Session) publishState(snap *SessionState) {
	if snap == nil {
		return
	}
	s.stateSinkMu.RLock()
	fn := s.stateSink
	s.stateSinkMu.RUnlock()
	if fn == nil {
		return
	}

	// The same live facts a verb would read. Without this the clients were the
	// one audience told less than everybody else: the snapshot they were
	// pushed carried only what had been stored, so a pane whose shell never
	// announces its directory appeared to have none, and the rail's file
	// section had nothing to ask about.
	s.fillLiveFacts(snap)

	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	if snap.changeSeq <= s.deliveredSeq {
		return
	}
	s.deliveredSeq = snap.changeSeq
	// A daemon-side push reaches the clients by a different road than a client
	// sync does, so what the peers hold afterwards is not what the sync
	// suppressor last recorded. Forget the record rather than try to keep it in
	// step: the cost of being wrong here is one state sync too many, and the
	// cost of being wrong the other way is a peer that never hears about a
	// change.
	s.forgetBroadcastFingerprint()
	fn(snap)
}

// resendState hands the session's current state to one client that missed a
// broadcast of it, in the same order as publishState delivers, so the copy can
// never arrive behind a newer state the client was already sent.
//
// The attach repair used to take a snapshot and queue it with no order
// against publishState. A mutation published between the two reached the
// client first, and the older snapshot followed it. The client adopted the
// older state last: a client attaching beside a current one put the current
// one's tree ops back on, at a Version below the one that turned them off.
//
// The snapshot is taken outside pushMu, because fillLiveFacts takes the pane
// locks and publishState never holds pushMu across those. Under pushMu it is
// checked against what was delivered, by change count. Older than that, it is
// taken again. Newer, it is a change whose own delivery has not run yet, so it
// goes to every client through the sink and the late delivery is dropped as
// stale. The same, it goes to send alone.
//
// The check used to compare Version. A client push keeps Version the same, so
// a peer's push forwarded between the snapshot and the check passed as the
// same state, and the older snapshot followed it to the client.
func (s *Session) resendState(send func(*SessionState)) {
	s.stateSinkMu.RLock()
	fn := s.stateSink
	s.stateSinkMu.RUnlock()
	for {
		snap := s.GetState()
		if hook := stateResendSnapshotTaken.Load(); hook != nil {
			(*hook)()
		}
		s.pushMu.Lock()
		if snap.changeSeq < s.deliveredSeq {
			s.pushMu.Unlock()
			continue
		}
		if snap.changeSeq > s.deliveredSeq && fn != nil {
			s.deliveredSeq = snap.changeSeq
			s.forgetBroadcastFingerprint()
			fn(snap)
		} else {
			send(snap)
		}
		s.pushMu.Unlock()
		return
	}
}

// stateResendSnapshotTaken runs in resendState between the snapshot and the
// check against what was delivered. It is unset outside tests, which use it
// to land a mutation in that window on purpose.
var stateResendSnapshotTaken atomic.Pointer[func()]

// pushSends is what deliverPush may send for one snapshot, made ready
// before pushMu is taken: the messages are encoded and the fingerprint is
// taken, so pushMu is held only to queue them. toSender answers the client
// that pushed, and is nil when its push was not reconciled. toPeers sends to
// every client but that one, and is nil when there are none. fp is the
// snapshot's fingerprint, read only with toPeers.
type pushSends struct {
	toSender func()
	toPeers  func()
	fp       uint64
}

// deliverPush hands the state after a client push to the clients that need
// it, in the same order as publishState and resendState deliver. snap is the
// merged state, taken after the push, and pushSeq is the change count the
// push itself made. prepare makes the sends for a snapshot ready. withPeers
// false asks it for the reply alone.
//
// Both sends used to run outside pushMu with no check. Two clients pushing at
// once could forward in the opposite order to the one their pushes landed in,
// and a peer adopted the older state last. A push forwarded inside an attach
// repair let the repair's older snapshot follow it, because a push keeps
// Version the same and the repair compared Version. The reply to the sender
// was written straight to its socket, ahead of an older state already queued
// to it, and the older state landed last.
//
// Under pushMu, the snapshot is checked against what was delivered, by change
// count. A forward to the peers no newer than that is dropped: every peer
// already has a state at least as new on its way.
//
// The reply is not dropped. A client whose push was reconciled drops every
// state built before its push (see TUIClient.PredatesOwnPush), so the reply
// may be the only state it takes, and what was delivered may not have reached
// it: a forward the fingerprint suppressed counts as delivered and sends
// nothing. An older reply is taken again, as in resendState. One at the count
// delivered goes to the sender alone, behind what is queued to it.
//
// A snapshot newer than the push carries a later change whose own delivery
// has not run yet. It goes to every client through the sink, the sender
// included, and the late delivery is dropped as stale. Otherwise the reply
// goes to the sender, and the snapshot to the peers unless they already hold
// it.
func (s *Session) deliverPush(snap *SessionState, pushSeq uint64, prepare func(snap *SessionState, withPeers bool) pushSends) {
	if snap == nil {
		return
	}
	s.stateSinkMu.RLock()
	fn := s.stateSink
	s.stateSinkMu.RUnlock()
	sends := prepare(snap, true)
	if sends.toSender == nil && sends.toPeers == nil {
		return
	}

	s.pushMu.Lock()
	for snap.changeSeq < s.deliveredSeq && sends.toSender != nil {
		// Taken again outside pushMu, which is never held across the pane
		// locks. The peers have a newer state on its way, so the new
		// snapshot is for the sender alone.
		s.pushMu.Unlock()
		snap = s.GetState()
		sends = prepare(snap, false)
		s.pushMu.Lock()
	}
	defer s.pushMu.Unlock()
	if snap.changeSeq <= s.deliveredSeq {
		if sends.toSender != nil {
			sends.toSender()
		}
		return
	}
	s.deliveredSeq = snap.changeSeq
	if snap.changeSeq > pushSeq && fn != nil {
		s.forgetBroadcastFingerprint()
		fn(snap)
		return
	}
	if sends.toSender != nil {
		sends.toSender()
	}
	if sends.toPeers == nil {
		return
	}
	// A merge that landed on the state already forwarded is not sent again.
	// See the call site in handleUpdateState for why a suppressed sync costs
	// a peer nothing.
	if s.broadcastFPSet && s.broadcastFP == sends.fp {
		return
	}
	s.broadcastFP = sends.fp
	s.broadcastFPSet = true
	sends.toPeers()
}

// statePushSnapshotTaken runs in handleUpdateState between the merged
// snapshot and its forward to the peers. It is unset outside tests, which
// use it to land another change in that window on purpose.
var statePushSnapshotTaken atomic.Pointer[func()]

// forgetBroadcastFingerprint drops the record, so the next client sync is
// forwarded whatever it says. pushMu must already be held: publishState holds
// it for the whole delivery. forgetBroadcast is the same for a caller that
// does not hold it.
func (s *Session) forgetBroadcastFingerprint() {
	s.broadcastFPSet = false
}

// forgetBroadcast drops the record for a client joining the session. The
// record says what every peer holds, and a joining client holds its attach
// snapshot instead. See handleAttach.
func (s *Session) forgetBroadcast() {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	s.forgetBroadcastFingerprint()
}

// CreatePTY creates a new PTY in this session. windowID, if non-empty, is the
// client-side window UUID exported to the shell as TUIOS_WINDOW_ID. onExit, if
// non-nil, is invoked with the PTY ID when the process exits; it is set before
// the monitor goroutine starts so it is always visible to monitorExit.
func (s *Session) CreatePTY(windowID string, width, height int, onExit func(ptyID string)) (*PTY, error) {
	return s.createPTY(width, height, ptySpawn{windowID: windowID, onExit: onExit})
}

// restorePTYWithGrants creates a fresh PTY for a resurrected window. It
// behaves like CreatePTY but starts the shell in cwd (when that directory
// still exists) and marks the shell as restored: the shell's environment
// carries TUIOS_RESTORED=1 and a one-line banner is written to the terminal so
// the user can see the process is a freshly respawned shell, not the original
// long-lived one. grants are the window's saved grants, which the new process
// holds from its first instruction. history, when not nil, is the pane's saved
// history, which the new emulator shows above the banner.
func (s *Session) restorePTYWithGrants(windowID string, width, height int, cwd string, grants *Grants, history *savedHistory, workspace int, onExit func(ptyID string)) (*PTY, error) {
	return s.createPTY(width, height, ptySpawn{windowID: windowID, cwd: cwd, restored: &restoreSpec{history: history, savedCwd: cwd}, onExit: onExit, grants: grants, workspace: workspace})
}

// restorePlaceholderPTY starts the placeholder of a window a renderer draws
// natively (WindowState.Kind), for a restore: the window comes back as what
// it was, not as a shell.
func (s *Session) restorePlaceholderPTY(windowID string, width, height int, cwd, kind, uri string, workspace int, onExit func(ptyID string)) (*PTY, error) {
	return s.createPTY(width, height, ptySpawn{windowID: windowID, cwd: cwd, command: PlaceholderCommand(kind, uri), onExit: onExit, workspace: workspace})
}

// ptySpawn is what createPTY starts a pane with, beside its size.
type ptySpawn struct {
	// windowID is the client-side window id, exported as TUIOS_WINDOW_ID.
	windowID string
	cwd      string
	command  []string
	// env is the caller's KEY=VALUE pairs. See createPTY.
	env        []string
	host       string
	restored   *restoreSpec
	onExit     func(ptyID string)
	stdout     *os.File
	extraFiles []*os.File
	grants     *Grants
	// workspace is the workspace the window is being made on, for the
	// shell's HERDR_TAB_ID. 0 takes it from the state. See herdrTabFor.
	workspace int
	// noStartDir records no start folder for the window: a pane without
	// admin and with no folder of its own asked for it. See
	// NewWindowOptions.Bounded.
	noStartDir bool
	// keepOpen writes the exit status into the pane when its process exits.
	// See keep_open.go.
	keepOpen bool
	// closeOnExit marks a pane whose onExit closes its window. See
	// PTY.closeOnExit and PTY.ownShell.
	closeOnExit bool
	// shellIntegration is new-window's shell_integration: auto or off for
	// this pane, "" for [shell] integration. See shellIntegrationFor.
	shellIntegration string
	// cellWidth and cellHeight are the session's cell in pixels, read by
	// createPTY before the process starts. See ptyspawn.SpawnTTY.
	cellWidth, cellHeight int
}

// createPTY starts a pane's process. sp.command, when non-empty, is an argv
// exec'd as the PTY's process in place of
// the shell. It is deliberately not persisted: a restored window respawns as a
// shell, because silently rerunning a program the user ran once is not what
// restoration promises. sp.env, KEY=VALUE pairs, goes on top of the daemon's
// environment and under the TUIOS_ variables; see buildEnvWith. It is not
// persisted either, and a window on another machine ignores it.
//
// stdout, when non-nil, is the process's standard output instead of the PTY:
// a popup's captured output goes to a pipe the daemon reads, while the program
// still draws on the PTY through stderr or /dev/tty. It is only honoured for a
// local process. extraFiles are inherited as fd 3 and up, again only by a
// local process.
//
// grants is what the pane may do through tuios, nil for the default. A local
// pane is entered in the grant table before its process starts and leaves it
// when the process exits, so the process is never placed in a pane the table
// does not know. See pane_grants.go.
func (s *Session) createPTY(width, height int, sp ptySpawn) (*PTY, error) {
	defer s.holdPaneLife()()
	// A window that was given grants and gets a new process with none named
	// keeps what it was given, even when its last process has already gone
	// and taken its entry in the grant table with it. Read before ptysMu is
	// taken, so the two locks are never held together here.
	if sp.grants == nil && sp.host == "" && sp.windowID != "" {
		sp.grants = s.recordedGrants(sp.windowID)
	}
	// startDir is the folder a local shell starts in, "" for the daemon's: cwd
	// when it is a folder. Decided once, so the shell, its start folder and a
	// restored pane's banner agree.
	var startDir string
	if sp.host == "" && sp.cwd != "" {
		if info, err := os.Stat(sp.cwd); err == nil && info.IsDir() {
			startDir = sp.cwd
		}
	}
	if sp.restored == nil && sp.host == "" && sp.windowID != "" && !sp.noStartDir {
		dir := s.StartDir()
		if startDir != "" {
			dir = startDir
		}
		s.noteStartDir(sp.windowID, dir)
	}

	s.ptysMu.Lock()
	defer s.ptysMu.Unlock()

	id := uuid.New().String()
	ctx, cancel := context.WithCancel(context.Background())

	if sp.host == "" && sp.windowID != "" && s.config != nil && s.config.grants != nil {
		table := s.config.grants
		table.add(sp.windowID, id, s.Name(), sp.grants)
		exit := sp.onExit
		sp.onExit = func(ptyID string) {
			table.remove(sp.windowID, ptyID)
			if exit != nil {
				exit(ptyID)
			}
		}
		// A spawn that fails leaves no process to exit.
		defer func() {
			if _, ok := s.ptys[id]; !ok {
				table.remove(sp.windowID, id)
			}
		}()
	}

	// The pane's own OSC 7577 token, for its first process only. See
	// program_resume.go.
	resume := newPaneResume(s.newResumeToken(sp.host))

	shell, missingShell := s.resolveShell()
	if missingShell != "" {
		log.Printf("Warning: configured shell %q not found, using %s", missingShell, shell)
	}

	// The PTY and the process are created together, and retried together, by
	// ptyspawn: a spawn can be refused with a transient EPERM from the kernel's
	// controlling-terminal grab, and that refusal belongs to every spawn path
	// rather than to this one. See the ptyspawn package comment.
	//
	// The command is rebuilt per attempt, because an exec.Cmd that failed to
	// start cannot be started again.
	// A window on another machine takes the same path from here down. Only the
	// two lines that produce the handle differ: the process is started over a
	// link instead of here, so there is no exec.Cmd to wait on and no local pid
	// to read. Everything below is the code a local pane runs, which is the
	// point of the paneIO seam.
	var (
		ptyInstance paneIO
		cmd         *exec.Cmd
		err         error
	)
	if sp.host != "" {
		ptyInstance, err = s.openRemotePaneFor(sp.windowID, sp.host, width, height, sp.cwd, sp.command)
		if err != nil {
			cancel()
			return nil, err
		}
		if rp, ok := ptyInstance.(*remotePane); ok && s.onRemotePane != nil {
			s.onRemotePane(sp.windowID, rp)
		}
	} else {
		// The pane starts with the session's cell, so the guest's first
		// pixel size is its last until a resize. A cell applied after the
		// start reached a shell as a SIGWINCH at the size it started at.
		if s.config != nil && s.config.CellSize != nil {
			if w, h, ok := s.config.CellSize(s.ID); ok {
				sp.cellWidth, sp.cellHeight = w, h
			}
		}
		ptyInstance, cmd, err = ptyspawn.SpawnTTY(width, height, sp.cellWidth, sp.cellHeight, func(tty string) *exec.Cmd {
			var cmd *exec.Cmd
			if len(sp.command) > 0 {
				//tuios:allow-exec ptyspawn starts the pane program on a pseudo console
				cmd = exec.Command(sp.command[0], sp.command[1:]...)
			} else {
				//tuios:allow-exec ptyspawn starts the pane program on a pseudo console
				cmd = exec.Command(shell)
			}
			cmd.Env = append(s.buildEnvFor(sp.windowID, sp.workspace, sp.restored != nil, sp.env, sp.command), resume.env()...)
			// The user's own shell starts with the prompt marks on. A command
			// is the caller's program, run as it was named.
			if len(sp.command) == 0 && s.shellIntegrationFor(sp.shellIntegration) {
				if args, env, ok := shellinteg.Setup(shell, cmd.Env); ok {
					cmd.Args = append(cmd.Args, args...)
					cmd.Env = env
				}
			}
			if len(sp.command) == 0 && s.config != nil && s.config.ShellLogin != nil && s.config.ShellLogin() {
				shellinteg.Login(cmd)
			}
			// The pane's terminal, so a tuios client can tell whether it runs
			// on it or only inherited the pane's variables. See
			// nested_attach.go.
			if tty != "" {
				cmd.Env = append(cmd.Env, PaneTTYEnv+"="+tty)
			}
			if sp.stdout != nil {
				cmd.Stdout = sp.stdout
			}
			if len(sp.extraFiles) > 0 && runtime.GOOS != "windows" {
				cmd.ExtraFiles = sp.extraFiles
			}
			// Start the shell in cwd when one was named and still exists; otherwise
			// fall back to the shell's default (inherited) directory.
			//
			// The restored flag used to gate this too, which meant a caller that
			// asked a fresh window for a directory was answered with a shell
			// somewhere else and no indication of it. Restoration and placement are
			// separate questions: the flag still decides the banner, because that
			// is what it is about.
			if startDir != "" {
				cmd.Dir = startDir
			}
			return cmd
		}, debugLog)
		if err != nil {
			cancel()
			return nil, err
		}
		// Under a systemd user service, the pane gets a scope of its own, so
		// its OOM kill does not stop the daemon. See internal/panescope.
		panescope.Place(cmd.Process.Pid, log.Printf)
	}

	// Create VT emulator for persistent terminal state
	// This maintains scrollback, screen content, cursor position across reconnects
	//
	// For a restored shell, seed the emulator with a one-line banner so the
	// respawned process is clearly marked, under the pane's saved history when
	// there is one (see scrollback_persist.go). This is written directly
	// (before the reader/writer goroutines start) so it lands ahead of the
	// shell's first prompt; it only touches the daemon-side emulator and never
	// the real PTY, so the shell is unaffected.
	var terminal vt.Terminal
	if sp.restored != nil {
		// A saved folder the shell could not start in left it in the daemon's.
		// A pane saved with no folder names none.
		startedIn := startDir
		if startedIn == "" && sp.restored.savedCwd != "" {
			startedIn, _ = os.Getwd()
		}
		terminal = newRestoredEmulator(width, height, s.scrollbackLines(), startedIn, sp.restored)
	} else {
		terminal = vt.NewWithScrollback(width, height, s.scrollbackLines())
	}
	pty := s.installPTY(ctx, cancel, id, ptyInstance, cmd, width, height, sp, terminal)
	if cmd != nil {
		pty.proc = cmd.Process
		pty.procStart = processStart(cmd.Process)
		pty.resume = resume
	}
	pty.startPTY()
	s.TouchActive()
	return pty, nil
}

// installPTY builds the PTY around a pane's terminal device and emulator and
// enters it in the session, without starting its goroutines. The caller holds
// ptysMu. createPTY and adoptPTY differ only in where the device and the
// process came from.
func (s *Session) installPTY(ctx context.Context, cancel context.CancelFunc, id string, ptyInstance paneIO, cmd *exec.Cmd, width, height int, sp ptySpawn, terminal vt.Terminal) *PTY {
	pty := &PTY{
		ID:          id,
		sessionID:   s.ID,
		windowID:    sp.windowID,
		host:        sp.host,
		pty:         ptyInstance,
		cmd:         cmd,
		ctx:         ctx,
		cancel:      cancel,
		terminal:    terminal,
		width:       width,
		height:      height,
		spawnW:      width,
		spawnH:      height,
		subscribers: make(map[string]*ptySubscriber),
		paceWake:    make(chan struct{}, 1),
		vtWriteChan: make(chan vtChunk, 256),
		vtDone:      make(chan struct{}),
		respWake:    make(chan struct{}, 1),
		onExit:      sp.onExit,
		exitedAlone: s.notePaneExitedAlone,
		ownShell:    len(sp.command) == 0 && !sp.closeOnExit && sp.host == "",
		debug:       debugEnabled(),
		rawLog:      newPTYLogger(id),
		spawnedAt:   time.Now(),
		// The cell the process started with, so UpdatePixelDimensions with
		// the same cell writes nothing to the pty.
		cellWidth:  sp.cellWidth,
		cellHeight: sp.cellHeight,
	}
	if sp.keepOpen {
		pty.keepOpen = newExitNote()
	}
	pty.closeOnExit = sp.closeOnExit
	if sp.host == "" {
		pty.gate = newReadGate(ptyInstance)
	}

	// Per-PTY control-plane event emitter, pre-tagged with this window and PTY
	// ID. It routes through the session's event sink so events reach the daemon's
	// event hub; when no sink is installed it is a cheap no-op.
	pty.home.Store(s)
	pty.hasFocus = func() bool { return pty.owner().paneHasFocus(sp.windowID) }
	pty.emit = func(ev SessionEvent) {
		ev.Window = sp.windowID
		ev.PTYID = id
		owner := pty.owner()
		owner.emit(ev)
		// Per chunk this is one compare and one atomic load. See pane_marks.go.
		if bit := paneMarkBit(ev.Type); bit != 0 && pty.raisePaneMark(bit) {
			owner.notePaneMark(id, sp.windowID, bit)
		}
	}
	// The pane's folder and branch label its session in the listing. The
	// branch is read on its own goroutine after a move.
	pty.place.onChange = func() {
		if s := pty.owner(); s != nil {
			s.noteListingChange()
		}
	}

	s.setUpPaneTerminal(pty, terminal)

	// The shell's first directory is known before it prints a prompt, so the
	// pane has a place from the start even under a shell that never reports
	// OSC 7, which bash and zsh mostly do not.
	//
	// A pane on another machine is seeded with nothing, and that is the honest
	// answer rather than a gap. Both seeds here are paths on this machine: the
	// command's directory is one this daemon chose, and the daemon's own
	// working directory is plainly local. Neither describes where a shell on
	// another machine started, and the far side is free to ignore the
	// directory that was asked for when it does not exist there. So the pane
	// has no place until its own shell announces one over OSC 7, which is the
	// only report that actually comes from the machine the process is on.
	if cmd != nil {
		if seed := cmd.Dir; seed != "" {
			pty.place.setCwd(seed)
		} else if wd, err := os.Getwd(); err == nil {
			pty.place.setCwd(wd)
		}
	}

	// Before the goroutines start, so the emulator needs no lock yet.
	terminal.SetReportColors(s.reportFg, s.reportBg, s.reportPal)
	s.ptys[id] = pty
	if sp.host == "" {
		s.places.Store(id, pty)
	}

	return pty
}

// startPTY starts the goroutines that move a pane's bytes and wait for its
// process.
func (pty *PTY) startPTY() {
	// Start VT writer goroutine (single, persistent)
	go pty.vtWriter()

	// Start output reader
	go pty.readOutput()

	// Start terminal response forwarder. The daemon's emulator generates query responses
	// (DA, CPR, etc.) which must be sent to the PTY for applications to receive.
	// Client emulators DRAIN their responses to prevent duplicates. The
	// emulator wakes it for each reply it queues, and it is woken once here
	// for anything queued before.
	if pty.terminal != nil {
		pty.terminal.OnResponse(pty.wakeResponses)
	}
	go pty.forwardTerminalResponses()
	pty.wakeResponses()

	// Monitor process exit
	go pty.monitorExit()
}

// TouchActive records that the session was just used.
//
// "Used" has to include a keystroke reaching a pane, and that is the only
// reason this is exported. A client's state sync is not a reliable signal,
// because redundant syncs are suppressed and a keystroke need not change any
// state. A session someone is typing in is active, and the listing and the "most recently
// active" session lookup both read this.
func (s *Session) TouchActive() {
	s.activeMu.Lock()
	s.lastActive = time.Now()
	s.activeMu.Unlock()
	s.noteListingChange()
}

// LastActive is when the session was last used.
func (s *Session) LastActive() time.Time {
	s.activeMu.Lock()
	defer s.activeMu.Unlock()
	return s.lastActive
}

// TouchUsed records that the person used the session now. Only a
// MsgSessionUsed report from a client that may act as the person calls it
// (see session_used.go). A window spawn, a routed command, a tape and a
// restore do not. It bumps LastActive too.
//
// A use marks the session dirty at most once per usedSaveGap, so the first use
// after an idle spell reaches disk within about two seconds. A later use marks
// it stale, and the saver writes it within resurrectionInterval. See
// usedSaveGap.
func (s *Session) TouchUsed() {
	now := time.Now()
	s.activeMu.Lock()
	s.lastUsed, s.lastActive = now, now
	save := now.Sub(s.usedMarked) >= usedSaveGap
	if save {
		s.usedMarked = now
	}
	s.activeMu.Unlock()
	s.noteListingChange()
	if save {
		s.stateDirty.Set()
	} else {
		s.saveStale.Set()
	}
}

// LastUsed is when the person last used the session, zero when never.
func (s *Session) LastUsed() time.Time {
	s.activeMu.Lock()
	defer s.activeMu.Unlock()
	return s.lastUsed
}

// setLastUsed puts back the time a saved session was last used, on restore.
func (s *Session) setLastUsed(t time.Time) {
	s.activeMu.Lock()
	s.lastUsed = t
	s.activeMu.Unlock()
}

// holdPaneLife takes the pane lifecycle lock for reading and returns its
// release. It is taken before ptysMu, never under it.
func (s *Session) holdPaneLife() func() {
	if s.config == nil || s.config.paneLife == nil {
		return func() {}
	}
	s.config.paneLife.RLock()
	return s.config.paneLife.RUnlock
}

// GetPTY returns a PTY by ID.
func (s *Session) GetPTY(id string) *PTY {
	s.ptysMu.RLock()
	defer s.ptysMu.RUnlock()
	return s.ptys[id]
}

// ClosePTY closes and removes a PTY.
func (s *Session) ClosePTY(id string) error {
	defer s.holdPaneLife()()
	return s.closePTYHeld(id)
}

// closePTYHeld is ClosePTY for a caller that holds the pane lifecycle lock
// already, as a live upgrade does while it closes exited remote panes.
func (s *Session) closePTYHeld(id string) error {
	s.ptysMu.Lock()
	defer s.ptysMu.Unlock()

	pty, exists := s.ptys[id]
	if !exists {
		return errfmt.Errorf("PTY %s not found", id)
	}

	delete(s.ptys, id)
	s.places.Delete(id)
	return pty.Close()
}

// ListPTYIDs returns all PTY IDs in this session.
func (s *Session) ListPTYIDs() []string {
	s.ptysMu.RLock()
	defer s.ptysMu.RUnlock()

	ids := make([]string, 0, len(s.ptys))
	for id := range s.ptys {
		ids = append(ids, id)
	}
	return ids
}

// hasLivePTY reports whether a PTY with this ID is still open on the session.
// A window whose PTY is gone has been closed; see reconcileStale.
func (s *Session) hasLivePTY(id string) bool {
	s.ptysMu.RLock()
	defer s.ptysMu.RUnlock()
	_, ok := s.ptys[id]
	return ok
}

// PTYCount returns the number of PTYs.
func (s *Session) PTYCount() int {
	s.ptysMu.RLock()
	defer s.ptysMu.RUnlock()
	return len(s.ptys)
}

// GetState returns the current session state.
func (s *Session) GetState() *SessionState {
	s.stateMu.RLock()
	state := s.snapshotStateLocked()
	s.stateMu.RUnlock()

	s.fillLiveFacts(state)
	return state
}

// fillLiveFacts writes what the emulators and the processes know into a
// snapshot, over the top of what was stored.
//
// It is applied to every snapshot that leaves the session, both the ones a
// verb reads and the ones pushed to clients, and that is the point. It used to
// run in GetState alone, so `tuios list-windows` reported a pane's directory
// and the client drawing that same pane was never told it. Local panes hid it:
// a shell that announces over OSC 7 reaches the client through its own
// emulator, so only a pane whose shell says nothing went without, and the
// panes that say nothing are exactly the ones on another machine.
//
// It writes into the copy. The stored state keeps holding only what was
// actually announced, which is what resurrection saves.
func (s *Session) fillLiveFacts(state *SessionState) {
	if state == nil {
		return
	}
	// Retitle from the live emulators. The stored title is only as fresh as the
	// last sync from a client, which knows the title of the windows it is
	// subscribed to and nothing about the rest, so a reattach or a resurrection
	// snapshot built from the stored value alone brings back a title the window
	// stopped having. Taken outside stateMu: the PTY map is a different lock.
	live := s.livePaneFacts()
	// The icon names are the emulators' alone, so a value a client pushed
	// back never outlives the program's own.
	state.IconNames = nil
	for i := range state.Windows {
		fact := live[state.Windows[i].PTYID]
		if fact.title != "" {
			state.Windows[i].Title = ClampDisplayText(fact.title)
		}
		if fact.iconName != "" {
			if state.IconNames == nil {
				state.IconNames = make(map[string]string)
			}
			state.IconNames[state.Windows[i].ID] = fact.iconName
		}
	}

	// And fill the directory the same way, for the same reason. A shell that
	// announces one wins, because it is the shell's own answer and it stays
	// right when the pane is running something that changed directory without
	// the process doing so. The read of the process is what a pane whose shell
	// never announced gets, and it is the only thing a client on another
	// machine can be given. Both are live and both win over the stored value,
	// which is only where the window was created: a client takes the
	// directory from here when the pane is not on its machine, so a stored
	// value that won would keep that client on the first folder for good. This
	// writes into the copy, so the stored state keeps what it had.
	cwds := s.liveCwds()
	for i := range state.Windows {
		w := &state.Windows[i]
		place := live[w.PTYID].place
		w.CwdHost = place.elsewhere
		// The drag and drop registration is live too, and the daemon's alone.
		dnd := live[w.PTYID].dnd
		w.DnDAccepts, w.DnDOffers, w.DnDID, w.DnDOwner = dnd.accepts, dnd.offers, dnd.id, dnd.owner
		switch {
		case place.cwd != "":
			w.Cwd = place.cwd
		case cwds[w.PTYID] != "":
			w.Cwd = cwds[w.PTYID]
		case w.Cwd == "" && place.seed != "":
			// The process read is cached, and a snapshot taken just after
			// the spawn can come from a read made before it. The folder
			// the shell was started in is the answer until then.
			w.Cwd = place.seed
		}
	}

	// A window on another machine whose link is lost says so, and until
	// when the far machine keeps its process. Nothing stored holds this: it
	// is true only while it is true, so whatever a client pushed back is
	// cleared first.
	for i := range state.Windows {
		state.Windows[i].HostLink, state.Windows[i].HostLinkUntil, state.Windows[i].HostEnded = "", 0, ""
		state.Windows[i].HostKeysLost = 0
	}
	for id, link := range s.liveHostLinks() {
		for i := range state.Windows {
			if state.Windows[i].PTYID == id {
				state.Windows[i].HostLink = link.state
				state.Windows[i].HostLinkUntil = link.until
				state.Windows[i].HostEnded = link.ended
				state.Windows[i].HostKeysLost = link.keysLost
			}
		}
	}
	stopped := s.stoppedScreens()
	recorded := s.recordedPanes()
	for i := range state.Windows {
		state.Windows[i].ScreenStopped = stopped[state.Windows[i].PTYID]
		state.Windows[i].Recording = recorded[state.Windows[i].PTYID]
	}
}

// hostLinkFact is one remote pane's link state for a snapshot.
type hostLinkFact struct {
	state    string
	until    int64
	ended    string
	keysLost int
}

// liveHostLinks is the link state of every window on another machine whose
// link is not up, or that lost input to a dropped link, by PTY id.
func (s *Session) liveHostLinks() map[string]hostLinkFact {
	s.ptysMu.RLock()
	defer s.ptysMu.RUnlock()
	var out map[string]hostLinkFact
	for id, pty := range s.ptys {
		rp, ok := pty.pty.(*remotePane)
		if !ok {
			continue
		}
		state, until := rp.linkState()
		lost := rp.lostKeys()
		if state == "" && lost == 0 {
			continue
		}
		if out == nil {
			out = make(map[string]hostLinkFact)
		}
		fact := hostLinkFact{state: state, ended: rp.endedWhy(), keysLost: lost}
		if !until.IsZero() {
			fact.until = until.Unix()
		}
		out[id] = fact
	}
	return out
}

// placeFact is what a pane's shell reported about where it is.
type placeFact struct {
	cwd       string
	elsewhere string
	// seed is the folder the shell was started in, for a shell that has not
	// announced one.
	seed string
}

// paneFact is what a pane's emulator and shell know now, for a snapshot.
type paneFact struct {
	title    string
	iconName string
	place    placeFact
	dnd      dndRegistrationFact
}

// livePaneFacts is each pane's live facts by PTY id, in one pass over the
// PTYs: the title its application last set, and what its shell announced
// over OSC 7, the folder and the machine when the report named another one,
// or else the folder the shell was started in. A pane with none of them is
// left out. A few atomic loads per pane, so it is not cached the way the
// process read is.
func (s *Session) livePaneFacts() map[string]paneFact {
	s.ptysMu.RLock()
	defer s.ptysMu.RUnlock()
	out := make(map[string]paneFact, len(s.ptys))
	for id, pty := range s.ptys {
		var fact paneFact
		fact.title = pty.Title()
		fact.iconName = pty.IconName()
		fact.dnd = pty.dnd.fact()
		if _, remote := pty.pty.(*remotePane); !remote {
			fact.place = placeFact{cwd: pty.place.announcedCwd(), elsewhere: pty.place.Elsewhere()}
			if fact.place.cwd == "" {
				fact.place.seed = pty.place.Cwd()
			}
		}
		if fact.title != "" || fact.iconName != "" || fact.place != (placeFact{}) || fact.dnd.accepts || fact.dnd.offers {
			out[id] = fact
		}
	}
	return out
}

// forgetCwdCache drops the cached directory read, so the next snapshot asks
// again rather than repeating an answer that is known to be stale.
func (s *Session) forgetCwdCache() {
	s.cwdCacheMu.Lock()
	s.cwdCache, s.cwdReadAt = nil, time.Time{}
	s.cwdCacheMu.Unlock()
}

// cwdReadInterval bounds how often a session reads its shells' directories out
// of the operating system. A second is well under the time it takes a person to
// notice a cd, and well over the rate the render path asks.
const cwdReadInterval = time.Second

// liveCwds is each window's working directory, read from the process the daemon
// owns, keyed by PTY id.
//
// The stored Cwd is only ever set by a shell announcing one over OSC 7, and
// most shells are not configured to announce. That was survivable while the
// only consumer was the file section running on the same machine as the pane,
// because it could read the process itself when nothing was announced. It
// stopped being survivable once a client could attach a session on another
// machine: that client has no process to read, so a pane on another machine had
// no directory at all, and a file section with nothing to be about does not
// draw a row, which means the whole section disappears.
//
// The side that owns the process is the side that can answer. It answers here,
// and the answer crosses the wire with the rest of the window state, so a
// client gets a directory the same way whether the pane is on this machine or
// another one.
func (s *Session) liveCwds() map[string]string {
	s.cwdCacheMu.Lock()
	if s.cwdCache != nil && time.Since(s.cwdReadAt) < cwdReadInterval {
		cached := s.cwdCache
		s.cwdCacheMu.Unlock()
		return cached
	}
	s.cwdCacheMu.Unlock()

	// Read outside the cache lock so the two are never held together. Two
	// callers racing here both do the work and both store the same answer,
	// which is cheaper than serialising the render path behind a syscall.
	s.ptysMu.RLock()
	cwds := make(map[string]string, len(s.ptys))
	for id, pty := range s.ptys {
		if cwd, ok := pty.ProcessCwd(); ok && cwd != "" {
			cwds[id] = cwd
		}
	}
	s.ptysMu.RUnlock()

	s.cwdCacheMu.Lock()
	s.cwdCache, s.cwdReadAt = cwds, time.Now()
	s.cwdCacheMu.Unlock()
	return cwds
}

// liveTitles maps PTY ID to the title that PTY's application last set, for every
// PTY that has set one.
func (s *Session) liveTitles() map[string]string {
	s.ptysMu.RLock()
	defer s.ptysMu.RUnlock()

	titles := make(map[string]string, len(s.ptys))
	for id, pty := range s.ptys {
		if t := pty.Title(); t != "" {
			titles[id] = t
		}
	}
	return titles
}

// snapshotStateLocked returns a copy of the canonical state. The caller must
// hold stateMu (for read or write).
func (s *Session) snapshotStateLocked() *SessionState {
	// Return a copy
	stateCopy := *s.state
	stateCopy.Windows = make([]WindowState, len(s.state.Windows))
	copy(stateCopy.Windows, s.state.Windows)
	// Worktree is a pointer, so the struct copy above aliases the canonical
	// record rather than copying it. That was harmless while the only write was
	// SetWorktree replacing the whole pointer, but the fan prompt writes the
	// status fields through the pointer under stateMu, and the snapshot is
	// encoded for the wire after stateMu is released. Copying the record here
	// is what makes the snapshot a snapshot. WorktreeInfo is value fields
	// apart from Verify and PR, which are only ever replaced whole, so one
	// level is the whole of it.
	if s.state.Worktree != nil {
		wt := *s.state.Worktree
		stateCopy.Worktree = &wt
	}
	if s.state.WorkspaceFocus != nil {
		stateCopy.WorkspaceFocus = make(map[int]string)
		maps.Copy(stateCopy.WorkspaceFocus, s.state.WorkspaceFocus)
	}
	if s.state.FocusHistory != nil {
		stateCopy.FocusHistory = make(map[int][]string, len(s.state.FocusHistory))
		for workspace, history := range s.state.FocusHistory {
			stateCopy.FocusHistory[workspace] = slices.Clone(history)
		}
	}
	if s.state.Options != nil {
		stateCopy.Options = make(map[string]string, len(s.state.Options))
		maps.Copy(stateCopy.Options, s.state.Options)
	}
	if s.state.WorkspaceNames != nil {
		stateCopy.WorkspaceNames = make(map[int]string, len(s.state.WorkspaceNames))
		maps.Copy(stateCopy.WorkspaceNames, s.state.WorkspaceNames)
	}
	if s.state.WorkspaceOrder != nil {
		stateCopy.WorkspaceOrder = slices.Clone(s.state.WorkspaceOrder)
	}
	// A card's history and block are never written in place (TaskState.note).
	stateCopy.Tasks = slices.Clone(s.state.Tasks)
	stateCopy.WindowMoves = slices.Clone(s.state.WindowMoves)
	if s.state.WorkspaceMasterRatio != nil {
		stateCopy.WorkspaceMasterRatio = maps.Clone(s.state.WorkspaceMasterRatio)
	}
	if s.state.WorkspaceStackRatio != nil {
		stateCopy.WorkspaceStackRatio = maps.Clone(s.state.WorkspaceStackRatio)
	}
	if s.state.WorkspaceMasterSplits != nil {
		stateCopy.WorkspaceMasterSplits = cloneMasterSplits(s.state.WorkspaceMasterSplits)
	}
	if s.state.WorkspaceMasterLayout != nil {
		stateCopy.WorkspaceMasterLayout = maps.Clone(s.state.WorkspaceMasterLayout)
	}
	if s.state.WorkspaceHasCustom != nil {
		stateCopy.WorkspaceHasCustom = maps.Clone(s.state.WorkspaceHasCustom)
	}
	if s.state.WorkspaceLayoutModes != nil {
		stateCopy.WorkspaceLayoutModes = maps.Clone(s.state.WorkspaceLayoutModes)
	}
	stateCopy.PushSeen, stateCopy.PushTable = maps.Clone(s.pushSeen), true
	// A v0.12 client reads both and falls back to its old paths without
	// them, so they stay on the wire, always on.
	stateCopy.LayoutTreeOps = true
	stateCopy.ScratchWorkspaces = true
	// Taken under the state lock, so a copy with a higher number shows the
	// state at least as late as one with a lower number.
	stateCopy.SnapshotSeq = s.snapSeq.Add(1)
	stateCopy.changeSeq = s.changeSeq
	// WorkspaceTrees, WindowToBSPID, PaneGeometry and ScrollStrip are left
	// aliased on purpose: the daemon only ever replaces those whole, never
	// writes into what they point at, so a snapshot that shares them is reading
	// something nothing mutates. Deep-copying the BSP trees on every mutation
	// would cost more than that buys. The invariant is the whole of the safety
	// here, so a daemon-side write *through* one of those pointers has to clone
	// the field here first. See the Worktree case above, which is exactly that
	// invariant broken.
	return &stateCopy
}

// SetDisplayName records the session's optional display label. It runs through
// mutateState, so the new label reaches every attached client on the same push
// every other daemon-side mutation uses, and the periodic resurrection save
// picks it up with the rest of the state. An empty name clears the label; the
// session's identity (Name) is untouched either way.
func (s *Session) SetDisplayName(name string) error {
	return s.mutateState(func(st *SessionState) error {
		st.DisplayName = name
		return nil
	})
}

// SetAccent records the session's optional accent slot, propagated and persisted
// exactly as SetDisplayName is. The value is opaque to the daemon: it is the
// client's palette that knows what a slot name means.
func (s *Session) SetAccent(accent string) error {
	return s.mutateState(func(st *SessionState) error {
		st.Accent = accent
		return nil
	})
}

// SetNote records the session's return note, or the note of the window
// target names when target is not empty, propagated and persisted exactly as
// SetDisplayName is. The note is stored as given: the verb cleans it.
// It returns the window id the note went on, empty for the session.
func (s *Session) SetNote(target, note string) (string, error) {
	var id string
	err := s.mutateState(func(st *SessionState) error {
		if target == "" {
			st.Note = note
			return nil
		}
		idx, err := findWindowStateIndex(st.Windows, target)
		if err != nil {
			return err
		}
		if idx < 0 {
			return errfmt.Errorf("no window found matching %q", target)
		}
		st.Windows[idx].Note = note
		id = st.Windows[idx].ID
		return nil
	})
	return id, err
}

// RestoreNotes puts saved notes back on a session a restore just rebuilt.
// UpdateState keeps the daemon's own copy of the notes (see
// retainDaemonExclusive), and a new session has none, so the restore cannot
// hand them in through the state it pushes.
func (s *Session) RestoreNotes(sessionNote string, windowNotes map[string]string) {
	if sessionNote == "" && len(windowNotes) == 0 {
		return
	}
	_ = s.mutateState(func(st *SessionState) error {
		st.Note = sessionNote
		for i := range st.Windows {
			if n, ok := windowNotes[st.Windows[i].ID]; ok {
				st.Windows[i].Note = n
			}
		}
		return nil
	})
}

// SetSpace files the session under the named space, propagated and persisted
// exactly as SetDisplayName is. An empty space takes it out of any.
func (s *Session) SetSpace(space string) error {
	return s.mutateState(func(st *SessionState) error {
		st.Space = space
		return nil
	})
}

// SetGlobal sets or clears the session's global mark (SessionState.Global),
// propagated and persisted exactly as SetSpace is. A global session is in no
// space, so setting the mark also takes the session out of its space.
func (s *Session) SetGlobal(global bool) error {
	return s.mutateState(func(st *SessionState) error {
		st.Global = global
		if global {
			st.Space = ""
		}
		return nil
	})
}

// SetRank records the session's place in the session order, propagated and
// persisted exactly as SetDisplayName is. Zero takes it out of the order.
func (s *Session) SetRank(rank int) error {
	return s.mutateState(func(st *SessionState) error {
		st.Rank = rank
		return nil
	})
}

// rank is the session's place in the session order, zero for none.
func (s *Session) rank() int {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return s.state.Rank
}

// MarkRestored records that this session was rebuilt from saved state. It runs
// through mutateState rather than being written into the state the restore
// pushes, because a client sync always takes the daemon's value for this field
// and would otherwise wipe it right back off.
func (s *Session) MarkRestored() {
	_ = s.mutateState(func(st *SessionState) error {
		st.Restored = true
		return nil
	})
}

// ClearRestored drops the restored mark now that a client is looking at the
// session. It is a no-op on a session that was not restored.
//
// Deliberately not published to the session's clients. This runs inside the
// attach handler, which has already recorded the connection's session, so a
// state push here reaches the attaching client on the same socket ahead of the
// attach reply it is blocked waiting for, and that client fails the attach with
// "unexpected response". Nothing needs the push: every surface that shows the
// mark for a session it is not attached to reads it from the session listing,
// which is polled.
func (s *Session) ClearRestored() {
	s.stateMu.RLock()
	restored := s.state.Restored
	s.stateMu.RUnlock()
	if !restored {
		return
	}
	_, _ = s.mutateStateLocked(func(st *SessionState) error {
		st.Restored = false
		return nil
	})
}

// SetOption records a daemon-owned session option under stateMu. It is the write
// side of the JSON verb protocol's set-option and is safe for concurrent use.
func (s *Session) SetOption(key, value string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if s.state.Options == nil {
		s.state.Options = make(map[string]string)
	}
	s.state.Options[key] = value
	s.noteStateChangeLocked()
}

// GetOption reads a daemon-owned session option under stateMu, returning the
// value and whether the key was set. It is the read side of get-option.
func (s *Session) GetOption(key string) (string, bool) {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	if s.state.Options == nil {
		return "", false
	}
	v, ok := s.state.Options[key]
	return v, ok
}

// OptionKeys returns every option key set on this session, sorted. It backs the
// available-keys hint on a get-option miss, so a caller that guessed a key wrong
// learns which keys exist without a second round trip.
func (s *Session) OptionKeys() []string {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	keys := make([]string, 0, len(s.state.Options))
	for k := range s.state.Options {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ResurrectionState returns a copy of the session state enriched for on-disk
// resurrection: each window's Cwd is filled from its live PTY process so a
// cold-start restore can respawn the shell in the same directory. Clients never
// send Cwd, so this daemon-side capture is the only source of it.
func (s *Session) ResurrectionState() *SessionState {
	state := s.GetState()
	now := time.Now()
	for i := range state.Windows {
		// The program resume record is read from the pane, never taken from
		// the live state, which a client pushes. See program_resume.go.
		state.Windows[i].ProgramResume = nil
		ptyID := state.Windows[i].PTYID
		if ptyID == "" {
			continue
		}
		if pty := s.GetPTY(ptyID); pty != nil {
			if cwd, ok := pty.ProcessCwd(); ok {
				state.Windows[i].Cwd = cwd
			}
			state.Windows[i].ProgramResume = pty.resume.saved(pty, now)
		}
	}
	live := make(map[string]bool, len(state.Windows))
	for i := range state.Windows {
		live[state.Windows[i].ID] = true
		state.Windows[i].StartDir = s.windowStartDir(state.Windows[i].ID)
	}
	// A window that closed takes its start folder with it. One recorded in
	// the last minute may be a window whose process started and that is not
	// in the state yet, so it stays until a later save.
	s.startDirs.Range(func(k, v any) bool {
		if !live[k.(string)] && time.Since(v.(startDirEntry).at) > time.Minute {
			s.startDirs.Delete(k)
		}
		return true
	})
	// The first window's directory is the session's, and this is the one place
	// it is read on a cadence: a save happens only when the state changed, so a
	// shell that moved into or out of a worktree is noticed here and an idle
	// session is never looked at.
	if len(state.Windows) > 0 {
		s.refreshWorktree(state.Windows[0].Cwd)
	}
	state.SessionID = s.ID
	state.StartDir = s.StartDir()
	state.KittyGraphics, state.SixelGraphics = s.GraphicsCapabilities()
	state.LastUsed = 0
	if used := s.LastUsed(); !used.IsZero() {
		state.LastUsed = used.UnixNano()
	}
	return state
}

// UpdateState converges a client's view of the session onto the daemon's state.
//
// The daemon owns this state, so a client sync does not simply replace it. The
// incoming snapshot carries the daemon Version the client last saw. When that
// version is current the client has seen everything the daemon did and its
// snapshot is taken as sent. When it is behind, the client built its snapshot
// before a daemon-side mutation it has never seen (a layout op the same client
// sent by any client does not count: see missedMutationLocked), and the fields the daemon
// owns are restored on top of it rather than being silently undone. Fields no
// client ever sets (Options, Cwd, ResurrectionVersion) are carried over either
// way.
//
// It reports whether the state was applied as the client sent it. False means
// the result differs from what was pushed, and the caller is expected to send
// the merged state back so that client converges instead of pushing the same
// stale view again.
//
// This is where an attached TUI's mutations land, so it is also where the window
// lifecycle events for those mutations are raised: the state that ends up
// canonical is diffed against the state it replaces. See state_events.go.
func (s *Session) UpdateState(state *SessionState) bool {
	return s.UpdateStateFrom(state, true)
}

// NotePush records that the push numbered seq from the client connection origin
// has reached the session, so every state handed out from here on says so in
// PushSeen. It is recorded whether or not the push is then accepted: a client
// counts every push it sent, and a refused one that was never counted here
// would leave it taking every later broadcast for an older one.
func (s *Session) NotePush(origin string, seq uint64) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.notePushLocked(origin, seq)
}

// notePushLocked is NotePush for a caller that holds stateMu. A push or an op
// that changes the state is counted here, inside the same critical section as
// the change, so no snapshot can say the daemon has seen push k while showing
// the state from before it. A client that trusted such a snapshot took an old
// tree over the op it had just sent.
func (s *Session) notePushLocked(origin string, seq uint64) {
	if origin == "" || seq == 0 || len(origin) > maxPushOriginLen {
		return
	}
	if s.pushSeen == nil {
		s.pushSeen = make(map[string]uint64)
	}
	if seq > s.pushSeen[origin] {
		s.pushSeen[origin] = seq
	}
}

// ForgetPush drops a client connection's entry from the push table once it has
// left the session, so the table holds the clients that are here.
func (s *Session) ForgetPush(origin string) {
	if origin == "" {
		return
	}
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	delete(s.pushSeen, origin)
	if s.refusedOrigin == origin {
		s.refusedOrigin = ""
	}
	delete(s.clientFocusMoved, origin)
	delete(s.askedFocusMoved, origin)
}

// UpdateStateFrom is UpdateState for a push from a client that may or may not
// be the person. seen false keeps the push from marking the focused window's
// finished turn seen: a client running inside a pane is an agent looking, and
// finished_unread is about whether the person has. See human_origin.go.
func (s *Session) UpdateStateFrom(state *SessionState, seen bool) bool {
	accepted, _, _ := s.updateStateFrom(state, seen)
	return accepted
}

// updateStateFrom is UpdateStateFrom that also reports whether the push was
// built before a tree op another client sent. Such a push is accepted, because
// it cannot undo a tree op (see missedMutationLocked). But the client that
// sent it has not seen that tree, and a client is never sent its own push
// back, so the caller answers it with the session's state. seq is the change
// count the push made (see Session.changeSeq).
func (s *Session) updateStateFrom(state *SessionState, seen bool) (accepted, behind bool, seq uint64) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()

	// The push is counted here, with the change it makes. The table it goes
	// into lives beside the state, not in it. The origin is also what tells
	// one client's focus move from another's, below.
	origin := state.PushOrigin
	s.notePushLocked(origin, state.PushSeq)
	state.PushOrigin, state.PushSeq, state.PushSeen, state.PushTable, state.SnapshotSeq = "", 0, nil, false, 0

	accepted = true
	unmoved := state.FocusUnmoved
	state.FocusUnmoved = false
	byCommand := state.FocusByCommand
	state.FocusByCommand = false
	tilingUnmoved := state.TilingUnmoved
	state.TilingUnmoved = false
	prev := s.state
	if prev != nil && unmoved && keepSessionFocus(state, prev) {
		// The push's focus was stale and the session's stands, so the
		// client is answered with the state as merged.
		accepted = false
	}
	if prev != nil && tilingUnmoved && keepSessionTiling(state, prev) {
		// The same for the tiling mode.
		accepted = false
	}
	staleForeign := false
	if prev != nil {
		behind = state.BaseVersion != 0 && s.missedPeerTreeLocked(origin, state.BaseVersion, prev.Version)
		if state.BaseVersion != 0 && s.missedMutationLocked(state.BaseVersion, prev.Version) {
			// Decided on the push as it arrived, before reconcileStale rewrites
			// its windows: a slipped client's stale pushes must not end the
			// slip's one log line.
			if origin != "" && s.refusedOrigin == origin {
				staleForeign = s.foreignPushLocked(state, prev)
			}
			mine := focusViewOf(state)
			reconcileStale(state, prev, s.hasLivePTY)
			if state.BaseVersion < s.zoomOpAt {
				// The daemon set a zoom the client had not seen when it
				// built the push, so the push's zoom flags are older.
				keepDaemonZoom(state, prev)
			}
			if s.pushOwnsFocusLocked(origin, state.BaseVersion, mine) {
				// Nothing the client missed moved the focus, so the focus in
				// the push is the person's latest move.
				keepClientFocus(state, mine)
			}
			accepted = false
		} else if s.foreignPushLocked(state, prev) {
			// The push names windows of another session and none of this
			// one's: a client slip. The session keeps its state and the
			// sender is answered with it.
			if origin == "" || s.refusedOrigin != origin {
				s.refusedOrigin = origin
				LogError("Refused a state update to %s: it names none of the session's windows", s.Name())
			}
			return false, behind, s.changeSeq
		}
		// A push from this origin is taken, by either path: a later slip
		// from it is logged again. A stale-merged push that named none of the
		// session's windows is still the slip.
		if s.refusedOrigin == origin && !staleForeign {
			s.refusedOrigin = ""
		}
		// A push built before a renumber keys its workspace maps by the old
		// numbers. The windows and the focus were taken from the session
		// above, and the maps are taken with them.
		if s.workspaceRenumberMissedLocked(state.BaseVersion) {
			takeWorkspaceMapsFrom(state, prev)
			accepted = false
		}
		retainDaemonExclusive(state, prev)
		if state.columnsByOp {
			state.WorkspaceScrollColumns = prev.WorkspaceScrollColumns
		}
		// Version counts daemon-side mutations only, so converging on a client
		// snapshot carries it forward unchanged: the client is not telling the
		// daemon anything the daemon did not already know.
		state.Version = prev.Version
	}
	if moves := s.askedFocusMoved[origin]; moves != nil && state.BaseVersion != 0 {
		moves.seen(state.BaseVersion)
		if moves.last() == 0 {
			delete(s.askedFocusMoved, origin)
		}
	}
	state.BaseVersion = 0

	before := snapshotLifecycle(prev)
	if prev != nil && !focusViewOf(prev).sameFocus(focusViewOf(state)) {
		if s.clientFocusMoved == nil {
			s.clientFocusMoved = make(map[string]int)
		}
		s.clientFocusMoved[origin] = state.Version
	}
	// The name is the daemon's. A client that built this push before a rename
	// still carries the old one, and taking it would undo the rename.
	state.Name = s.Name()
	s.state = state
	// A push that minimized a window got its stamp here, which the client
	// that sent it does not have: it is answered with the session's state,
	// so its dock lists the panes in the order every other client does.
	if stampMinimizedLocked(state, time.Now().UnixNano()) {
		behind = true
	}
	// A window the client closed takes its subagents with it.
	s.forgetSubagentsLocked(state)
	// A client pushing state with a pane focused has that pane in front of
	// its user, so whatever it finished has been seen.
	if seen {
		s.markCompletionSeenLocked(state.FocusedWindowID)
		// A move of the focus is the person turning to a pane, which ends an
		// approval hold on it (see approvals.go). Only a move: a push that
		// keeps the focus says nothing new. A move a command made is not the
		// person turning to the pane.
		if !byCommand && state.FocusedWindowID != "" && (prev == nil || prev.FocusedWindowID != state.FocusedWindowID) {
			s.emit(SessionEvent{Type: eventPaneFocused, Window: state.FocusedWindowID})
		}
	}
	s.TouchActive()
	if s.noteWorkspacesLocked() {
		// The push left a workspace empty or opened one past the last, and
		// the session renumbered: a daemon-side change the sender has not
		// seen, so it is answered with the state.
		s.state.Version++
		s.noteRenumberLocked()
		accepted = false
	}
	s.noteStateChangeLocked()
	s.emitLifecycleLocked(before)
	return accepted, behind, s.changeSeq
}

// foreignPushLocked reports whether a push taken as sent names another
// session's windows: prev holds a window, the push names at least one, and none
// of the push's windows is one prev holds or has a live PTY of this session.
// It copies nothing and stops at the first window prev holds. The caller holds
// stateMu.
func (s *Session) foreignPushLocked(state, prev *SessionState) bool {
	if len(prev.Windows) == 0 || len(state.Windows) == 0 {
		return false
	}
	for i := range state.Windows {
		w := &state.Windows[i]
		for j := range prev.Windows {
			if prev.Windows[j].ID == w.ID {
				return false
			}
		}
		if w.PTYID != "" && s.hasLivePTY(w.PTYID) {
			return false
		}
	}
	return true
}

// pushOwnsFocusLocked reports whether a stale push from origin, built at base,
// may keep its own focus, mine: no daemon move and no other client's move of
// the focus landed at or after base. Such a move may postdate the push, and the
// push would undo it. The origin's own earlier moves do not count: the push
// is newer than they are.
//
// A daemon move the origin asked for is the origin's own as well, when the
// push moved the focus away from where it was before that move. The client
// sent the request first, so the push is the newer of the two. Without this,
// a switch made just after a new-window key, before the client had seen the
// window, was overridden: the session went back to the new window's
// workspace. A push that still shows the focus from before the move did not
// move it, and the window the client asked for keeps the focus.
//
// The caller holds stateMu.
func (s *Session) pushOwnsFocusLocked(origin string, base int, mine focusView) bool {
	if base < s.focusMovedVersion {
		return false
	}
	for o, v := range s.clientFocusMoved {
		if o != origin && v >= base {
			return false
		}
	}
	for o, moves := range s.askedFocusMoved {
		if o != origin {
			if moves.last() > base {
				return false
			}
			continue
		}
		// The focus the push would show had it not moved is the one from
		// before the first move it has not seen.
		m, ok := moves.firstAfter(base)
		if !ok {
			continue
		}
		if m.version == 0 || (mine.window == m.before.window && mine.workspace == m.before.workspace) {
			return false
		}
	}
	return true
}

// askedFocusMove is a daemon move of the focus that a client asked for:
// the version it made, and the focus just before it.
type askedFocusMove struct {
	version int
	before  focusView
}

// maxAskedFocusMoves bounds askedFocusMoves. A client that has more requests
// in flight than this keeps the session's focus on a stale push.
const maxAskedFocusMoves = 16

// askedFocusMoves is one client's askedFocusMove records, oldest first.
// dropped is the newest version let go to stay in bound.
type askedFocusMoves struct {
	moves   []askedFocusMove
	dropped int
}

func (a *askedFocusMoves) add(m askedFocusMove) {
	if len(a.moves) == maxAskedFocusMoves {
		a.dropped = a.moves[0].version
		a.moves = a.moves[1:]
	}
	a.moves = append(a.moves, m)
}

// last is the version of the newest record, zero for none.
func (a *askedFocusMoves) last() int {
	if len(a.moves) == 0 {
		return max(a.dropped, 0)
	}
	return a.moves[len(a.moves)-1].version
}

// firstAfter returns the oldest record a push built at base has not seen.
// ok is false when it has seen them all. A record with version zero means
// the oldest unseen one was let go, and its focus is not known.
func (a *askedFocusMoves) firstAfter(base int) (askedFocusMove, bool) {
	if base < a.dropped {
		return askedFocusMove{}, true
	}
	for _, m := range a.moves {
		if m.version > base {
			return m, true
		}
	}
	return askedFocusMove{}, false
}

// seen drops the records a push built at base has seen.
func (a *askedFocusMoves) seen(base int) {
	if base >= a.dropped {
		a.dropped = 0
	}
	i := 0
	for i < len(a.moves) && a.moves[i].version <= base {
		i++
	}
	a.moves = a.moves[i:]
}

// markFocusIntentLocked records, from inside a mutateState function, that the
// mutation is an explicit focus request. See focusIntent.
func (s *Session) markFocusIntentLocked() {
	s.focusIntent = true
}

// mutateState runs fn against the canonical state under the state lock, raises
// the window lifecycle events implied by whatever fn changed, and hands the
// resulting state to the state sink. Daemon-side (headless) window operations go
// through it so they emit through the same diff as a TUI state sync, rather than
// each op emitting for itself.
//
// The sink call is what makes an attached client a subscriber to the daemon
// rather than the daemon's only writer: every mutation the daemon makes itself
// reaches the client's renderer through this one place, so a new daemon-side
// operation is live in the TUI without a line of routing code of its own.
func (s *Session) mutateState(fn func(state *SessionState) error) error {
	snap, err := s.mutateStateLocked(fn)
	if err != nil {
		return err
	}
	// Deliberately outside the state lock: the sink writes to client sockets.
	s.publishState(snap)
	return nil
}

// mutateStateLocked is mutateState's critical section. It returns the snapshot
// to publish once the lock is released.
func (s *Session) mutateStateLocked(fn func(state *SessionState) error) (*SessionState, error) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()

	before := snapshotLifecycle(s.state)
	focusBefore := focusViewOf(s.state)
	s.focusIntent, s.focusNeutral, s.focusAskedBy = false, false, ""
	if err := fn(s.state); err != nil {
		s.focusIntent, s.focusNeutral, s.focusAskedBy = false, false, ""
		return nil, err
	}
	s.noteAgentTurnsLocked(before, time.Now().UnixNano())
	stampMinimizedLocked(s.state, time.Now().UnixNano())
	clearStaleSilenceLocked(before, s.state)
	clearNowAtRestLocked(before, s.state)
	wakeSettledLocked(before, s.state)
	clearQuietOfLeftAgentLocked(before, s.state)
	s.forgetSubagentsLocked(s.state)
	pruneDeadLeaves(s.state)
	// A daemon-side mutation is exactly what a client sync must not undo, so it
	// is what advances the version. A client that pushes a snapshot built before
	// this point is reconciled by UpdateState rather than winning by arriving
	// last.
	s.state.Version++
	if !s.focusNeutral && (s.focusIntent || !focusBefore.sameFocus(focusViewOf(s.state))) {
		if s.focusAskedBy != "" {
			if s.askedFocusMoved == nil {
				s.askedFocusMoved = make(map[string]*askedFocusMoves)
			}
			moves := s.askedFocusMoved[s.focusAskedBy]
			if moves == nil {
				moves = &askedFocusMoves{}
				s.askedFocusMoved[s.focusAskedBy] = moves
			}
			moves.add(askedFocusMove{version: s.state.Version, before: focusBefore})
		} else {
			s.focusMovedVersion = s.state.Version
		}
	}
	s.focusIntent, s.focusNeutral, s.focusAskedBy = false, false, ""
	if s.noteWorkspacesLocked() {
		s.noteRenumberLocked()
	}
	s.noteStateChangeLocked()
	s.emitLifecycleLocked(before)
	return s.snapshotStateLocked(), nil
}

// emitLifecycleLocked diffs the current state against before and emits the
// resulting events. It is called with the state lock held, deliberately: holding
// it across the emit is what keeps a session's events in the same order as the
// mutations that caused them when several callers mutate concurrently. It is
// safe because the sink only stamps a sequence number and does non-blocking
// channel sends; it never re-enters the session.
func (s *Session) emitLifecycleLocked(before lifecycleSnapshot) {
	events := diffLifecycle(before, snapshotLifecycle(s.state))
	// A task card held by a pane that closed, or whose agent left, is let
	// go here, in the change that closed it. See releasedTaskEvents.
	events = append(events, releasedTaskEvents(s, s.state, events, time.Now().UnixNano())...)
	moving := s.movingWindow
	events = append(events, endedConversations(before, events, moving, s.Name())...)
	s.movingWindow = ""
	for _, ev := range events {
		if moving != "" && ev.Window == moving {
			switch ev.Type {
			case EventWindowClosed:
				// The pane left for another session, which reports it.
				continue
			case EventWindowCreated:
				ev = SessionEvent{Type: EventWindowMoved, Window: ev.Window, PTYID: ev.PTYID, Workspace: ev.hookWorkspace, hookTitle: ev.hookTitle, hookWorkspace: ev.hookWorkspace}
			}
		}
		s.emit(ev)
	}
}

// Stop closes all PTYs and cleans up.
func (s *Session) Stop() {
	// Stop resurrection saving
	if s.stopResurrection != nil {
		s.stopResurrection()
	}
	// Final save before stopping. Capture cwds while the shells are still alive.
	// This is the last chance to persist the session, so a failure here is the
	// difference between it coming back and not; it is reported rather than
	// dropped even though Stop cannot act on it.
	final := s.ResurrectionState()
	if s.holdingCheckpoint() {
		log.Printf("Session %q keeps its last saved layout: panes were killed by a signal just before the stop", s.Name())
	} else {
		if err := s.persist(final); err != nil {
			LogError("Final resurrection save for session %q failed, it will not come back: %v", s.Name(), err)
		}
		// Every pane with output since its last save, whatever the interval:
		// this is the save a restart restores from.
		s.persistMu.Lock()
		s.saveHistory(final, true)
		s.persistMu.Unlock()
	}

	// Before the panes go, so a hold cannot publish a state against a session
	// that has already saved and stopped.
	s.stopAgentHoldTimer()
	s.idle.stop()
	s.agentMetaPrune.stop()
	s.subagentPrune.stop()
	s.subagentFlush.stop()
	// A stopped session must not stay reachable from the daemon's transcript watcher.
	s.dropAgentTranscripts()

	defer s.holdPaneLife()()
	s.ptysMu.Lock()
	defer s.ptysMu.Unlock()

	for id, pty := range s.ptys {
		_ = pty.Close()
		delete(s.ptys, id)
		s.places.Delete(id)
	}
}

// Size returns the current session dimensions.
func (s *Session) Size() (width, height int) {
	s.sizeMu.RLock()
	defer s.sizeMu.RUnlock()
	return s.width, s.height
}

// Resize records the session dimensions when the effective size changes (min
// of all connected clients).
//
// It records and nothing more. A pane's winsize belongs to the client layout,
// which announces each pane's own content size over ResizePTY. Resizing every
// PTY to the session's outer box here handed each guest the whole viewport's
// dimensions; the retile that followed re-announced only panes whose tile size
// changed, so a pane whose geometry survived the resize kept a winsize wider
// than the pane and its shell drew prompts the pane's emulator had to wrap.
func (s *Session) Resize(width, height int) {
	s.sizeMu.Lock()
	s.width = width
	s.height = height
	s.sizeMu.Unlock()
}

// LayoutReserve returns the chrome reserve every client of this session lays
// its panes out around. Recorded here beside the size because it is the other
// half of the same answer.
func (s *Session) LayoutReserve() LayoutReserve {
	s.sizeMu.RLock()
	defer s.sizeMu.RUnlock()
	return s.reserve
}

// SettleLayout records a size and a reserve together and returns the generation
// they were recorded at, which is what tells a client whether an announcement
// carrying them is newer than the one it last applied.
func (s *Session) SettleLayout(width, height int, r LayoutReserve) uint64 {
	s.sizeMu.Lock()
	defer s.sizeMu.Unlock()
	s.width, s.height = width, height
	s.reserve = r
	s.layoutGen++
	return s.layoutGen
}

// SizeOwner is the client that set a session's size, as the hint over the
// leftover names it. Every field is "" when it is not known.
type SizeOwner struct {
	// Machine is the client's machine, Kind its ClientKind, and Client its
	// connection ID.
	Machine, Kind, Client string
}

// swapWindowSizePolicy records the window_size policy the session's size was
// last settled under, and the client that set it, and reports whether either
// changed. Guarded by sizeMu with the size it describes.
func (s *Session) swapWindowSizePolicy(policy string, by SizeOwner) bool {
	s.sizeMu.Lock()
	defer s.sizeMu.Unlock()
	if s.sizePolicy == policy && s.sizedBy == by {
		return false
	}
	s.sizePolicy, s.sizedBy = policy, by
	return true
}

// SizedBy is the client that set the session's size.
func (s *Session) SizedBy() SizeOwner {
	s.sizeMu.RLock()
	defer s.sizeMu.RUnlock()
	return s.sizedBy
}

// WindowSizePolicy is the window_size policy in force for the session's size:
// smallest, largest or latest. Empty before any client has been measured.
func (s *Session) WindowSizePolicy() string {
	s.sizeMu.RLock()
	defer s.sizeMu.RUnlock()
	return s.sizePolicy
}

// LayoutGeneration is the generation the session's layout currently stands at.
func (s *Session) LayoutGeneration() uint64 {
	s.sizeMu.RLock()
	defer s.sizeMu.RUnlock()
	return s.layoutGen
}

// Info returns session information.
func (s *Session) Info() SessionInfo {
	s.sizeMu.RLock()
	width, height := s.width, s.height
	s.sizeMu.RUnlock()

	windows := s.windowSummaries()

	s.stateMu.RLock()
	displayName, accent, space, rank := s.state.DisplayName, s.state.Accent, s.state.Space, s.state.Rank
	note := s.state.Note
	currentWorkspace := s.state.CurrentWorkspace
	restored := s.state.Restored
	focusedPTY := ""
	if w, ok := findWindowState(s.state, s.state.FocusedWindowID); ok {
		focusedPTY = w.PTYID
	}
	s.stateMu.RUnlock()

	// The focused pane's place labels the session. Read after stateMu is
	// released: the PTY table has its own lock and the two are never nested.
	var dir, branch string
	if p := s.GetPTY(focusedPTY); p != nil {
		dir, branch = p.place.place()
	}

	return SessionInfo{
		Name:             s.Name(),
		ID:               s.ID,
		Created:          s.Created.Unix(),
		LastActive:       s.LastActive().Unix(),
		WindowCount:      len(windows),
		Attached:         false, // Will be set by manager
		Width:            width,
		Height:           height,
		Windows:          windows,
		DisplayName:      displayName,
		Accent:           accent,
		Note:             note,
		CurrentWorkspace: currentWorkspace,
		Restored:         restored,
		Global:           s.isGlobal(),
		Space:            space,
		Rank:             rank,
		Dir:              dir,
		Branch:           branch,
		Worktree:         s.worktreeListing(),
	}
}

// windowSummaries builds the lightweight per-window listing for Info() from the
// cached window states, titled from the live emulators. Each pane's folder is
// the one liveCwds read, which caches its process reads, so it stays cheap
// enough to run on every session list.
func (s *Session) windowSummaries() []WindowSummary {
	live := s.liveTitles()
	cwds := s.liveCwds()

	s.stateMu.RLock()
	defer s.stateMu.RUnlock()

	if len(s.state.Windows) == 0 {
		return nil
	}
	out := make([]WindowSummary, 0, len(s.state.Windows))
	for i := range s.state.Windows {
		w := &s.state.Windows[i]
		title := w.CustomName
		if title == "" {
			title = live[w.PTYID]
		}
		if title == "" {
			title = w.Title
		}
		if title == "" {
			title = "shell"
		}
		// A named pane has nothing to gain from a command name, and offering one
		// would let it outrank the name the user chose.
		fg := w.ForegroundCmd
		if w.CustomName != "" {
			fg = ""
		}
		out = append(out, WindowSummary{
			ID:            w.ID,
			Title:         title,
			AgentState:    string(w.ShownAgentState()),
			AgentReason:   w.AgentReason,
			AgentStateAt:  w.AgentStateAt,
			AgentHarness:  w.AgentHarness,
			AgentMessage:  w.AgentMessage,
			AgentKind:     agentBlockedBy(*w),
			CompletionSeq: w.CompletionSeq,
			AgentMeta:     w.AgentMeta,
			AgentQueued:   w.AgentQueued,
			DraftHeld:     w.AgentDraftHeld,
			AgentQuiet:    w.AgentQuiet,
			AgentSettled:  w.AgentSettled,
			Subagents:     w.AgentSubagents,
			SubagentList:  w.AgentSubagentList,
			ProgramStatus: w.ProgramStatus,
			ForegroundCmd: fg,
			Workspace:     w.Workspace,
			// The rail pane is left out of a rail's rows as the scratch
			// terminal is, and an older reader knows only this mark.
			Scratch:     w.Scratch || w.Rail != "",
			Rail:        w.Rail != "",
			Note:        w.Note,
			AgentParent: agentParentRef(*w),
			Cwd:         firstNonEmpty(cwds[w.PTYID], w.Cwd),
		})
	}
	return out
}

// getShell returns the shell a new pane in this session runs.
func (s *Session) getShell() string {
	shell, _ := s.resolveShell()
	return shell
}

// resolveShell picks the shell for a new pane: the one the client that made
// the session named, then the daemon's appearance.preferred_shell, then $SHELL
// and the platform default, through the same config.ShellFor the standalone
// path uses. missing is the preferred shell when it was set and not found,
// for the spawn path to log.
func (s *Session) resolveShell() (shell, missing string) {
	if s.config != nil && s.config.Shell != "" {
		return s.config.Shell, ""
	}
	preferred := ""
	if s.config != nil && s.config.PreferredShell != nil {
		preferred = s.config.PreferredShell()
	}
	shell, notFound := config.ShellFor(preferred)
	if notFound {
		missing = preferred
	}
	return shell, missing
}

// shellIntegrationFor reports whether a pane's shell starts with the prompt
// marks on: the pane's own choice when it made one, else [shell] integration.
func (s *Session) shellIntegrationFor(pane string) bool {
	if pane != "" {
		return config.ShellIntegrationOn(pane)
	}
	return s.config == nil || s.config.ShellIntegration == nil || s.config.ShellIntegration()
}

func (s *Session) buildEnv(windowID string, restored bool) []string {
	return s.buildEnvWith(windowID, restored, nil)
}

// buildEnvWith is buildEnvFor a pane that runs the user's shell.
func (s *Session) buildEnvWith(windowID string, restored bool, extra []string) []string {
	return s.buildEnvFor(windowID, 0, restored, extra, nil)
}

// buildEnvFor is buildEnv with a caller's own variables, for a pane that runs
// command (nil for the user's shell). The caller's variables replace the
// daemon's variables of the same name, and every variable set below them,
// TERM and the TUIOS_ contract, is set after them and wins. The caller's
// variables are checked before they get here (callerEnv), which refuses a
// TUIOS_ name outright. command decides what a harness started directly is
// told beyond that: see guestenv.TermProgramFor. workspace is the one the
// window is being made on, 0 to read it from the state (herdrTabFor).
func (s *Session) buildEnvFor(windowID string, workspace int, restored bool, extra, command []string) []string {
	// The daemon's environment, less TMUX and TMUX_PANE. A daemon started from
	// inside tmux would otherwise hand every pane the variables that make a
	// program believe it is in a tmux pane. See guestenv.WithoutHostMultiplexer.
	env := guestenv.WithoutHostMultiplexer(os.Environ())
	if len(extra) > 0 {
		replaced := make(map[string]bool, len(extra))
		for _, kv := range extra {
			if k, _, ok := strings.Cut(kv, "="); ok {
				replaced[k] = true
			}
		}
		kept := env[:0:0]
		for _, kv := range env {
			if k, _, _ := strings.Cut(kv, "="); !replaced[k] {
				kept = append(kept, kv)
			}
		}
		env = append(kept, extra...)
	}
	// The session's agent link replaces the daemon's SSH_AUTH_SOCK, unless the
	// caller gave the pane one of its own (a split that follows ssh does).
	if s.config != nil && s.config.AgentEnv != nil && !slices.ContainsFunc(extra, func(kv string) bool {
		return strings.HasPrefix(kv, "SSH_AUTH_SOCK=")
	}) {
		if agent := s.config.AgentEnv(s.ID); len(agent) > 0 {
			env = slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "SSH_AUTH_SOCK=") })
			env = append(env, agent...)
		}
	}
	// The display of the session's newest local client, when the daemon has
	// none of its own, unless the caller gave the pane a display itself.
	if s.config != nil && s.config.DisplayEnv != nil && !slices.ContainsFunc(extra, func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return slices.Contains(displayVarNames, k)
	}) {
		if disp := s.config.DisplayEnv(s.ID); len(disp) > 0 {
			env = slices.DeleteFunc(env, func(kv string) bool {
				k, _, _ := strings.Cut(kv, "=")
				return slices.Contains(displayVarNames, k)
			})
			env = append(env, disp...)
		}
	}

	// The TERM the session's first client named, checked against this
	// machine's terminfo: a client's xterm-kitty is no use to a pane on a host
	// with no entry for it. See guestenv.PaneTerm.
	term := ""
	if s.config != nil {
		term = s.config.Term
	}
	env = append(env, "TERM="+guestenv.PaneTerm(term))

	colorTerm := "truecolor"
	if s.config != nil && s.config.ColorTerm != "" {
		colorTerm = s.config.ColorTerm
	}
	env = append(env, "COLORTERM="+colorTerm)
	kitty, sixel := s.GraphicsCapabilities()
	env = append(env, "TERM_PROGRAM="+guestenv.TermProgramFor(command, kitty, sixel))
	env = append(env, "TERM_PROGRAM_VERSION="+guestenv.TermProgramVersion())
	env = append(env, envvars.Session+"="+s.Name())
	// TUIOS_HOST names the machine this pane runs on. A pane is always local
	// to the daemon that made it, so this is the daemon's own hostname, on
	// every machine: a program that wants to know where it is reads it, and a
	// program that sends mail to another machine signs with it.
	if s.config != nil && s.config.HostName != "" {
		env = append(env, envvars.Host+"="+s.config.HostName)
	}
	if windowID != "" {
		env = append(env, envvars.WindowID+"="+windowID)
		// TUIOS_PANE_ID is an alias a state-reporting shim guards on, mirroring
		// the pane-id contract other multiplexers' agent integrations use.
		env = append(env, envvars.PaneID+"="+windowID)
		// TUIOS_PANE_TOKEN proves the pane id to restrict-connection where
		// the kernel cannot name the caller's pane. See pane_token.go.
		if s.config != nil && s.config.PaneToken != nil {
			if tok := s.config.PaneToken(windowID); tok != "" {
				env = append(env, envvars.PaneToken+"="+tok)
			}
		}
		// TUIOS_PANE_GRANTS says what the pane may do through tuios as it
		// starts. pane-grants gives the current answer. See pane_grants.go.
		if s.config != nil && s.config.grants != nil {
			env = append(env, envvars.PaneGrants+"="+s.config.grants.envValue(windowID))
		}
	}
	// TUIOS_ENV marks a process as running under tuios, and TUIOS_SOCKET tells a
	// shim which daemon socket to report to. Together with the pane id above they
	// are the whole contract the agent-state shim needs; a shim finds nothing to
	// report to when they are unset and no-ops.
	env = append(env, "TUIOS_ENV=1")
	if s.config != nil && s.config.SocketPath != "" {
		env = append(env, envvars.Socket+"="+s.config.SocketPath)
	}
	// TUIOS_SERVER names this daemon's server, so a tuios run in the pane
	// reaches this daemon. It is set here rather than inherited, because the
	// process that started the daemon need not have applied it (tuios-web runs
	// its daemon in-process). The default server's panes get none.
	env = slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, serverscope.Env+"=") })
	if name := serverscope.Name(); name != "" {
		env = append(env, serverscope.Env+"="+name)
	}
	// A harness that reports to herdr (Crush) finds tuios's herdr protocol
	// socket here, when this pane starts one. See herdr_compat.go.
	if s.config != nil && s.config.HerdrEnv != nil {
		env = append(env, s.config.HerdrEnv(s.ID, windowID, s.herdrTabFor(windowID, workspace), command)...)
	}
	// ssh, git and gpg ask the person in the Inbox when the pane's program
	// has no terminal (askpass.go). The person's own choice wins: a pane
	// whose environment, the daemon's or the caller's, sets SSH_ASKPASS or
	// SSH_ASKPASS_REQUIRE (never, prefer or force) gets neither from tuios.
	if s.config != nil && s.config.AskpassEnv != nil && !slices.ContainsFunc(env, func(kv string) bool {
		k, v, _ := strings.Cut(kv, "=")
		return (k == "SSH_ASKPASS" || k == "SSH_ASKPASS_REQUIRE") && v != ""
	}) {
		if ask := s.config.AskpassEnv(); len(ask) > 0 {
			env = slices.DeleteFunc(env, func(kv string) bool {
				return strings.HasPrefix(kv, "SSH_ASKPASS=") || strings.HasPrefix(kv, "SSH_ASKPASS_REQUIRE=")
			})
			env = append(env, ask...)
		}
	}
	// Mark restored shells so the user's shell rc (and scripts) can react, and
	// so the restore is observable without relying on the visual banner.
	if restored {
		env = append(env, "TUIOS_RESTORED=1")
	}

	return env
}

// PTY methods

// maxSubscriberQueue bounds, in bytes, the output one (client, pane) stream
// holds for a client that has stopped taking it. The queue used to be bounded
// by slot count alone, and with 16 KiB reads that was 64 MiB per stream, so a
// daemon's heap grew by hundreds of megabytes while one stalled client sat
// behind one flooding pane. Past this the stream is marked gapped and stops
// queuing; it resumes from the ring once it has drained (resumeAfterGap). A
// variable so a test can lower it.
var maxSubscriberQueue int64 = 8 << 20

// ptySubscriber is one client's output stream. sent is the stream position of
// the last chunk this subscriber was handed, which is where the client is
// resumed if it comes back.
type ptySubscriber struct {
	out  ptyQueue
	sent atomic.Int64
	// queued is how many bytes sit on out that the stream goroutine has not
	// taken yet.
	queued atomic.Int64
	// gapped is set when a chunk could not be queued, because the queue held
	// maxSubscriberQueue bytes or subscriberSlots chunks. Nothing more is queued
	// for a gapped stream: what it holds drains, and then the stream is
	// rebuilt from sent through the ring. A chunk dropped in the middle of a
	// stream used to be a silent hole the client painted the rest of the
	// stream on top of, until the next workspace switch replaced the screen.
	gapped atomic.Bool
	// missed says the catch-up could not start where the subscriber asked,
	// because the ring had already rolled past that position. Set once, by
	// subscribeLocked.
	missed bool

	// framesWaiting counts the frames on out that the stream goroutine has not
	// taken. skipped counts the frames dropped for newer ones. See
	// kitty_frames.go.
	framesWaiting atomic.Int32
	skipped       atomic.Int64
	// noPace marks a client that never holds the pane: a read-only viewer or
	// a client on another machine. See holdForSlowSubscribers.
	noPace atomic.Bool
	// frames says the client takes frames of the pane when it floods, and
	// lagged that the client reported it is behind. See pty_frames.go.
	frames, lagged atomic.Bool
	// acks says the client reports each frame it draws, and drawn is the
	// position of the last frame it reported. See pty_frames.go.
	acks  atomic.Bool
	drawn atomic.Int64
	// gfxHold says the client reports each graphics mark once its terminal
	// took the frame before it, and gfxSent and gfxTaken are the last mark
	// sent and the last one reported. See graphics_backpressure.go.
	gfxHold           atomic.Bool
	gfxSent, gfxTaken atomic.Uint64
	// gfxWake tells the stream goroutine a mark was reported.
	gfxWake chan struct{}

	// Read and written by broadcast only, under streamMu. seen is the stream
	// position this client has been handed or skipped up to. open is the
	// frame it is gathering, and passFrame sends the rest of a frame as it
	// arrives. latest is the newest waiting frame of each image on each
	// screen, and lastFrame the last frame queued, while nothing but a
	// cursor move has come after it.
	seen      int64
	skipFrame bool // the catch-up began inside this frame: skip its rest
	// The catch-up began inside a graphics command that is not a frame,
	// which starts at skipFrom: skip its rest.
	skipSpan  bool
	skipFrom  int64
	open      *queuedFrame
	passFrame bool
	latest    map[imageKey]*queuedFrame
	lastFrame *queuedFrame
}

// ptyChunk is one item on a subscriber's stream: output bytes, or the size the
// daemon's emulator took at exactly this point. A resize carries no bytes and
// so does not move the stream position.
type ptyChunk struct {
	data          []byte
	width, height int // both > 0 marks a resize rather than output
	// frame is one whole kitty graphics frame instead of data. See
	// kitty_frames.go.
	frame *queuedFrame
	// end is the stream position just after the chunk's last byte, set on
	// output and frames, zero on a resize. A stream-pane subscriber reads it
	// to number what it sends (verb_stream_pane.go); the attach stream does
	// not need it.
	end int64
}

// size is how many bytes the chunk holds.
func (c ptyChunk) size() int64 {
	if c.frame != nil {
		return c.frame.size
	}
	return int64(len(c.data))
}

// resizeMark records the stream position a resize took effect at. The ring
// holds bytes only, so without the marks a subscriber resumed across a resize
// was handed the whole span at one width and laid out at that width lines the
// daemon had wrapped at another. Guarded by outputMu and pruned with the ring.
type resizeMark struct {
	seq           int64
	width, height int
}

func (c ptyChunk) isResize() bool { return c.width > 0 && c.height > 0 }

// resyncPrefix homes the cursor and clears the screen and the scrollback. It
// goes in front of a catch-up the client cannot splice onto what it already
// holds.
var resyncPrefix = []byte("\x1b[H\x1b[2J" + scrollclear.Drop)

// cancelPrefix is CAN, which ends any sequence a parser is part way through
// and draws nothing. It goes in front of a rolled catch-up for a client that
// restored a snapshot: see subscribeLocked.
var cancelPrefix = []byte{0x18}

// Subscribe adds a subscriber to receive PTY output, resuming it at fromSeq: the
// stream position a previous subscription for this client reached, as returned
// by Unsubscribe. Zero means the client has seen nothing of this PTY and gets
// the whole catch-up buffer.
//
// Resuming is what makes hiding and showing a pane free. A client subscribes
// again every time the pane's workspace becomes current, and it already holds
// the pane's screen; replaying the buffer from the top painted the pane's whole
// history a second time below the paint already there, which is the stacked
// prompts a workspace switch used to leave behind.
func (p *PTY) Subscribe(clientID string, fromSeq int64) *ptyQueue {
	return p.subscribe(clientID, fromSeq, false)
}

// SubscribeFromSnapshot is Subscribe for a client that has just laid down an
// authoritative snapshot of the pane ending at fromSeq. When the catch-up ring
// has rolled past fromSeq, a plain Subscribe clears the client's screen before
// replaying the tail so the tail paints against a known state; that clear
// throws away the snapshot's rows, which are exactly what a full-screen program
// drew and cannot be recovered from the ring (issue #123). A snapshot is the
// whole of the stream up to fromSeq, so the tail replays on top of it.
func (p *PTY) SubscribeFromSnapshot(clientID string, fromSeq int64) *ptyQueue {
	return p.subscribe(clientID, fromSeq, true)
}

func (p *PTY) subscribe(clientID string, fromSeq int64, fromSnapshot bool) *ptyQueue {
	return &p.subscribeSub(clientID, fromSeq, fromSnapshot).out
}

// subscribeSub is Subscribe returning the subscriber itself. A stream
// goroutine holds on to it, so that when the goroutine ends it releases its
// own subscription and not a newer one the same client has made since.
func (p *PTY) subscribeSub(clientID string, fromSeq int64, fromSnapshot bool) *ptySubscriber {
	p.subscribersMu.Lock()
	defer p.subscribersMu.Unlock()
	p.subscribeLocked(clientID, fromSeq, fromSnapshot)
	return p.subscribers[clientID]
}

// subscriberFor returns the client's stream, or nil when it has none. The
// stream goroutine reads it once per stream to account for what it takes.
func (p *PTY) subscriberFor(clientID string) *ptySubscriber {
	p.subscribersMu.RLock()
	defer p.subscribersMu.RUnlock()
	return p.subscribers[clientID]
}

// resumeAfterGap rebuilds the gapped stream cur once it has drained. The new
// stream resumes at the position the old one reached, so the client is handed
// what it missed from the ring, behind a clear when the ring has rolled past
// it. It returns nil when cur is not gapped, still holds chunks, or is no
// longer the client's stream: a client that unsubscribed and subscribed again
// while cur's goroutine was still draining has a new stream, and rebuilding
// over it would close the queue its new goroutine reads.
func (p *PTY) resumeAfterGap(clientID string, cur *ptySubscriber) (*ptyQueue, *ptySubscriber) {
	p.subscribersMu.Lock()
	defer p.subscribersMu.Unlock()
	sub, ok := p.subscribers[clientID]
	if !ok || sub != cur || !sub.gapped.Load() || sub.out.len() > 0 {
		return nil, nil
	}
	sub.out.close()
	delete(p.subscribers, clientID)
	debugLog("[DEBUG] PTY %s: client %s fell behind at %d, resuming from the ring", p.ID[:8], clientID, sub.sent.Load())
	q := p.subscribeLocked(clientID, sub.sent.Load(), false)
	next := p.subscribers[clientID]
	next.noPace.Store(sub.noPace.Load())
	next.frames.Store(sub.frames.Load())
	next.acks.Store(sub.acks.Load())
	next.gfxHold.Store(sub.gfxHold.Load())
	p.wakePacer()
	return q, next
}

// subscribeLocked is subscribe with subscribersMu held.
func (p *PTY) subscribeLocked(clientID string, fromSeq int64, fromSnapshot bool) *ptyQueue {
	// Return the existing queue if already subscribed
	if existing, ok := p.subscribers[clientID]; ok {
		debugLog("[DEBUG] PTY %s: client %s already subscribed", p.ID[:8], clientID)
		return &existing.out
	}

	// subscriberSlots bounds the count of chunks, maxSubscriberQueue bounds
	// their bytes. Each chunk is one PTY read of up to 16 KiB, and the
	// catch-up below is at most the ring, so the byte bound is the one a
	// stalled client meets. The queue grows with the backlog: an idle pane
	// holds a few slots per client, not all of them (subscriber_queue.go).
	sub := newSubscriber()
	p.subscribers[clientID] = sub
	p.subscriberCount.Store(int32(len(p.subscribers)))
	debugLog("[DEBUG] PTY %s: added subscriber %s (total: %d)", p.ID[:8], clientID, len(p.subscribers))

	// Send whatever the client has not seen to catch it up.
	p.outputMu.RLock()
	// A client that fell further behind than the buffer reaches cannot be
	// resumed exactly, so it gets everything still held rather than a gap.
	bufStart := p.outputSeq - int64(p.outputPos)
	// The catch-up ends where broadcast has got to. readOutput appends a read
	// to the ring before it broadcasts it, so a subscribe can land between
	// the two: that read goes out through broadcast, which cuts it into text
	// and frames, rather than in the catch-up, which the cut has not seen.
	ringEnd := p.outputPos
	if unscanned := p.unbroadcast.Load(); unscanned > 0 {
		ringEnd = max(0, p.outputPos-int(unscanned))
	}
	endSeq := bufStart + int64(ringEnd)
	start := 0
	rolled := fromSeq > 0 && fromSeq < bufStart
	sub.missed = fromSeq < bufStart
	if fromSeq > bufStart {
		start = min(int(fromSeq-bufStart), ringEnd)
	}
	// A catch-up that starts inside a kitty graphics command would hand the
	// client the rest of it with no start, and the client prints the payload
	// as text. Start after it instead. A frame still arriving is skipped as
	// it arrives (route).
	if inside, end := p.gfx.spanAt(bufStart + int64(start)); inside {
		if end < 0 {
			start = ringEnd
			sub.skipFrame = p.gfx.inFrame
			sub.skipSpan, sub.skipFrom = !p.gfx.inFrame, p.gfx.spanFrom
		} else if end <= endSeq {
			start = int(end - bufStart)
		}
	}
	if n := ringEnd - start; n > 0 {
		debugLog("[DEBUG] PTY %s: sending %d buffered bytes to new subscriber", p.ID[:8], n)
		send := func(c ptyChunk) {
			if sub.out.push(c) {
				sub.queued.Add(int64(len(c.data)))
			} else {
				debugLog("[DEBUG] PTY %s: failed to send catch-up chunk (queue full)", p.ID[:8])
			}
		}
		// The replay is cut at every resize mark inside it and the resize sent
		// between the two segments, so the client lays each segment out at the
		// width the daemon laid it out at. One flat replay put the whole span
		// at one width, and a catch-up that crossed a resize came back with
		// every line after it wrapped where the daemon had not wrapped it.
		startSeq := bufStart + int64(start)
		// The width the replay begins at. A client resumed here is usually at
		// it already and skips it; a rolled client, whose screen the resync
		// below clears, is not.
		for _, m := range slices.Backward(p.resizeMarks) {
			if m.seq <= startSeq {
				send(ptyChunk{width: m.width, height: m.height})
				break
			}
		}
		var prefix []byte
		switch {
		case rolled && fromSnapshot:
			// The snapshot ends at fromSeq, and its PendingInput is the start
			// of the sequence the daemon's parser was in there. That start is
			// finished by the bytes after fromSeq, and the ring no longer
			// holds them: the tail begins in some later sequence. Joined to
			// the old start, the tail's first bytes made a different
			// sequence, such as "\x1b[" and ";1H" moving the cursor to the
			// top left, and the next text painted over rows only the
			// snapshot held. CAN drops the old start, so the tail begins
			// from a parser at rest, as it would on a fresh client.
			prefix = cancelPrefix
		case rolled:
			// The client still holds the screen it drew up to fromSeq, and the
			// bytes between there and the buffer's start are gone. Appending the
			// tail to that screen splices two halves of the stream that never
			// met: the missing bytes carried the cursor moves and the modes the
			// tail is written against, so the guest's output lands wherever the
			// old screen had left off. Clear first, so the tail repaints from a
			// known state instead of over a stale one.
			//
			// A client that just restored a snapshot is not in that state: the
			// snapshot is the whole of the stream up to fromSeq, and clearing
			// it throws away rows a full-screen program drew that the ring no
			// longer holds (issue #123). The tail replays on top of it.
			prefix = resyncPrefix
		}
		segStart := start
		cut := func(end int) {
			if end == segStart && prefix == nil {
				return
			}
			seg := make([]byte, 0, len(prefix)+end-segStart)
			seg = append(seg, prefix...)
			prefix = nil
			seg = append(seg, p.outputBuffer[segStart:end]...)
			send(ptyChunk{data: seg, end: bufStart + int64(end)})
			segStart = end
		}
		for _, m := range p.resizeMarks {
			if m.seq <= startSeq || m.seq > endSeq {
				continue
			}
			cut(int(m.seq - bufStart))
			send(ptyChunk{width: m.width, height: m.height})
		}
		cut(ringEnd)
	} else {
		debugLog("[DEBUG] PTY %s: no buffered output to send", p.ID[:8])
	}
	sub.sent.Store(endSeq)
	sub.seen = endSeq
	p.outputMu.RUnlock()

	// The size the stream is at where the catch-up ends, behind it. A resize
	// is only broadcast to the subscribers of the moment, so one that landed
	// between a client's snapshot and its subscribe reaches nobody; this
	// states the answer on every subscribe instead of leaving the pane at
	// whatever width the client last heard about. It is a no-op whenever
	// nothing was missed.
	//
	// It is the last resize mark at or before endSeq, not the emulator's size.
	// The emulator parses behind the ring, so right after a resize it can
	// still be at the old size while the catch-up already holds the new one.
	// Its size pushed here took the client back to the old width after the
	// catch-up, and the client laid out everything after it at a width the
	// daemon no longer had, until the next resize. The emulator's size is
	// only the answer for a pane that was never resized.
	mw, mh, marked := p.streamSizeAt(endSeq)
	p.terminalMu.RLock()
	if p.terminal != nil {
		if !marked {
			mw, mh = p.terminal.Width(), p.terminal.Height()
		}
		sub.out.push(ptyChunk{width: mw, height: mh})
	}
	p.terminalMu.RUnlock()

	return &sub.out
}

// streamSizeAt is the size of the last resize that took effect at or before
// stream position seq, and false when the pane has none.
func (p *PTY) streamSizeAt(seq int64) (width, height int, ok bool) {
	p.outputMu.RLock()
	defer p.outputMu.RUnlock()
	for _, m := range slices.Backward(p.resizeMarks) {
		if m.seq <= seq {
			return m.width, m.height, true
		}
	}
	return 0, 0, false
}

// Unsubscribe removes a subscriber and returns the stream position it reached,
// to hand back to Subscribe when the client returns.
func (p *PTY) Unsubscribe(clientID string) int64 {
	return p.unsubscribe(clientID, nil)
}

// unsubscribeSub is Unsubscribe for one stream: it removes the client's
// subscriber only while that is still sub. A stream goroutine ends some time
// after the client has let its subscription go, and by then the client may
// have subscribed again. Removing by client ID alone took the new
// subscription with it, and the pane stopped updating until it was hidden and
// shown once more.
func (p *PTY) unsubscribeSub(clientID string, sub *ptySubscriber) {
	p.unsubscribe(clientID, sub)
}

// unsubscribe removes the client's subscriber, when only is nil or is that
// subscriber.
func (p *PTY) unsubscribe(clientID string, only *ptySubscriber) int64 {
	p.subscribersMu.Lock()
	defer p.subscribersMu.Unlock()

	sub, ok := p.subscribers[clientID]
	if !ok || (only != nil && sub != only) {
		return 0
	}
	// Closing lets the streaming goroutine drain what is still queued, so every
	// chunk broadcast up to here does reach the client.
	sub.out.close()
	delete(p.subscribers, clientID)
	p.subscriberCount.Store(int32(len(p.subscribers)))
	p.wakePacer()
	return sub.sent.Load()
}

// Write sends input to the PTY.
//
// Input of more than largeFrame bytes, such as a paste, takes the pane's one
// slot for a large write. A second large write waits for the slot, so large
// writes into a pane that reads go in one after another, however many queue.
// It is refused with errPaneInputBusy once the write holding the slot has
// held it longer than paneWriteWait: the pane is not reading. The clock is
// the holder's, not the waiter's, so a write queued behind several others
// into a pane that reads slowly is not taken for one into a pane that does
// not read. A pane whose program does not read its input blocks the write,
// and the write holds the input's memory while it waits, so one waiting
// write per pane bounds that memory to the largest input, 16 MiB, for each
// pane, plus the writes waiting for the slot, each until the pane has not
// read for paneWriteWait. Every path that types into a pane comes through here:
// client input, send-text, paste-buffer, send-keys, submit-prompt and
// respond. Only a caller that may already write to the pane can make it hold
// that memory. See frame_budget.go.
//
// While the daemon types a prompt into the pane, Write first waits for the
// prompt's Enter, so the input does not join the prompt. See delivery_hold.go.
func (p *PTY) Write(data []byte) (int, error) {
	p.deliveryHold.wait()
	return p.writeNow(data)
}

// writeNow is Write without the wait for a delivery hold.
func (p *PTY) writeNow(data []byte) (int, error) {
	if p.pty == nil {
		return 0, errfmt.Errorf("PTY not available")
	}
	if len(data) > largeFrame {
		if err := p.takeLargeSlot(); err != nil {
			return 0, err
		}
		defer p.giveLargeSlot()
	}
	p.flushWinsize()
	if s := p.owner(); s != nil {
		s.noteActivity()
	}
	return p.pty.Write(data)
}

// paneWriteWait is how long the write holding a pane's large write slot may
// hold it before the next large write is refused. A variable so a test can
// shorten it.
var paneWriteWait = 5 * time.Second

// largeSlotCh is the pane's slot for a large write.
func (p *PTY) largeSlotCh() chan struct{} {
	p.largeSlotOnce.Do(func() { p.largeSlot = make(chan struct{}, 1) })
	return p.largeSlot
}

// takeLargeSlot takes the pane's large write slot, waiting as Write says.
//
// The wait runs out paneWriteWait after the current holder took the slot,
// and starts over each time the slot passes to another write. Timing the
// wait from the waiter's own start instead refused the sixth of six queued
// 1 MiB writes into cat on a slow machine (go test -race on a CI runner):
// the five ahead of it took longer than paneWriteWait in total, while each
// one went in well within it.
func (p *PTY) takeLargeSlot() error {
	slot := p.largeSlotCh()
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case slot <- struct{}{}:
			p.largeSince.Store(time.Now().UnixNano())
			return nil
		default:
		}
		// 0 means the holder is between taking the slot and recording when,
		// or is giving it back: either way it has only just held it.
		since := time.Now()
		if ns := p.largeSince.Load(); ns != 0 {
			since = time.Unix(0, ns)
		}
		wait := time.Until(since.Add(paneWriteWait))
		if wait <= 0 {
			return errPaneInputBusy
		}
		if timer == nil {
			timer = time.NewTimer(wait)
		} else {
			timer.Reset(wait)
		}
		select {
		case slot <- struct{}{}:
			p.largeSince.Store(time.Now().UnixNano())
			return nil
		case <-timer.C:
			// Look again: the slot may have passed to another write, whose
			// own paneWriteWait starts now.
		}
	}
}

// giveLargeSlot gives the slot back.
func (p *PTY) giveLargeSlot() {
	p.largeSince.Store(0)
	<-p.largeSlotCh()
}

// largeWriteWaiting reports whether a large write holds the pane's slot.
func (p *PTY) largeWriteWaiting() bool { return p.largeSince.Load() != 0 }

// errPaneInputBusy refuses a large input to a pane that has not read the
// last one.
var errPaneInputBusy = errors.New("the pane has not read the last large input yet")

// Size returns the current PTY dimensions.
func (p *PTY) Size() (width, height int) {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	return p.width, p.height
}

// SetCellSize sets the cell dimensions in pixels for the PTY's VT emulator.
// This enables proper XTWINOPS responses (CSI 14t, CSI 16t) for applications
// that query terminal pixel dimensions.
func (p *PTY) SetCellSize(cellWidth, cellHeight int) {
	p.terminalMu.Lock()
	defer p.terminalMu.Unlock()
	if p.terminal != nil && cellWidth > 0 && cellHeight > 0 && !p.frozen.Load() {
		p.terminal.SetCellSize(cellWidth, cellHeight)
	}
}

// UpdatePixelDimensions sets the cell size on the VT emulator, records it for
// later resizes, and sets the PTY's pixel size from it and the current size.
//
// The PTY is only written when the cell size changed. Resize already carries
// the pixel size, so the call that follows every resize has nothing to add,
// and writing the same winsize again is a wasted syscall. A pane that cannot
// take pixels (a remote pane, ConPTY) is not written at all.
func (p *PTY) UpdatePixelDimensions(cellWidth, cellHeight int) error {
	if cellWidth <= 0 || cellHeight <= 0 {
		return nil
	}
	p.SetCellSize(cellWidth, cellHeight)

	p.winsizeMu.Lock()
	defer p.winsizeMu.Unlock()
	if p.frozen.Load() {
		p.frozenCellW, p.frozenCellH = cellWidth, cellHeight
		return nil
	}
	if p.cellWidth == cellWidth && p.cellHeight == cellHeight {
		return nil
	}
	p.cellWidth, p.cellHeight = cellWidth, cellHeight
	if _, ok := p.pty.(ptyspawn.WinsizeSetter); !ok {
		return nil
	}
	// A size already held is written with the new pixels when it is due.
	if p.winsizeHeld.Load() {
		return nil
	}
	width, height := p.Size()
	return p.setWinsizeLocked(width, height)
}

// Resize changes the PTY and terminal emulator size.
//
// The emulator is not resized here. A resize is a point in the pane's output
// stream, not an event outside it: the guest has already produced bytes this
// pane has not laid out yet, and which width they are laid out at decides where
// they wrap. Queueing the resize behind them puts it at one byte, tells every
// subscriber the same byte, and leaves the daemon and its clients agreeing on
// the line at the seam. Resizing the emulator here instead let a client that
// had already resized itself lay out everything produced between asking and
// being heard one width narrower than the daemon did, and a line that wrapped
// differently is in the scrollback for good.
func (p *PTY) Resize(width, height int) error {
	// A resize to the size the pane is already at is nothing, and has to cost
	// nothing. It is not a rare case: every client of a session announces every
	// pane's size for itself, so a second client attaching, or a client
	// re-announcing after a retile that moved nothing, arrives here with the
	// size that is already set.
	//
	// A resize is not free. It marks the ring, broadcasts a width to every
	// subscriber, resizes the emulator (which drops the scroll region a
	// full-screen program had set) and SIGWINCHes the guest into repainting.
	// A repaint at an unchanged width is invisible when it works and is a line
	// of lost scrollback when the guest's own idea of where the cursor is does
	// not survive it.
	//
	// Zero is not a size and is left to the layers below to reject; it must not
	// be recorded as the pane's own.
	//
	// The size is recorded, queued for the emulator and applied to the real PTY
	// under one lock, because every client of a session announces sizes on
	// its own connection and two of them can arrive here at once. Recording
	// under one lock and queueing under another let a pair of resizes be
	// recorded in one order and queued in the other: the pane then said 26
	// columns while its emulator sat at 22, and the next 26 from anyone was
	// declined above as unchanged, so nothing ever put the emulator right. A
	// client attached to that pane was handed a snapshot laid out at a width
	// no client was drawing.
	p.streamMu.Lock()
	defer p.streamMu.Unlock()
	// The size the clients ask for is kept apart from the size the pane
	// takes, because a lease (pane_lease.go) can hold the pane smaller, and
	// the pane goes back to the size asked for when the lease ends.
	if width > 0 && height > 0 {
		p.askedW, p.askedH = width, height
	}
	width, height = p.leasedSizeLocked(width, height)
	// A reflow leaves scratch behind that cleanupLoop releases, and a pane
	// whose program does not repaint prints nothing to wake it.
	if s := p.owner(); s != nil {
		if w := s.wakes.Load(); w != nil {
			w.cleanup.Set()
		}
	}
	return p.resizeStreamLocked(width, height)
}

// resizeStreamLocked is Resize with streamMu held and the lease applied.
func (p *PTY) resizeStreamLocked(width, height int) error {
	if p.frozen.Load() {
		if width > 0 && height > 0 {
			p.frozenW, p.frozenH = width, height
		}
		return nil
	}
	p.terminalMu.Lock()
	unchanged := width > 0 && height > 0 && p.width == width && p.height == height
	oldW, oldH := p.width, p.height
	p.width, p.height = width, height
	p.terminalMu.Unlock()
	if unchanged {
		return nil
	}
	// A size change is rare and is the one thing a shell repaints its prompt
	// for, so it is worth a line in `tuios logs`: a pane that gains blank lines
	// on a focus move is answered by whether this line appears with it.
	LogBasic("PTY %s resized %dx%d -> %dx%d", shortID(p.ID), oldW, oldH, width, height)

	if !p.vtClosed {
		// Recorded against the ring before it is broadcast, so a catch-up cut
		// from the ring later replays it between the same two bytes every
		// subscriber of this moment saw it between.
		p.outputMu.Lock()
		p.resizeMarks = append(p.resizeMarks, resizeMark{seq: p.outputSeq, width: width, height: height})
		p.outputMu.Unlock()
		p.broadcast(ptyChunk{width: width, height: height}, 0)
		select {
		case p.vtWriteChan <- vtChunk{width: width, height: height}:
		case <-p.ctx.Done():
		}
	}

	// The real PTY is resized without waiting for the emulator to catch up
	// with the backlog. The pixel size goes in the same ioctl: see
	// ptyspawn.SetWinsize. A resize inside a burst is held and written with
	// the burst's last size: see pty_winsize.go.
	p.winsizeMu.Lock()
	defer p.winsizeMu.Unlock()
	return p.setWinsizeLocked(width, height)
}

// GetTerminalState returns the current terminal screen state for restore.
// Returns the visible screen content as a 2D array of cells.
//
// maxScrollback bounds the scrollback rows included: zero means
// DefaultStateScrollback and a negative number means none. The rows returned
// are the newest ones. Taking them from the front instead, which is what this
// did, handed a pane with a long history its most ancient screenfuls and
// dropped everything the user had actually been looking at.
//
// have is how many rows the caller's own emulator already holds, and bounds the
// reply the same way maxScrollback does: only the rows past it can be used, so
// only those are sent. ScrollbackLen in the reply is always the true length, so
// the caller's own arithmetic against it is unaffected by either bound.
func (p *PTY) GetTerminalState(maxScrollback, have int) *TerminalState {
	state, _ := p.terminalState(maxScrollback, have, false)
	return state
}

// terminalState is GetTerminalState, with the pane's kitty graphics commands
// when graphics is set. Both are read under one hold of terminalMu, which the
// emulator holds while it takes a command, so every command is either in the
// log or in the stream after the snapshot's Seq, never in both.
func (p *PTY) terminalState(maxScrollback, have int, graphics bool) (*TerminalState, paneGraphics) {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()

	if p.terminal == nil {
		return nil, paneGraphics{}
	}

	// The emulator's own size, not the pane's announced one. They differ only
	// while a resize is still behind output in the stream, and a snapshot has
	// to describe the grid it is serializing: reporting the size the pane is
	// about to be handed one row of cells short.
	state := TerminalStateOf(p.terminal, p.terminal.Width(), p.terminal.Height(), maxScrollback, have)
	state.Seq = p.vtSeq
	return state, p.graphicsLocked(state, graphics)
}

// GetTerminalStatePacked is GetTerminalState with the cells packed as they are
// read, for a client that asked for the packed form. The result is the same as
// GetTerminalState followed by Pack, without building every cell of the screen
// and the history as a CellState first: for a screen that was 1.4 MB of
// garbage per request, allocated under terminalMu.
//
// The history rows are copied in their encoded form under terminalMu and
// packed after it is released, so the pane's output waits for a copy of a
// few bytes a cell and not for the packing: 1000 rows of a 207-column pane
// held it for about 50 ms.
func (p *PTY) GetTerminalStatePacked(maxScrollback, have int) *TerminalState {
	state, _ := p.terminalStatePacked(maxScrollback, have, false)
	return state
}

// terminalStatePacked is GetTerminalStatePacked, with the kitty graphics
// commands as terminalState reads them.
func (p *PTY) terminalStatePacked(maxScrollback, have int, graphics bool) (*TerminalState, paneGraphics) {
	p.terminalMu.RLock()
	if p.terminal == nil {
		p.terminalMu.RUnlock()
		return nil, paneGraphics{}
	}
	state, finish := snapshot.CapturePacked(p.terminal, p.terminal.Width(), p.terminal.Height(), maxScrollback, have)
	state.Seq = p.vtSeq
	gfx := p.graphicsLocked(nil, graphics)
	p.terminalMu.RUnlock()
	finish()
	if gfx.remap {
		_ = RemapSixelMarkers(state, gfx.keep)
	}
	return state, gfx
}

// paneGraphics is the images a client restoring a pane runs again: kitty
// commands and sixel images (kitty_replay.go). When remap is set the caller
// still has to give the snapshot's sixel marker cells the ids in keep, and id
// 0 to the rest (RemapSixelMarkers), after it packs.
type paneGraphics struct {
	kitty  []KittyReplay
	sixels []SixelReplay
	keep   map[uint32]uint32
	remap  bool
}

// graphicsLocked is the pane's images for a snapshot, when graphics asks for
// them. Once the pane has drawn a sixel image the daemon kept, its marker
// cells carry the daemon's ids. Only the ids of the images sent along stay:
// the reader cannot know any other, and one could name another picture on
// its side. They are rewritten in state now when it is given, or by the
// caller (remap). The caller holds terminalMu.
func (p *PTY) graphicsLocked(state *TerminalState, graphics bool) paneGraphics {
	var g paneGraphics
	if graphics {
		g.kitty = p.kittyReplayLocked()
		g.sixels = p.sixelReplayLocked()
	}
	if !p.kittyReplay.markedSixels() {
		return g
	}
	g.keep = make(map[uint32]uint32, len(g.sixels))
	for _, s := range g.sixels {
		g.keep[s.ID] = s.ID
	}
	if state != nil {
		_ = RemapSixelMarkers(state, g.keep)
		return g
	}
	g.remap = true
	return g
}

// CaptureContent renders the PTY's current screen (and optionally its
// scrollback) to text from the daemon-side VT emulator. When ansi is true the
// output keeps SGR escape sequences; otherwise it is plain text.
//
// This is how capture-pane is answered, attached or not. It used to be answered
// here only when nothing was attached and routed to the client otherwise, which
// made the result of a read depend on whether someone happened to be watching.
// The client's OS.capturePane is the same rendering of a VT emulator fed by the
// same PTY, so there was nothing the round trip could add; it survives only as
// the local scrollback browser's own reader.
func (p *PTY) CaptureContent(scrollback, ansi bool) string {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	return vt.StripKittyPlaceholders(p.captureContent(scrollback, ansi))
}

// paneMeta is what a capture reports about a pane beside its content.
type paneMeta struct {
	// HistoryRows is how many scrollback lines the pane holds above its
	// screen: the lines a "recent" capture has before the screen.
	HistoryRows int
	// Revision changes whenever the pane's content can have changed: output
	// reached its emulator, or the emulator was resized. It only grows, and
	// it counts from 0 again when the daemon restarts. Two captures with one
	// revision have the same content.
	Revision int64
}

// metaLocked is the pane's paneMeta. Callers hold terminalMu.
func (p *PTY) metaLocked() paneMeta {
	m := paneMeta{Revision: p.vtSeq + p.vtResizes}
	if p.terminal != nil {
		m.HistoryRows = p.terminal.ScrollbackLen()
	}
	return m
}

// Meta is the pane's paneMeta now.
func (p *PTY) Meta() paneMeta {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	return p.metaLocked()
}

// CaptureContentMeta is CaptureContent plus the pane's paneMeta, read under
// the same lock, so the revision is the one the content was taken at.
//
// unwrap joins the rows the terminal soft-wrapped (see capture_unwrap.go). It
// is read under the same lock as the content, so the wrap flags describe the
// rows that were captured.
func (p *PTY) CaptureContentMeta(scrollback, ansi, unwrap bool) (string, paneMeta) {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	content := p.captureContent(scrollback, ansi)
	if unwrap {
		content = unwrapCapture(p.terminal, content, scrollback)
	}
	return content, p.metaLocked()
}

// CaptureContentResolvedMeta is CaptureContent with styling on, plus the SGR
// index colours rewritten to 24-bit RGB against the given palette, and the
// pane's paneMeta, read under the same lock. The daemon still knows nothing
// about themes: the palette is an explicit parameter, the client's theme
// palette, so the capture matches what the client paints. A bare reset stays
// a bare reset. Indices 0-15 come from the palette, the standard 256-colour
// cube and grey ramp resolve through their fixed formulas, and only true
// colour passes through untouched.
func (p *PTY) CaptureContentResolvedMeta(scrollback bool, palette [16]color.Color, unwrap bool) (string, paneMeta) {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	content := p.captureContent(scrollback, true)
	if unwrap {
		content = unwrapCapture(p.terminal, content, scrollback)
	}
	return ResolveSGR(content, palette), p.metaLocked()
}

// captureContent is the shared core of the two capture paths. Callers hold
// terminalMu.
func (p *PTY) captureContent(scrollback, ansi bool) string {
	// A sixel image's cells are markers in the grid; a capture gets blanks.
	return vt.StripSixelMarkers(p.captureContentRaw(scrollback, ansi))
}

func (p *PTY) captureContentRaw(scrollback, ansi bool) string {
	if p.terminal == nil {
		return ""
	}

	var content string
	if ansi {
		content = p.terminal.Render()
	} else {
		content = p.terminal.String()
	}

	if scrollback {
		scrollbackLen := p.terminal.ScrollbackLen()
		if scrollbackLen > 0 {
			var sb strings.Builder
			if texter, ok := p.terminal.(scrollbackTexter); ok && !ansi {
				texter.AppendScrollbackText(&sb)
				sb.WriteString(content)
				return sb.String()
			}
			p.terminal.ScrollbackRows(0, scrollbackLen, func(_ int, line uv.Line) bool {
				if ansi {
					sb.WriteString(line.Render())
				} else {
					sb.WriteString(line.String())
				}
				sb.WriteByte('\n')
				return true
			})
			sb.WriteString(content)
			content = sb.String()
		}
	}

	return content
}

// scrollbackTexter is an emulator that writes its scrollback as plain text
// without decoding every line into cells. The pure Go emulator is one. The
// plain capture uses it when it is there and reads line by line otherwise, and
// the two give the same bytes.
type scrollbackTexter interface {
	AppendScrollbackText(*strings.Builder)
}

// captureState identifies what the emulator has been given: the stream
// position it has applied and the size it has. Output and resizes are the
// only things that change a pane's content, and each moves one of these, so a
// capture taken at one captureState reads the same as any later capture at an
// equal one.
type captureState struct {
	seq           int64
	width, height int
}

// captureStateLocked is the pane's captureState. Callers hold terminalMu.
func (p *PTY) captureStateLocked() captureState {
	st := captureState{seq: p.vtSeq}
	if p.terminal != nil {
		st.width, st.height = p.terminal.Width(), p.terminal.Height()
	}
	return st
}

// currentCaptureState is the pane's captureState now.
func (p *PTY) currentCaptureState() captureState {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	return p.captureStateLocked()
}

// capturePlainAt is CaptureContent without styling, plus the captureState the
// capture was taken at, read under the same lock, and how long it held the
// lock. The time spent waiting for the lock is not in held.
func (p *PTY) capturePlainAt(scrollback bool) (content string, state captureState, held time.Duration) {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	start := time.Now()
	content, state = p.captureContent(scrollback, false), p.captureStateLocked()
	return content, state, time.Since(start)
}

// Close terminates the PTY.
func (p *PTY) Close() error {
	p.cancel()

	// Before anything else, so a settle scan already armed cannot fire against a
	// pane whose emulator is about to be closed.
	p.stopScreenSettle()

	// Close all subscriber queues
	p.subscribersMu.Lock()
	for id, sub := range p.subscribers {
		sub.out.close()
		delete(p.subscribers, id)
	}
	p.subscriberCount.Store(0)
	p.subscribersMu.Unlock()

	// Hang up the pane's jobs, as a terminal that goes away does, and kill
	// its program after a grace. See killPaneTree.
	killPaneTree(p.proc, p.exitedChan())
	// A reader waiting for output is in poll, which closing the master does
	// not end.
	if p.gate != nil {
		p.gate.wake()
	}

	p.kittyReplay.close()

	// Mark the VT emulator closed so forwardTerminalResponses returns EOF on
	// its next read. (A read already blocked in the response pipe is only
	// unblocked once Emulator.Close CloseWrites the pipe.)
	if p.terminal != nil {
		_ = p.terminal.Close()
	}

	// No held window size may be written once the descriptor is closed.
	p.closeWinsize()

	// The pane's emulator and scrollback are garbage now. A burst of closes
	// is one trim, once the daemon settles. See memtrim.
	memtrim.Request()

	// Close PTY. This unblocks readOutput's pending Read, which then closes
	// vtWriteChan so vtWriter exits.
	if p.pty != nil {
		return p.pty.Close()
	}
	return nil
}

// ProcessCwd returns the current working directory of the PTY's shell process.
// The second return is false when it cannot be determined (process gone, or an
// unsupported platform). Used to capture cwd for session resurrection.
func (p *PTY) ProcessCwd() (string, bool) {
	// A pane on another machine has no process here to read. The machine
	// running it is the only one that can say where it is, so the answer is
	// the one that machine last gave, and asking for a fresher one is started
	// here rather than waited for: this is called from GetState, which is on
	// the render path.
	if rp, ok := p.pty.(*remotePane); ok {
		return rp.Cwd()
	}
	if p.proc == nil {
		return "", false
	}
	return ptyspawn.ProcessCwd(p.proc.Pid)
}

// ShellPID returns the process id of the PTY's shell child, or 0 when the process
// is not running. It is the anchor the agent auto-detector uses to resolve the
// pane's foreground process group.
func (p *PTY) ShellPID() int {
	if p.proc == nil {
		return 0
	}
	return p.proc.Pid
}

// TTYName returns the path of the pane's terminal device, such as /dev/pts/3.
// It is empty for a pane on another machine, and on a platform whose PTY has
// no device name (ConPTY).
func (p *PTY) TTYName() string {
	if named, ok := p.pty.(interface{ SlaveName() string }); ok {
		return named.SlaveName()
	}
	return ""
}

// exitedChan closes when the pane's process has exited and been reaped. A
// pane already marked exited, also one a live upgrade brought back exited,
// gets a closed channel.
func (p *PTY) exitedChan() <-chan struct{} {
	p.exitedMu.Lock()
	defer p.exitedMu.Unlock()
	if p.exitedCh == nil {
		p.exitedCh = make(chan struct{})
		if p.exited {
			close(p.exitedCh)
		}
	}
	return p.exitedCh
}

// IsExited returns true if the shell process has exited.
func (p *PTY) IsExited() bool {
	p.exitedMu.RLock()
	defer p.exitedMu.RUnlock()
	return p.exited
}

// ExitStatus returns the process's exit status and whether it has exited. A
// process ended by a signal reports -1.
// ExitSignal is the signal that ended the pane's process, 0 when it exited
// on its own or is still running.
func (p *PTY) ExitSignal() int { return int(p.exitSignal.Load()) }

func (p *PTY) ExitStatus() (int, bool) {
	p.exitedMu.RLock()
	defer p.exitedMu.RUnlock()
	return p.exitCode, p.exited
}

// gateRetryDelay is how long a pane's reader waits before it asks the read
// gate again after a poll failed.
const gateRetryDelay = 50 * time.Millisecond

func (p *PTY) readOutput() {
	// Closing vtWriteChan lets vtWriter's range terminate when the read loop
	// exits. Resize sends on it too, so the close is taken under the lock it
	// sends under and leaves the flag that stops it trying.
	defer func() {
		// A pane kept open shows its exit status under the last output, so
		// it is written before the emulator's channel closes.
		p.noteReadEnd()
		p.streamMu.Lock()
		p.vtClosed = true
		close(p.vtWriteChan)
		p.streamMu.Unlock()
		p.rawLog.Close()
		if p.gate != nil {
			p.gate.close()
		}
	}()

	buf := make([]byte, 16*1024) // 16KB: matches typical PTY pipe buffer
	gateFailed := false
	for {
		select {
		case <-p.ctx.Done():
			return
		default:
		}

		// A pane streaming graphics waits here while a client is behind,
		// so the program waits in write() instead of the client's stream
		// being cut. See holdForSlowSubscribers.
		p.holdForSlowSubscribers()

		// Output is waited for outside readMu and read under it, so a
		// quiesce never waits on a quiet program. See pty_quiesce.go.
		if p.gate != nil {
			ready, err := p.gate.wait(p.pty)
			if err != nil {
				// Not knowing whether output waits, the reader asks again
				// rather than read: a read with nothing to take would hold
				// readMu until the program next prints.
				if !gateFailed {
					LogError("Pane %s: %v. Retrying", shortID(p.ID), err)
					gateFailed = true
				}
				select {
				case <-time.After(gateRetryDelay):
				case <-p.ctx.Done():
					return
				}
				continue
			}
			if !ready {
				return
			}
		}
		p.readMu.Lock()
		if p.quiesced {
			resumed := p.resumed
			p.readMu.Unlock()
			select {
			case <-resumed:
			case <-p.ctx.Done():
				return
			}
			continue
		}

		n, err := p.pty.Read(buf)
		if err != nil {
			p.readMu.Unlock()
			// A pane on another machine ends here. Its stream stopping is the
			// only notice that crosses: the far side closes the connection
			// when the process exits, when the owner hangs up and when the
			// link drops, and none of those leaves anything here to wait on.
			// Without this the window stayed open around a pane that had
			// nothing behind it, because monitorExit had returned at once.
			if p.host != "" {
				p.noteExit(0)
			}
			return
		}

		if n > 0 {
			data := make([]byte, n)
			copy(data, buf[:n])

			// Who holds the foreground, read first and only for a chunk
			// holding an OSC 7501 report: a program that reports and exits
			// at once may already be gone a moment later. See
			// PTY.reportGroup.
			reportGroup := p.readerReportGroup(data)

			// The raw stream, when TUIOS_PTY_LOG asks for it. Taken here,
			// before anything reads or reorders it, so what lands in the file
			// is what the program wrote.
			p.rawLog.Write(data)

			// A tuios client whose output lands in this pane announces
			// itself with a probe. See nest_probe.go.
			p.scanNestProbes(data)

			// Held across all three steps so a resize taken under the same
			// lock cannot land between two of them: the daemon's emulator and
			// every subscriber must change width at the same byte.
			//
			// Taken before readMu is let go, so a quiesce that gets readMu
			// next finds this chunk either queued or still holding streamMu,
			// and its own marker lands behind it.
			p.streamMu.Lock()
			p.readMu.Unlock()

			// Store in ring buffer for reconnection
			p.outputMu.Lock()
			seq := p.appendToBuffer(data)
			for _, tap := range p.outputTaps {
				tap.add(data)
			}
			p.outputMu.Unlock()

			// Broadcast to subscribers
			p.broadcast(ptyChunk{data: data}, seq)

			// VT emulator: feed via a dedicated single goroutine to
			// avoid unbounded goroutine growth at high FPS.
			//
			// This send blocks rather than dropping. Falling behind is fine;
			// skipping a chunk is not. Every route a client takes into a pane
			// rehydrates it from this emulator, so a chunk dropped here is
			// output that no client will ever see again: the screen it is
			// handed is missing the cursor moves and modes the rest of the
			// stream is written against. Blocking applies backpressure to the
			// shell, which is what a terminal does when a program outputs
			// faster than the terminal can take it. vtWriter only ever holds
			// the leaf terminal lock and never waits on this loop, so there is
			// nothing here to deadlock against.
			select {
			case p.vtWriteChan <- vtChunk{data: data, seq: seq, group: reportGroup}:
			case <-p.ctx.Done():
				p.streamMu.Unlock()
				return
			}
			p.streamMu.Unlock()
			p.reportPacing()

			// A shell that put back the window size the daemon replaced
			// has printed after doing it. See winsizeKeep.
			p.keepWinsize()

			// Record the activity time for the agent-state stall heuristic before
			// anything that can block, so a demotion decision is made against when
			// output actually arrived.
			p.lastOutput.Store(time.Now().UnixNano())
			if f := p.draftWatch.Load(); f != nil {
				(*f)()
			}

			// Raise a control-plane output-activity event. This is a lightweight
			// signal (byte count only, no content) that drives wait-for-output and
			// window-idle waits and lets a subscriber know the pane is active; the
			// raw bytes still flow only through the binary subscriber stream.
			if p.emit != nil {
				p.emit(SessionEvent{Type: EventOutput, Bytes: n})
			}
		} else {
			p.readMu.Unlock()
		}
	}
}

// vtChunk is one chunk of PTY output and the stream position it ends at, or a
// resize to apply between the chunks either side of it.
type vtChunk struct {
	data          []byte
	seq           int64
	width, height int // both > 0 marks a resize rather than output
	// group is the foreground process group the reader read for a chunk
	// holding an OSC 7501 report, plus one; 0 for any other chunk. See
	// PTY.reportGroup.
	group int64
	// ack, when set, marks no output: vtWriter closes it once every chunk
	// queued before it is written. See PTY.Quiesce.
	ack chan struct{}
	// notice marks the line tuios puts into the stream after an emulator
	// fault, which is written even to a pane the daemon stopped feeding.
	// See pane_vt_fault.go.
	notice bool
}

// setUpPaneTerminal gives a pane's emulator everything the daemon needs from
// it: the callbacks that raise the pane's events, the kitty and sixel
// settings, the cell size, and the semantic marks the pane reads. A pane's
// first emulator and one rebuilt after a fault (rebuildTerminal) go through
// here, so the two cannot differ.
func (s *Session) setUpPaneTerminal(pty *PTY, terminal vt.Terminal) {
	scrollclear.Apply(terminal)
	// A local pane on Windows runs on a ConPTY, which cannot carry the kitty
	// keyboard protocol (see vt.Emulator.DisableKittyKeyboardProtocol). A
	// remote pane runs on a real PTY at the far end and keeps it.
	if pty.host == "" && ptyspawn.HostIsConPTY() {
		terminal.DisableKittyKeyboardProtocol()
	}
	if pty.cellWidth > 0 && pty.cellHeight > 0 {
		terminal.SetCellSize(pty.cellWidth, pty.cellHeight)
	}

	// Raise control-plane events from the daemon-side VT emulator: bell, an
	// app-driven title change, and alt-screen mode toggles. These fire from the
	// single vtWriter goroutine; the emitter only does a non-blocking hub publish,
	// so it never re-enters the terminal lock held during Write.
	pty.marks = terminal.SemanticMarkers()
	terminal.SetCallbacks(vt.Callbacks{
		Bell: func() { pty.emit(SessionEvent{Type: EventBell}) },
		Title: func(title string) {
			pty.title.Store(&title)
			pty.emit(SessionEvent{Type: EventWindowRetitled, Title: title})
		},
		// Recorded, then pushed to the clients, which label an unnamed
		// workspace with it. A client draws the dock pill of a workspace
		// whose panes it does not stream, so it cannot read the name off
		// its own emulator. Programs send OSC 1 rarely, unlike a title.
		ExplicitIconName: func(name string) {
			if pty.setIconName(ClampDisplayText(name)) {
				pty.owner().publishLiveFactsSoon()
			}
		},
		AltScreen: func(on bool) {
			// Entered or left, the alternate screen starts over, and the
			// images on it are gone.
			pty.kittyReplay.clearScreen(true)
			pty.emit(SessionEvent{Type: EventModeChanged, Mode: "alt-screen", Enabled: on})
		},
		// Recorded, not applied: this fires with the terminal lock held, and
		// the record is two atomics plus one branch read on its own goroutine.
		//
		// A pane on another machine keeps the plain record, for the session's
		// label. Its shell reports a folder on that machine, which this side
		// would read as a shell that went somewhere else; the machine running
		// it says where it is instead (remotePane.Cwd).
		WorkingDirectory: func(raw string) {
			if _, remote := pty.pty.(*remotePane); remote {
				pty.place.setCwd(raw)
				return
			}
			if pty.place.announce(raw) {
				pty.owner().noteCwdMove(pty, pty.place.Cwd())
			}
		},
		// Parked rather than applied: this fires with the terminal lock held, and
		// applying it mutates session state. The read goroutine picks it up on the
		// output event carrying these same bytes.
		Progress: func(state vt.ProgressState, percent int) {
			pty.storeAgentProgress(state, percent)
		},
		// A desktop notification: published at once, like the bell, and parked
		// for the read goroutine to match against the harness's rules, like the
		// progress report.
		Notify: func(title, body string) {
			title, body = capNotifyText(title), capNotifyText(body)
			pty.storeAgentNotify(title, body)
			pty.emit(SessionEvent{Type: EventNotification, Title: title, Body: body})
		},
		// A shell's OSC 133 marks: recorded under the track's own leaf lock
		// and published at once, like the bell. See shell_commands.go. A
		// prompt also ends the working and blocked OSC 7501 records.
		SemanticMark: func(m vt.SemanticMarker) {
			pty.noteProgramStatusMark(m)
			pty.noteShellMark(m)
			pty.resume.noteMark(pty, m)
		},
		// An OSC 7501 report, or a full reset: stored at once, in order with
		// the prompt marks, and handed on by the vtWriter after the write.
		ProgramStatus: func(ev progstatus.Event) {
			// A full reset (RIS) takes every image with it.
			if ev.Reset {
				pty.kittyReplay.clearScreen(false)
				pty.kittyReplay.clearScreen(true)
			}
			pty.noteProgramStatus(ev)
		},
		// A drag and drop registration is kept for the clients that attach
		// later, and a query is answered here, once. Not for a pane on
		// another machine: the daemon that runs its program answers there,
		// and an answer from here would be a second one. See
		// dnd_registration.go.
		PrivateOSC: func(cmd int, data []byte) {
			// A program resume report. Only a local pane has a token, and
			// the token is what the report is checked against. See
			// program_resume.go.
			if cmd == progresume.Command {
				pty.resume.note(pty, data, time.Now())
				return
			}
			if cmd != dnd.Code || pty.host != "" || !s.dragAndDrop() {
				return
			}
			reply, changed := pty.dnd.note(data, func() int { return ForegroundGroup(pty.ShellPID()) })
			if reply != nil {
				terminal.WriteResponse(reply)
			}
			// Pushed off this goroutine, which holds the terminal lock. A
			// program registers once when it starts, so this is rare.
			if changed {
				pty.owner().publishLiveFactsSoon()
			}
		},
	})

	// DA1 and XTSMGRAPHICS answer from what the attached clients can show.
	terminal.SetSixelAdvertised(func() bool { return pty.owner().SixelAdvertised() })
	// A sixel image is kept for a client that restores the pane later, and
	// its marker cells carry the id it is kept under. See kitty_replay.go.
	terminal.SetSixelPassthroughFunc(func(cmd *vt.SixelCommand, x, y int) uint32 {
		return pty.kittyReplay.noteSixel(cmd, kittyReplayCellPos(terminal, x, y))
	})

	// Handle kitty graphics queries on the daemon side for low-latency
	// responses. All other commands flow through the raw PTY broadcast.
	// The daemon reads only the control keys, so it does not decode the
	// payload of a frame that only the clients draw.
	remotePane := pty.host != ""
	terminal.SetKittyHeaderOnly(true)
	pty.kittyReplay.setElsewhere(remotePane)
	// A screen clear takes that screen's images with it, here as on the host.
	terminal.KittyMainState().SetClearCallback(func() { pty.kittyReplay.clearScreen(false) })
	terminal.KittyAltState().SetClearCallback(func() { pty.kittyReplay.clearScreen(true) })
	// A file a pane on another machine names for an upload is a path over
	// there. Checked here, the answer would tell that pane what files this
	// machine has.
	terminal.SetKittyFilesElsewhere(remotePane)
	terminal.SetKittyPassthroughFunc(func(cmd *vt.KittyCommand, rawData []byte) {
		if cmd.Action == vt.KittyActionQuery {
			if response := pty.owner().kittyQueryResponse(cmd, remotePane); response != nil {
				terminal.WriteResponse(response)
			}
			return
		}
		if response := kittyAnimationRefusal(cmd, remotePane, pty.owner().kittyAnimation.Load()); response != nil {
			terminal.WriteResponse(response)
		}
		at := kittyReplayPosOf(terminal)
		if cmd.Placeholder {
			// The emulator dropped the top-left cell of an image drawn with
			// placeholder cells. See kittyReplayLog.notePlaceholderLocked.
			at = kittyReplayCellPos(terminal, cmd.CellX, cmd.CellY)
		}
		pty.kittyReplay.note(cmd, rawData, at)
		// The daemon's grid makes room for the image as the client's
		// terminal does, so a snapshot of it (an attach, a guios resize)
		// keeps the text under the picture where the client drew it, and
		// shows where the picture is. The ghostty backend has no such
		// method and keeps its grid as before.
		if r, ok := terminal.(interface{ ReserveKittyPlacement(*vt.KittyCommand) }); ok {
			r.ReserveKittyPlacement(cmd)
		}
		// With no client attached to this pane, nothing will read the object
		// a shared memory frame names. See kitty_medium.go.
		if !remotePane && pty.subscriberCount.Load() == 0 {
			releaseUnreadKittyMedium(cmd)
		}
	})
}

// vtWriter is a single persistent goroutine that feeds the daemon's VT
// emulator. Using a dedicated goroutine (instead of spawning one per PTY
// read) prevents unbounded goroutine growth at high FPS.
func (p *PTY) vtWriter() {
	if p.vtDone != nil {
		defer close(p.vtDone)
	}
	// The emulator's size, for a rebuild after a fault: the old emulator is
	// not asked again once it has panicked.
	var size [2]int
	p.terminalMu.Lock()
	if p.terminal != nil {
		size = [2]int{p.terminal.Width(), p.terminal.Height()}
	}
	p.terminalMu.Unlock()
	var faults []time.Time
	frozen := false
	for chunk := range p.vtWriteChan {
		if chunk.ack != nil {
			close(chunk.ack)
			continue
		}
		resize := chunk.width > 0 && chunk.height > 0
		if resize {
			size = [2]int{chunk.width, chunk.height}
		}
		focusOn, fault, stack := p.feedVT(chunk, frozen)
		if fault != nil {
			faults, frozen = p.vtFault(chunk, fault, stack, faults, size)
			continue
		}
		if resize {
			continue
		}
		p.noteFocusReporting(focusOn)
		p.flushProgramStatus()
	}
}

// outputRingMax is the most the catch-up ring holds.
const outputRingMax = 64 * 1024

// outputRingSize is the size the catch-up ring grows to for n bytes: a power
// of two from 1 KiB that holds them, up to outputRingMax.
func outputRingSize(n int) int {
	size := 1024
	for size < n && size < outputRingMax {
		size *= 2
	}
	return min(size, outputRingMax)
}

// appendToBuffer records a chunk in the catch-up buffer and returns the stream
// position it ends at. Callers hold streamMu, so the ring may be reassigned
// here while broadcast reads its length.
func (p *PTY) appendToBuffer(data []byte) int64 {
	p.unbroadcast.Add(int64(len(data)))
	p.outputSeq += int64(len(data))
	// Marks the ring has rolled past stop being split points, but the newest
	// of them is still the width the ring's first byte was laid out at, so a
	// catch-up can start a rolled client at it.
	// A ring that is still growing prunes as the full ring would, so it keeps
	// the marks the full ring keeps.
	bufStart := p.outputSeq - int64(max(len(p.outputBuffer), outputRingMax))
	for len(p.resizeMarks) > 1 && p.resizeMarks[1].seq <= bufStart {
		p.resizeMarks = p.resizeMarks[1:]
	}
	// Grow before anything shifts: a ring below its bound gets room for this
	// chunk, so it never drops a byte the full ring would still hold.
	if len(p.outputBuffer)-p.outputPos < len(data) && len(p.outputBuffer) < outputRingMax {
		grown := make([]byte, outputRingSize(p.outputPos+len(data)))
		copy(grown, p.outputBuffer[:p.outputPos])
		p.outputBuffer = grown
	}
	bufLen := len(p.outputBuffer)
	// If data is bigger than the buffer, keep only the tail
	if len(data) >= bufLen {
		copy(p.outputBuffer, data[len(data)-bufLen:])
		p.outputPos = bufLen
		return p.outputSeq
	}
	// Shift in half-buffer steps until there is room. A single half-shift is
	// not always enough when len(data) exceeds bufLen/2, so loop until the
	// remaining space fits or the buffer is empty.
	for bufLen-p.outputPos < len(data) && p.outputPos > 0 {
		half := min(bufLen/2, p.outputPos)
		copy(p.outputBuffer, p.outputBuffer[half:p.outputPos])
		p.outputPos -= half
	}
	// Advance by bytes actually copied so outputPos can never exceed bufLen.
	n := copy(p.outputBuffer[p.outputPos:], data)
	p.outputPos += n
	return p.outputSeq
}

// broadcast hands a chunk ending at stream position seq to every subscriber.
// Output is cut into text and kitty graphics frames on the way, so a client
// that is behind can skip frames (kitty_frames.go).
func (p *PTY) broadcast(chunk ptyChunk, seq int64) {
	p.subscribersMu.RLock()
	defer p.subscribersMu.RUnlock()

	if p.debug {
		debugLog("[DEBUG] PTY %s: BROADCAST called with %d bytes, %d subscribers", p.ID[:8], len(chunk.data), len(p.subscribers))
	}
	if chunk.isResize() {
		// A resize carries no bytes, so there is no position for it to be
		// behind and nothing to skip it against: it goes to every
		// subscriber. A frame a client is gathering ends before it, so the
		// frame goes first. A resize leaves sent where the last bytes put
		// it; it used to store its zero, and a client that switched away
		// after a resize came back to the whole ring painted over its screen.
		for clientID, sub := range p.subscribers {
			if sub.gapped.Load() {
				continue
			}
			if sub.open != nil {
				p.flushOpen(clientID, sub)
			}
			if !sub.out.push(chunk) {
				sub.gapped.Store(true)
				sub.forgetFrames()
			}
		}
		return
	}

	// Cut even with nobody subscribed, so the scanner never loses its place
	// in the stream.
	p.reads++
	p.unbroadcast.Add(-int64(len(chunk.data)))
	segs, saw := p.gfx.scan(chunk.data, seq)
	// Read without outputMu: appendToBuffer reassigns the ring only with
	// streamMu held, and so does every caller of broadcast.
	p.gfx.pruneSpans(seq - int64(max(len(p.outputBuffer), outputRingMax)))
	if saw {
		p.graphicsAt.Store(time.Now().UnixNano())
	}
	// A chunk appended between a subscriber's catch-up being copied and this
	// broadcast running is in both, because Subscribe blocks the broadcast
	// rather than the append. route skips what a subscriber has seen:
	// delivering it again paints it twice at the seam, which is one
	// duplicated line every time a pane is shown while it is producing. A
	// gapped stream takes nothing more until it is rebuilt from the ring:
	// queuing past the hole would paint the rest of the stream on top of it.
	for clientID, sub := range p.subscribers {
		p.route(clientID, sub, segs)
	}
}

// noteExit marks the process gone and tells everything that was waiting on it.
// It is idempotent: a pane on another machine can reach it from the read loop
// and from a close at the same time.
//
// The two callers differ only in what they know. A local pane arrives with the
// exit status the kernel gave it; a pane on another machine arrives with the
// fact that its stream ended, which is all that crosses. That is why the code
// is a parameter rather than read from the command here.
func (p *PTY) noteExit(code int) {
	p.exitedMu.Lock()
	if p.exited {
		p.exitedMu.Unlock()
		return
	}
	p.exited = true
	p.exitCode = code
	if p.exitedCh != nil {
		close(p.exitedCh)
	}
	p.exitedMu.Unlock()
	p.logExit(code)
	if p.keepOpen != nil {
		p.keepOpen.exited(p)
	}

	debugLog("[DEBUG] PTY %s: process exited with code %d", p.ID[:8], p.exitCode)

	// The process attached to the terminal exited: its working and blocked
	// OSC 7501 records go, and done and error stay.
	if p.progStatus.DropTransient() {
		p.progStatusDirty.Store(true)
		p.flushProgramStatus()
	}

	if p.exitedAlone != nil && p.ctx.Err() == nil && p.keepOpen == nil {
		p.exitedAlone(p.ID, p.ownShell, p.ExitSignal())
	}

	// Notify callback (used by daemon to inform clients)
	if p.onExit != nil {
		p.onExit(p.ID)
	}

	// Raise a control-plane window-exit event so wait-for window-exit resolves.
	if p.emit != nil {
		p.emit(SessionEvent{Type: EventWindowExit})
	}
}

// forwardTerminalResponses sends the replies the daemon's emulator queues
// (DA1, CPR and the rest) to the program. Client emulators drain theirs, so
// the program gets one copy.
//
// The emulator queues a reply while vtWriter writes to it, and from elsewhere:
// when the cell size or the colours it reports change, and when a kitty file
// upload's check ends, on a goroutine of its own. Every reply wakes this loop
// through OnResponse, set in startPTY, so a flood that asks for nothing costs
// it nothing. The replies are taken and written under respMu. Taking them under the lock
// is what lets a quiesce flush them: once it holds respMu, no reply is in this
// goroutine's hands. See pty_quiesce.go.
func (p *PTY) forwardTerminalResponses() {
	if p.terminal == nil {
		return
	}
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-p.respWake:
		}
		p.respMu.Lock()
		p.sendResponsesLocked()
		p.respMu.Unlock()
	}
}

// sendResponsesLocked writes every queued reply to the program. The caller
// holds respMu.
func (p *PTY) sendResponsesLocked() {
	for {
		data := p.terminal.TakeResponses()
		if len(data) == 0 || p.pty == nil {
			return
		}
		_, _ = p.pty.Write(data)
	}
}

// wakeResponses tells forwardTerminalResponses the emulator may have queued
// a reply. It never blocks: one pending wake covers any number of writes.
func (p *PTY) wakeResponses() {
	select {
	case p.respWake <- struct{}{}:
	default:
	}
}

// isGlobal reports whether this session is a global one. See
// SessionState.Global.
func (s *Session) isGlobal() bool {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return s.state.Global
}

// ScratchKey is the name a scratch pane is kept under, with the built-in
// scratch terminal's name filled in.
func (w WindowState) ScratchKey() string {
	if w.ScratchName == "" {
		return "scratch"
	}
	return w.ScratchName
}
