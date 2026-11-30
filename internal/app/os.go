// Package app provides the core TUIOS application logic and window management.
package app

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/dockengine"
	"github.com/Gaurav-Gosain/tuios/internal/scrollback"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/agentseen"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/debuglog"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/hooks"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/pastebuf"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/tape"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
	"github.com/Gaurav-Gosain/tuios/internal/textedit"
	"github.com/Gaurav-Gosain/tuios/internal/ui"
	"github.com/Gaurav-Gosain/tuios/pkg/applist"
	"github.com/google/uuid"
	"tuios.dev/swatch"
)

// Mode represents the current interaction mode of the application.
type Mode int

const (
	// WindowManagementMode allows window manipulation and navigation.
	WindowManagementMode Mode = iota
	// TerminalMode passes input directly to the focused terminal.
	TerminalMode
)

// ResizeCorner identifies which corner is being used for window resizing.
type ResizeCorner int

const (
	// TopLeft represents the top-left corner for resizing.
	TopLeft ResizeCorner = iota
	// TopRight represents the top-right corner for resizing.
	TopRight
	// BottomLeft represents the bottom-left corner for resizing.
	BottomLeft
	// BottomRight represents the bottom-right corner for resizing.
	BottomRight
)

// BorderResizeEdge names which single edge a pane-border drag moves. Unlike a
// corner resize, a border drag moves exactly one edge: a tiled pane's shared
// divider, or one side of a floating pane.
type BorderResizeEdge int

const (
	// BorderEdgeNone means no border-resize gesture is active.
	BorderEdgeNone BorderResizeEdge = iota
	// BorderEdgeLeft moves the window's left edge.
	BorderEdgeLeft
	// BorderEdgeRight moves the window's right edge.
	BorderEdgeRight
	// BorderEdgeTop moves the window's top edge.
	BorderEdgeTop
	// BorderEdgeBottom moves the window's bottom edge.
	BorderEdgeBottom
)

// SnapQuarter represents window snapping positions. The zones and the
// rectangles are internal/layout's, which the desktop app reads too.
type SnapQuarter = layout.Snap

const (
	// NoSnap indicates the window is not snapped.
	NoSnap = layout.NoSnap
	// SnapLeft snaps window to left half of screen.
	SnapLeft = layout.SnapLeft
	// SnapRight snaps window to right half of screen.
	SnapRight = layout.SnapRight
	// SnapTopLeft snaps window to top-left quarter.
	SnapTopLeft = layout.SnapTopLeft
	// SnapTopRight snaps window to top-right quarter.
	SnapTopRight = layout.SnapTopRight
	// SnapBottomLeft snaps window to bottom-left quarter.
	SnapBottomLeft = layout.SnapBottomLeft
	// SnapBottomRight snaps window to bottom-right quarter.
	SnapBottomRight = layout.SnapBottomRight
	// SnapFullScreen maximizes window to full screen.
	SnapFullScreen = layout.SnapFullScreen
	// Unsnap restores window to its previous position.
	Unsnap = layout.Unsnap
)

// WindowLayout stores a window's position and size for workspace persistence
type WindowLayout struct {
	WindowID string
	X        int
	Y        int
	Width    int
	Height   int
}

