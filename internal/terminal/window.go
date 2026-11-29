// Package terminal provides terminal window management and PTY abstraction.
package terminal

import (
	"context"
	"fmt"
	"image/color"
	"log"
	"os"
	"os/exec"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"tuios.dev/vt/dnd"

	uv "github.com/charmbracelet/ultraviolet"

	"charm.land/lipgloss/v2"
	xpty "github.com/charmbracelet/x/xpty"

	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/debuglog"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/guestenv"
	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
	"github.com/Gaurav-Gosain/tuios/internal/scrollclear"
	"github.com/Gaurav-Gosain/tuios/internal/sessiontree"
	"github.com/Gaurav-Gosain/tuios/internal/shellinteg"
	"github.com/Gaurav-Gosain/tuios/internal/textedit"
)

// ioMu guards the emulator cell buffer: the PTY reader and the daemon output
// path write it, Resize reallocates it, and the renderer reads it.
//
// It is NOT reentrant, and that is not a style preference but a hard
// correctness rule. sync.RWMutex starves readers once a writer is queued, so a
// goroutine that holds RLockIO and then takes RLockIO again on the same window
// parks behind that queued writer while still holding the read lock the writer
// is waiting for. Neither side can proceed and the process wedges at zero CPU.
// A live PTY produces output constantly, so the writer is queued often and the
// window for this is wide.
//
// The rule for callers: never take either lock while already holding either
// lock on the same window, and do not call a helper that takes one from inside
// a locked region. Where a value is needed on both sides of that boundary,
// follow the split this package already uses (a locking entry point plus a
// lock-free variant for callers that are already inside, as with
// ScrollbackLenSync and ScrollbackLen), or hoist the read out of the locked region entirely.

// LockIO takes the exclusive lock for PTY writes, which mutate the cell buffer.
func (w *Window) LockIO() { w.ioMu.Lock() }

// UnlockIO releases the lock LockIO took.
func (w *Window) UnlockIO() { w.ioMu.Unlock() }

// RLockIO takes the shared lock for rendering, which reads the cell buffer.
func (w *Window) RLockIO() { w.ioMu.RLock() }

// RUnlockIO releases the lock RLockIO took.
func (w *Window) RUnlockIO() { w.ioMu.RUnlock() }

// TryRLockIO takes the read side only if it is free, and reports whether it
// did. The compositor uses it so that a pane which is mid-VT-write cannot hold
// up the frame: a pane under a heavy burst has the exclusive lock taken and
// retaken continuously, and a blocking RLockIO there stalls the whole screen,
// including the pane the user is typing into. A caller that fails to acquire
// must fall back to the pane's last rendered frame and leave it dirty, so the
// pane repaints as soon as the lock is free. Dropping an intermediate frame
// from a pane producing thousands of lines a second loses nothing a user could
// have read; stalling the frame that carries their keystroke does.
//
// One caller may then block: the lone pane drawn from its cells
// (chooseDirectPane) waits with RLockIO once it has served its last frame for
// a frame period, and only while StreamChunkHeld says the holder is the output
// writer with one chunk. Without that wait a flood kept it on its old cells.
func (w *Window) TryRLockIO() bool { return w.ioMu.TryRLock() }

// StreamChunkHeld reports whether the output writer holds ioMu for one chunk
// of pane output, a hold of at most maxVTChunk bytes of parse. A longer
// exclusive hold, such as a resize reflow, reports false.
func (w *Window) StreamChunkHeld() bool { return w.streamChunk.Load() }

// SetTiled updates the tiled flag and re-syncs the emulator/PTY size. Resize
// deducts border cells based on Tiled (0 when tiled/borderless, 2 when
// bordered), so flipping the flag without a resize leaves the terminal one
// border off in each axis. Callers that toggle tiling (shared-borders changes,
// tiling enable/disable) must go through here. No-op when unchanged.
func (w *Window) SetTiled(tiled bool) {
	if w.Tiled == tiled {
		return
	}
	w.Tiled = tiled
	w.Resize(w.Width, w.Height)
	w.InvalidateCache()
}

// The following scalar/string fields are written by the VT callbacks on the
// PTY/monitor goroutine and read on the Bubble Tea UI goroutine, so they are
// stored atomically and accessed only through these methods.

// ProcessExited reports whether the window's process has exited.
func (w *Window) ProcessExited() bool { return w.processExited.Load() }

// SetProcessExited records whether the window's process has exited.
func (w *Window) SetProcessExited(exited bool) { w.processExited.Store(exited) }

// Title returns the current window title.
func (w *Window) Title() string {
	if p := w.title.Load(); p != nil {
		return *p
	}
	return ""
}

// SetTitle records the current window title.
func (w *Window) SetTitle(t string) { w.title.Store(&t) }

// IconName returns the name the window's program gave with OSC 1, the label
// of an unnamed workspace while the window is its active one. OSC 0 does not
// set it. Only a standalone window records it: a daemon window's comes with
// the daemon's state (app.OS.paneIconName).
func (w *Window) IconName() string {
	if p := w.iconName.Load(); p != nil {
		return *p
	}
	return ""
}

// SetIconName records the name OSC 1 gave.
func (w *Window) SetIconName(n string) { w.iconName.Store(&n) }

// IsAltScreen reports whether the application is using the alternate screen buffer.
func (w *Window) IsAltScreen() bool { return w.isAltScreen.Load() }

// SetAltScreen records whether the application is using the alternate screen buffer.
func (w *Window) SetAltScreen(v bool) { w.isAltScreen.Store(v) }

// Cache for local terminal environment variables (detect once, reuse for local windows)
// SSH sessions will detect per-connection based on their environment
var (
	localTermType  string
	localColorTerm string
	localEnvOnce   sync.Once
)

// Window represents a terminal window with its own shell process.
// Each window maintains its own virtual terminal, PTY, and rendering cache.
// Scrollback buffer support is provided by the vendored vt library.
type Window struct {
	// paneText is the emulator with its history read through the window
	// (Text, PaneText), kept while the emulator is the same.
	paneText atomic.Pointer[paneText]
	// remote is the history only the daemon holds (window_history_remote.go).
	remote atomic.Pointer[remoteHistory]

	// modesOnly, when set, filters the stream before the emulator sees it
	// (window_modes_only.go).
	modesOnly modesFilter

	title         atomic.Pointer[string]           // Written on PTY/monitor goroutine, read on UI goroutine
	iconName      atomic.Pointer[string]           // OSC 1 name; written like title
	geomSnap      atomic.Pointer[GeometrySnapshot] // See PublishGeometry
	CustomName    string                           // User-defined window name
	Width         int
	Height        int
	X             int
	Y             int
	Z             int
	ID            string
	Terminal      vt.Terminal
	Pty           xpty.Pty
	Cmd           *exec.Cmd // Write-once; the monitor goroutine reads it unlocked, see waitForCmd
	ShellPgid     int       // Process group ID of the shell
	cwd           cwdCache  // Memoised working directory, see CWD
	LastUpdate    time.Time
	Dirty         bool
	ContentDirty  bool
	PositionDirty bool
	CachedContent string
	CachedLayer   *lipgloss.Layer
	// CachedLayerBorder is the border colour CachedLayer was drawn with. The
	// border colour depends on things outside the pane (focus, the input mode,
	// the session tint), so the renderer reuses the layer only while the colour
	// it wants matches this one. Issue #642: entering terminal mode on an idle
	// pane kept the window mode border until the guest drew something.
	CachedLayerBorder color.Color
	// reportKey names the OSC 10 and 11 answer the emulator was last given.
	// Written on the UI goroutine only. See SetReportColors.
	reportKey string
	// RenderedCols and RenderedRows are the display geometry of the pane body
	// the renderer produced last: the column count every one of its lines
	// fills, and its line count. Zero means the renderer cannot vouch for the
	// frame, which is how one it did not lay out over the whole grid is
	// reported. The border box reads them to decide whether it still has to
	// re-flow the body to the pane's rectangle, which costs a wrap and three
	// width scans over a frame that is already exactly that shape.
	RenderedCols, RenderedRows int
	// CachedContentCols and CachedContentRows are the same geometry for
	// CachedContent. They are written only where CachedContent is, so a
	// rectangle can never be read against a frame it does not describe.
	CachedContentCols, CachedContentRows int
	// cachedContentDim is the dim percentage CachedContent was rendered at,
	// zero for an undimmed frame. It belongs with the two above for the same
	// reason: a cached frame is only usable by a caller that wants the frame it
	// actually holds, and once unfocused panes can be dimmed, focus is one of
	// the things that decides what it holds.
	//
	// Unexported behind accessors because nothing outside the render path has
	// any business setting it, and setting it wrong serves a stale frame.
	cachedContentDim int
	// CachedCursor is what this window's cursor was the last time the render
	// loop could read it outside a synchronized update: where it is, whether it
	// is hidden, and the shape the guest asked for. Reading the live one needs
	// the I/O lock, which output bursts can hold almost continuously. Reusing
	// this sample keeps those panes from delaying the user's keystroke echo.
	CachedCursor       uv.Position
	CachedCursorHidden bool
	CachedCursorStyle  vt.CursorStyle
	CachedCursorSteady bool
	// CachedCursorColor is the cursor colour the guest set with OSC 12, nil
	// when it set none, so the host keeps its own.
	CachedCursorColor color.Color
	// SyncHoldContent is the last frame this window rendered from a guest that
	// was not mid-update, kept solely so the synchronized-output hold (DEC 2026)
	// has something complete to present. Every other cache here is invalidated
	// by a layout action, which is precisely when the hold needs one: a retile
	// or a scroll landing while the guest is between 2026h and 2026l used to
	// leave the renderer nothing to hold and it composed the half-drawn buffer.
	// Replaced by the next complete frame and dropped on close; deliberately
	// untouched by MarkContentDirty, MarkPositionDirty and InvalidateCache.
	SyncHoldContent    string
	LastTerminalSeq    int
	IsBeingManipulated bool // True when being dragged or resized
	// announcedW/H are the emulator dimensions last handed downstream: to the
	// PTY, to the daemon, and to the guest as a redraw. Resize used to decide
	// "did the size change" by comparing against Width and Height, which is
	// wrong the moment a resize is split in two. ResizeVisual sets Width and
	// Height for the live preview, so by the time the deferred half runs they
	// already match, Resize concludes nothing changed, and nothing downstream is
	// told: the guest keeps drawing to the size it had before the drag.
	//
	// INVARIANT: this is the size the real PTY has, and Resize skips announcing
	// on the strength of it. So the two must move together. Resize and
	// SeedAnnouncedSize are the only things allowed to write these fields, and
	// nothing outside this file may call Pty.Resize or DaemonResizeFunc without
	// recording the result: a caller that announces a size behind Resize's back
	// leaves the record naming a size the shell no longer has, and the next
	// Resize back to that size is skipped as redundant when it is the only thing
	// that would have corrected the shell. That is exactly how a full-screen
	// pane ended up running an 80x24 shell.
	announcedW, announcedH int
	// toldW/H are the size the guest has actually been sent, which equals
	// announcedW/H except while a hold is open. A layout update walks a pane
	// through several rectangles and only the last one is real, so the hold lets
	// Resize record the intent step by step and sends the settled size once.
	// See HoldAnnouncements.
	toldW, toldH int
	// announceHolds counts the holds currently open on this pane. It is a depth
	// count rather than a flag because two holds now overlap: a layout update
	// holds for the length of one call (settleSizes), and a pointer gesture
	// holds from the press until the button comes up, which spans many. A
	// retile inside a gesture must not end the gesture's hold, so the inner one
	// releases to a depth of one and only the outer release reaches the guest.
	announceHolds int
	UpdateCounter int                // Counter for throttling background updates
	cancelFunc    context.CancelFunc // For graceful goroutine cleanup
	// ioMu guards the emulator cell buffer and the Pty/Terminal handles. See
	// the block comment above LockIO for the full contract; the short version:
	//
	//   LOCK ORDER (global, whole process):
	//       app.OS.terminalMu  ->  Window.ioMu  ->  KittyPassthrough.mu / SixelPassthrough.mu
	//
	//   May be held together: terminalMu and ioMu, in that order only
	//   (renderTerminal does exactly this). Never take terminalMu while
	//   holding ioMu. Never take ioMu inside a passthrough callback: the PTY
	//   reader already holds ioMu across Terminal.Write, which dispatches
	//   those callbacks under kp.mu/sp.mu, so the reverse order closes a
	//   cycle (see OS.snapshotPlacementScrollbackLens).
	//
	//   NOT REENTRANT, either side, on the same window. sync.RWMutex starves
	//   readers behind a queued writer, so RLock-inside-RLock deadlocks
	//   against a writer waiting on the outer RLock.
	//
	//   NEVER BLOCK WHILE HOLDING IT. No Pty.Write, no Pty.Read, no channel
	//   send, no Cmd.Wait. Snapshot the handle under the lock, release, then
	//   block (SendInput and both handleIOOperations goroutines do this). A
	//   blocking write under the read lock wedges the renderer, because the
	//   PTY reader's queued LockIO starves every later RLock.
	//
	//   Two windows' ioMu are never held simultaneously, so there is no
	//   window-to-window ordering to respect.
	ioMu                   sync.RWMutex
	Minimized              bool        // True when window is minimized to dock
	MinimizedAt            int64       // When the daemon saw it minimized (Unix ns), for the dock's order; 0 outside a daemon session
	MinimizeHighlightUntil time.Time   // Highlight dock tab until this time
	PreMinimizeX           int         // Store position before minimizing
	PreMinimizeY           int         // Store position before minimizing
	PreMinimizeWidth       int         // Store size before minimizing
	PreMinimizeHeight      int         // Store size before minimizing
	Workspace              int         // Workspace this window belongs to
	Zoomed                 bool        // True when window is zoomed (fullscreen)
	PreZoomX               int         // Store position before zooming
	PreZoomY               int         // Store position before zooming
	PreZoomWidth           int         // Store size before zooming
	PreZoomHeight          int         // Store size before zooming
	processExited          atomic.Bool // Written on PTY/monitor goroutine, read on UI goroutine
	// Multi-click tracking. What a press selects is decided by how many clicks
	// it makes; the selection itself is copy mode's, see CopyMode below.
	LastClickTime time.Time
	LastClickX    int
	LastClickY    int
	ClickCount    int
	// ScrollbackOffset mirrors CopyMode.ScrollOffset for rendering
	ScrollbackOffset int // Number of lines scrolled back (0 = at bottom, viewing live output)
	// scrollAnchorLine is the same viewport top said as a place in the history
	// rather than as a distance from its end: the absolute scrollback line the
	// first drawn row holds. It means nothing unless scrollAnchored is set, so
	// a zero-valued window is on live output rather than pinned to the oldest
	// line it ever had.
	//
	// ScrollbackOffset alone cannot hold a scrolled pane still, because the end
	// it counts back from moves. See window_scroll_anchor.go.
	scrollAnchorLine int
	// scrollAnchored says the pane is parked in its history. Only a scrolled
	// pane has an anchor; a live one follows the end of the output by design.
	scrollAnchored bool
	// scrollOffsetSeen is the offset this window had the last time the anchor
	// was reconciled, so the record half can tell a deliberate scroll from an
	// offset it derived itself.
	scrollOffsetSeen int
	// Alternate screen buffer tracking for TUI detection.
	// Written on PTY/monitor goroutine, read on UI goroutine.
	isAltScreen atomic.Bool // True when application is using alternate screen buffer (nvim, vim, etc.)
	// Opening marks a pane that has just been created and has not yet been
	// placed by the tiling layout. The layout consumes it to decide where the
	// pane's open animation starts from, and clears it, so it is true for
	// exactly one placement. Client-local and never synced: whether a pane is
	// new is a property of the client that is about to draw it appearing, not
	// of the session.
	Opening bool
	// Floating pane support
	IsFloating bool // True when window is floating (not in BSP tiling)
	IsPinned   bool // True when floating pane persists across workspace switches
	// IsPopup marks a transient floating pane that runs one command and closes
	// when the command exits. It rides with IsFloating rather than replacing it,
	// because everything that skips a float has to skip a popup too.
	//
	// PopupWidth and PopupHeight are the size the caller asked for, as written:
	// "60" for cells, "60%" for a share of the pane region. The request is kept
	// rather than the box it resolves to, because the box is this client's and
	// the request is the session's. See session.WindowState.PopupWidth.
	IsPopup bool
	// IsScratch marks a pane of a scratch group, an ordinary window on the
	// group's own workspace. It is the session's, like IsPopup. See
	// session.WindowState.Scratch.
	IsScratch bool
	// Stack names the stack the pane is in, empty when it is in none, and
	// StackIndex is its place in that stack. The stack's members share one
	// tile: the one that is not minimized has it, and every other shows as a
	// title row. See app/stack.go.
	Stack      string
	StackIndex int
	// Kind and URI say what draws the pane and what it shows: empty for a
	// terminal, or "view", "web" or "app" for a pane a native renderer draws
	// itself. The daemon sets them. See session.WindowState.Kind.
	Kind string
	URI  string
	// ScratchName keys a scratch pane: "scratch" (or empty, from before
	// names) for the built-in one, the entry's name for a command entry.
	ScratchName string
	// Rail marks the session's rail pane, the pane a client draws in its
	// rail's pane section, with the command line it runs. It is the
	// session's, like IsScratch. See session.WindowState.Rail.
	Rail string

	PopupWidth  string
	PopupHeight string
	// PopupDim is nil to inherit the popup or modal dim, or an explicit override.
	PopupDim *config.PopupDim
	// Cell dimensions in pixels (for TIOCGWINSZ pixel reporting to child processes)
	CellPixelWidth  int
	CellPixelHeight int
	// Vim-style copy mode
	CopyMode *CopyMode // Copy mode state (nil when not active)
	// Daemon session support
	PTYID             string                   // ID of daemon-managed PTY (empty for local PTYs)
	DaemonMode        bool                     // True when PTY is managed by daemon
	DaemonWriteFunc   func([]byte) error       // Callback for sending input to daemon PTY
	DaemonResizeFunc  func(w, h int) error     // Callback for resizing daemon PTY
	DaemonCloseFunc   func()                   // Callback when window is closed (to notify daemon)
	OnProcessExit     func()                   // Callback when PTY process exits (to close window)
	ClipboardSetFunc  func(string)             // Callback to propagate clipboard to host
	NotifyFunc        func(title, body string) // Callback for guest desktop notifications (OSC 9/777/99)
	BellFunc          func()                   // Callback for guest bell (BEL)
	CwdFunc           func(cwd string)         // Callback for the shell's working directory changing (OSC 7)
	NvimNavFunc       func(direction string)   // Callback for nvim navigation requests (OSC 7777)
	NvimNavStateFunc  func(active bool)        // Callback for nvim navigation state (OSC 7777)
	NvimNavResetFunc  func()                   // Callback when the alternate screen exits
	DnDFunc           func(dnd.Command)        // Callback for a drag and drop message (OSC 72)
	outputQ           *outputQueue             // Queue for serializing daemon PTY output writes
	outputDone        chan struct{}            // Signal to stop the output writer and render coalescer goroutines
	suppressCallbacks atomic.Bool              // Suppress VT emulator callbacks during state restoration (prevents race conditions)
	closed            atomic.Bool              // Set by Close() so the external output queue sender (WriteOutputAsync) stops before teardown

	// hasFocus is whether this pane has focus on a screen someone could be
	// looking at, as the app last set it. The PTY reader reads it when the
	// guest turns on focus reporting. See SetHasFocus.
	hasFocus atomic.Bool
	// pointerCapture is whether the guest asked for pointer capture (OSC
	// 7731). Written by the PTY reader, read by the input handlers. See
	// pointer_capture.go.
	pointerCapture atomic.Bool
	// focusReporting is whether the guest had focus reporting on after the
	// last PTY read. Only the PTY reader goroutine touches it.
	focusReporting bool

	// HasNewOutput is set when new data is written to the terminal.
	// Used by MarkTerminalsWithNewContent to avoid unconditional dirty-marking.
	HasNewOutput atomic.Bool
	// HasGraphicsOutput is set instead of HasNewOutput for a write that was
	// only kitty graphics commands leaving every cell as it was, while the
	// cursor is hidden: a frame of a guest that streams images. See
	// graphicsOnly.
	HasGraphicsOutput atomic.Bool

	// frameInterval is the coalescer's floor in nanoseconds, 0 for the
	// default. See SetFrameInterval.
	frameInterval atomic.Int64

	// coalesceSignal is the renderCoalescer's own render-trigger flag.
	// outputWriter (daemon panes) or the PTY reader (local panes) sets it after
	// each write; renderCoalescer consumes it at a
	// capped rate to fire PTYDataChan. It is separate from HasNewOutput so the
	// coalescer no longer consumes that flag: HasNewOutput survives for the UI
	// goroutine's MarkTerminalsWithNewContent, which does the dirty-marking.
	// This keeps window model fields (Dirty/ContentDirty/CachedContent) off the
	// background goroutine, which otherwise races the renderer and Close().
	coalesceSignal atomic.Bool

	// coalesceWake wakes the coalescer when the flag above is set, so it can
	// sleep between bursts instead of polling for a flag that is almost always
	// false. Buffered 1 with a non-blocking send: the coalescer only needs to
	// know that something arrived, not how much.
	coalesceWake chan struct{}

	// renderCostNanos is what the client's last composed frame cost, written by
	// the UI goroutine after every real compose. The coalescer paces itself
	// against it so a pane cannot keep asking for frames faster than the client
	// can draw them; see coalesceInterval.
	renderCostNanos atomic.Int64

	// queuedBytes is how much daemon output has been queued for this pane's
	// emulator and not yet written to it. WriteOutputAsync adds what it
	// managed to queue, outputWriter subtracts what it takes back off, so it
	// is the pane's backlog in bytes rather than in channel slots, which vary
	// in size by two orders of magnitude. The coalescer reads it to find out
	// whether the frame it is about to ask for has already been superseded;
	// see coalesceInterval.
	queuedBytes atomic.Int64
	// lagReport tells the daemon this pane's output is more than lagMark
	// ahead of the emulator, and lagSent says it was told since the queue
	// last ran empty. See window_frames.go.
	lagReport atomic.Pointer[func()]
	lagSent   atomic.Bool
	// drawnReport tells the daemon the window drew a frame of the pane, and
	// drawnSeq is one past the position of the frame to report, zero for
	// none. See window_frames.go.
	drawnReport atomic.Pointer[func(seq int64)]
	drawnSeq    atomic.Int64

	// outputEpoch stamps every chunk queued for the emulator. DiscardPendingOutput
	// bumps it, and outputWriter throws away anything stamped with an older one,
	// which is how a pane that has just been restored from a daemon snapshot
	// avoids having output from before the snapshot applied on top of it.
	outputEpoch atomic.Uint64

	// writesBegun and writesNoted count the output writer's changes to the
	// emulator: begun before each one, noted once its output flag is set. See
	// EmulatorWrites.
	writesBegun, writesNoted atomic.Uint64

	// streamChunk is set while the output writer holds ioMu for one chunk of
	// pane output (at most maxVTChunk bytes). See StreamChunkHeld.
	streamChunk atomic.Bool

	// streamOwnsSize is set while a daemon subscription feeds this emulator,
	// which is when the stream is what resizes it. See SetStreamOwnsSize.
	streamOwnsSize atomic.Bool

	// lastScrollbackLen is the most recent scrollback length ScrollbackLenSync
	// managed to read. It answers that call when the I/O lock is busy, so the
	// compositor never waits on a bursting pane just to size a scrollbar.
	lastScrollbackLen atomic.Int64

	// PTYDataChan is a shared channel (buffered 1) that PTY readers signal
	// to trigger rendering. Non-blocking send coalesces rapid updates.
	PTYDataChan chan struct{}

	Tiled bool // True when window is in shared-border tiling mode (no individual borders)

	// AgentState is the semantic agent state the daemon reports for this pane
	// (working, needs_input, idle, done, errored, or empty for none). It is set
	// from the daemon state sync and read by the renderer to draw the per-window
	// state indicator; it is written and read on the UI goroutine, like CustomName.
	AgentState string
	// AgentMessage is the optional short note reported with AgentState.
	AgentMessage string
	// AgentReason is why AgentState is not the state the agent gave:
	// "silent" for a hooked pane that stopped reporting, whose AgentState is
	// then unknown. Empty otherwise.
	AgentReason string
	// AgentKind is what sort of block a needs_input state is ("approval",
	// "question"), as the daemon recorded it, empty when the source did not
	// say. The rail draws it as the row's need word.
	AgentKind string
	// AgentHarness is the harness id the reporting source named, empty when the
	// state came from something that named none. Alert sinks pass it on.
	AgentHarness string
	// StartedBySession and StartedByWindow name the pane whose call created
	// this one, as the daemon recorded it. Both are empty when no pane did.
	StartedBySession string
	StartedByWindow  string
	// AgentChild marks an agent pane another agent started: the StartedBy
	// pane is its parent agent, and the rail draws its row under the
	// parent's.
	AgentChild bool
	// AgentMeta is what the pane reported about its agent through
	// set-agent-meta, as the daemon synced it. The rail draws it. Replaced
	// whole on every sync and never edited in place.
	AgentMeta []sessiontree.MetaToken
	// AgentQueued is how many messages wait in the pane's delivery queue, as the
	// daemon synced it. Zero for none, and from a daemon that has no queue.
	AgentQueued int
	// AgentDraftHeld is true while the person's draft in the agent's input
	// box holds the next queued message, as the daemon synced it.
	AgentDraftHeld bool
	// AgentSettled marks an agent the person put away on the Settled shelf,
	// as the daemon synced it.
	AgentSettled bool
	// AgentQuiet marks a pane that raises no alert unless it asks for an
	// approval. The rail marks the row.
	AgentQuiet bool
	// AgentSubagents is how many subagents the pane's agent is running, as the
	// daemon synced it. Zero for none, and from a daemon that counts none.
	AgentSubagents int
	// AgentSubagentList is the subagents themselves, as the daemon synced
	// them, in start order. Nil from a daemon that sends only the count.
	// Replaced whole on every sync and never edited in place.
	AgentSubagentList []sessiontree.Subagent
	// ProgramStatus is the pane's OSC 7501 records, as the daemon synced them,
	// the root first. Replaced whole on every sync and never edited in place.
	ProgramStatus []sessiontree.ProgramRecord
	// AgentStateAt is when the pane entered AgentState (Unix nanoseconds), as
	// the daemon stamped it. The rail shows the elapsed time so a pane waiting
	// on input reads differently from one that just started working.
	AgentStateAt int64
	// AgentCompletionSeq is the daemon's count of turns this pane has finished
	// (session.WindowState.CompletionSeq). The rail compares it with the count
	// the pane had when it was last focused.
	AgentCompletionSeq uint64
	// ForegroundCmd is the base name of what the pane is running, as the daemon
	// detected it, or empty at a shell prompt. Session surfaces label a row with
	// it, because a title is the same string for every pane in one directory.
	ForegroundCmd string
	// Cwd is the directory the pane's shell last said it was in, from OSC 7, or
	// empty when it has never said.
	//
	// It is written on the Update goroutine from the cwd-change channel, never
	// from the PTY reader, which is why it is a plain field: CwdFunc does the
	// non-blocking send and the app applies it where the rest of the window
	// model is owned.
	//
	// Empty is a real and common state. A shell only fills this in if it emits
	// OSC 7, which fish does out of the box and bash and zsh mostly do not, so
	// anything reading it has to have an answer for not knowing.
	Cwd string
	// DaemonCwd is the last directory the daemon reported for the pane, so a
	// client that takes the directory from the daemon can tell a new answer
	// from the same answer sent again. See app.OS.takeDaemonCwd.
	DaemonCwd string
	// CwdAnnounced says this client parsed an OSC 7 report from the pane's
	// shell itself, so Cwd is the shell's own answer and as fresh as any.
	CwdAnnounced bool
	// CwdHost names the machine the pane's shell last reported a folder on,
	// when that is not the machine the pane runs on: the pane is running ssh.
	// Empty otherwise. Only the daemon reports it.
	CwdHost string
	// CwdElsewhereDir is the folder that report from CwdHost named. An ssh
	// split starts the new pane there. Only a client that runs the pane
	// itself sets it.
	CwdElsewhereDir string

	// Host is the machine the pane's process runs on, empty for this one.
	//
	// It is carried on the client, rather than left in the session state the
	// daemon holds, because it is a thing the person has to be able to see. A
	// pane whose shell is on another machine looks exactly like one whose
	// shell is here, and the difference decides what a command in it does: the
	// same line is a different act on a build box than on a laptop. So the
	// frame says which machine, and it says it whether or not the shell is
	// cooperating about its prompt.
	Host string
	// hostElsewhere mirrors Host != "" for the PTY reader goroutine, which
	// may not read Host while the update loop writes it. See
	// ProcessElsewhere.
	hostElsewhere atomic.Bool
	// HostLink is "reconnecting" while the link to Host is lost and the far
	// machine keeps the process for its grace, and empty otherwise. The frame
	// says so in words, because a pane whose screen stopped moving looks the
	// same as one whose process has nothing to say.
	HostLink string
	// ScreenStopped is set while the daemon has stopped feeding this pane's
	// terminal emulator after it failed again and again. The rail says so.
	ScreenStopped bool
	// Recording is set while the daemon writes this pane to an asciicast
	// file (record-pane). The rail marks the pane.
	Recording bool

	KittyPassthroughFunc func(cmd *vt.KittyCommand, rawData []byte)
	SixelPassthroughFunc func(cmd *vt.SixelCommand, cursorX, cursorY, absLine int)

	// cmdWaitOnce ensures cmd.Wait() is only called once to prevent race conditions
	cmdWaitOnce sync.Once
	// ioWg tracks I/O goroutines for clean shutdown
	ioWg sync.WaitGroup
}