// OS represents the main application state and window manager.
// It manages all windows, workspaces, and user interactions.
type OS struct {
	// tml holds the TML surfaces this client draws. See tml.go.
	tml tmlClient

	// switchSeenPending is set by a session switch and consumed once the
	// message that caused it has been handled. See markSwitchSeen.
	switchSeenPending bool

	// ClientTitle is the title of the terminal this client runs in, set
	// through herdr's client.window_title.set. Empty sets none.
	ClientTitle string

	// FullZoom makes every zoom take the whole pane region, as zoom_size = 100
	// does, whatever the config says. A zoom of part of the screen is a camera
	// over the whole layout, which resizes the hidden panes' PTYs for every
	// client of the session. A renderer that draws the zoom itself (the GUI
	// bridge) sets it, so a zoom there resizes the zoomed pane alone.
	FullZoom bool

	// NoRail keeps this model from taking any columns for a rail, and from
	// reading or writing whether the session shows one. A renderer that draws
	// its own sidebar (the GUI bridge) sets it. A rail its terminal clients
	// show would take columns from panes the renderer draws whole, and a rail
	// this model hid would stay hidden for them.
	NoRail bool

	// OwnPaneBorders lays the panes out with shared borders on this client
	// only. Pane geometry is session state, and a terminal client with
	// shared_borders off gives each guest two columns and two rows less than
	// its rectangle. A renderer that draws its own frames (the GUI bridge)
	// sets it to give the guest the whole rectangle, and sends
	// SessionSharedBorders in its state, so the session keeps the setting it had.
	OwnPaneBorders bool

	// SessionSharedBorders is the session's shared borders setting while
	// OwnPaneBorders is on. It starts as this client's config says.
	SessionSharedBorders bool

	// frameRate drives the program's frame ticker from NormalFPS and finds the
	// display's rate for max_fps = "auto". See frame_rate.go.
	frameRate frameRate

	Dragging         bool
	Resizing         bool
	BorderResizing   bool // a pane-border drag is moving one edge
	BorderResizeEdge BorderResizeEdge
	// BorderResizeGrab is how far the dragged edge lies from the cell the
	// pointer pressed, along the axis it moves: a pane-border drag keeps the
	// edge that far from the pointer, so the pane does not jump on the press.
	BorderResizeGrab         int
	ResizeCorner             ResizeCorner
	PreResizeState           terminal.Window
	ResizeStartX             int
	ResizeStartY             int
	DragOffsetX              int
	DragOffsetY              int
	DragStartX               int // Track where drag started
	DragStartY               int // Track where drag started
	TiledX                   int // Original tiled position X
	TiledY                   int // Original tiled position Y
	TiledWidth               int // Original tiled width
	TiledHeight              int // Original tiled height
	DraggedWindowIndex       int // Index of window being dragged
	AutoScrollDir            int // -1 = up, 0 = none, 1 = down (for drag auto-scroll)
	AutoScrollActive         bool
	SelectionDragged         bool // the pointer moved during the current selection gesture
	ScrollbarDragging        bool
	ScrollbarDragWindowIndex int // -1 when not dragging
	// ScrollbarGrabOffset is the rows between the pointer and the thumb's first
	// row, fixed when the bar is grabbed so the thumb rides under the pointer
	// instead of jumping to it on every motion event.
	ScrollbarGrabOffset int
	Windows             []*terminal.Window
	FocusedWindow       int
	// PrevFocusedID is the window focus came from most recently, for the
	// last_pane toggle. A window ID, not an index: indices shift on close and
	// reorder.
	PrevFocusedID string
	// lastFocusedID is the window reconcilePrevFocus last saw focused. Focus
	// moves through FocusWindow, new panes, workspace switches, closes and
	// the daemon, so the previous pane is read off the landed focus once a
	// message, not written by every caller.
	lastFocusedID string
	Width         int
	Height        int
	Mode          Mode
	// mode is the choice beneath the borrows open now; see mode.go.
	mode modeState
	// terminalMu guards the m.Windows slice and the per-window dirty flags and
	// render caches against the UI goroutine's render pass. It does NOT guard
	// emulator cell data; that is Window.ioMu.
	//
	//   LOCK ORDER (global, whole process):
	//       app.OS.terminalMu  ->  Window.ioMu  ->  KittyPassthrough.mu / SixelPassthrough.mu
	//
	//   terminalMu is the outermost of the three. renderTerminal is the only
	//   place that holds terminalMu and a window's ioMu at once, and it takes
	//   them in that order. Nothing may take terminalMu while holding any
	//   window's ioMu.
	//
	//   NOT REENTRANT. The holders here (MarkAllDirty,
	//   MarkTerminalsWithNewContent, FlushPTYBuffersAfterResize,
	//   renderTerminal) must not call each other. In particular do not call
	//   MarkAllDirty from inside a renderTerminal locked region.
	//
	//   NEVER BLOCK WHILE HOLDING IT: it is taken on the UI goroutine every
	//   frame, so any block here is a visible stall.
	terminalMu sync.RWMutex
	LastMouseX int
	LastMouseY int
	// sessionView is where the last frame put the view of a session larger
	// than this client, and pointerInLayout says the mouse event being
	// handled was mapped through it. See pane_view.go.
	sessionView     sessionView
	pointerInLayout bool
	// pressInLayout says the button press now held was mapped to the layout
	// frame, so the drag and the release that follow it are too.
	pressInLayout bool
	// pressInLeftover says the button press now held landed on the leftover,
	// and pointerSwallowed that the mouse event being handled is one the
	// leftover takes. See MapPointer.
	pressInLeftover  bool
	pointerSwallowed bool
	// lastActivity is when the person last gave input at this client, and
	// wasLatest whether the daemon named the session's window_size policy
	// latest on the last message. activitySession is the session that was
	// for, and activitySince when this client moved into it. See
	// reportActivity.
	lastActivity    time.Time
	wasLatest       bool
	activitySession string
	activitySince   time.Time
	// viewMark is the last mark renderViewMark built. See viewMarkCache.
	viewMark viewMarkCache
	// leftoverRight and leftoverBottom are the last strips renderLeftover
	// built. See pane_leftover.go.
	leftoverRight, leftoverBottom leftoverCache
	// sessionClients is how many clients the daemon last said the session
	// has: from the attach reply, then from each join, leave and resize. It
	// is 0 from a daemon that does not say. The leftover is drawn only while
	// it is not 1: a client alone in its session sees a smaller session only
	// for the moment between its own resize and the daemon's answer.
	sessionClients int
	// pointerSeenX/Y is where the host last reported the pointer, whether or
	// not that motion reached Update. LastMouseX/Y is the position of the
	// last motion that did reach it, which is what the filter's "moved a
	// cell" tests are written against, so the two cannot be one field. See
	// NotePointerSeen.
	pointerSeenX    int
	pointerSeenY    int
	ShowHelp        bool
	InteractionMode bool              // True when actively dragging/resizing
	WindowExitChan  chan string       // Channel to signal window closure
	windowExits     windowExitQueue   // Overflow for exits WindowExitChan could not take
	PTYDataChan     chan struct{}     // Signaled by PTY readers when new output arrives (buffered 1, coalescing)
	StateSyncChan   chan StateSyncMsg // Channel for thread-safe state sync from callbacks
	ClientEventChan chan ClientEvent  // Channel for thread-safe client join/leave notifications
	// pluginCellsIn holds the newest push of the plugins' cells. A push
	// carries every cell, so only the newest matters, and a plugin that
	// changes its cells often must not crowd resizes, approvals and mail
	// out of ClientEventChan. See plugin_ui.go.
	pluginCellsIn chan session.PluginUIPayload
	// DaemonExitChan carries the two daemon events that end this client: the
	// session was destroyed, or the connection dropped. See daemon_exit.go.
	DaemonExitChan chan tea.Msg
	// daemonReconnect is the wait for a new daemon after the connection to
	// this machine's daemon was lost. See daemon_reconnect.go.
	daemonReconnect    *daemonReconnect
	daemonReconnectGen int
	// daemonWaiting is daemonReconnect != nil, for the panes' write funcs,
	// which run off the Update goroutine too: input typed while the client
	// waits is not sent to a connection that is gone.
	daemonWaiting atomic.Bool
	// restart is the restart dialog. See daemon_restart.go.
	restart daemonRestart
	// RestartExec is set with ExitRestarted: what the entry point runs to
	// bring the client back. RestartFailure is set with ExitRestartFailed.
	RestartExec    *RestartExec
	RestartFailure *RestartFailure
	// UpgradeExec is set with ExitUpgradeFollowed: the build a live upgrade
	// gave the daemon, for the entry point to run. followedUpgrade is
	// OSOptions.AfterUpgrade, upgradeAnnounced says its note is shown, and
	// followUpgrades is OSOptions.FollowUpgrades.
	// See upgrade_follow.go.
	UpgradeExec      *UpgradeExec
	followedUpgrade  string
	upgradeAnnounced bool
	followUpgrades   bool
	// calm is calm mode's runtime state. See calm.go.
	calm calmState
	// restartLater says the person put the version notice off for this run.
	restartLater bool
	// afterRestart is OSOptions.AfterRestart.
	afterRestart   bool
	Animations     []*ui.Animation // Active animations
	CPUHistory     []float64       // CPU usage history for graph
	LastCPUUpdate  time.Time       // Last time CPU was updated
	RAMUsage       float64         // Cached RAM usage percentage
	LastRAMUpdate  time.Time       // Last time RAM was updated
	cpuLast        cpuTicks        // previous CPU reading, the baseline for the next sample
	cpuHasLast     bool            // cpuLast holds a reading
	cpuUnavailable bool            // the last CPU reading failed; the meter shows n/a
	ramUnavailable bool            // the last RAM reading failed; the meter shows n/a
	AutoTiling     bool            // Automatic tiling mode enabled
	MasterRatio    float64         // Master window width ratio for tiling (0.1-0.9)
	// TouchClient marks a session whose pointer is a finger. It is per session
	// rather than a config global because one server holds several at once and
	// a phone attaching must not change what the desktop beside it can hit.
	TouchClient bool
	// BrowserPaste says which keys make this session's browser paste. See
	// OSOptions.BrowserPaste.
	BrowserPaste BrowserPasteKeys

	// RemoteClient marks a client process that is not on the user's machine.
	// See OSOptions.RemoteClient.
	RemoteClient bool

	// Settings is this session's appearance and behaviour, copied from the
	// process seed when the session was built and thereafter its own.
	//
	// A value, not a pointer, so a read is a field offset and an OS built as a
	// struct literal is never nil. It is written only on the Bubble Tea
	// goroutine: the settings page edits it live through setConfigFromRegistry,
	// and a config reload replaces it wholesale. Background goroutines that
	// need a setting are handed the value they need when they are started, not
	// a pointer to this.
	//
	// This is the thing that stops one client's settings page reaching another
	// client's frame. See config.Settings.
	Settings config.Settings

	// Caps is the terminal this session draws to, as it described itself when
	// the connection was made. It is per session rather than a package global
	// because one server process holds several sessions at once: an SSH client
	// in kitty and one in xterm are two different terminals, and the graphics
	// each gets must be decided from its own.
	//
	// Immutable after NewOS. Never nil: NewOS falls back to the process host
	// when the caller has nothing better, and a hand-built OS literal in a test
	// gets the same fallback through Caps() below.
	Caps *HostCapabilities

	// Capture is capture mode: the window pick, the region drag and the
	// full-screen grab. Zero when the mode is off.
	Capture captureState

	// ShotPreview is the panel that opens after a capture. Zero when closed,
	// and never read by tickNeedsWork: it is a static panel.
	ShotPreview screenshotPreview

	// captureHits are the window rectangles capture mode drew a highlight
	// around this frame, so the click handler reads what was drawn instead of
	// recomputing a layout. Reused between frames, never reallocated.
	captureHits []captureHit

	// shotImagePlaced records that the preview's kitty placement is on the
	// host, so closing the panel takes it down again. shotImageSent records
	// that the picture itself is resident, so a panel that only moved costs a
	// placement and not another upload. shotPlacement is what was last drawn,
	// so an unchanged frame emits nothing at all.
	shotImagePlaced bool
	shotImageSent   bool
	shotPlacement   screenshotPlacementState

	// shotCaptures counts the captures this client has taken. It is what
	// names the picture the host holds, because the host holds one picture
	// under the preview's image id and the only question that matters is
	// whether that picture is this capture's. The file name cannot answer it:
	// two captures in one second share a name.
	shotCaptures int

	// shotDiscarded holds the serials of captures the user dismissed before
	// their file was written. The result that arrives afterwards removes its
	// own file and says nothing. Nil when nothing is pending, which is almost
	// always, so it costs an idle frame nothing.
	shotDiscarded []int

	// BSP tiling state
	WorkspaceTrees      map[int]*layout.BSPTree // BSP tree per workspace
	PreselectionDir     layout.PreselectionDir  // Pending preselection direction (0 = none)
	TilingScheme        layout.AutoScheme       // Default auto-insertion scheme
	SplitTargetWindowID string                  // Window ID to split (set before AddWindow for splits)
	// pendingSplitDir/pendingSplitTarget carry a forced-direction split (ctrl+b |
	// / -) across the daemon round trip. The daemon owns window creation, so the
	// new pane is not built locally; it arrives later through a state sync. These
	// remember which side of which pane the split was meant for so the sync path
	// can honor the direction instead of falling back to the spiral scheme.
	pendingSplitDir    layout.PreselectionDir
	pendingSplitTarget string
	WindowToBSPID      map[string]int // Maps window UUID to stable BSP integer ID
	BSPIDToWindowID    map[int]string // Reverse of WindowToBSPID: BSP integer ID to window UUID (speed-up for GetWindowByIntID)
	NextBSPWindowID    int            // Next BSP window ID to assign (starts at 1)
	RenameKind         RenameKind     // What the open rename editor targets (RenameNone when closed)
	rename             textedit.Line  // the rename editor's text and caret
	RenameTargetID     string         // Window the rename in flight applies to
	// renameMachine is the machine of a session rename on a machine other
	// than the attached one, and renameSeed the name it opened with. Both are
	// empty for every other rename.
	renameMachine, renameSeed string
	renameHit                 overlay.Rect // Where the dialog was drawn, in screen cells
	renameClearHit            overlay.Rect // Where its clear hint was drawn, in screen cells
	PrefixActive              bool         // True when prefix key was pressed (tmux-style)
	// SubMenu is the leader sub-menu open now (leader, then w, m, t, D, T, L
	// or the tuios menu key), SubMenuNone when none is.
	SubMenu        SubMenu
	LastPrefixTime time.Time // Time when prefix was activated
	// LockHeld is true while lock mode keeps a menu open after a repeatable
	// action, until esc. See lock_mode.go.
	LockHeld bool
	// nest is true while nest mode gives the focused pane every key, the
	// leader too. See nest_mode.go.
	nest bool
	// windowModeNoted is set once the client has said that window mode is
	// off. See window_mode_off.go.
	windowModeNoted bool
	// keyModes are the key modes that are on, the top one last. See
	// key_modes.go.
	keyModes               []string
	HelpScrollOffset       int                           // Scroll offset for help menu
	HelpCategory           int                           // Current help category index (for left/right navigation)
	HelpSearchMode         bool                          // True when help search is active
	helpSearch             textedit.Line                 // the help search line, with its caret
	CurrentWorkspace       int                           // Current active workspace (1-9)
	NumWorkspaces          int                           // Total number of workspaces
	WorkspaceFocus         map[int]int                   // Remembers focused window per workspace
	FocusHistory           map[int][]string              // Newest-first focus history per workspace
	WorkspaceLayouts       map[int][]WindowLayout        // Stores custom layouts per workspace
	WorkspaceHasCustom     map[int]bool                  // Tracks if workspace has custom layout
	WorkspaceMasterRatio   map[int]float64               // Stores master ratio per workspace
	WorkspaceStackRatio    map[int]float64               // Stack ratio per workspace, the only copy (see setWorkspaceStackRatio)
	WorkspaceMasterSplits  map[int]layout.MasterSplits   // Every other master-stack split per workspace, the only copy (see SyncMasterStackFromGeometry)
	WorkspaceLayoutMode    map[int]string                // Layout mode chosen per workspace; no entry follows the session's
	sessionLayoutMode      string                        // The mode the session was created with, the fallback for a workspace the state did not count
	ShowLogs               bool                          // True when showing log overlay
	LogMessages            []LogMessage                  // Store log messages
	logList                listnav.State                 // the log viewer's cursor and its first drawn row
	msgView                messageViewState              // the message view, see message_view.go
	recentMessages         []messageEntry                // the newest messages the dock showed, for prefix+N
	notifHoverAt           time.Time                     // when the pointer came onto the message block; zero when it is not on it
	notifHoldSpent         bool                          // the hold ended with the pointer still on the block; it starts again only after the pointer leaves
	wrapCache              [wrapCacheSize]wrapCacheEntry // wrapped message texts, see wrapCached
	wrapCacheNext          int                           // the slot wrapCached fills next
	Notifications          []Notification                // Active notifications
	notifHit               notifHitZones                 // where the message block was drawn last frame
	dockWorkspaceHits      []dockWorkspaceHit            // where the dock's workspace pills were drawn last frame
	dockWorkspaceArrowHits []dockWorkspaceArrowHit       // where the strip's overflow arrows were drawn last frame
	dockStrip              dockStripMemo                 // the last workspace strip drawn and its key
	dockWorkspaceScroll    int                           // index of the first workspace pill the strip draws
	dockWorkspaceScrollFor int                           // the workspace that offset was last pulled into view for
	dockWorkspaceScrollAt  int                           // the viewport width it was pulled into view at
	dockWorkspaceDrag      dockWorkspaceDragState        // the click-or-drag gesture on a workspace pill
	dockItemHits           []dockItemHit                 // where the dock's minimized entries were drawn last frame
	dockOverflowHit        dockOverflowHit               // where the entries' overflow marker was drawn last frame
	dockSessionHits        []dockSessionHit              // where the dock's session controls were drawn last frame
	notifDrawn             notifDrawn                    // what the last frame showed of the live message
	dockSessionHover       DockSessionAction             // which session control the pointer is on, DockSessionNone for neither
	dockCustomHits         []dockCustomHit               // where the custom components were drawn last frame
	welcomeAsk             bool                          // the first start's welcome question waits for an answer; see welcome_choice.go
	welcomeHits            []welcomeChoiceHit            // where the welcome choices were drawn last frame
	dockButtonHover        int                           // the dock button under the pointer, plus one; 0 for none
	dockButtonsShown       int                           // how many dock buttons the last frame drew before the more button
	dockPlan               dockPlan                      // which components are on which side, in draw order
	diagramsTold           map[string]bool               // the diagram types the person heard need the sketch plugin, this session
	pluginCells            map[string]session.PluginCell // what plugins show on the dock, by name, nil until one does
	dockEngine             *dockengine.Engine            // refresh scheduler for the components that move on their own
	// RemoteCommandChan carries a verb the daemon routed to this client, for
	// the hosts that cannot Send into the program directly. See dock_remote.go.
	RemoteCommandChan chan RemoteCommandMsg
	// stateSyncsArrived counts the states QueueStateSync took, on the read
	// loop. stateSyncsApplied is the newest of them Update has taken,
	// heldRemote the routed commands that wait for one, and heldRemoteGen
	// names the timeout armed for them. See remote_after_sync.go.
	stateSyncsArrived atomic.Uint64
	stateSyncsApplied uint64
	heldRemote        []RemoteCommandMsg
	heldRemoteGen     uint64
	ClipboardContent  string // Store clipboard content from tea.ClipboardMsg
	ShowCacheStats    bool   // True when showing style cache statistics overlay
	// Quit menu state. The menu replaces the old yes/no quit dialog: a small
	// list overlay on the shared list-overlay grammar, registered in OverlayHits
	// as kind "quit" so hover, click and click-away routing come from the same
	// machinery as every other overlay. Items are built once per open (see
	// OpenQuitMenu) so the rows reflect the session state at that moment.
	ShowQuitMenu bool
	// quitList is the quit menu's cursor and window.
	quitList              listnav.State
	QuitMenuItems         []QuitMenuItem
	QuitMenuOtherSessions []string // non-current sessions at open time; [0] is the kill-and-go-next target
	// Close-session confirmation, the micro-dialog the dock's recessed control
	// and ctrl+b X both raise. Its rows are fixed, so only the selection is
	// state; what it says about the session is counted as it draws.
	// SessionCloseTarget is the session it was raised on, by identity, or "" for
	// the attached one: closing that quits this client, closing any other leaves
	// this client where it is.
	ShowSessionClose   bool
	SessionCloseTarget string
	// SessionCloseWorkspace turns the dialog into close_workspace's: it asks
	// about the panes of this workspace, not the session. 0 is the session.
	SessionCloseWorkspace int
	// SessionCloseWindow turns the dialog into a one-pane confirmation. It is
	// how a tuios://window/<id>/close link closes: the pane a program in
	// another pane named gets named back to the person holding the mouse
	// before anything dies. It holds the pane's ID, not its index, because
	// m.Windows can change while the dialog is open, and an index would then
	// name another pane. "" is no pane.
	SessionCloseWindow string

	// focusOnlyHidden is, per workspace, the panes the last focus-only press
	// minimized, by id. See focus_only.go.
	focusOnlyHidden map[int][]string
	// closeList is the close-session dialog's cursor.
	closeList listnav.State
	// SessionCloseWorktreeToll is what the delete-worktree row would take, read
	// by a round trip after the dialog opened. Nil, or Loaded false, is a toll
	// that has not landed yet, and the dialog says nothing about the worktree
	// until it has: a count it does not have is a count it must not invent.
	SessionCloseWorktreeToll *worktreeToll
	// pendingWorktreeKill makes the next SessionKilledMsg a silent one: the
	// worktree-deletion note is on screen and is the one record of where the
	// stashed changes went, so the kill's own "Killed session" note would
	// replace it with less news. Set only when KillOtherSession will actually
	// post, and read once, by the kill handler.
	pendingWorktreeKill bool
	// Pending resize tracking for debouncing PTY resize during mouse drag
	PendingResizes map[string][2]int // windowID -> [width, height] of pending PTY resize
	// pendingCopy is text a settled multi-click selection will put on the
	// clipboard, and selectionSeq names the gesture it belongs to. See
	// clipboard_copy.go for why the write waits.
	pendingCopy  string
	selectionSeq uint64
	// pastePending says a clipboard query is still waiting for the terminal's
	// answer, and pasteSeq names the query it belongs to. See clipboard_paste.go
	// for why an unanswered query has to time out.
	pastePending bool
	pasteSeq     uint64
	// pasteAskedAt is when the last clipboard query went out, zero when no
	// query waits for its answer. It outlives pastePending: the timeout only
	// says nothing came back yet, and a terminal that asks the user first
	// (Ghostty does) answers later. See ClaimPasteReply.
	pasteAskedAt time.Time
	// imagePaste holds the image paste's test seams. See image_paste.go.
	imagePaste imagePasteState
	// clipboardAsk is the pane clipboard write waiting for the user, and
	// clipboardApproved the one the user allowed and not yet sent. See
	// clipboard_osc52.go.
	clipboardAsks map[string]*clipboardAsk
	// clipboardCopyNotes is the dock message id each pane's "copied" line
	// has, so the line is updated in place.
	clipboardCopyNotes map[string]string
	clipboardAskSeq    uint64
	clipboardApproved  *string

	// Performance optimization caches
	cachedSeparator      string      // Cached dock separator, styled
	cachedSeparatorWidth int         // Width of cached separator
	cachedSeparatorChar  string      // Glyph the cached separator was built from
	cachedSeparatorColor color.Color // Rule colour the cached separator was styled in
	cachedViewContent    viewContent // Cached full View() output to skip rendering on idle ticks
	renderSkipped        bool        // True when frame-skip fired; View() returns cached content
	// screen writes this client's frames when it has one; screenSeq counts
	// the frames that changed a cell. See screen.go.
	screen    *termio.Screen
	screenSeq uint64
	// blank is the blank pane body a lone pane drawn from its emulator is
	// boxed around, kept for its size. See pane_cells.go.
	blank struct {
		s    string
		w, h int
	}
	// hold is the cells the direct pane last drew. See pane_cells.go.
	directHold paneHold
	// keepHostPictures says this host has kitty graphics and is not the browser
	// client, so a frame carries no ED 2. The render sets it and the frame writer reads it. See keepPicturesFrame.
	keepHostPictures atomic.Bool
	quietFrame       bool // The tick composes for the message block alone; see TickerMsg
	// tickStats records how the maintenance tick spent itself so the idle
	// benchmark and idle e2e can prove ticks stay cheap when nothing moves.
	tickStats tickStats
	// emulatorReleasedAt is when the maintenance tick last dropped the panes'
	// spare emulator buffers. See emulator_release.go.
	emulatorReleasedAt time.Time
	// emulatorReleasePending says a frame changed since the last release, so
	// the panes may hold buffers again. The release is armed only while it is
	// set, so an idle client releases once and then sleeps.
	emulatorReleasePending bool
	// frameBuffersReleaseDue says the next frame served from the cache drops
	// the canvas. See releaseFrameBuffers.
	frameBuffersReleaseDue bool
	// tick is the maintenance tick armed for the next job that is due. See
	// tick_deadline.go.
	tick tickTimer
	// screensaver is the idle animation. It deliberately adds nothing to the
	// maintenance tick: arming is one deferred timer and the running animation
	// drives its own frames. See screensaver.go.
	screensaver screensaverState
	// spotlight is the beam that lights one part of the screen and dims the
	// rest. Client-local appearance, like ShowKeys: nothing about it crosses
	// the wire and a peer sees its own screen unchanged. See spotlight.go.
	spotlight spotlightState
	// motion is the overlay fade-in, the scrim's shade and the working-row
	// shimmer, with the clock that drives them. See motion.go.
	motion motionState

	// shake is the pointer gesture that toggles the beam, when the person
	// turned it on. Fixed size, no timer, no tick: see shake.go.
	shake shakeState
	// celebration is a short confetti burst drawn over the composed frame. It
	// schedules frames only while particles are alive. See celebrate.go.
	celebration celebrationState
	// themeFx is the running theme transition, if any. See
	// theme_transition.go.
	themeFx themeTransition
	// wsSlide is the running workspace slide, if any. See
	// workspace_slide.go.
	wsSlide workspaceSlide
	// arriving is set while a workspace switch lays out the workspace it
	// lands on. See animateWindow.
	arriving bool
	// lastInteractionRender is when a motion event last produced a frame.
	// Motion events arrive faster than a frame can be composed, so this
	// bounds how often they are allowed to redraw.
	lastInteractionRender time.Time
	// frameWritten is when the renderer last finished writing a frame. See
	// motionBudgetFrom.
	frameWritten frameWrittenClock
	// pointerMotionPending is set when a motion event dropped its frame to the
	// frame budget. It is the term that flushes that position: hover and the
	// mouse-anchored beam have no tick of their own. False whenever the pointer
	// is at rest, which is what keeps the idle tick idle. See update.go.
	pointerMotionPending bool
	// viewportResizing is set while terminal sizes are still arriving. A retile
	// it drives places panes directly instead of easing them into position, and
	// resizes them visually only, exactly as a mouse resize drag does: a resize
	// is not a transition to be animated, and telling every PTY and backend
	// about a size the user is still choosing is the single most expensive thing
	// in the path.
	viewportResizing bool
	// viewportResizeGen counts terminal resizes so a settle armed by an earlier
	// one can be recognised as stale and ignored.
	viewportResizeGen uint64
	// viewportResizeAt is when the last terminal size arrived, and
	// lastPointerAt when the last mouse event did. They are what make the two
	// deferrals above expire on their own: see resizeDeferralActive. A flag that
	// is only ever cleared by a message arriving is a flag that stays set
	// forever the one time that message does not arrive, and there is no way to
	// guarantee it does: a panic recovered in Update drops the command that
	// would have armed the settle, and a mouse release is lost whenever the
	// pointer leaves the surface the events come from.
	viewportResizeAt time.Time
	lastPointerAt    time.Time

	// wheelAxis is the axis the scroll gesture in progress is on, so a
	// trackpad's sideways drift can be told from a scroll the user meant. See
	// wheel_axis.go.
	wheelAxis wheelAxis

	// zenHidden records the zen-mode border visibility of the last composed
	// frame, so the idle tick can detect the mouse-mode timeout crossing and
	// force a repaint (borders must reappear or melt away exactly once).
	zenHidden bool
	// pointerDown tracks whether a mouse button is held, so a gesture cannot
	// outlive the button that started it even when no further event arrives.
	pointerDown bool
	// announceGestureHeld is whether the pointer gesture's announcement hold is
	// open. See announce_batch.go: while it is, no pane is told a size, so the
	// sizes a drag passes through never reach a guest as a SIGWINCH.
	announceGestureHeld bool
	// pendingBSPSync is set when a resize motion changed window geometry and the
	// BSP tree's ratios have not been re-derived from it yet. The sync exists so
	// the shared-borders separator overlay follows the drag, so it only has to
	// run on frames that are actually composed; it is whole-tree work and running
	// it per motion event makes the drag cost scale with window count.
	pendingBSPSync bool
	// bspResizeScratch holds the layout rebuilt on each resize step. It is
	// reused so a mouse drag does not allocate a map per motion event.
	bspResizeScratch map[int]layout.Rect
	renderCanvas     *frameCanvas // Reused across frames; resized on change, cleared per frame
	canvasIsFrame    bool         // renderCanvas holds the last frame drawn, which the fast path and the saver do not leave
	// separatorMemo is the last divider overlay and the inputs it was drawn
	// from. See renderSeparatorOverlay.
	separatorMemo separatorMemo
	// layerCells is each identified layer's string parsed to cells, kept across
	// frames so an unchanged layer is copied rather than parsed. See compose.go.
	layerCells map[string]*cellLayer
	composeGen uint64
	// keepLayerCells skips dropping the cells of layers a compose did not
	// draw. The workspace slide's snapshot composes the panes alone, and the
	// rail's and the dock's cells are still wanted on the next frame.
	keepLayerCells bool
	composeScratch []composedLayer
	// kept is what the canvas was drawn from, for a frame that keeps it, and
	// canvasKept says the last frame kept it. frameRows marks the rows composes changed since the screen was last
	// handed a frame, and frameRowsAll says any row may have. See compose.go.
	kept         keptCanvas
	canvasKept   bool
	frameRows    []bool
	frameRowsAll bool
	// railFit is the rail's row budget scratch, reused by every row the rail
	// draws. See railScratch.
	railFit railScratch
	// groundCache is each surface's resolved background and the setting and
	// theme it was resolved from. paneContentRects is each pane layer's
	// content rectangle on this frame, in screen cells, filled only while the
	// pane or chrome background is on. See background.go.
	groundCache      [surfaceCount]groundMemo
	paneContentRects map[string]image.Rectangle
	// host is what this client's terminal said about its own colours, and
	// paneReport the answer panes are given from it. See host_colors.go.
	host       hostColors
	paneReport paneReportMemo
	// paneReportSent is the answer panes were last given, held while a theme
	// is only previewed. See reportedToPanes in background.go.
	paneReportSent    paneReport
	paneReportSentSet bool
	// hostPixel is the state of SGR-pixel mouse reports from this client's
	// terminal. See host_pixel_mouse.go.
	hostPixel hostPixelMouse
	// splitMouse holds a pixel report the input decoder split at a minus
	// sign while the rest of it arrives. See host_mouse_split.go.
	splitMouse splitMouseReport
	// conptyNUL holds a Ctrl+Space that may be the phantom ConPTY puts before
	// a shifted character on Windows. See conpty_shift_nul.go.
	conptyNUL heldNUL
	// hostPS is whether this client's terminal takes OSC 7501 reports and
	// what was last sent to it. See host_program_status.go.
	hostPS hostProgramStatus
	// hostResume is what this client reported to its terminal with OSC 7577.
	// See host_program_resume.go.
	hostResume hostResume
	// fastPaint is the buffer the fullscreen fast path paints its frame into
	// while a background it draws is on. See background_fast.go.
	fastPaint fastPainter
	// scrollbarRects is where each pane's scrollbar was drawn on the last frame,
	// keyed by window ID. Recorded by the renderer, read by input.
	scrollbarRects map[string]ScrollbarRect
	// windowButtonRects is where each window's title-bar controls were drawn,
	// keyed by window ID. Recorded by the renderer, read by input. Unlike the
	// scrollbar's it is not cleared per frame: a window composed from its cached
	// layer still has its controls on screen. See pruneWindowButtonRects.
	windowButtonRects map[string][]WindowButtonRect
	// windowButtonHover is the window whose controls the pointer is on, empty
	// for none. The dots style reveals its symbols on it.
	windowButtonHover string
	// linkHover is the run of pane cells the pointer is on, and linkHoverOn
	// whether there is one. Gesture-scoped runtime state, resolved from arriving
	// motion and never from a frame. The render loop reads it to underline the
	// run, the label reads it to name the target, and the click handler reads it
	// to decide what a press on pane content means. See link_pointer.go.
	linkHover   PaneLink
	linkHoverOn bool
	// Reused per-frame scratch for graphics placement refresh (avoids per-frame allocs)
	kittyPosMap     map[string]*WindowPositionInfo // Reused map for kitty placement refresh
	kittyPosBacking []WindowPositionInfo           // Backing storage for kittyPosMap values
	// kittyChrome is the rectangle of every chrome layer the last composed
	// frame drew above all panes: popovers, dialogs, the rail, the dock,
	// tooltips. A kitty image is painted by the host over the finished frame,
	// so it is cut around these. Reused across frames.
	kittyChrome []cellRect
	// Scrollback lengths snapshotted before a placement refresh takes the
	// passthrough lock. The refresh callbacks run under kp.mu/sp.mu and must
	// not take a window's ioMu there: the PTY reader holds ioMu while
	// Terminal.Write drives the kitty and sixel callbacks, which take
	// kp.mu/sp.mu, so reading ioMu under kp.mu/sp.mu closes a lock cycle.
	placementScrollbackLen map[string]int
	// SSH mode fields
	SSHSession SSHConn // SSH session reference (nil in local mode)
	// configReloads is this session's subscription to the config file, and
	// stopConfigWatch ends it. See config_watch.go.
	configReloads   <-chan tea.Msg
	themeReloads    <-chan ThemeFilesReloadedMsg
	stopConfigWatch func()
	// omarchyChanges is this session's subscription to the Omarchy theme,
	// and stopOmarchyFollow ends it. See omarchy_follow.go.
	omarchyChanges    <-chan swatch.Palette
	stopOmarchyFollow func()
	// Client is where the person looking at this screen is sitting. The
	// booleans around it are what it implies, kept because they are what the
	// code reads and what the tests set. See ClientKind.
	Client    ClientKind
	IsSSHMode bool // True when running over SSH
	// SSHIsLoopback is true when an SSH session arrived over loopback (the
	// same machine). The human is at this box, so the native clipboard is
	// theirs and the local fallback is safe; a remote SSH peer is not.
	SSHIsLoopback bool
	// Daemon mode fields
	IsDaemonSession bool               // True when running as part of a persistent daemon session
	DaemonClient    *session.TUIClient // Client for daemon communication (nil in local mode)
	SessionName     string             // Name of the daemon session (if attached)
	// lastWorkspace and lastSession are where this client was before the
	// current workspace and session, for last_workspace and last_session.
	lastWorkspace int
	lastSession   lastSession
	// focusEnterPending says a select_window key went to the daemon and the
	// focus it moves enters terminal mode when its push lands. See
	// daemon_actions.go.
	focusEnterPending bool
	// colsSeen keys the scrolling columns of each workspace as the session
	// was last known to hold them. See scroll_columns_sync.go.
	colsSeen map[int]string
	// intentSent says the input being handled sent a daemon action, so the
	// push after it is skipped. See TakeIntentSent.
	intentSent bool
	// shownOn is the session this client last showed on each machine, by
	// machine name, for next_host and prev_host. See host_cycle.go.
	shownOn map[string]string
	// AttachedHost is the host DaemonClient reaches its daemon through, or ""
	// for the daemon on this machine. See SwitchToHostSession.
	AttachedHost string
	// hostReturn is the session on this machine to come back to if the link
	// to AttachedHost drops and cannot be got back, or "" when the client
	// started on the host.
	hostReturn string
	// sessionSwitchHook, when set, replaces the connection work of
	// switchSession. Tests set it to see which machine and name a surface
	// asked for without a daemon on either end. Nil in production.
	sessionSwitchHook func(host, name string) error
	// hostReconnect is the attempt to get a dropped link back, nil when there
	// is nothing to get back. See host_reconnect.go.
	hostReconnect *hostReconnect
	// hostReconnectGen numbers those attempts, so a dial that finishes after
	// the user has moved on is discarded rather than applied.
	hostReconnectGen int
	// hostReconnectReason is the sentence the exit notice shows when the
	// client gave up on a link and had nowhere on this machine to return to.
	hostReconnectReason string
	// foreignTickGen is the generation of the listing poll timer now armed, and
	// foreignSessionReplan asks Update to arm a new one. See
	// foreignSessionReplanCmd.
	foreignTickGen       uint64
	foreignSessionReplan bool

	// SessionDisplayName and SessionAccent are the attached session's
	// daemon-owned label and accent slot, both empty when unset. They are
	// labels only: SessionName stays the identity every keyed map, every
	// switch and the daemon's own addressing use.
	SessionDisplayName string
	SessionAccent      string
	// SessionNote is the attached session's return note, daemon-owned like
	// the label. noteAnnouncedFor is the session whose note the dock last
	// showed on arrival, so the note is shown once per attach or switch and
	// not again when it changes while you stay. paneNotes are the attached
	// session's pane notes by window id, only the panes that have one.
	SessionNote      string
	noteAnnouncedFor string
	paneNotes        map[string]string
	// sessionColors is the automatic colour each session was arbitrated onto for
	// the surface currently being drawn, settled once per render by
	// refreshSessionColors. Derived state, never persisted and never synced: it
	// is a pure function of the session names on screen, so every client
	// computes the same map without saying anything to anyone.
	sessionColors map[string]Accent
	// sessionPoolCache remembers the theme's tell-apart hues and the key they
	// were built from, so a render asking per row does not re-lift the
	// palette each time.
	sessionPoolCache []sessionHue
	sessionPoolKey   sessionPoolKey
	// SessionRestored is the attached session's daemon-owned restored mark. The
	// daemon clears it on attach, so it is normally false here; it is carried
	// anyway so the attached row reads from the same field every other row does.
	// Distinct from RestoredFromState below, which is this client's own
	// bookkeeping about having applied a state snapshot.
	SessionRestored bool
	// SessionGlobal is the attached session's daemon-owned global mark, which
	// says it is meant to hold panes from more than one machine. Every other
	// session's arrives with the cached listing; this one comes down with the
	// session state, the same way SessionRestored does.
	SessionGlobal bool
	// SessionSpace is the space the attached session is filed under, empty for
	// none. It is daemon-owned and comes down with the session state, like
	// SessionGlobal; every other session's arrives with the cached listing.
	SessionSpace string
	// markStyleCache holds the selection, search and copy mode cursor styles
	// so they are built once rather than per matching cell per frame. See
	// marks() in render_terminal.go.
	markStyleCache *markStyles

	// machineSheet is the add-a-machine sheet while it is open, or nil, and
	// msCanvas the grid it is drawn on. See machine_sheet.go.
	machineSheet *machineSheet
	msCanvas     *ckCanvas

	// taskCapture is the task capture sheet, open or kept as the draft,
	// taskCaptureClosed says it is kept and not shown, and tcCanvas the
	// grid it is drawn on. tcFiling is a draft whose add-task call is out,
	// tcPending an open of the sheet held until its answer comes, tcPendingGen
	// counts the held opens, and tcOpenGen counts the openings, so a read for an earlier one is
	// dropped. See task_capture.go.
	taskCapture       *taskCapture
	taskCaptureClosed bool
	tcFiling          *taskCapture
	tcPending         *tcPendingOpen
	tcPendingGen      uint64
	tcOpenGen         uint64
	tcCanvas          *ckCanvas

	// copyFlash is the band of light crossing text that was just copied, or
	// nil. It is dropped the moment it has run its course, so an idle client
	// holds nothing. See copy_flash.go.
	copyFlash *copyFlash
	// copyFlashMore is the sweeps over the other panes of a multi copy mode
	// yank. They share copyFlash's clock and mean nothing while it is nil.
	copyFlashMore []copyFlash

	// MultiCopy is multi copy mode while it is on, or nil. See multicopy.go.
	MultiCopy *MultiCopy

	// hints is hints mode while it is open, or nil. See hints.go.
	hints *hintsState
	// paneLabels is the display_panes labels while they are up, or nil. See
	// pane_labels.go.
	paneLabels *paneLabelsState
	// dropZone is where the pane a drag holds would land if dropped where the
	// pointer last was, or nil outside a drag: the press, the release and a
	// lost release each clear it. See tiling_drop.go.
	dropZone *Drop
	// dropZoneShown is whether the highlight is drawn: the zone's delay has
	// run out, or there is none. dropZoneGen moves on whenever the zone
	// changes or is cleared, which cancels the delay armed for the last one.
	dropZoneShown bool
	dropZoneGen   uint64
	// dropZoneX/Y is the point dropZone was worked out at, in the layout
	// frame, so a retile can work it out again without a motion.
	dropZoneX, dropZoneY int
	// dropLook is the preview's colours and its memo of washed text colours,
	// kept across a drag's frames. See drop_zone_render.go.
	dropLook dropLook
	// fileDrag is a row of the rail's files section held by the pointer, on
	// its way to a pane. See file_drop.go.
	fileDrag fileDragState
	// sidebarPressCopy is ctrl or shift held at the last left press, which a
	// click on a files row reads to copy the path. See NoteSidebarPressCopy.
	sidebarPressCopy bool
	// dropLayout is the map the landing rectangle of an edge drop is laid out
	// into, kept so that working one out does not allocate a map each time.
	dropLayout map[int]layout.Rect

	// prefixRepeatUntil is when the prefix stops being armed after a
	// repeatable prefix command. Zero when nothing is armed. See
	// ArmPrefixRepeat.
	prefixRepeatUntil time.Time

	// SessionWorktree is the attached session's daemon-owned worktree record,
	// nil when its directory is not a linked git worktree. Every other
	// session's arrives with the cached listing; this one comes down with the
	// session state, so the rail reads the attached row from live state exactly
	// as it reads the rest of that row.
	SessionWorktree *session.WorktreeInfo
	// setupCard is the worktree setup card's state. See
	// worktree_setup_card.go.
	setupCard setupCardState
	// WorkspaceNames maps a workspace number to its daemon-owned label. An
	// unnamed workspace shows its number, so an absent entry is not a missing
	// label but the normal case.
	WorkspaceNames map[int]string
	// paneIconNames maps a daemon window's ID to the name its program gave
	// with OSC 1 (session.SessionState.IconNames). See paneIconName.
	paneIconNames map[string]string
	// pendingWorkspaceOrder is the order a drag of the dock's pills dropped
	// them in, shown until the daemon's renumber arrives, so the strip does
	// not snap back for the length of the round trip. See workspace_order.go.
	pendingWorkspaceOrder []int
	// workspaceTabKeys is the session's herdr tab keys as this client last
	// adopted them, which is what a renumber is read against. See
	// adoptWorkspaceRenumbering. workspaceTabKeysKnown is false until a state
	// has been adopted.
	workspaceTabKeys      map[int]int
	workspaceTabKeysKnown bool
	// workspaceMoveInFlight is set while a renumber this client asked for has
	// not come back in a state. See RenumberWorkspaces.
	workspaceMoveInFlight bool
	RestoredFromState     bool // True after RestoreFromState, cleared after first resize
	// DaemonStateVersion is the daemon state version this client last saw. It is
	// echoed back on every state sync so the daemon can tell a snapshot built
	// from its current state apart from one built before a mutation of its own.
	DaemonStateVersion int
	streamTap          StreamTap // See SetStreamTap; nil for every client but tuios gui-bridge
	// ReloadFilter, when set, sees a config read from disk before it is put
	// in force. tuios gui-bridge keeps its own chrome off with it: its
	// renderer draws the dock and the rail itself, and a reload would bring
	// them back above the panes for every client of the session.
	ReloadFilter func(*config.UserConfig) *config.UserConfig
	// SnapshotScrollback is how many history rows a pane's snapshot asks
	// the daemon for; 0 is the daemon's default, 1000. tuios gui-bridge sets
	// it to its renderer's own history, so a reopen shows as much as the
	// renderer keeps.
	SnapshotScrollback int
	SubscribedPTYs     map[string]bool // Tracks which PTY IDs are currently subscribed (for visibility optimization)
	// hostEndedTold is the windows whose pane on another machine ended that
	// this client has told the person about, so each is told once.
	hostEndedTold map[string]bool
	// hostKeysLostSeen is the last HostKeysLost this client saw for each
	// window on another machine, so it tells the person once for each loss
	// and says nothing of a loss from before it attached.
	hostKeysLostSeen map[string]int
	// RestoredStreamSeq is the stream position each pane's snapshot was taken
	// at, from the restore that precedes the subscribe on the attach path.
	RestoredStreamSeq map[string]int64
	// ExitReason records why the program stopped, for the caller to report and
	// to pick an exit status. Empty means the user quit or detached normally.
	// It is written only on the Bubble Tea goroutine, in Update.
	ExitReason ExitReason

	// detachFired makes the after-detach hook fire once per client, however
	// that client left. There are two arrivals now, a deliberate detach and a
	// connection that ended, and over SSH one client can reach both: leader-d
	// fires it and the middleware's Cleanup runs afterwards anyway. Atomic
	// because Cleanup runs after the program has exited, off the UI goroutine.
	detachFired atomic.Bool
	// focusReportedID is the pane this client last treated as focused for
	// DECSET 1004 focus reports. See reportFocusChange.
	focusReportedID string
	// QuitRequested records that the user deliberately quit this client, which
	// in a daemon session also kills the session. The daemon then announces the
	// session ending and the connection dropping, and both announcements can
	// arrive before the program finishes quitting. Without this flag those
	// announcements are indistinguishable from a session killed from elsewhere,
	// and a deliberate quit reports an error. Written only on the Bubble Tea
	// goroutine, like ExitReason.
	QuitRequested bool

	// stripSnapGen counts the wheel steps that moved the strip, so a snap
	// timer fires only for the last one, and stripSnapDir is the way the last
	// one went. See strip_snap.go.
	stripSnapGen uint64
	stripSnapDir int

	// clickReveal is a press that focused a pane, held until the button comes
	// up so the release can tell a click from the start of a drag. See
	// ArmClickReveal.
	clickReveal struct {
		armed bool
		x, y  int
	}

	// SidebarWidthPref is the expanded rail width this session asks for, or 0
	// to take the configured default. It is synced with the session's other
	// clients: the rail is chrome, and the panes' box is settled across every
	// client, so two clients disagreeing about the rail costs one of them a
	// blank band rather than moving anybody's panes.
	SidebarWidthPref int

	// SharedBorders and PaneGap are the layout arithmetic inside the panes' box:
	// whether tiled panes merge their border boxes into single dividers, and how
	// much empty ground the tiler keeps between neighbours. They are model state
	// rather than reads of the config globals because they are inputs to pane
	// geometry, and every input to pane geometry has to be identical across a
	// session's attached clients, because a PTY has exactly one size. Two clients whose
	// config files (or live settings) disagreed here computed different
	// rectangles for the same panes and dragged the shared PTYs back and forth
	// between the two answers on every push.
	//
	// Seeded from this client's config, then settled across the session by state
	// sync (session.PaneGeometryState). Purely visual appearance (theme,
	// colours, border style, title position, dimming) deliberately stays
	// per-client and configurable; these two are synced only because they move
	// rectangles.
	SharedBorders bool
	PaneGap       int
	// ScrollColumnWidth is a column's width in the scrolling layout, as a
	// percent of the screen, before anything resizes it. Session state for the
	// same reason the two above are: it is what every column's cell width is
	// computed from, so two clients holding different values would hand the same
	// pane two different widths.
	ScrollColumnWidth int
	// lastConfigSharedBorders and lastConfigPaneGap are the config globals as
	// this OS last saw them, so adoptConfigPaneGeometry can tell a config-side
	// change (adopt it) from a session-side one (leave the config alone). See
	// adoptConfigPaneGeometry.
	lastConfigSharedBorders bool
	lastConfigPaneGap       int
	lastConfigScrollWidth   int
	// WorkspaceMasterLayout is each workspace's master-stack shape, for the
	// workspaces somebody changed at run time. See master_layout.go.
	WorkspaceMasterLayout map[int]session.MasterLayoutState
	// masterSeeded marks the workspaces this client has offered its configured
	// shape to the session for. See seedMasterLayout.
	masterSeeded map[int]bool
	// sidebarSeeded records that this client has offered its configured
	// sidebar visibility to the session it is attached to. See seedSidebar.
	sidebarSeeded bool
	// sidebarSession is the session's sidebar visibility as this client last
	// adopted it, or empty when the session has none or the daemon does not
	// keep it. See adoptSidebarVisibility.
	sidebarSession string
	// chromeSeen is the chrome this client drew around the panes, and the
	// size it drew it on, as of the end of the last Update. See settleChrome.
	chromeSeen struct {
		reserve       session.LayoutReserve
		width, height int
	}
	// layoutGenApplied is the layout generation of the last session resize
	// this client laid its panes out for, and layoutGenPushed the one its
	// last push named. A session resize newer than the last push is pushed.
	// See session/layout_gen.go.
	layoutGenApplied, layoutGenPushed uint64
	// commandDriving is set while Update handles a message a command sent
	// this client (a routed run-command, or a key of send-keys or a tape),
	// and commandFocusMoved when such a message moved the focus and no push
	// has said so yet. A push made under either is marked FocusByCommand. A
	// key or click of the person's clears commandFocusMoved: the focus they
	// move is theirs.
	commandDriving, commandFocusMoved bool
	// focusGiven is the focus (focusKey) this client last pushed or was
	// given by a sync. A push that still shows it is marked FocusUnmoved.
	focusGiven    string
	focusGivenSet bool
	// tilingGiven is the tiling mode (tilingKey) this client last pushed or
	// was given by a sync. A push that still shows it is marked
	// TilingUnmoved.
	tilingGiven    string
	tilingGivenSet bool

	// lastConfigMaster is the configured master-stack shape as this OS last
	// saw it. See adoptConfigMasterLayout.
	lastConfigMaster session.MasterLayoutState

	// SessionReserve is the chrome reserve every client attached to this
	// session lays its panes out around: the largest any of them asks for, as
	// settled by the daemon. The panes' box is the render size less this, which
	// is what makes the box, and so every pane's size, identical on every
	// client. Zero outside a daemon session, where this client's own chrome is
	// the only chrome there is.
	SessionReserve session.LayoutReserve

	// Multi-client effective size (min of all clients in session)
	EffectiveWidth  int // Effective width for rendering (min of all clients, 0 = use terminal size)
	EffectiveHeight int // Effective height for rendering (min of all clients, 0 = use terminal size)

	// syncedFP fingerprints the state last accepted by the daemon from this
	// client, and syncedFPSet says whether there is one. See SyncStateToDaemon.
	syncedFP    uint64
	syncedFPSet bool
	// treeSeen keys, by workspace, the BSP tree the session was last known to
	// hold: the one this client last sent as an op or last took from the
	// daemon. See layout_tree_sync.go.
	treeSeen map[int]string
	// treeDerived keys, by workspace, a tree this client reworked while
	// applying a state, which it shows and does not send. See
	// layout_tree_sync.go.
	treeDerived map[int]string

	// daemonLayoutSeen is the newest SessionState.DaemonLayout this client
	// has applied: the last layout change the daemon made itself that this
	// client sent its rectangles for.
	daemonLayoutSeen int

	// applyingPeerSync is set while ApplyStateSync is folding a state that came
	// from somewhere else into this client. It is what makes a sync loop
	// impossible rather than unlikely: no push may leave this client while it is
	// set, so a layout this client worked out because it disagreed with the
	// arriving one cannot travel back out and provoke the same disagreement in
	// reverse. See SyncStateToDaemon and syncAnswerOwed.
	applyingPeerSync bool
	// syncAnswerOwed records that something inside the sync did have news for
	// the daemon: a window the daemon asked this client to place, and it
	// placed. That is an answer to a question, not an echo of a layout, so it is
	// sent once, after the sync has been applied and the guard is down.
	syncAnswerOwed bool
	// treeAnswerBase is the Version of the state being answered while the
	// trees owed after applying it are sent, and zero otherwise.
	// treeAnswerUser holds the workspaces whose tree the user had changed
	// before that state arrived. Every other tree sent then is this client's
	// reading of the state, and the daemon refuses it when a peer changed
	// that workspace's tree after the state. See LayoutTreePayload.BaseVersion.
	treeAnswerBase int
	treeAnswerUser map[int]bool
	// turnsWithinSync holds the panes whose finished turn a sync folded away
	// (see noteAgentTurnWithin), until the sync has adopted its focus. The
	// windows are updated before the focus, and a turn has to be judged by
	// the focus the same sync names.
	turnsWithinSync []*terminal.Window
	// daemonWindowIntent is set from the moment this client asks the daemon to
	// open or close a window until it learns what the daemon did. While it is
	// set this client does not know the session's window set, so the snapshot it
	// holds describes a session that no longer exists and must not be pushed.
	// See SyncStateToDaemon, AddWindow and DeleteWindow.
	daemonWindowIntent bool
	// windowIntentErr is why the last window request did not go out, read
	// once by addWindowInChecked.
	windowIntentErr error
	// heldNotice is a daemon notice about a window on its way, such as why a
	// split did not follow ssh. The sync that brings the window shows it
	// again after its own count note, which would hide it.
	heldNotice string
	// paneRequests is, by workspace, when this client asked the daemon for
	// the pane a switch to that empty workspace opens. A switch back to the
	// workspace before the pane arrives asks for nothing more. A sync that
	// shows a window there clears the entry, and an entry older than
	// paneRequestTimeout counts as gone. See openPaneOnEmptyWorkspace.
	paneRequests map[int]paneRequest
	// Keyboard enhancement support (Kitty protocol)
	KeyboardEnhancementsEnabled bool // True when terminal supports keyboard enhancements
	// quitting is set when the client has decided to end. See QuitCmd.
	quitting bool
	// lastKeyboardEnhancements is what the last frame asked the terminal for,
	// which a quitting client keeps asking for. See QuitCmd.
	lastKeyboardEnhancements tea.KeyboardEnhancements
	// KeyboardFlags is the flag set the host answered the enhancement query
	// with, so tuios knows what it actually got rather than what it asked for.
	// Zero means the terminal never answered, which is not the same as a refusal.
	KeyboardFlags int
	// hostGrantedAllKeys is set once the host has answered with report-all-keys
	// in effect. See AllKeysPending.
	hostGrantedAllKeys bool
	// paneKeysDown maps the code of each key press that went to a pane to that
	// pane's window ID, so its release goes to the same pane and the release
	// of a key tuios kept for itself goes nowhere. See NotePaneKeyDown.
	paneKeysDown map[rune]string
	// hostKey is the last key press as the host terminal sent it. See NoteHostKey.
	hostKey tea.KeyPressMsg
	// hold is the momentary window-management mode (see hold_mode.go).
	hold holdMode
	// optionAdviceShown keeps the macOS Option advice to once per run.
	optionAdviceShown bool
	// currentPointer is the last OSC 22 pointer shape written, to avoid
	// redundant writes. Per model, since each served client has its own host.
	currentPointer PointerShape
	// Keybind registry for user-configurable keybindings
	KeybindRegistry *config.KeybindRegistry
	// ConfigWarnings holds the problems found in the loaded config, reported to
	// the user once the TUI is up (see reportConfigWarnings).
	ConfigWarnings []string
	// ConfigNotices holds settings the file asks for that this client cannot
	// carry out, such as desktop notifications in a browser. The file is not
	// wrong, so they are logged and announced as notices, never counted as
	// config problems.
	ConfigNotices []string
	// ConfigReadOnly stops the settings page writing the config file. Set by
	// entrypoints that serve someone else's session; see OSOptions.
	ConfigReadOnly bool
	// ListKeys is the keys that move every list, from [keybindings.lists]. Nil
	// reads the defaults.
	ListKeys *listnav.Keymap
	// BrowserClient says the far end is a browser tab. See browser_client.go
	// for what that costs and what tuios says about it.
	BrowserClient bool
	// LearnMode is the guided tour in the browser build: nothing quits, and
	// what the demo cannot do says so. See learn_mode.go.
	LearnMode bool
	// learnSpawn is what the New agent sheet reads in Learn mode. See
	// learn_cockpit.go.
	learnSpawn func() LearnSpawnInfo
	// learnFans are the panes Learn mode starts as the attempts of a fan,
	// by window. See learn_cockpit.go.
	learnFans map[string]ckWorktree
	// OnAction, when set, hears the name of every action the dispatcher runs,
	// before it runs. The browser build reports it to the page, so a lesson
	// knows which binding a key reached. Nil everywhere else.
	OnAction func(action string)
	// OnNotification, when set, hears every message shown in the dock, with
	// its level. The browser build reports it to the page. Nil everywhere else.
	OnNotification func(message, level string)
	// LearnNotes, when set, replaces Learn mode's notes by their default
	// text. The notes talk about a browser tab; tuios tutor runs in a
	// terminal. An empty replacement shows no note.
	LearnNotes map[string]string
	// learn is what Learn mode reads in place of the disk and git: the fake
	// shell's files and repository. Nil everywhere else. See
	// SetLearnBackend.
	learn LearnBackend
	// configReadOnlyTold keeps the "this will not be saved" notice to once per
	// session, since it would otherwise fire on every keypress in the settings
	// page.
	configReadOnlyTold bool
	// settingsSaves runs the config writes in the order they were made. See
	// settings_save.go.
	settingsSaves *settingsSaveQueue
	// Showkeys overlay: a bottom-right, dock-aware keycast that shows the last
	// few keypresses as styled pills and expires them after a short timeout. It
	// renders purely from ShowKeys plus RecentKeys, gated on nothing else.
	ShowKeys bool // True when the showkeys overlay is enabled
	// overrides are this run's flags over the config file. See
	// OSOptions.Overrides.
	overrides  config.Overrides
	RecentKeys []KeyEvent // Ring buffer of recently pressed keys
	// crash is the recovered panic the crash overlay is showing, or nil.
	//
	// It is a snapshot and not a view: nothing in it points back into this
	// struct, so the overlay can be drawn when the rest of the model cannot be
	// trusted. See crash_overlay.go.
	crash *CrashReport
	// crashNotice is what the crash overlay says about the last key pressed on
	// it. The overlay carries its own because the dock, where a notification
	// normally lands, is drawn by the compositor and a render-path crash is the
	// compositor failing. See CopyCrashReport.
	crashNotice string
	// recentActions is the ring of keybind action names the crash report reads
	// for its closest honest answer to "what were you doing". Names only,
	// never keystrokes or text. See NoteAction.
	recentActions []string
	// Tape scripting support
	ScriptPlayer       *tape.Player          // script playback engine
	ScriptMode         bool                  // True when running a tape script
	ScriptPaused       bool                  // True when script playback is paused
	ScriptExecutor     *tape.CommandExecutor // executes tape commands
	ScriptSleepUntil   time.Time             // When to resume after a sleep command
	ScriptFinishedTime time.Time             // When the script finished (for auto-hide)
	// WaitUntilRegex playback state. When ScriptWaitRegex is non-nil, playback
	// blocks until the focused window's screen matches it or ScriptWaitDeadline
	// passes, whichever comes first.
	ScriptWaitRegex    *regexp.Regexp
	ScriptWaitDeadline time.Time
	// Pane-readiness gate. A tape command that creates a pane (Split, NewWindow,
	// SmartSplit) does not create it here: in a daemon session it asks the daemon
	// and the pane arrives later, on a state push. Until it does, the focused
	// window is still the old one, so the next Type would be typed into the pane
	// the tape just split away from. ScriptAwaitWindows is the window count
	// playback must see before it dispatches anything else, and
	// ScriptAwaitDeadline bounds the wait so a pane that never arrives stalls the
	// tape for a few seconds rather than forever.
	ScriptAwaitWindows  int
	ScriptAwaitDeadline time.Time
	// Tape manager UI
	ShowTapeManager   bool              // True when showing tape manager overlay
	TapeManager       *TapeManagerState // Tape manager state
	TapeRecorder      *tape.Recorder    // Tape recorder for recording sessions
	TapeRecordingName string            // Name of current recording
	// Menu is the declared menu open now (see config.MenuConfig), "" when none is.
	Menu string
	// menuOrigin is the overlay the open menu was opened from. See
	// MenuOrigin.
	menuOrigin MenuOrigin
	// MenuAction is an action a menu opened over an overlay hands back to
	// that overlay, for the one call of its key handler that follows
	// (internal/input/menus.go). It is set and cleared there only.
	MenuAction MenuHandback
	// MouseOff is set by toggle_mouse: the client stops asking the host for
	// mouse reports, so the host terminal selects text itself, as tmux's
	// mouse off does.
	MouseOff bool
	// MarkedPaneID is the pane mark_pane marked, for join_marked_*.
	MarkedPaneID string
	// ProcessingRemoteKeys is true while the client handles a key that
	// send-keys typed, and between the keys of a send-keys chain that is
	// still running. Every gate that asks "did the person press this" reads
	// it. A RemoteKeyMsg sets it for its own handler call, whatever other
	// chains do, and a key from the person's terminal clears it for its call.
	// Between messages it follows remoteKeyChains.
	ProcessingRemoteKeys bool
	// remoteKeyChains counts the send-keys chains started and not yet done.
	// Two send-keys can overlap, and the first one to end must not mark the
	// other one's keys as the person's.
	remoteKeyChains int
	// ScriptWait is the WaitFor playback is holding for, nil when none is.
	ScriptWait *scriptWait
	// ScriptFailure says where and why the last tape stopped, empty when it
	// ran to the end. It outlives script mode, so tuios tape play can exit
	// with it after the person quits.
	ScriptFailure string
	// scriptInFlight is true from the tick that hands a tape command to
	// Update until Update has run it, so the next command waits for the one
	// before it. Without it a tick could send the next command before a
	// NewWindow had armed the wait for its pane.
	scriptInFlight bool
	// scriptRequestID is the tuios tape exec waiting for this tape's result.
	scriptRequestID string
	// scriptRestoreAnimations is true when the running tape turned
	// animations off and has to turn them back on when it ends.
	scriptRestoreAnimations bool
	// scriptCmds are the commands the current tape command's actions and keys
	// returned, for Update to return. See queueScriptCmd.
	scriptCmds []tea.Cmd
	// Kitty Graphics Protocol passthrough for forwarding to host terminal
	KittyPassthrough *KittyPassthrough
	// lateAnimationOK says the host accepted the animation probe's valid
	// frame edit in a late answer. See kitty_late_probe.go.
	lateAnimationOK bool
	// Sixel Graphics passthrough for forwarding to host terminal
	SixelPassthrough *SixelPassthrough
	// kittySymbols draws kitty images as glyphs on a host without
	// graphics; see kitty_symbols.go.
	kittySymbols    kittySymbols
	TextSizingState *TextSizingState
	// richSource holds the rich blocks shown as their source, by key, and
	// blocks the drawings of rich blocks, made again when blockGen moves.
	// See cockpit_blocks.go.
	richSource map[string]bool
	// richPicture holds the Mermaid blocks flipped from the default of
	// [agents] mermaid, mermaidPics their pictures, and mermaidCellsWait
	// says a laid out picture waits for its glyphs. See
	// cockpit_mermaid_pic.go.
	richPicture      map[string]bool
	mermaidPics      map[mermaidPicKey]*mermaidPic
	mermaidCellsWait bool
	blocks           map[ckBlockKey]*ckBlockDrawing
	blockGen         int
	blockView        int
	PostRenderWriter *PostRenderWriter
	// settleOwed holds the IDs of the settle probes read since the last
	// flush. See settle_probe.go.
	settleOwed []string
	// cursorPark keeps the host cursor hidden where tuios parks it for
	// input methods, nil when the writer has no frame hook. See
	// cursor_park.go.
	cursorPark *cursorPark
	// Hooks manager for shell-command hooks
	HookManager *hooks.Manager
	// PendingClipboardSet receives clipboard content from guest apps via OSC 52.
	// The bubbletea Update loop reads this and calls tea.SetClipboard().
	PendingClipboardSet chan ClipboardSetMsg
	// PendingSessionCreate receives the outcome of a detached-session creation,
	// which is a daemon round trip and must not run on the Update goroutine: it
	// contends with the background session poll for the client's round-trip lock,
	// and blocking here stops input, rendering and socket draining.
	PendingSessionCreate chan SessionCreatedMsg
	// PendingSessionKill receives the outcome of killing another session, which
	// waits for the daemon's post-kill listing and so cannot run on the Update
	// goroutine either.
	PendingSessionKill chan SessionKilledMsg
	// PendingNotification receives guest desktop notifications and bells (OSC 9/777/99, BEL).
	// The notification callbacks fire on a window's PTY writer goroutine, so they cannot
	// touch OS notification state directly (the render goroutine reads m.Notifications).
	// The bubbletea Update loop drains this and calls ShowNotification, mirroring the
	// PendingClipboardSet path.
	PendingNotification chan NotificationMsg
	// fileWatch is the watch on the files section's folder. See
	// sidebar_files_watch.go.
	fileWatch fileWatcher
	// PendingCwdChange receives OSC 7 working-directory changes from windows'
	// PTY goroutines. The bubbletea Update loop drains it and, for the focused
	// window only, checks whether the new directory carries a .tuios.tape. This
	// is the detection half of the project-tape feature; it never executes
	// anything, it only stats, reads to hash, and surfaces a passive indicator.
	PendingCwdChange      chan CwdChangedMsg
	PendingNvimNavigation chan NvimNavigationMsg
	nvimNavigators        map[string]bool
	pendingNvimNavigation *pendingNvimNavigation
	// Drag and drop between panes over OSC 72. See dnd.go.
	dndIn    *dndInbox
	dndPanes map[string]*dndPane
	dndPress *dndPress
	dndDrag  *dndDrag
	dndHost  dndHostState
	// dndDropGen numbers the drops for their deadline ticks, and
	// dndDropArmed says this message armed one. See dndDropTimeout.
	dndDropGen   int
	dndDropArmed bool
	// tapeDetect holds the project-tape detection state (trust store, session
	// memory of handled directories, debounce bookkeeping, and the current
	// passive indicator). See tape_detect.go.
	tapeDetect tapeDetectState
	// ShowTapeReview is true when the project-tape review/trust dialog is open.
	// TapeReview holds its state (path, trust status, reviewed content, header).
	// See tape_review.go.
	ShowTapeReview bool
	TapeReview     *TapeReviewState
	// review is the review overlay: a pane's diff, its notes, and the
	// compare view of a fan. See review_overlay.go.
	review reviewState
	// reviewFar is the verb connection the review keeps to the attached
	// host's daemon, so a read or a note is one round trip over the link, not
	// a new stream. CloseReview closes it.
	reviewFar tmlFar
	// reviewLive is the live review's watch on the disk. See review_live.go.
	reviewLive reviewLive
	// filesGit is the Files view's git marks, and filesGitLive their watch.
	// See files_view_git.go.
	filesGit     filesGitState
	filesGitLive reviewLive
	// railGit is the rail files section's git marks, and railGitLive their
	// watch. See sidebar_files_git.go.
	railGit     railGitState
	railGitLive reviewLive
	// OverlayLeader is a leader pressed while an overlay owned the keyboard,
	// held for one key to see whether it starts the screenshot chord. Nil when
	// nothing is held. See routeOverlayScreenshot in internal/input.
	OverlayLeader *tea.KeyPressMsg
	// hostFocus is whether the host terminal has focus, from its focus
	// events. See host_focus.go.
	hostFocus hostFocusState
	// Scrollback browser overlay
	ShowScrollbackBrowser bool
	ScrollbackBrowser     *scrollback.Browser
	// Command palette overlay
	ShowCommandPalette  bool
	fileSearch          bool
	fileSearchGen       uint64
	fileSearchCancel    *atomic.Bool
	fileSearchScanning  bool
	fileSearchTruncated bool
	fileSearchErr       string
	// fileSearchView says the search was started from the Files view, so a
	// result goes there. See openFileSearchAt.
	fileSearchView bool
	// paletteList is the palette's filter, cursor and window. Its window
	// counts list rows, headings included. See list_picker.go.
	paletteList listnav.State
	// PaletteSessionItems holds the session/window entries built from the
	// session tree when the palette opens. Built once per open, not per frame:
	// BuildSessionTree does a blocking daemon round trip in daemon mode, and the
	// palette renders every frame it is on screen.
	PaletteSessionItems []CommandPaletteItem
	// PaletteItems is the merged list the filter and the renderer read. Merging
	// is cached because the renderer rebuilds the filtered list every frame, and
	// with a few thousand programs on $PATH rebuilding the merge that often is
	// the difference between a palette that costs nothing to leave open and one
	// that does not.
	PaletteItems []CommandPaletteItem
	// PaletteKeybindItems holds the one-row-per-action keybind entries, built
	// when the palette opens. They are reached only behind the "#" token (see
	// splitPaletteKeybinds): a few hundred rows in the palette's default list
	// would bury the twenty commands it is actually for.
	PaletteKeybindItems []CommandPaletteItem
	// PaletteSettingItems is one row per settings row, built when the palette
	// opens. See CommandPaletteItem.Setting.
	PaletteSettingItems []CommandPaletteItem
	// Launcher overlay: the programs a session can start, which is a separate
	// list from the palette's commands (see launcher.go for why).
	ShowLauncher bool
	// launcherList is the launcher's filter, cursor and window. See
	// list_picker.go.
	launcherList listnav.State
	// LauncherItems holds one row per known program, rebuilt when a scan lands
	// rather than per frame: with a few thousand programs on $PATH, rebuilding
	// per frame is the difference between an overlay that costs nothing to
	// leave open and one that does not.
	LauncherItems []LauncherItem
	// launcherScanned says a scan has landed, so an empty list is a scan that
	// found nothing rather than one still running.
	launcherScanned bool
	// LauncherOpenedAt is when the launcher last opened, which is when its
	// scan started: "Scanning for programs" waits for the loading delay.
	LauncherOpenedAt time.Time
	// loadingFrameAt is the latest loading frame armed (see loadingFrameCmd).
	loadingFrameAt time.Time
	// whichKeyCache is the which-key panel's last layout.
	whichKeyCache whichKeyCache
	// launcherIcons holds the decoded app icons and what is currently drawn on
	// the host. Nil until the launcher first needs one.
	launcherIcons *launcherIcons
	// replyPreview draws the images of a reply's draft, nil until one does.
	// See inbox_reply_preview.go.
	replyPreview *replyPreview
	// pastePreview is the card that shows an image just pasted as a path.
	// See paste_preview.go.
	pastePreview pastePreviewState

	// quickLook is the rail's preview of the file under the files cursor.
	// See quicklook.go.
	quickLook quickLookState
	// explorer is the Files view. See files_view.go.
	explorer explorerState
	// paths is what the disk said about the paths the pointer stopped on.
	// See path_links.go.
	paths pathCache
	// replyEditorDir is the private folder of the file $EDITOR has open for
	// a draft, removed when it closes. See inbox_reply_history.go.
	replyEditorDir string
	// scrollbackEditorDir is the private folder of the scrollback file the
	// editor has open, removed when it closes. See os_selection.go.
	scrollbackEditorDir string
	// launcherIconCells is where the last frame put each row's icon, in
	// panel-relative cells, for the flush that follows the frame.
	launcherIconCells []launcherIconPlacement
	// pathApps caches the $PATH scan across opens, refreshing only the
	// directories whose mtime moved.
	pathApps *applist.Cache
	// desktopApps caches the .desktop scan across opens, reparsing only the
	// files whose mtime moved. Nil on a platform that has no such thing.
	desktopApps *desktopCache
	// guestApps, when set, is the whole of what the launcher offers, in place
	// of $PATH and .desktop files. See OSOptions.GuestApps.
	guestApps []applist.Entry
	// launcherSource is the two caches merged into the one list the launcher
	// ranks, refreshed when a scan lands.
	launcherSource []applist.Entry
	// launchHistory ranks programs by how recently and often they were run.
	launchHistory *applist.Frecency
	// pendingSeeds holds command lines waiting for the daemon-created panes
	// they are to be typed into.
	pendingSeeds []pendingSeed
	// The agent mailbox overlay and the mirror behind it. See agent_mail.go.
	ShowAgentMail bool
	AgentMail     AgentMailState
	// draftMouse is a mouse press in the open draft (draft_mouse.go).
	draftMouse draftPress
	// The Inbox overlay and the mirror of the daemon's attention queue behind
	// it. See inbox.go.
	ShowInbox bool
	Inbox     InboxState
	// inboxEvents carries what the Inbox watcher reads off the daemon, and
	// stopInbox ends the watcher. Both nil until the watcher starts.
	inboxEvents chan tea.Msg
	stopInbox   func()
	// transfers is the mirror of the daemon's copies between machines, the
	// Copies panel and its dialogs. See transfers.go.
	transfers transfersState
	// farOpen is o on a file of another machine: the offers in the dock and
	// the copies that open when they end. See sidebar_file_open_far.go.
	farOpen farOpenState
	// agentsSwitchedOff is the agent switch as applyAgentsSwitch last saw
	// it, so a config change that did not touch it does nothing.
	agentsSwitchedOff bool

	// FederationHosts is what the daemon last said about the machines in the
	// [hosts] config table, with the sessions each holds. The rail reads it and
	// never writes it; it is refreshed by a Cmd, never inside Update. See
	// sidebar_hosts.go.
	FederationHosts []FederationHost
	// LocalLoad is the load of the machine the client's daemon runs on, as
	// the last host listing carried it: Cores is 0 until one did.
	LocalLoad federation.Load
	// federationGen counts snapshots, so the rail's render cache can tell one
	// from the next without comparing them.
	federationGen uint64
	// federationPolling stays true while the daemon holds at least one host. It
	// starts true so the first poll happens, and the first answer turns it off
	// for a daemon with no hosts, which is the default install.
	federationPolling bool
	// federationPushed is true while the daemon streams every host that is
	// up and pushes each change, so the rail's poll drops to a slow backstop.
	// See FederationHostsMsg.Pushed.
	federationPushed bool
	// hostSignInUntil is when the fast host poll that opening a Tailscale
	// sign-in page started ends. See host_signin.go.
	hostSignInUntil time.Time
	// hostSignInPending holds the machines whose sign-in page the person
	// asked for before the daemon had one, with when the request lapses.
	hostSignInPending map[string]time.Time
	// hostOpen is the session on another machine a rail click waits for, and
	// hostOpenGen counts the clicks. See host_open.go.
	hostOpen    *hostOpenPending
	hostOpenGen uint64
	// hostReconnectDeferred says the link to the attached host was lost, or
	// its reconnect stopped, while a rail click waited. The reconnect starts
	// when no click waits any more. See resumeAfterHostOpen.
	hostReconnectDeferred bool
	// federationTickGen is the generation of the host poll timer now armed. A
	// tick from an older generation is dropped, so the snapshot's re-arm and
	// the tick's own re-arm cannot leave two loops running.
	federationTickGen uint64
	// hostTests are the results of the settings page's last link test, keyed by
	// host name. A row prefers its test result to the daemon's snapshot: the
	// test is newer, and it is what the user just asked for.
	hostTests map[string]federation.HostReport
	// hostTestRunning is true while a link test is in flight, so the row cannot
	// start a second one.
	hostTestRunning bool
	// hostsToApply are the hosts the person changed on the settings page
	// since the last save. The daemon applies a file change that dials a
	// new host only for the person, so the save asks it to (applyHostsCmd).
	hostsToApply []string
	// navigator is the pane navigator (choose_tree) while it is up. See
	// navigator.go.
	navigator navigatorState
	// gotoPicker is the go-to picker (goto_picker), and the places the
	// client has been. See goto_picker.go.
	gotoPicker gotoPickerState
	// navLayoutPick is the navigator layout the v key last chose, kept for
	// the next time the navigator opens. Empty is the configured one.
	navLayoutPick string
	// buffers is the paste buffer chooser, and pasteBufs the store of a
	// client with no daemon. See paste_buffers.go.
	buffers   bufferChooser
	pasteBufs *pastebuf.Store
	// pasteHold holds the keys typed while a paste reads its buffer from
	// the daemon. See holdKeyForPaste.
	pasteHold pasteHold
	// Machine picker overlay: which machine a new window's process runs on.
	//
	// A session can hold windows from several machines, and the only way to
	// make one was the command line. This is the way from inside, and it is a
	// picker rather than a prompt because the answer is one of a known list.
	ShowHostPicker bool
	// HostPickerPurpose is what the machine picker was opened for: a window or
	// a session. The list and the keys are the same; only the title and what
	// enter does differ. See host_picker.go.
	HostPickerPurpose HostPickerPurpose
	// hostList is the picker's filter, cursor and window. See list_picker.go.
	hostList listnav.State
	// HostPickerItems is the list as it stood when the picker opened. It is
	// held rather than rebuilt per keystroke so the rows cannot move under the
	// cursor while somebody is typing: a link coming up mid-search would
	// otherwise change what Enter means.
	HostPickerItems []HostPickerItem
	// attachedHosts is the attached machine's own host list, for the window
	// picker while the client is on another machine. See
	// host_picker_attached.go.
	attachedHosts       attachedHostView
	attachedHostsLoaded bool
	attachedHostsCh     chan AttachedHostsMsg

	// Layout picker overlay
	ShowLayoutPicker bool
	LayoutCycleIndex int             // Current index in saved layouts for cycling
	MultifocusSet    map[string]bool // Window IDs that receive keystrokes simultaneously
	UseBSPLayout     bool            // true = BSP tiling, false = master-stack
	// announceDepth counts the open settleSizes holds. See announce_batch.go.
	announceDepth int
	// Scrolling tiling (niri-like) layout
	UseScrollingLayout        bool                            // true = scrolling columns mode
	WorkspaceScrollingLayouts map[int]*layout.ScrollingLayout // per-workspace scrolling layouts
	scrollingFocusSyncing     bool                            // guard to prevent recursive sync
	// pendingScrollColumns holds the session's columns for a workspace that has
	// no strip yet, until GetOrCreateScrollingLayout builds one from them. See
	// adoptScrollColumns.
	pendingScrollColumns map[int][]session.SerializedScrollColumn
	LayoutPickerItems    []LayoutTemplate
	// LayoutPickerLoading is true while the picker waits on the daemon's list.
	LayoutPickerLoading bool
	LayoutPickerMode    string // "load" or "save"
	// layoutList is the list's filter, cursor and window, and layoutSaveName
	// the name the layout is saved under. See list_picker.go.
	layoutList     listnav.State
	layoutSaveName textedit.Line

	// Settings overlay state.
	ShowSettings     bool
	SettingsCategory int // active settings category (tab) index
	// settingsList is the row cursor and window within the active category.
	settingsList    listnav.State
	SettingsEditing bool // true while a text setting is being edited inline
	// settingsEdit is the text of the setting being edited, with its caret.
	settingsEdit textedit.Line
	// settingsSearch is the search line over every tab. See settings_search.go.
	settingsSearch settingsSearchState
	// settingsUndo is the changes made on the settings page, newest last, so
	// ctrl+z can take them back one at a time. See settings_reset.go.
	settingsUndo []settingsUndoEntry
	// wheelMoving is set while the mouse wheel moves a list, which never wraps
	// at the ends. See listWraps.
	wheelMoving bool

	// Keybind manager overlay state. ShowKeybindManager and KeybindTab are
	// exported because the renderer and the input handler live in other
	// packages; everything else belongs to the overlay alone (see
	// keybind_manager.go) and is reached through methods, so the recorder's
	// armed flag cannot be set from anywhere that would not also disarm it.
	ShowKeybindManager bool
	KeybindTab         int
	keybinds           keybindManager

	// Theme picker overlay state.
	ShowThemePicker bool
	// presetPicker is the keybind preset picker, and presetHint the welcome
	// row's suggestion, read from the home folder once.
	presetPicker presetPickerState
	presetHint   *presetSuggestion
	// themeList is the picker's filter, cursor and window. See list_picker.go.
	themeList           listnav.State
	ThemePickerOriginal string // theme active when the picker opened, for cancel
	// ThemePickerShade lists all themes, only dark ones or only light ones.
	ThemePickerShade int
	// ThemePickerDelete is the theme a ctrl+d asked to delete, waiting for y.
	ThemePickerDelete string
	// ThemePickerPair is the theme a pick waits on while the picker asks
	// whether it is for the dark theme, the light one or both. Empty when
	// it asks nothing. See appearance.theme_light.
	ThemePickerPair string
	// schemeApplied is the theme followSchemeTheme last put in force.
	schemeApplied string
	// themeHook is what the after-theme-change hook last saw. See
	// theme_hook.go.
	themeHook themeHookState
	// themeEvent is the theme this client last reported for the theme
	// event. See theme_event.go.
	themeEvent themeEventState
	// gradient is the focused border's gradient. See border_gradient.go.
	gradient borderGradient
	// themeEditor is the theme editor side sheet. See theme_editor.go.
	themeEditor themeEditorState
	// workspaceMarkSet holds the bell and activity marks of the workspaces
	// not in view, as bits. See workspace_marks.go.
	workspaceMarkSet map[int]uint8

	// Glyph picker overlay state, the theme picker's opposite number.
	ShowGlyphPicker bool
	// glyphList is the picker's filter, cursor and window. See list_picker.go.
	glyphList           listnav.State
	GlyphPickerOriginal string // set active when the picker opened, for cancel
	// GlyphPickerSamples is one preview per set, built when the picker opens.
	// Each borrows the active selection to read what its set draws, which is
	// not something to do per frame while composing one.
	GlyphPickerSamples map[string]glyphSample

	// Screen saver effect picker state. The third of the family, and the one
	// whose preview is an animation rather than a still: see effect_picker.go.
	ShowEffectPicker bool
	// effectList is the picker's filter, cursor and window. See list_picker.go.
	effectList           listnav.State
	EffectPickerOriginal string // effect set when the picker opened
	// effectPreview is the animation behind the panel. Unexported for the same
	// reason the saver's state is: nothing outside this package drives it, and
	// it holds an engine that must not be shared.
	effectPreview effectPreview

	// Dock layout editor state. The dock is three ordered lists, which is the
	// one thing on the settings page no row can express.
	ShowDockEditor bool
	// dockList is the dock editor's cursor and window.
	dockList           listnav.State
	DockEditorOriginal dockLists // the lists when it opened, for cancel

	// Rail layout editor state. The rail's sections are one ordered list with a
	// percent on each entry, which no settings row can hold either.
	ShowSectionEditor bool
	// sectionList is the rail section editor's cursor and window.
	sectionList           listnav.State
	SectionEditorOriginal string // the layout when it opened, for undo

	// Floating overlay placement + mouse hit-testing. Each overlay kind keeps
	// its own drag displacement in OverlayOffsets so panels (e.g. settings and
	// the theme picker) can be moved independently. OverlayHits records every
	// panel rendered in the current frame, back to front, so the mouse handlers
	// can route clicks to the topmost panel under the cursor.
	OverlayOffsets map[string][2]int
	// overlayAnchors holds the centred top row each open panel was first drawn
	// at, so a panel whose height changes while it is open stays put rather
	// than jumping. See overlayOrigin.
	overlayAnchors map[string]overlayAnchor
	// hits is the frame's hit record: where each surface on it drew its
	// mouse targets, in draw order. See frame_hits.go.
	hits        frameHits
	OverlayHits []overlayPanelHit
	OverlayDrag overlayDragState
	// OverlayZOrder is the stacking order of the currently-open draggable
	// overlays, bottom to top. Clicking a panel moves it to the end (top).
	OverlayZOrder []string

	// Sidebar mouse hit-testing and view state. SidebarHits records the on-screen
	// rectangle of every sidebar row rendered in the current frame, so the mouse
	// handlers can route clicks, wheels, and right-clicks without re-deriving the
	// layout. Each of the rail's sections holds its own scroll offset, so the
	// wheel scrolls the one under the pointer and no header can be scrolled
	// away; sidebarSectionY is where each section was drawn, which is how a
	// wheel event finds its section. Scrolls are clamped by the next render.
	SidebarHits []sidebarRowHit
	// A docked session owns its own daemon connection and terminal snapshot;
	// neither is part of the center session's window list or state sync.
	sidebarSessions           [2]sidebarSessionView
	sidebarSessionEvents      chan sidebarSessionEvent
	sidebarSessionStateEvents [2]chan sidebarSessionEvent // latest snapshot for each rail
	sidebarSessionStateMu     [2]sync.Mutex               // serialize replacements from old/new clients
	sidebarSessionDone        chan struct{}
	sidebarSessionFocus       int // 0 none, 1 left, 2 right, 3 the rail pane (railPaneFocus)
	// SidebarScroll is each rail section's own scroll offset, indexed by
	// section, so a reset or a swap covers every section at once.
	SidebarScroll [sidebarSectionCount]int

	// stopCh is closed by Cleanup. Every listener command takes it when it is
	// armed, so a session that ends leaves none of them parked on a channel
	// nothing will send to again. See stopSignal.
	stopMu sync.Mutex
	stopCh chan struct{}
	stopOn bool

	// sidebarAgentAnchor keeps the agents section's viewport on the row it was
	// left on rather than on the index that row happened to have, since that
	// section resorts itself on live agent state. See sidebar_anchor.go.
	sidebarAgentAnchor sidebarScrollAnchor
	// sidebarAgentsUnfolded shows the agent rows at rest that the section
	// otherwise folds into one line, until the rail loses the keyboard, or,
	// for an unfold a click made without it, until a click outside the rail
	// or a pane is focused. See
	// sidebarFoldAgents.
	sidebarAgentsUnfolded bool
	// sidebarSubagentFold is the open or shut state the person gave each
	// pane's subagent heading on this rail, keyed by sidebarSubagentKey. A
	// pane not in it takes appearance.sidebar.subagent_collapse. Client
	// memory only: it lasts as long as the client.
	sidebarSubagentFold map[string]bool
	// sidebarSubagentFoldGen counts the toggles of any rail's headings, for
	// the rails' signatures.
	sidebarSubagentFoldGen int
	// subagentHideDue is the earliest moment a finished subagent's row is
	// due to go under appearance.sidebar.subagent_hide_finished, noted while
	// the rail is drawn, and subagentHideArmed the moment a frame was last
	// asked for. See subagentHideCmd.
	subagentHideDue   time.Time
	subagentHideArmed time.Time
	// sidebarReveal is what the last frame was drawn for, so a focus change
	// can scroll the terminals and sessions sections to the row that now
	// matters and a frame with no change leaves them alone. See
	// sidebar_reveal.go.
	sidebarReveal   sidebarRevealState
	sidebarSectionY [sidebarSectionCount][2]int
	// SidebarSectionSplit is the pinned section's dragged share of the rail in
	// percent, or 0 for the layout's own. Persisted in the sidebar state file.
	// sidebarSplit is the drag on the divider and sidebarSplitGeom what the
	// last frame wrote down for it. See sidebar_split.go.
	SidebarSectionSplit int
	sidebarSplit        sidebarSplitState
	sidebarSplitGeom    sidebarSplitGeom
	// sidebarStripRows is what the collapsed strip drew on each of its lines,
	// recorded by the renderer as it draws. The hover tooltip reads it to name
	// what is under the pointer, including the badge, which is a readout rather
	// than a control and so has no hit rectangle of its own.
	sidebarStripRows []sidebarStripRow
	// Tooltip is the hover label state shared by the collapsed rail and the
	// dock's session controls: which control the pointer is on, when it landed,
	// and whether the label has been drawn. Gesture-scoped runtime state; the
	// Shown latch is also the tick gate.
	Tooltip tooltipState
	// filesView is the rail's file view: the directory it is listing, what is in
	// it, and the pane it was opened from. Zero when the rail is on its three
	// sections, which is every frame nobody has asked for a listing. See
	// sidebar_files.go.
	filesView fileViewState
	// filesTree is the files section's tree: the open folders per session and
	// the listing of each one on screen. See sidebar_files_tree.go.
	filesTree fileTreeState
	// filesRows is the files section's rows, kept until the listing moves.
	filesRows fileRowsCache

	// gitView is the rail's git section: the repository the focused pane is in
	// and how far its branch has drifted. Derived state, never persisted and
	// never synced, refreshed off the render path. See sidebar_git.go.
	gitView gitView
	// gitWatch is the watch on gitView's repository, and gitShown says a rail
	// drew the section on this message. See sidebar_git_watch.go.
	gitWatch gitWatcher
	gitShown bool
	// railCustom is the rail's custom section: whether its command is loaded
	// in the dock engine, a generation the render cache keys on, and the
	// per-run context last handed to the engine. See sidebar_custom.go.
	railCustom railCustomState
	// filePrompt is the file action dialog: the create prompt, the rename
	// prompt, or the delete confirmation. Zero when none is up, which is every
	// frame nobody has pressed a file action key on. See sidebar_file_ops.go.
	filePrompt filePromptState
	// worktreePrompt is the worktree dialog: a branch name asked over a
	// repository, whose enter hands the daemon's new-worktree verb a command.
	// Zero when it is closed, the way filePrompt is. See worktree_prompt.go.
	worktreePrompt worktreePromptState
	// pluginApproval is the dialog that asks the person about a native
	// plugin that waits for approval. See plugin_approval.go.
	pluginApproval pluginApprovalState
	// upgradeConfirm is the dialog that asks the person whether a pane may
	// upgrade the daemon. See upgrade_confirm.go.
	upgradeConfirm upgradeConfirmState
	// askpass is the dialog that asks the person for a secret a program in
	// a pane needs. See askpass_dialog.go.
	askpass askpassState
	// prompt is the prompt the palette shows. See prompt.go.
	prompt promptState
	// pressingTapeKeys is true while a tape's Press runs keys through the
	// input handler (PressKeys). Those keys are not the person's: the
	// plugin approval dialog ignores them.
	pressingTapeKeys bool
	// runningScriptAction is true while RunAction runs an action for a tape,
	// run-command or another program. The action is not the person's: a
	// Reload config run that way does not turn on a new hook.
	runningScriptAction bool
	// hooksWaitTold is set once the client has said that config.toml has a
	// hook that waits for Reload config. See hook_reload.go.
	hooksWaitTold bool
	// fileClip is what a copy or a cut in the files section captured, waiting
	// for a paste. It holds paths and no bytes, so it costs nothing to carry.
	fileClip fileClipboard
	// sidebarPendingCmd is the command the last rail gesture produced, parked
	// because SidebarClick answers a bool. Drained by the click handler.
	sidebarPendingCmd tea.Cmd
	// integrationAsk is the question an integration notice opens before it
	// writes a file. See integration_confirm.go.
	integrationAsk integrationAsk
	// SidebarPeek is the session the terminals section is previewing while the
	// pointer or the rail cursor rests on its row. Gesture-scoped runtime state
	// like the marquee: never persisted, cleared by the same motion stream that
	// created it.
	SidebarPeek string
	// SidebarAgentFilter and SidebarAgentSort are the agents section's two
	// controls: which sessions it lists ("all" or "session") and in what order
	// ("priority" or "recent"). Persisted in the sidebar state file; an empty or
	// unrecognised value reads back as the default.
	SidebarAgentFilter string
	SidebarAgentSort   string
	// SidebarAgentsSeen is set, and persisted, once an agent has run where
	// this client could see it. See agentsSeen.
	SidebarAgentsSeen bool
	// agentIntegrationInstalled is set when a harness has tuios's hooks
	// installed, read once at start off the UI goroutine. See agentsSeen.
	agentIntegrationInstalled bool
	// agentsPage is the settings page's Agents tab: the integration report it
	// draws, the row whose actions are open, and the notices already shown.
	// See settings_agents.go.
	agentsPage agentsPageState
	// agentNoticesDismissed holds the integration notices the person
	// dismissed, by agentNoticeKey, persisted with the rail's state.
	agentNoticesDismissed map[string]bool
	// machineOffersShown holds the machines offered this run, by ssh
	// target. machineOffersNever is the never list of sidebar.json, and
	// machineOffersRemoved the targets taken off it this run, which the
	// merge on save must not bring back. See machine_offer.go.
	machineOffersShown   map[string]bool
	machineOffersNever   map[string]bool
	machineOffersRemoved map[string]bool
	// settingsAgentsOpen is the Alerts tab's agent group opened or closed by
	// hand; nil follows agentsSeen.
	settingsAgentsOpen *bool
	// SidebarCollapsed is the rail folded down to its glyph strip. It is one of
	// the two states the user can put the rail in (the other is the stored
	// width, which a drag on the edge still sets freely); the responsive
	// breakpoints fold over it exactly as they fold over the stored width.
	// Persisted in the sidebar state file.
	SidebarCollapsed bool
	// SidebarCollapsedRepos is the set of repositories whose worktree group is
	// folded shut on the rail, keyed by repository name. A group holds whatever
	// sessions that repository has right now, so the name is the only key that
	// survives the sessions in it being replaced. Persisted in the sidebar
	// state file. See sidebar_worktrees.go.
	SidebarCollapsedRepos map[string]bool
	// SidebarCollapsedHosts is the set of machines whose group is folded shut
	// on the rail, keyed by host name. Persisted in the sidebar state file.
	// See sidebar_hosts.go.
	SidebarCollapsedHosts map[string]bool
	// SidebarHostOrder is the user's drag-defined order of the machine groups,
	// applied over the daemon's sorted table (machines not named here keep
	// their sorted order after the named ones). This machine is always first
	// and is not in it. SidebarHostIDs is the machine order displayed last
	// frame, which is what a starting drag snapshots. Persisted in the sidebar
	// state file.
	SidebarHostOrder []string
	SidebarHostIDs   []string
	// sidebarMachineGroups is whether the last frame laid the sessions section
	// out by machine, which is what steps its rows in under their machine's
	// heading. Derived by the render from the stored snapshot, never stored:
	// with no other machine there are no headings and no step, so the rail of
	// a machine that stands alone is untouched. See sidebar_hosts.go.
	sidebarMachineGroups bool
	// SidebarHostSessionOrder is the drag-defined session order of each other
	// machine, keyed by host name, kept apart from SidebarOrder so a drag while
	// attached on build cannot write build's names over this machine's order.
	SidebarHostSessionOrder map[string][]string
	// sessionOrderLocal holds, by machine, the build of a daemon that turned
	// set-session-order down, as a verb it does not know or one a link does
	// not allow: its rail order stays this client's until that machine runs
	// another build. sessionOrderPush is, by machine, the
	// order sent and not answered yet, and the one waiting behind it. See
	// session_order.go.
	sessionOrderLocal map[string]string
	sessionOrderPush  map[string]*sessionOrderPush
	// SidebarOrder is the user's drag-defined session order, applied over the
	// daemon's creation-order list (sessions not named here keep their natural
	// order after the named ones). Persisted in the sidebar state file.
	// SidebarSessionIDs is the session order actually
	// displayed last frame (the draft order while a drag is in progress), which
	// is what a starting drag snapshots. SidebarDrag carries the press-or-drag
	// gesture on a session row between mouse events.
	SidebarOrder      []string
	SidebarSessionIDs []string
	SidebarDrag       sidebarDragState
	// SidebarAccents is the accent the user gave a window, by window ID: either
	// a theme ANSI slot or a picked colour (see Accent). Persisted alongside the
	// order; the daemon does not own it, so it is this client's view of its own
	// windows.
	SidebarAccents map[string]Accent
	// SidebarAgentSeen is the unread bit of finished panes, by window ID: an
	// entry means "this done pane has been looked at". Whether a client has
	// looked at a pane is that client's business, not the daemon's, so it lives
	// beside the accents rather than in session state.
	SidebarAgentSeen map[string]bool
	// SidebarAgentSeenSeq is, by window ID, the daemon's finished-turn count
	// (CompletionSeq) the pane had when this client's user last focused it. A
	// pane at rest whose count has moved past it finished a turn nobody here
	// has looked at, and the rail draws it as finished and unread.
	SidebarAgentSeenSeq map[string]uint64
	// SidebarAgentSeenAt is, by window ID, when this client's user last had an
	// agent pane in front of them (Unix nanoseconds). It is written when focus
	// enters or leaves an agent pane, so for a pane not in front of the user it
	// is the moment they looked away: where "while you were away" starts.
	// Persisted beside SidebarAgentSeenSeq, and per client for the same reason.
	SidebarAgentSeenAt map[string]int64
	// SidebarAgentViewed is, by window ID, the agent's state-entry time
	// (AgentStateAt) when this client's user last had its thread on screen
	// in the agents view. A row whose agent finished or failed after it draws
	// the unseen mark. See agent_unseen.go.
	SidebarAgentViewed map[string]int64
	// agentAlertRuns is the run each agent last alerted for, and the state a
	// client first saw it in. See agentseen.AlertLedger.
	agentAlertRuns agentseen.AlertLedger
	// sidebarStateSocket is the daemon socket the persisted window-keyed maps
	// were written against, and the guard on pruning them: window IDs mean
	// nothing outside the daemon that issued them.
	sidebarStateSocket string
	// pendingAgentAlerts holds agent alerts waiting out their settle window, by
	// window ID. A non-empty map is the only thing that keeps the maintenance
	// tick awake for them, so an idle session with nothing parked pays nothing.
	pendingAgentAlerts map[string]pendingAgentAlert
	// programAlerts is, for each pane whose state comes from OSC 7501, when
	// it last raised an alert outside tuios (a notification, a bell, a sound,
	// a hook) and the alert held back since. See programAlertOutside.
	programAlerts map[string]*programAlert
	// Accent picker state: what is being accented (a pane or a session) and
	// which one, the colour under the cursor and where that cursor is, and the
	// hit geometry the renderer records as it draws the grid, the hue strip and
	// the chips.
	ShowAccentPicker     bool
	AccentPickerTarget   AccentTarget
	AccentPickerTargetID string
	AccentPicker         accentPickerState
	accentHits           []accentHit
	accentDrag           accentHitKind
	accentDragging       bool
	// accentDragCol pins a slider drag to the channel it started on. The kind
	// alone is not enough for a control that has five of itself stacked in a
	// column: without this, sliding down from R onto G would start driving G.
	accentDragCol int
	// Sidebar hover: the last mouse position seen inside the band, so the row
	// under the cursor is highlighted the way overlay rows are. SidebarHoverActive is
	// cleared as soon as motion leaves the band.
	SidebarHoverActive bool
	SidebarHoverX      int
	SidebarHoverY      int
	// SidebarEdge carries the width-resize gesture on the rail's edge rule
	// between mouse events; while Active the pointer column sets the rail width.
	SidebarEdge sidebarEdgeState
	// Sidebar marquee: the identity of the hovered row whose overflowing title is
	// scrolling and when that scroll began. An empty key means nothing scrolls,
	// so the render tick idles; sidebarMarqueeSeen is the per-frame mark that
	// keeps the key alive only while its row still renders as hovered.
	SidebarMarqueeKey   string
	SidebarMarqueeStart time.Time
	sidebarMarqueeSeen  bool
	// Sidebar keyboard focus scope (the rail). While SidebarFocused the rail owns
	// the keyboard: pane and window bindings do not fire, and the cursor row is
	// SidebarNav[SidebarCursor]. SidebarNav is the ordered list of interactive
	// rows the last frame rendered, in drawn order, the keyboard equivalent of
	// SidebarHits, so keyboard navigation lands on exactly the rows a click
	// would. Every control the renderer records a rectangle for is in it, its own
	// key or not: the walk is the one route that depends on no binding but the
	// cursor keys, and the section keys are the way past the controls for anyone
	// who does not want to step on them. SidebarRevealedForFocus records that entering the
	// scope had to turn the sidebar on, so exiting turns it back off.
	SidebarFocused          bool
	SidebarCursor           int
	SidebarNav              []sidebarNavRow
	SidebarRevealedForFocus bool
	// sidebarReturnWindow records the pane the keyboard came from when the rail
	// took it, so leaving the rail can hand it back; the rail's mode lease
	// (mode.go) hands back the mode. sidebarLastRow is the same bargain
	// pointing the other way: the row the rail was left on, so re-entering starts
	// where it stopped rather than back at the attached session. See
	// sidebar_return.go.
	sidebarReturnWindow string
	sidebarLastRow      sidebarNavRow
	sidebarLastRowSet   bool
	// sidebarFollowSession, when set, tells the next nav build to place the
	// cursor on that session's row after it rebuilds. It is how a reorder or a
	// switch keeps the cursor on the session it moved once the tree relaid out,
	// without the handler guessing the post-relayout index.
	sidebarFollowSession string
	// sidebarFollowFile asks the next nav build to put the cursor on a row of
	// the files section once the listing it was set for has arrived.
	//
	// Walking into a folder replaces the listing, so the row the cursor was on
	// (a file row is identified by its name) is gone from the new one, and the
	// rebuild fell back to index 0, which is the first session row at the very
	// top of the rail. Every step into a folder threw the keyboard out of the
	// section it was working in.
	//
	// sidebarFollowFileName is the entry to land on, empty to land on the
	// section's first row. Walking up names the folder just left, so stepping
	// out puts the cursor back on where it came from. sidebarFollowFileGen is
	// the listing generation it was set for, so the cursor moves when the new
	// listing arrives and not on a frame drawn while it is still loading.
	sidebarFollowFile     bool
	sidebarFollowFileName string
	sidebarFollowFileGen  uint64
	// sidebarCursorWant is a row the cursor was moved to that the last frame
	// may not have drawn: the next name of a files section scrolled past it,
	// or the folder a tree row belongs to. The next nav build scrolls the
	// section to it and puts the cursor there. Until then it is the cursor
	// row every key acts on. See sidebarWantCursor.
	sidebarCursorWant    sidebarNavRow
	sidebarCursorWantSet bool
	// zoomRelayout asks the next retile to slide its panes rather than place
	// them, because the zoom has just moved and the whole layout is going
	// somewhere new.
	//
	// One shot, consumed by the retile it was set for. A camera zoom moves
	// every pane on screen at once, and a retile that placed them outright
	// would cut between two arrangements with nothing to say which pane had
	// been zoomed. Ordinary retiles stay a placement: a resize is not a move,
	// and putting the whole layout in motion whenever anything changed would
	// be worse than saying nothing.
	//
	// The BSP tiler animates every placement already, so this is for the
	// master-stack one, which does not.
	zoomRelayout bool
	// zoomCanvasNow is the camera the last retile laid the panes out through,
	// or the identity when it laid them out at their own size.
	//
	// Recorded by the tilers for the render to read. The divider grid needs it:
	// the BSP tiler's dividers come from the tree, in the coordinates the tree
	// was laid out in, so without the same transform the panes went through
	// they are drawn at the layout's own size across a screen showing it at
	// another. Reading it rather than recomputing it keeps the layout work in
	// the tiler, where the rest of it is.
	zoomCanvasNow zoomCanvas
	// sidebarCache holds the last styled rail keyed by a cheap signature of every
	// input that changes the rows, so a frame drawn for an unrelated reason (a
	// pane printing output) does not rebuild and restyle the whole rail.
	sidebarCache sidebarRenderCache
	// railNow is the clock of the rail being keyed and built, set for the
	// length of sidebarPanelLines. See railClock.
	railNow time.Time
	// The second edge keeps its render cache and recorded hits separate from
	// the original rail. sidebarDrawing is set only during the synchronous
	// render pass for that edge, never across an Update or background run.
	secondarySidebarCache sidebarRenderCache
	secondarySidebarHits  []sidebarRowHit
	secondaryRailView     secondaryRailView
	secondaryWidthPref    int
	secondaryCollapsed    bool
	sidebarFocusSecondary bool
	sidebarDrawing        bool
	sidebarDrawingWidth   int
	sidebarDrawingEdge    sidebarEdge
	railCustomSecond      railCustomState
	// sidebarTitles debounces window titles for the rail so bursty title churn
	// does not thrash the rows; sidebarTitlePending is set while an adopted title
	// is still catching up, keeping the tick alive until it settles.
	sidebarTitles       map[string]railTitleEntry
	sidebarTitlePending bool
	// sidebarTitleGen is the daemon listing generation the rail titles were last
	// brought up to date with. A window this client dropped its subscription to
	// only ever retitles through that listing, so the generation is the tick's
	// only signal that such a title moved.
	sidebarTitleGen uint64

	// Right-click gesture disambiguation. A plain right press on a pane arms
	// both a corner resize and a pending context menu; the release decides.
	// Movement past the drag threshold keeps the resize, a release without it
	// cancels the resize and opens the menu at the press cell.
	RightClickPending bool
	RightPressX       int
	RightPressY       int

	// ClickToTypePending is armed by a left press on a pane's content area in
	// window-management mode. A release without a drag focuses the pane and
	// enters terminal mode, so clicking a pane is enough to start typing. The
	// title bar and borders never arm it, so dragging is unaffected.
	ClickToTypePending bool

	// Ctrl-drag gesture: a ctrl + left press on a pane's content is a
	// newcomer-friendly way to grab a window for moving without aiming at the
	// title bar. CtrlDragPending arms the click-vs-drag decision; it commits to
	// a move (CtrlDragging, routed through the same drag machinery as a
	// title-bar drag) only once the pointer passes the drag threshold, and a
	// sub-threshold release falls through to the ctrl+click multi-select.
	// CtrlDragIndex is the grabbed window. A committed drag drops on release or
	// as soon as a mouse event arrives without ctrl held.
	CtrlDragPending bool
	CtrlDragging    bool
	CtrlDragIndex   int
	// CtrlClickLink is the link under a ctrl + left press, when the press
	// was on one and link_click allows ctrl. A release before the drag
	// threshold opens it; a drag clears it. See handleMouseRelease.
	CtrlClickLink string

	// ContextMenu is the open shift+right-click menu, or nil. It is deliberately
	// not one of the draggable overlay kinds: a context menu is anchored to the
	// cell it was opened on and is dismissed by the next click, so it has no use
	// for a drag offset or a place in the click-to-raise order.
	ContextMenu *ContextMenu

	// pathPicker is the open path picker, or nil. Like the context menu it is
	// anchored, to the focused pane's cursor, and is not one of the draggable
	// overlay kinds. See path_picker.go.
	pathPicker *pathPicker

	// menuWorkspace carries the workspace a pill menu was opened on across the
	// gap between the menu closing and its row's action being dispatched. See
	// TakeMenuWorkspace.
	menuWorkspace int
	// menuFrom is the menu a row was taken from, so a submenu row opens the
	// submenu at its anchor and on its target. See OpenSubmenu.
	menuFrom *ContextMenu
	// menuSession carries the session a rail row's menu was opened on, the same
	// way menuWorkspace carries a pill's. See TakeMenuSession.
	menuSession string
	// menuRepo carries the repository a rail group header's menu was opened
	// on, the same way menuSession carries a session row's. See TakeMenuRepo.
	menuRepo string
	// menuFile carries the listing row a files-section menu was opened on, the
	// same way menuSession carries a session row's. See fileMenuTarget.
	menuFile fileMenuTarget

	// UserConfig is the loaded user configuration. The settings page mutates
	// it in place and persists it so live changes survive a restart. May be
	// nil if the config failed to load at startup.
	UserConfig *config.UserConfig

	// startupApplied guards the one-shot startup preferences (open a default
	// window, start tiled) so they run only on the first WindowSizeMsg, once
	// the real terminal dimensions are known, and never again.
	startupApplied bool

	// pendingStartTerminalMode records that the start_in_terminal_mode startup
	// preference still needs to be applied but had no window to focus yet. In a
	// daemon session the default window is created asynchronously, so entry into
	// terminal mode is deferred until that window materializes through a state
	// sync and can be focused.
	pendingStartTerminalMode bool
	// pip is this client's picture-in-picture view. See pip.go.
	pip pipState
	// railPane is this client's view of the rail's pane section. See
	// rail_pane.go.
	railPaneView railPaneState
	// PiPPressed says the button that is down was pressed on the
	// picture-in-picture view, so its release is the view's as well.
	PiPPressed bool

	// PointerCaptureOwner is the ID of the pane that owns the drag in
	// progress, when the press went to a pane whose program asked for pointer
	// capture. Every motion and the release go to that pane until the button
	// comes up, wherever the pointer is. Empty when no pane owns a drag. See
	// internal/input/pointer_capture.go.
	PointerCaptureOwner string
	// MiddleBindingPressed says a terminal-mode binding took the middle
	// button press, so its release is the binding's as well.
	MiddleBindingPressed bool
	// scratchPending says the scratch terminal was asked for and has not
	// arrived yet, and scratchPendingAt is when. See scratch.go.
	scratchPending   string
	scratchPendingAt time.Time
	// scratchReturnID and scratchReturnMode are the pane and the mode the
	// focus goes back to when the scratch terminal hides.
	scratchReturnID string
	// scratchStarted is when each local scratch pane started, by window id,
	// so a command that exits at once is reported. See noteLocalScratchExit.
	scratchStarted map[string]time.Time
	// deadScratch is the scratch panes the daemon reported as stopped that
	// this client may still hold. See handleScratchOpened.
	deadScratch map[string]bool
	// scratchBase is the workspace a scratch group is shown over, while one
	// is on the screen, and scratchBaseTiling the tiling mode it had: a group
	// always tiles. scratchViewName is the group's name. See scratch.go.
	scratchBase       int
	scratchBaseTiling bool
	scratchViewName   string
	scratchReturnMode Mode
	// forceTerminalMode is OSOptions.StartInTerminalMode: applyStartupPreferences
	// enters terminal mode once a pane is focused, for any session.
	forceTerminalMode bool
	// layoutInstant places the next layout without animation. See
	// applyStartupTiling and layoutAnimationDuration.
	layoutInstant bool
	// msgClock is the clock reading layoutClock hands out while one message is
	// handled. Update sets it before each message and clears it after.
	msgClock time.Time

	// sessionUnarranged records that the session this client attached to had
	// never been laid out by anybody: every window it carried was still marked
	// Unplaced, which only the daemon's own window creation sets and any client
	// push clears. It tells a session the user arranged apart from a fresh one
	// the daemon happened to pre-populate, which is the difference the [startup]
	// settings turn on. See applyStartupPreferences.
	sessionUnarranged bool
}

// Notification represents a message shown in the dock's right-hand block.
//
// There is no Animation field any more. The old corner toast faded in and out,
// which meant every notification's appearance depended on how recently a frame
// had been composed; the message now occupies a block of the dock and its age
// is carried by the dock's hairline burning down beneath it, which is a
// function of wall-clock time alone.
type Notification struct {
	ID        string
	Message   string
	Type      string // "info", "success", "warning", "error"
	StartTime time.Time
	Duration  time.Duration

	// Target is the pane the message came from, when it came from one. A
	// targeted message is clickable: its body jumps there and dismisses it,
	// which is why it draws underlined. Nil for the messages with no source to
	// go to (copy confirmations, config warnings, switch failures).
	Target *NotifTarget

	// Sticky messages ignore Duration and wait to be dismissed with esc. An
	// error is sticky by default: nothing carrying a failure should vanish on a
	// timer the user did not start.
	Sticky bool

	// AgentState is the agent state a message announces, empty for every other
	// message. The dock draws that state's own mark and colour for it
	// (agentMark), the one the rail and the title bar draw, rather than a
	// Nerd Font severity icon that said the same thing in a different shape.
	AgentState string

	// Source names where the message came from, resolved when it was raised.
	// Empty means tuios itself. See notifSourceName.
	Source string

	// Ambient marks a notice tuios raises on its own about what changed
	// around this client. It never covers a live message that is not
	// ambient. See queueNotification.
	Ambient bool
}