// CopyModeState represents the current state within copy mode
type CopyModeState int

const (
	// CopyModeNormal is the default navigation mode
	CopyModeNormal CopyModeState = iota
	// CopyModeSearch is active when typing a search query
	CopyModeSearch
	// CopyModeVisualChar is character-wise visual selection
	CopyModeVisualChar
	// CopyModeVisualLine is line-wise visual selection
	CopyModeVisualLine
	// CopyModeVisualBlock is a rectangular visual selection
	CopyModeVisualBlock
)

// InVisual reports whether the state is one of the visual selections.
func (s CopyModeState) InVisual() bool {
	return s == CopyModeVisualChar || s == CopyModeVisualLine || s == CopyModeVisualBlock
}

// SelectionState is the kind of selection the pane draws: the visual state,
// or the one the search prompt opened from, or normal when there is none.
func (cm *CopyMode) SelectionState() CopyModeState {
	if cm.State == CopyModeSearch {
		return cm.SearchReturn
	}
	return cm.State
}

// Position represents a 2D coordinate
type Position struct {
	X, Y int
}

// SearchMatch represents a single search result
type SearchMatch struct {
	Line   int    // Absolute line number (scrollback + screen)
	StartX int    // Start column
	EndX   int    // End column (exclusive)
	Text   string // Matched text
}