// NotifTarget names the pane a message came from. The workspace is deliberately
// absent: it is resolved from live state at jump time, because a stored index
// goes stale the moment the window is moved.
type NotifTarget struct {
	// Host is the machine the session is on, as attachedMachine names it, when
	// the message names one: the Inbox's alerts do. Empty means the machine
	// the client is attached to, which is every other message.
	Host      string
	SessionID string
	WindowID  string
	// Thread, when set, is the mail thread the message is about: activating
	// the message opens the mailbox on it rather than jumping to a pane.
	Thread uint64
	// ClipboardAsk, when set, names a pane's clipboard write that waits for
	// the user: activating the message allows it. See clipboard_osc52.go.
	ClipboardAsk uint64
	// DaemonRestart marks the version notice: activating it opens the
	// restart dialog. See warnOnBuildMismatch.
	DaemonRestart bool
	// AgentInstall names the harness of an integration notice: activating
	// the message asks to install or update that integration, then does it
	// the way the Agents tab's action row does. See installFromNotice.
	AgentInstall string
	// FarOpen names an offer to copy a file of another machine here and
	// open it: activating the message takes it. See
	// sidebar_file_open_far.go.
	FarOpen uint64
	// ClipboardVersion counts the changes to that ask's text. It is part of
	// the target, so a message drawn with one text is not the same message as
	// one holding another. See clickVisibleNotification.
	ClipboardVersion uint64
	// OfferTarget, OfferDest and OfferMachine are the offer to add a
	// machine: the ssh target Never stores, the destination Add sets up, and
	// the name the message shows. See machine_offer.go.
	OfferTarget, OfferDest, OfferMachine string
	// InboxItems is the ids of the Inbox items an alert is about, joined by
	// spaces. The message leaves the dock when the last of them closes, so
	// an alert does not stay after what it announced is over. See
	// clearClosedInboxAlerts.
	InboxItems string
}

// LogMessage represents a log entry with timestamp and level.
type LogMessage struct {
	Time    time.Time
	Level   string // INFO, WARN, ERROR
	Message string
	// Source names where the message came from, when a notification from a
	// pane wrote it. Empty means tuios itself.
	Source string
}

// KeyEvent represents a captured keyboard event for the showkeys overlay.
type KeyEvent struct {
	Key       string    // The key string representation
	Modifiers []string  // Modifier names (Ctrl, Shift, Alt, Cmd)
	Timestamp time.Time // When the key was pressed
	Count     int       // Number of consecutive identical keys
	Action    string    // Resolved action name (optional)
}

func createID() string {
	return uuid.New().String()
}

// verboseLog reports whether INFO-level logs are formatted and recorded.
// It is off by default so hot paths (retile traces) pay nothing in production,
// and is on with the internal debug switch (debuglog.Enabled), the same switch
// that gates the kitty and sixel passthrough trace logs. It is read at each
// use, so a --debug flag read after startup turns it on. WARN and ERROR are
// always recorded regardless of this flag.
var verboseLog = debuglog.Enabled

// nestedSwitchError is a switch the daemon refused because this client runs in
// a pane of the target session. The client is back on its own session.
type nestedSwitchError struct{ inside, target string }

func (e *nestedSwitchError) Error() string {
	return fmt.Sprintf("You are inside session %q. Switching this pane to %q would show tuios inside itself.", e.inside, e.target)
}