// SearchCache caches search results for performance
type SearchCache struct {
	Query     string
	Matches   []SearchMatch
	CacheTime time.Time
	Valid     bool

	// What the search was made over, so the next one can tell whether it
	// may search only the lines this one matched. See narrowedLines in
	// internal/input. CaseSensitive is the setting it ran with. Capped is
	// set when it stopped at the match limit, so Matches may not be all
	// of them. HistoryGen and HistoryLen are the history's generation and
	// length.
	CaseSensitive bool
	Capped        bool
	HistoryGen    uint64
	HistoryLen    int
}

// CopyPending is the second key a copy-mode command waits for. At most one
// is pending: a key that is not the one waited for ends the wait.
type CopyPending uint8

const (
	// CopyPendingNone waits for nothing.
	CopyPendingNone CopyPending = iota
	// CopyPendingG waits for the second g of gg.
	CopyPendingG
	// CopyPendingChar waits for the character after f, F, t or T.
	CopyPendingChar
)

// CopyMode holds all state for vim-style copy/scrollback mode
type CopyMode struct {
	Active       bool          // True when copy mode is active
	State        CopyModeState // Current sub-state
	CursorX      int           // Cursor X position (relative to viewport)
	CursorY      int           // Cursor Y position (relative to viewport)
	ScrollOffset int           // Lines scrolled back from bottom

	// Visual selection state
	VisualStart Position // Selection start (absolute coordinates)
	VisualEnd   Position // Selection end (absolute coordinates)

	// Search state
	Search         textedit.Line // the search text being typed, with its caret
	SearchMatches  []SearchMatch // All search results
	CurrentMatch   int           // Index of current match
	CaseSensitive  bool          // Case-sensitive search
	SearchBackward bool          // True for ? (backward), false for / (forward)
	SearchCache    SearchCache   // Cached search results (exported for copymode package)

	// Pending is the second key a two-key command waits for: the second g of
	// gg, or the character of f, F, t or T. PendingSince is when it began.
	Pending      CopyPending
	PendingSince time.Time

	// SearchOrigin is where the cursor was when the search prompt opened.
	// Each key typed into the prompt searches again from here, not from the
	// match the previous key jumped to, and Esc puts the cursor back here.
	SearchOrigin SearchOrigin
	// SearchReturn is the state the search prompt goes back to: the visual
	// selection it opened from, or normal. While the prompt is open over a
	// selection, the selection stays drawn and its end follows the cursor to
	// each match, as in tmux.
	SearchReturn CopyModeState

	// Character search state (f/F/t/T commands)
	PendingCharCount   int  // The count typed before f/F/t/T, 1 when none
	LastCharSearch     rune // Last searched character
	LastCharSearchDir  int  // 1 for forward (f/t), -1 for backward (F/T)
	LastCharSearchTill bool // true for till (t/T), false for find (f/F)

	// Count prefix (e.g., 10j means move down 10 times)
	PendingCount   int       // Accumulated count (0 means no count)
	CountStartTime time.Time // When the last digit of the count was typed

	// Implicit marks a copy mode session that the user never asked for.
	//
	// Rendering scrollback is copy mode's job, so a mouse wheel or a drag
	// inside a pane has to turn it on to show anything at all. That is a
	// mechanism, not a mode the user chose: an implicit session announces
	// nothing, keeps the dock showing terminal mode, draws no copy-mode
	// cursor, and ends the moment the view is back at the bottom or a key is
	// pressed. Copy mode entered on purpose (the prefix binding, the command
	// palette) leaves this false and behaves exactly as it always has.
	Implicit bool
}