// SwitchToSession detaches from the current daemon session and attaches to another.
// The connection to the daemon stays open. Only the session binding changes.
//
// The round trip goes first and the windows come down only once it has landed.
// Tearing down first meant a switch the daemon refused answered "show me that
// session" by leaving the user with no session at all, and nothing here could
// put it back: closing a window nils its terminal and its PTY behind a latch
// that only goes one way.
//
// A session nobody has arranged yet takes the [startup] tiling of this
// client's config once it lands, as it does on a first attach.
func (m *OS) SwitchToSession(targetSession string) error {
	if m.DaemonClient == nil {
		return errfmt.Errorf("not in daemon mode")
	}
	if targetSession == "" {
		return errfmt.Errorf("session name cannot be empty")
	}
	// A switch the person made ends a rail click that waits for another
	// machine. See host_open.go.
	m.cancelHostOpen()

	m.LogInfo("[SWITCH] Starting: %s → %s", m.SessionName, targetSession)

	savedWidth, savedHeight := m.Width, m.Height
	state, err := m.DaemonClient.SwitchSession(targetSession, savedWidth, savedHeight)
	if err != nil {
		m.LogError("[SWITCH] %v", err)
		if rollback, ok := errors.AsType[*session.SwitchRollback](err); ok {
			if rollback.State != nil {
				// The daemon took the detach and refused the attach, and the
				// client is back where it started. Detaching dropped every
				// subscription, so the panes still on screen have stopped
				// streaming and have to be rebuilt from the state the return
				// attach handed back.
				m.SessionName = m.DaemonClient.SessionName()
				m.rebuildForSession(rollback.State, savedWidth, savedHeight)
				m.MarkAllDirty()
			}
			// This client runs in a pane of the target. The CLI's advice does
			// not apply to a switch, so it is said here in the switch's terms.
			if nested, ok := session.AsNestedAttach(err); ok && rollback.State != nil {
				return &nestedSwitchError{inside: nested.Session, target: targetSession}
			}
			// Already says which session the client ended up on.
			return err
		}
		// The detach never landed, so nothing was given up: this client is still
		// on its own session with every pane streaming.
		return errfmt.Errorf("switch to %q failed: %w; still on %q", targetSession, err, m.SessionName)
	}
	from := lastSession{host: m.attachedMachine(), name: m.SessionName}
	m.SessionName = m.DaemonClient.SessionName()
	m.rebuildForSession(state, savedWidth, savedHeight)
	// The switch puts the session's focused pane in front of the person, which
	// is a look as a focus is, but it does not go through FocusWindow. A caller
	// may still focus another pane before the frame, so the mark waits for
	// the end of the message. See markSwitchSeen.
	m.switchSeenPending = true
	m.leftSession(from)
	// The components tell their commands which session they are drawing for,
	// and that answer just changed.
	m.SyncDockContext()
	// The mailbox is per session too. The read of the new session's ring is
	// asked for through the client event queue, because this runs inside a
	// handler that returns no command and the read must not run here.
	m.resetAgentMail()
	m.QueueClientEvent(ClientEvent{Type: "agent-mail-load"})

	m.MarkAllDirty()
	m.LogInfo("Session switch complete: now on %s with %d windows", m.SessionName, len(m.Windows))
	m.ShowNotification("Session: "+m.SessionName, "success", m.Settings.NotificationDuration)
	// Switching sessions is an attach: this client is now driving a different
	// session, and a hook that tracks which session is live has to hear about it
	// here as well as at startup.
	m.FireAttached()
	m.applyStartupToUnarranged()
	return nil
}