// SearchMatchCount is the match count as the search prompt shows it: "1000+"
// when the search stopped at limit matches (appearance.copy_search_max_matches),
// so a capped count does not read as the whole count.
func SearchMatchCount(n, limit int) string {
	if n >= limit {
		return fmt.Sprintf("%d+", limit)
	}
	return fmt.Sprint(n)
}

// SearchOrigin is the copy-mode cursor position saved when a search prompt
// opens. Line is an absolute buffer line (scrollback first, then the screen),
// not a scroll offset: a scroll offset counts from the bottom, so output that
// arrives while the prompt is open would move it to another line. Row is the
// viewport row the cursor was on, kept so a restore shows the same view.
type SearchOrigin struct {
	CursorX, Row, Line int
}

// BeginSearch opens the search prompt: / when backward is false, ? when it is
// true. The cursor position is saved as the origin the search runs from.
// scrollbackLen is the pane's scrollback length now, to make the origin line
// absolute. Matches from an earlier search are dropped, so an empty query
// shows none.
func (cm *CopyMode) BeginSearch(backward bool, scrollbackLen int) {
	cm.SearchReturn = CopyModeNormal
	if cm.State.InVisual() {
		cm.SearchReturn = cm.State
	}
	cm.State = CopyModeSearch
	cm.Search.Set("")
	cm.SearchBackward = backward
	cm.SearchMatches = nil
	cm.CurrentMatch = 0
	cm.SearchOrigin = SearchOrigin{
		CursorX: cm.CursorX,
		Row:     cm.CursorY,
		Line:    scrollbackLen - cm.ScrollOffset + cm.CursorY,
	}
}

// shortID trims an ID for a title or a log line. IDs reach this package from
// restored session state and from the daemon wire, where nothing guarantees
// they are UUID-length, so a plain id[:8] slice would panic.
func shortID(id string) string {
	if len(id) < 8 {
		return id
	}
	return id[:8]
}

// newWindowBase builds the part of a window both constructors share: the
// emulator sized to the inner area, the common fields, the cursor cache, the
// title, the theme and the emulator callbacks. It starts no goroutine and
// touches no PTY.
func newWindowBase(id, title string, x, y, width, height, z int, ptyDataChan chan struct{}, scrollbackLines int) *Window {
	if title == "" {
		title = "Terminal " + shortID(id)
	}

	// Create VT terminal with inner dimensions (accounting for borders)
	terminalWidth := max(width-2, 1)
	terminalHeight := max(height-2, 1)
	// How deep the scrollback goes is the session's setting, handed in rather
	// than read from a package global: one server process holds several
	// sessions and they need not agree about it.
	terminal := vt.NewWithScrollback(terminalWidth, terminalHeight, scrollbackLines)
	scrollclear.Apply(terminal)

	window := &Window{
		Width:         width,
		Height:        height,
		X:             x,
		Y:             y,
		Z:             z,
		ID:            id,
		Terminal:      terminal,
		PTYDataChan:   ptyDataChan,
		LastUpdate:    time.Now(),
		Dirty:         true,
		ContentDirty:  true,
		PositionDirty: true,
	}
	// The cursor cache is served whenever the render loop cannot take the I/O
	// lock, including on the very first frame, so it starts on what the fresh
	// emulator reports rather than on a zero value that means a blinking block.
	window.CachedCursorStyle, window.CachedCursorSteady = terminal.CursorStyle()
	window.SetTitle(title)

	applyTheme(terminal)

	terminal.SetCallbacks(vt.Callbacks{
		AltScreen: func(enabled bool) {
			// Suppress callback during state restoration to prevent race conditions
			// where buffered PTY output overwrites restored state
			if !window.suppressCallbacks.Load() {
				window.SetAltScreen(enabled)
				if !enabled && window.NvimNavResetFunc != nil {
					window.NvimNavResetFunc()
				}
				if !enabled {
					window.pointerCapture.Store(false)
				}
			}
		},
		Title: func(title string) {
			if title != "" {
				window.SetTitle(title)
			}
		},
		// A daemon window's comes with the daemon's state instead, so an
		// older sync and this emulator never take turns setting it.
		ExplicitIconName: func(name string) {
			if !window.DaemonMode {
				window.SetIconName(name)
			}
		},
		ClipboardSet: func(_ string, content string) {
			if window.ClipboardSetFunc != nil {
				window.ClipboardSetFunc(content)
			}
		},
		// No ClipboardQuery: an OSC 52 query is answered with empty content,
		// as xterm answers by default. The answer is written to the pane's
		// input, so it must not carry text a program in the pane chose.
		Notify: func(title, body string) {
			if window.NotifyFunc != nil {
				window.NotifyFunc(title, body)
			}
		},
		Bell: func() {
			if window.BellFunc != nil {
				window.BellFunc()
			}
		},
		WorkingDirectory: func(cwd string) {
			if window.CwdFunc != nil {
				window.CwdFunc(cwd)
			}
		},
		PrivateOSC: func(cmd int, data []byte) {
			if cmd == dnd.Code {
				// The drag and drop protocol. Parsed here, where the body is
				// still valid; the chunks are joined by the app.
				if window.DnDFunc != nil {
					if dnd, ok := dnd.Parse(data); ok {
						window.DnDFunc(dnd)
					}
				}
				return
			}
			if cmd == pointerCaptureOSC {
				if on, ok := parsePointerCapture(data); ok {
					window.pointerCapture.Store(on)
				}
				return
			}
			if cmd != nvimNavigatorOSC {
				return
			}
			handleNvimNavigatorOSC(data, func(direction string) {
				if window.NvimNavFunc != nil {
					window.NvimNavFunc(direction)
				}
			}, func(active bool) {
				if window.NvimNavStateFunc != nil {
					window.NvimNavStateFunc(active)
				}
			})
		},
	})

	return window
}