// rebuildForSession replaces everything this client holds for one session with
// everything it holds for another: the windows go, the per-session collections
// are reset, and the panes named by state are built and subscribed.
//
// It runs only once the daemon has confirmed which session this connection is
// on, because every step of it is irreversible.
func (m *OS) rebuildForSession(state *session.SessionState, savedWidth, savedHeight int) {
	// The surfaces of the session left are not drawn here any more.
	m.pruneTMLViews(state)
	// The daemon already dropped these subscriptions when it took the detach.
	// Unsubscribing again is what clears the client's own output, resize and
	// exit handlers, so a pane from the session just left cannot fire into the
	// session just joined.
	for _, w := range m.Windows {
		if w.DaemonMode && w.PTYID != "" {
			m.DaemonClient.UnsubscribePTY(w.PTYID)
		}
		// The host lets go of the pane's images. A switch back restores the
		// pane from the daemon, images and all (kitty_replay.go).
		if m.KittyPassthrough != nil {
			m.KittyPassthrough.OnWindowClose(w.ID)
		}
		w.Close()
	}

	m.Windows = nil
	m.FocusedWindow = -1
	// Indexes into the windows just closed. RestoreFromState rebuilds this
	// for a session with windows, and does not run for one without.
	m.WorkspaceFocus = make(map[int]int)
	m.WorkspaceTrees = make(map[int]*layout.BSPTree)
	m.WorkspaceScrollingLayouts = make(map[int]*layout.ScrollingLayout)
	m.pendingScrollColumns = nil
	m.WindowToBSPID = make(map[string]int)
	m.BSPIDToWindowID = make(map[int]string)
	m.NextBSPWindowID = 1
	m.Animations = nil
	m.MultifocusSet = nil
	m.MultiCopy = nil
	// Default to workspace 1, not 0: a brand-new target session has no windows,
	// so RestoreFromState (which repairs the workspace) never runs, and any
	// window then created would land on workspace 0, which SwitchToWorkspace
	// refuses to navigate to, leaving it permanently invisible.
	m.CurrentWorkspace = 1
	m.SubscribedPTYs = make(map[string]bool)
	// Requests for panes were made in the session just left.
	m.paneRequests = nil
	// The pinned pane belongs to the session just left. Its stream was
	// dropped above, and on a switch back the ids match again with nothing
	// streaming the pane, so the view would show a frozen screen.
	m.pip = pipState{occluder: m.pip.occluder[:0]}
	// The agents view's live box has the same problem. A session the daemon
	// restored keeps its window ids, so the box would see the same id after
	// a reattach, prime nothing, and stop updating. Forget it, and let the
	// next follow pick the pane again.
	m.cockpitLiveForget()

	// The box the panes go in is the new session's: its size under its own
	// window_size policy and its clients, and the chrome reserve its clients
	// agreed on, both from the attach reply. Neither is this client's own
	// terminal, and neither is the session just left.
	m.Width, m.Height = savedWidth, savedHeight
	m.EffectiveWidth, m.EffectiveHeight = savedWidth, savedHeight
	m.sessionClients = m.DaemonClient.AttachClientCount()
	if state != nil && state.Width > 0 && state.Height > 0 {
		m.EffectiveWidth, m.EffectiveHeight = state.Width, state.Height
	}
	if m.DaemonClient != nil {
		m.SessionReserve = m.DaemonClient.SessionLayoutReserve()
	}

	if state == nil || len(state.Windows) == 0 {
		// Nobody has arranged a session with no windows. RestoreFromState
		// records this for a session with windows, and does not run here.
		m.sessionUnarranged = true
		m.adoptEmptySessionVersion(state)
		// The labels are the session's, and RestoreFromState, which adopts
		// them for a session with windows, does not run for one without. The
		// global mark matters most: a new global session is empty, and with
		// the mark of the session just left its first pane was made on this
		// machine without the picker, or a plain session asked for one.
		if state == nil {
			state = &session.SessionState{}
		}
		m.adoptSessionLabels(state)
		return
	}

	// RestoreFromState also adopts the session's current workspace.
	if err := m.RestoreFromState(state); err != nil {
		m.LogError("Failed to restore state: %v", err)
	}
	// RestoreFromState took the session's size for this client's screen too.
	// The screen is this client's terminal.
	m.Width = savedWidth
	m.Height = savedHeight

	m.rehydrateWindows()
	m.TriggerAltScreenRedraws()
}