// NewWindow creates a new terminal window with the specified properties.
// It spawns a shell process, sets up PTY communication, and initializes the virtual terminal.
//
// A failure returns a nil window and the reason. The reason used to be dropped
// on the floor, which is how a pane that never appeared came to leave nothing
// behind to look at; the daemon path has always returned this error, and a user
// who cannot open a pane is owed the same answer whichever path they are on.
//
// command, when given, becomes the pane's process in place of the shell: argv
// exec'd directly, no shell parsing anything. The launcher runs programs this
// way because bytes typed at a shell are re-parsed by whatever shell it is,
// and the window closes when the program exits, the same way it does when a
// shell does.
func NewWindow(id, title string, x, y, width, height, z int, exitChan chan string, ptyDataChan chan struct{}, scrollbackLines int, command ...string) (*Window, error) {
	return NewWindowIn("", id, title, x, y, width, height, z, exitChan, ptyDataChan, scrollbackLines, command...)
}

// NewWindowIn is NewWindow with the directory the process starts in. An empty
// dir, or one that is not a directory, keeps this process's own.
func NewWindowIn(dir, id, title string, x, y, width, height, z int, exitChan chan string, ptyDataChan chan struct{}, scrollbackLines int, command ...string) (*Window, error) {
	return NewWindowInCell(dir, id, title, x, y, width, height, z, exitChan, ptyDataChan, scrollbackLines, 0, 0, command...)
}

// NewWindowInCell is NewWindowIn with the host's cell in pixels, zero when it
// is not known. The pty is made with that cell's pixel size before the process
// starts, so the SetCellPixelDimensions that follows writes the size the pty
// already has. Born with the fallback cell instead, the pty changed in its
// pixels alone when the host's cell came, and the kernel sent the shell a
// SIGWINCH at the size it started with.
func NewWindowInCell(dir, id, title string, x, y, width, height, z int, exitChan chan string, ptyDataChan chan struct{}, scrollbackLines, cellWidth, cellHeight int, command ...string) (*Window, error) {
	if dir != "" && !ptyspawn.DirExists(dir) {
		dir = ""
	}
	window := newWindowBase(id, title, x, y, width, height, z, ptyDataChan, scrollbackLines)
	terminalWidth := max(width-2, 1)
	terminalHeight := max(height-2, 1)

	// Get cached terminal environment (detected once on first window creation)
	termType, colorTerm := getTerminalEnv()

	if debuglog.Enabled() {
		debugMsg := fmt.Sprintf("[%s] NewWindow TERM=%s COLORTERM=%s (envTERM=%s envCOLORTERM=%s)\n",
			time.Now().Format("15:04:05.000"), termType, colorTerm, os.Getenv("TERM"), os.Getenv("COLORTERM"))
		if f, err := debuglog.Open(debuglog.Path); err == nil {
			_, _ = f.WriteString(debugMsg)
			_ = f.Close()
		}
	}

	// The PTY and its process are created together by ptyspawn, which is also
	// where the kernel's transient refusal of the controlling terminal is
	// absorbed. This path used to allocate and start them here, with no retry,
	// so a refusal the daemon path shrugged off left a standalone pane with no
	// shell in it and nothing on screen to say why. See the ptyspawn package
	// comment.
	//
	// The command is rebuilt per attempt: an exec.Cmd that failed to start
	// cannot be started again.
	ptyInstance, cmd, err := ptyspawn.SpawnTTY(terminalWidth, terminalHeight, cellWidth, cellHeight, func(string) *exec.Cmd {
		// #nosec G204 - the command is the user's own shell or a program they chose
		var cmd *exec.Cmd
		shell, integration, login := "", false, false
		if len(command) > 0 {
			cmd = exec.Command(command[0], command[1:]...)
		} else {
			shell, integration, login = detectShell()
			cmd = exec.Command(shell)
		}
		cmd.Dir = dir
		cmd.Env = append(guestBaseEnv(),
			"TERM="+termType,
			"COLORTERM="+colorTerm,
			"TERM_PROGRAM="+guestTermProgram(command),             // Terminal identity guests can act on
			"TERM_PROGRAM_VERSION="+guestenv.TermProgramVersion(), // Version for compatibility checking
			envvars.WindowID+"="+id,
			guestKittyAnimation(), // whether a=f frame edits reach the host
		)
		// The shell starts with the prompt marks on, as a daemon pane's does.
		if integration {
			if args, env, ok := shellinteg.Setup(shell, cmd.Env); ok {
				cmd.Args = append(cmd.Args, args...)
				cmd.Env = env
			}
		}
		if login {
			shellinteg.Login(cmd)
		}
		return cmd
	}, debugLine)
	if err != nil {
		return nil, err
	}

	// Resize PTY after process starts to ensure size is properly set
	// Some PTY implementations require the process to be running before accepting resize.
	//
	// Through SetWinsize, with the pixels Spawn gave it: a bare Resize writes
	// zero pixels, and the next real announcement then changes the winsize
	// at the same cell size, which SIGWINCHes a shell that may still be
	// starting (#1205).
	_ = ptyspawn.SetWinsize(ptyInstance, terminalWidth, terminalHeight, terminalWidth*cellWidth, terminalHeight*cellHeight)
	// The PTY has this size now, so a Resize to it tells the guest nothing.
	// Unseeded, the first layout announced the size the pane was born at,
	// and tellGuest SIGWINCHes the shell on every announcement.
	window.SeedAnnouncedSize(terminalWidth, terminalHeight)

	_, cancel := context.WithCancel(context.Background())

	window.Pty = ptyInstance
	window.Cmd = cmd
	window.cancelFunc = cancel

	// Store shell's process group ID for later detection of foreground processes
	if cmd.Process != nil {
		if pgid, err := getPgid(cmd.Process.Pid); err == nil {
			window.ShellPgid = pgid
		}
	}

	// Publish the initial geometry before the PTY reader starts, so the
	// passthrough callbacks running on that goroutine always have a snapshot
	// to read instead of the live fields the update loop mutates.
	window.PublishGeometry()

	// Output reaches the renderer through the same coalescer a daemon pane
	// uses, so a flooding local pane asks for at most one frame per interval
	// instead of one per PTY read. Close closes outputDone, which stops it.
	// outputQ stays nil: that is what tells the daemon-only paths
	// (WriteOutputAsync, outputWriter, the drain and resize sentinels) that
	// this pane has no daemon stream.
	window.outputDone = make(chan struct{})
	window.coalesceWake = make(chan struct{}, 1)
	go window.renderCoalescer()

	window.handleIOOperations()

	window.enableTerminalFeatures()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("window %s goroutine panic: %v\n%s", window.ID, r, debug.Stack())
			}
		}()

		// Wait for process to exit using sync.Once to prevent race conditions
		// with Close() which may also wait for the process.
		window.waitForCmd()

		window.SetProcessExited(true)

		cancel()

		// Give a small delay to ensure final output is captured
		time.Sleep(config.ProcessWaitDelay)

		// Notify exit channel (ctx is already cancelled above, so don't
		// include ctx.Done: it would randomly win the select and drop
		// the exit notification, causing the window to stay open)
		select {
		case exitChan <- id:
		default:
			// Safe to drop only here: SetProcessExited above is already true,
			// so the maintenance tick's exit sweep closes this window even if
			// nobody ever reads the signal. A daemon-backed pane has no such
			// backstop, which is why its exits are queued instead (see
			// app.OS.queueWindowExit).
		}
	}()

	return window, nil
}

// NewDaemonWindow creates a new terminal window that uses a daemon-managed PTY.
// Unlike NewWindow, this doesn't spawn a local PTY. I/O is proxied through the daemon.
// The caller is responsible for subscribing to PTY output and handling I/O.
func NewDaemonWindow(id, title string, x, y, width, height, z int, ptyID string, ptyDataChan chan struct{}, scrollbackLines int) *Window {
	window := newWindowBase(id, title, x, y, width, height, z, ptyDataChan, scrollbackLines)
	window.PTYID = ptyID
	window.DaemonMode = true
	// Each item is one batch off the daemon stream, up to 256 KiB.
	// maxQueuedBytes bounds the bytes; the slots only bound the count. The
	// queue starts empty and grows with the backlog (output_queue.go).
	window.outputQ = newOutputQueue()
	window.outputDone = make(chan struct{})
	window.coalesceWake = make(chan struct{}, 1)

	// The goroutines start last, after the theme and callbacks are in place.
	// Start output writer goroutine to serialize writes
	go window.outputWriter()
	// Start render coalescer to prevent partial-frame flickering
	go window.renderCoalescer()

	return window
}

// GuestCursor reads the guest's cursor: its position and whether it is
// hidden. It also refreshes the Cached* cursor fields, the style and colour
// included, so a caller that needs them reads them there after this call.
//
// The I/O lock is taken only if it is free. A pane in an output burst holds
// the exclusive side almost continuously, and the frame that would wait for
// it carries the user's keystroke echo. When the lock is busy the cursor the
// last read saw is returned. During a synchronized update the same cache holds
// the cursor with the last complete content, rather than exposing the guest's
// intermediate drawing positions or styles. ok is false without a terminal.
func (w *Window) GuestCursor() (pos uv.Position, hidden, ok bool) {
	if w.Terminal == nil {
		return pos, false, false
	}
	if w.TryRLockIO() {
		if w.Terminal == nil {
			// Close nils Terminal while it holds the lock.
			w.RUnlockIO()
			return pos, false, false
		}
		if !w.Terminal.IsSyncActive() {
			w.CachedCursor = w.Terminal.CursorPosition()
			w.CachedCursorHidden = w.Terminal.IsCursorHidden()
			w.CachedCursorStyle, w.CachedCursorSteady = w.Terminal.CursorStyle()
			w.CachedCursorColor = w.Terminal.GuestCursorColor()
		}
		w.RUnlockIO()
	}
	return w.CachedCursor, w.CachedCursorHidden, true
}

// SetHasFocus records whether this pane has focus on a screen someone could be
// looking at. A local pane whose guest turns on focus reporting (DECSET 1004)
// is sent the focus-in report when this is true, as xterm sends the current
// state on the set. A daemon pane is answered by the daemon instead.
func (w *Window) SetHasFocus(focused bool) {
	w.hasFocus.Store(focused)
}

// SetHost records the machine the pane's process runs on.
func (w *Window) SetHost(host string) {
	w.Host = host
	w.hostElsewhere.Store(host != "")
}

// ProcessElsewhere reports whether the pane's process runs on another
// machine. It is safe from any goroutine.
func (w *Window) ProcessElsewhere() bool { return w.hostElsewhere.Load() }

// SearchQuery is the search text.
func (cm *CopyMode) SearchQuery() string { return cm.Search.String() }