// stopSignal returns the channel Cleanup closes. It is made on first use, so an
// OS built as a literal has one too, and a command armed after Cleanup gets a
// channel that is already closed. A command takes it when it is armed, on the
// Update goroutine, rather than reading the field from inside itself, where it
// would race Cleanup running on the connection's goroutine.
func (m *OS) stopSignal() <-chan struct{} {
	m.stopMu.Lock()
	defer m.stopMu.Unlock()
	if m.stopCh == nil {
		m.stopCh = make(chan struct{})
	}
	return m.stopCh
}

// signalStop closes the channel stopSignal returns. A deliberate quit reaches
// Cleanup twice, so only the first call closes it.
func (m *OS) signalStop() {
	m.stopMu.Lock()
	defer m.stopMu.Unlock()
	if m.stopCh == nil {
		m.stopCh = make(chan struct{})
	}
	if !m.stopOn {
		m.stopOn = true
		close(m.stopCh)
	}
}

// Cleanup performs cleanup operations when the application exits.
// Cleanup releases per-session resources. It closes the daemon client, which
// stops the client read loop and drops the daemon-side connection, so an SSH or
// web session ending does not leak a goroutine, a socket, and a daemon connState.
// TUIClient.Close is idempotent, so calling Cleanup more than once is safe.
// State should be synced to the daemon before Cleanup, on the UI goroutine.
func (m *OS) Cleanup() {
	// An SSH client whose connection closed and a browser tab that went away
	// never pass through DetachClient, so the after-detach hook used to fire
	// for a deliberate leader-d and for nothing else. Attach has held for every
	// client since cd9637cf; this is the other half of the pair the hook
	// documentation promises, that three clients attaching is three attaches.
	//
	// Only a normal exit is a detach. A session that was killed and a daemon
	// that went away are not someone leaving, and ExitReason already separates
	// them; it is ExitNormal by default, which is what a dropped connection
	// leaves it as. FireDetached fires once per client, so the leader-d path
	// reaching here a moment later adds nothing.
	//
	// It runs before the client is closed, so a hook that asks the daemon
	// about the session it is being told about still has a session to ask.
	if m.IsDaemonSession && m.ExitReason == ExitNormal {
		m.FireDetached()
	}

	// A move on the rail the person made just before the client went, and
	// the client had not sent yet.
	m.flushSessionOrders(time.Second)
	// A settings change the person made just before the client went: its
	// write waits in a command that would end with the client.
	if m.settingsSaves != nil {
		m.settingsSaves.flush()
	}

	m.stopSidebarSessions()
	// The copy of an image the desktop viewer was given.
	m.replyPreview.removeOpened()
	m.removeReplyEditorFile()
	m.removeScrollbackEditorFile()
	m.stopWindowExitDrain()
	m.endConfigWatch()
	m.endOmarchyFollow()
	m.endInboxWatch()
	m.endTransfersWatch()
	// The git watch first: it nudges the files watch's channel, which
	// stopFileWatch closes.
	m.stopGitWatch()
	m.stopRailGitWatch()
	m.stopFileWatch()
	m.stopThreadWatch()
	// Ends every listener command the model armed, and the video frame writer.
	// Without it an SSH or web session that ended would stay reachable from the
	// goroutines bubbletea keeps for those commands, for the life of the server.
	m.signalStop()
	m.KittyPassthrough.stopAsyncWriter()
	// The dock's components are subprocesses this client started, and a push
	// component is a process that never exits on its own. An ephemeral SSH or
	// web session is a goroutine inside a long-lived server, so without this
	// every disconnect would leave one running command per push component and
	// the goroutines reading them.
	m.StopDockComponents()
	if m.DaemonClient != nil {
		_ = m.DaemonClient.Close()
		// The client's windows keep a writer, a coalescer and the emulator's
		// reader running until they are closed, and those hold the model. Closing
		// one only ends this client's side; the daemon owns the PTY. The client is
		// closed first so no output arrives for a closed window.
		for _, w := range m.Windows {
			w.Close()
		}
		return
	}

	// Ephemeral mode: the windows own local PTYs (child shells). When the whole
	// process is exiting these would be reaped anyway, but an ephemeral SSH
	// session is a goroutine inside a long-lived server: without closing them
	// here every disconnect would leak a shell process, its PTY, and the
	// window's I/O goroutines. Window.Close is idempotent, so this is safe even
	// when the local binary also calls Cleanup after the program exits.
	for _, w := range m.Windows {
		w.Close()
	}
}
