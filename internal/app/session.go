package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/hooks"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/ui"
	"tuios.dev/vt/snapshot"
)

// BuildSessionState creates a serializable SessionState from the current OS state.
// This is called progressively during Update() to sync state to the daemon.
// For windows with active animations, it uses the final (target) positions
// so other clients see the end state immediately without animation jitter.
func (m *OS) BuildSessionState() *session.SessionState {
	// While a scratch group is on the screen the session's workspace and
	// tiling mode are still the ones the user left: the group is this
	// client's view, and the focus on its pane is what the session holds of
	// it. See scratch.go.
	currentWorkspace, autoTiling := m.CurrentWorkspace, m.AutoTiling
	if m.InScratchView() {
		currentWorkspace, autoTiling = max(m.scratchBase, 1), m.scratchBaseTiling
	}
	state := &session.SessionState{
		Name:             m.SessionName,
		CurrentWorkspace: currentWorkspace,
		MasterRatio:      m.MasterRatio,
		AutoTiling:       autoTiling,
		Width:            m.GetLayoutWidth(),
		Height:           m.GetLayoutHeight(),
		WorkspaceFocus:   make(map[int]string),
		FocusHistory:     make(map[int][]string),
		// Tell the daemon which of its versions this snapshot was built from, so
		// it can reconcile rather than let a stale push undo its own mutations.
		BaseVersion: m.DaemonStateVersion,
	}
	// What this client paints behind pane content, or its terminal's own
	// colours, for the daemon's emulators to answer OSC 11, OSC 10 and OSC 4
	// with. See report_colors.go in the session package.
	state.PaneReportBg, state.PaneReportFg, state.PaneReportPalette = m.paneReportHex()

	// Build map of window -> animation for quick lookup
	windowAnimations := make(map[*terminal.Window]*ui.Animation)
	for _, anim := range m.Animations {
		if anim != nil && anim.Window != nil && !anim.Complete {
			windowAnimations[anim.Window] = anim
		}
	}

	// Build window states
	state.Windows = make([]session.WindowState, len(m.Windows))
	for i, w := range m.Windows {
		// Start with current values
		x, y, width, height := w.X, w.Y, w.Width, w.Height

		// If window has an active animation, use the final (end) position
		// This ensures other clients see the target state immediately
		if anim, hasAnim := windowAnimations[w]; hasAnim {
			x = anim.EndX
			y = anim.EndY
			width = anim.EndWidth
			height = anim.EndHeight
		}

		state.Windows[i] = session.WindowState{
			ID: w.ID,
			// Display text is clamped the way the daemon clamps it, so the
			// two agree and a long title cannot push the session past the
			// daemon's limit on a state update.
			Title:      session.ClampDisplayText(w.Title()),
			CustomName: session.ClampDisplayText(w.CustomName),
			X:          x,
			Y:          y,
			Width:      width,
			Height:     height,
			Z:          w.Z,
			Workspace:  w.Workspace,
			Minimized:  w.Minimized,
			// Carried back as the daemon stamped it, so this client's state
			// compares equal to the push it adopted. The daemon never takes it
			// from a client (retainDaemonExclusive).
			MinimizedAt:  w.MinimizedAt,
			PreMinimizeX: w.PreMinimizeX,
			PreMinimizeY: w.PreMinimizeY,
			PreMinimizeW: w.PreMinimizeWidth,
			PreMinimizeH: w.PreMinimizeHeight,
			PTYID:        w.PTYID,
			IsAltScreen:  w.IsAltScreen(), // Save alt screen state for mouse forwarding on restore
			IsFloating:   w.IsFloating,
			// Zoom is layout intent and it is shared: see WindowState.Zoomed.
			// The rectangle above is this client's zoom box, which a peer will
			// decline and recompute; the flag is what it decides that on.
			Zoomed:   w.Zoomed,
			PreZoomX: w.PreZoomX,
			PreZoomY: w.PreZoomY,
			PreZoomW: w.PreZoomWidth,
			PreZoomH: w.PreZoomHeight,
			// A popup is the same kind of intent again: the flag and the size
			// the caller asked for are the session's, the box above is this
			// client's and a peer declines it. See WindowState.Popup.
			Popup:       w.IsPopup,
			PopupWidth:  w.PopupWidth,
			PopupHeight: w.PopupHeight,
			PopupDim:    w.PopupDim,
			Scratch:     w.IsScratch,
			ScratchName: w.ScratchName,
			Rail:        w.Rail,
			Stack:       w.Stack,
			StackIndex:  w.StackIndex,
			Kind:        w.Kind,
			URI:         w.URI,
		}
	}

	// Set focused window ID
	if m.FocusedWindow >= 0 && m.FocusedWindow < len(m.Windows) {
		state.FocusedWindowID = m.Windows[m.FocusedWindow].ID
	}

	// Build workspace focus map (window index -> window ID)
	for workspace, windowIdx := range m.WorkspaceFocus {
		if windowIdx >= 0 && windowIdx < len(m.Windows) {
			state.WorkspaceFocus[workspace] = m.Windows[windowIdx].ID
		}
	}
	for workspace, history := range m.FocusHistory {
		state.FocusHistory[workspace] = slices.Clone(history)
	}

	// Serialize BSP trees for each workspace
	if m.WorkspaceTrees != nil && m.AutoTiling {
		state.WorkspaceTrees = make(map[int]*session.SerializedBSPTree)
		for ws, tree := range m.WorkspaceTrees {
			if tree != nil {
				serialized := tree.Serialize()
				if serialized != nil {
					state.WorkspaceTrees[ws] = &session.SerializedBSPTree{
						Root:         convertBSPNode(serialized.Root),
						AutoScheme:   serialized.AutoScheme,
						DefaultRatio: serialized.DefaultRatio,
					}
				}
			}
		}
	}
	// The scrolling layout's columns, for the reason the trees are here: a
	// session switch rebuilds from this state, and without them a widened column
	// came back at the default width. Not under the trees' check, because a
	// workspace only ever laid out as a strip has no tree.
	if m.AutoTiling {
		state.WorkspaceScrollColumns = m.scrollColumnsState()
	}

	// Save window to BSP ID mapping
	if m.WindowToBSPID != nil {
		state.WindowToBSPID = make(map[string]int)
		maps.Copy(state.WindowToBSPID, m.WindowToBSPID)
	}
	state.NextBSPWindowID = m.NextBSPWindowID
	state.TilingScheme = int(m.TilingScheme)
	// The layout mode travels with the topology it selects between. Without it a
	// scrolling session reattached as a BSP one: the tree survived and the mode
	// that reads it did not.
	state.LayoutMode = m.LayoutModeName()
	state.NumWorkspaces = m.NumWorkspaces
	// The master ratio for every workspace this client holds one for, so a peer
	// that has never visited a workspace lays it out at the session's ratio rather
	// than at its own config's and pushes that back over everyone else's. The
	// workspace on screen is folded in from the live value: SaveCurrentLayout only
	// flushes that into the map on the way out of a workspace, so the map alone
	// would be one tune behind for exactly the workspace being tuned.
	state.WorkspaceMasterRatio = make(map[int]float64, len(m.WorkspaceMasterRatio)+1)
	maps.Copy(state.WorkspaceMasterRatio, m.WorkspaceMasterRatio)
	if m.AutoTiling {
		state.WorkspaceMasterRatio[m.CurrentWorkspace] = m.MasterRatio
	}
	if len(state.WorkspaceMasterRatio) == 0 {
		state.WorkspaceMasterRatio = nil
	}
	// The stack ratios travel for the same reason. There is no live value to
	// fold in: the map is the only copy. Nil when no workspace has one, so a
	// session nobody resized a stack in says nothing, as older clients do.
	if len(m.WorkspaceStackRatio) > 0 {
		state.WorkspaceStackRatio = maps.Clone(m.WorkspaceStackRatio)
	}
	// The other splits travel on the same terms.
	if len(m.WorkspaceMasterSplits) > 0 {
		state.WorkspaceMasterSplits = make(map[int]layout.MasterSplits, len(m.WorkspaceMasterSplits))
		for ws, sp := range m.WorkspaceMasterSplits {
			state.WorkspaceMasterSplits[ws] = sp.Clone()
		}
	}
	// The layout modes travel for the same reason, and have no live value to
	// fold in either: recording happens when a row names a layout, so the map
	// is current by the time state is built.
	if len(m.WorkspaceLayoutMode) > 0 {
		state.WorkspaceLayoutModes = maps.Clone(m.WorkspaceLayoutMode)
	}
	// The master-stack shapes travel as ops (see master_layout.go), and the
	// daemon keeps its own copy whatever a push holds. They are here for the
	// state this client saves without a daemon.
	if len(m.WorkspaceMasterLayout) > 0 {
		state.WorkspaceMasterLayout = maps.Clone(m.WorkspaceMasterLayout)
	}
	// Which workspaces hold a layout a user arranged, for the reason the ratios
	// above travel: a peer that has never visited a workspace has no entry for it,
	// reads that as the tiler owning the workspace, and retiles over a layout
	// somebody arranged by hand. The rectangles are already carried on the windows
	// themselves; see SessionState.WorkspaceHasCustom. Written straight from the
	// map with no live value folded in, because MarkLayoutCustom writes the flag
	// the moment the user resizes rather than on the way out of the workspace.
	state.WorkspaceHasCustom = make(map[int]bool, len(m.WorkspaceHasCustom))
	maps.Copy(state.WorkspaceHasCustom, m.WorkspaceHasCustom)
	if len(state.WorkspaceHasCustom) == 0 {
		state.WorkspaceHasCustom = nil
	}
	// The rail travels with the session it is drawn beside. See
	// SessionState.SidebarWidth.
	state.SidebarWidth = m.SidebarWidthPref
	state.SidebarCollapsed = m.SidebarCollapsed
	// The pane geometry inputs travel with the session because they are inputs
	// to every client's layout arithmetic. Always sent, never nil: nil on the
	// wire means a client too old to say, and this one can.
	sharedBorders := m.SharedBorders
	if m.OwnPaneBorders {
		sharedBorders = m.SessionSharedBorders
	}
	state.PaneGeometry = &session.PaneGeometryState{
		SharedBorders:     sharedBorders,
		PaneGap:           m.PaneGap,
		ScrollColumnWidth: m.ScrollColumnWidth,
	}
	// Where the strip is scrolled to, on the workspace this state names. Shared
	// for the reason the focus is: the strip is one row of columns and this is a
	// place on it, so two clients holding one offset are looking at the same
	// place. See SessionState.ScrollStrip.
	state.ScrollStrip = m.ScrollStripState()
	// The box these rectangles were tiled in. See session/layout_gen.go.
	state.LayoutGen = m.layoutGenApplied

	return state
}

// convertBSPNode converts layout.SerializedNode to session.SerializedBSPNode
func convertBSPNode(node *layout.SerializedNode) *session.SerializedBSPNode {
	if node == nil {
		return nil
	}
	return &session.SerializedBSPNode{
		WindowID:   node.WindowID,
		SplitType:  node.SplitType,
		SplitRatio: node.SplitRatio,
		Left:       convertBSPNode(node.Left),
		Right:      convertBSPNode(node.Right),
	}
}

// clampWorkspace returns a valid workspace index. Workspaces are 1-based and
// SwitchToWorkspace refuses anything below 1, so a persisted or synced value of
// 0 must be normalized to 1 to keep every workspace reachable.
func clampWorkspace(ws int) int {
	if ws < 1 {
		return 1
	}
	return ws
}

// RestoreFromState restores the OS state from a SessionState.
// This is called when attaching to an existing session.
// The caller must set up PTY output handlers after calling this.
func (m *OS) RestoreFromState(state *session.SessionState) error {
	if state == nil {
		m.LogInfo("[RESTORE] RestoreFromState: state is nil")
		return nil
	}
	// The focus and the tiling mode an attach starts from are the ones the
	// daemon gave.
	defer m.noteStateGiven(state)

	m.LogInfo("[RESTORE] RestoreFromState: restoring %d windows", len(state.Windows))

	// Recorded before placeUnplacedWindows below, which is what makes every
	// window in the session look placed from here on.
	m.sessionUnarranged = stateUnarranged(state)

	// Adopting a whole session says nothing about what this client last pushed
	// to a daemon, and on a session switch it is a different session entirely.
	m.forgetSyncedState()

	m.SessionName = state.Name
	m.adoptSessionLabels(state)
	m.DaemonStateVersion = state.Version
	// The dock's bell and activity marks name workspaces of the session being
	// left. See workspace_marks.go.
	m.workspaceMarkSet = nil
	// A drag's order, and a move in flight, wait for the renumber of the
	// session they were made in.
	m.pendingWorkspaceOrder = nil
	m.workspaceMoveInFlight = false
	// Clamp to a valid workspace: SwitchToWorkspace rejects workspace < 1, so a
	// state carrying 0 (legacy, or a freshly created session with no windows)
	// would strand every subsequently created window on an unreachable workspace.
	m.CurrentWorkspace = clampWorkspace(state.CurrentWorkspace)
	m.MasterRatio = state.MasterRatio
	m.AutoTiling = state.AutoTiling
	// A whole session is being adopted, and on a session switch it is a different
	// session, so the ratios this client remembers are cleared rather than merged
	// with: they belong to the session being left.
	m.WorkspaceMasterRatio = make(map[int]float64, len(state.WorkspaceMasterRatio))
	m.adoptWorkspaceMasterRatio(state)
	m.WorkspaceStackRatio = make(map[int]float64, len(state.WorkspaceStackRatio))
	m.adoptWorkspaceStackRatio(state)
	m.WorkspaceMasterSplits = make(map[int]layout.MasterSplits, len(state.WorkspaceMasterSplits))
	m.adoptWorkspaceMasterSplits(state)
	m.WorkspaceLayoutMode = make(map[int]string, len(state.WorkspaceLayoutModes))
	maps.Copy(m.WorkspaceLayoutMode, state.WorkspaceLayoutModes)
	m.sessionLayoutMode = ""
	m.adoptSessionLayoutMode(state)
	// The shapes belong to the session too, and the seeds this client sent
	// were sent to the session being left.
	m.WorkspaceMasterLayout = maps.Clone(state.WorkspaceMasterLayout)
	m.masterSeeded = nil
	// Same for the custom-layout flags, and for the same reason: they belong to
	// the session being left.
	m.WorkspaceHasCustom = make(map[int]bool, len(state.WorkspaceHasCustom))
	m.adoptWorkspaceHasCustom(state)
	m.adoptSidebarState(state)
	// Taken before the layout below, which is computed against the rail.
	m.joinSession(state)
	// The pane geometry inputs are the session's, adopted before the layout
	// below is computed so a joining client tiles with the session's arithmetic
	// rather than its own config's.
	m.adoptPaneGeometry(state)

	// Set effective dimensions from state. This is the min of all connected clients
	// as calculated by the daemon. This ensures a new client joining respects
	// the existing effective size even before receiving a SessionResizeMsg.
	// Also set Width/Height so that window scaling works correctly when the terminal
	// size changes. Without this, oldWidth/oldHeight would be 0 and windows
	// would be clamped instead of scaled proportionally.
	if state.Width > 0 && state.Height > 0 {
		m.EffectiveWidth = state.Width
		m.EffectiveHeight = state.Height
		m.Width = state.Width
		m.Height = state.Height
		m.LogInfo("[RESTORE] Set size from state: %dx%d", state.Width, state.Height)
	}

	// The chrome reserve the session has agreed on, for the same reason and at
	// the same moment as the size: it is the other half of the box the panes go
	// in, and the layout below is computed against it. It comes off the client
	// rather than off the state because it is the daemon's answer, settled in
	// the attach reply, not anything a peer pushed.
	if m.DaemonClient != nil {
		m.SessionReserve = m.DaemonClient.SessionLayoutReserve()
		m.layoutGenApplied = m.DaemonClient.SessionLayoutGeneration()
	}

	// Clear existing windows
	for _, w := range m.Windows {
		w.Close()
	}
	m.Windows = nil
	// A pin names a pane of the windows just closed. See rebuildForSession.
	m.pip = pipState{occluder: m.pip.occluder[:0]}

	// Create windows from state
	for i, ws := range state.Windows {
		m.LogInfo("[RESTORE] Creating window %d: ID=%s, PTYID=%s", i, shortID(ws.ID), shortID(ws.PTYID))
		window := m.newWindowFromState(&ws)

		// CRITICAL: Suppress callbacks during restoration to prevent race condition
		// where buffered PTY output overwrites the restored IsAltScreen state
		// Callbacks will be re-enabled in restoreTerminalContent() after state is fully restored
		window.DisableCallbacks()

		m.Windows = append(m.Windows, window)
		m.LogInfo("[RESTORE] Window %d created: DaemonMode=%v, PTYID=%s", i, window.DaemonMode, shortID(window.PTYID))
	}

	// Restore focused window
	m.FocusedWindow = -1
	if state.FocusedWindowID != "" {
		for i, w := range m.Windows {
			if w.ID == state.FocusedWindowID {
				m.FocusedWindow = i
				break
			}
		}
	}
	// If no focused window matched, focus the first visible window in current workspace
	if m.FocusedWindow < 0 && len(m.Windows) > 0 {
		for i, w := range m.Windows {
			if w.Workspace == m.CurrentWorkspace && !w.Minimized {
				m.FocusedWindow = i
				break
			}
		}
	}

	// Restore workspace focus (window ID -> window index)
	m.WorkspaceFocus = make(map[int]int)
	for workspace, windowID := range state.WorkspaceFocus {
		for i, w := range m.Windows {
			if w.ID == windowID {
				m.WorkspaceFocus[workspace] = i
				break
			}
		}
	}
	m.FocusHistory = session.CloneFocusHistory(state.FocusHistory)

	// Restore window to BSP ID mapping FIRST (before BSP trees)
	// This ensures GetWindowIntID() returns correct IDs when we deserialize trees
	if state.WindowToBSPID != nil {
		m.WindowToBSPID = make(map[string]int)
		for k, v := range state.WindowToBSPID {
			m.WindowToBSPID[k] = v
			m.LogInfo("[RESTORE] WindowToBSPID: %s -> %d", shortID(k), v)
		}
	}
	m.NextBSPWindowID = state.NextBSPWindowID
	m.TilingScheme = layout.AutoScheme(state.TilingScheme)
	// Reattaching is the case this field exists for: the mode is what a user
	// most obviously notices losing, and it was the one part of the tiling state
	// that did not survive.
	//
	// The scrolling columns are set aside first, because entering the mode is
	// what builds the strip, and the strip is built from them.
	m.pendingScrollColumns = nil
	if state.AutoTiling {
		m.adoptScrollColumns(state.WorkspaceScrollColumns)
	}
	m.noteSessionColumns(state.WorkspaceScrollColumns)
	m.ApplyLayoutModeName(state.LayoutMode)
	m.LogInfo("[RESTORE] NextBSPWindowID=%d, TilingScheme=%d, LayoutMode=%s", m.NextBSPWindowID, m.TilingScheme, m.LayoutModeName())

	// Restore BSP trees
	if state.WorkspaceTrees != nil && state.AutoTiling {
		m.WorkspaceTrees = make(map[int]*layout.BSPTree)
		for ws, serialized := range state.WorkspaceTrees {
			if serialized != nil {
				// Convert session.SerializedBSPTree to layout.SerializedBSPTree
				layoutSerialized := &layout.SerializedBSPTree{
					Root:         convertSessionBSPNode(serialized.Root),
					AutoScheme:   serialized.AutoScheme,
					DefaultRatio: serialized.DefaultRatio,
				}
				tree := layoutSerialized.Deserialize()
				m.WorkspaceTrees[ws] = tree
				if tree != nil {
					ids := tree.GetAllWindowIDs()
					m.LogInfo("[RESTORE] BSP tree for workspace %d restored with %d windows: %v", ws, len(ids), ids)
				}
			}
		}
	}
	// The trees just taken are the session's, so none of them is news to send
	// back. See layout_tree_sync.go.
	m.noteSessionTrees()

	// A client joining a scrolling session starts where the session is looking,
	// not at the left end of the strip. The strip is built here rather than left
	// to the first retile because that retile only ever reveals the focused
	// column, which is a different place from wherever the session has actually
	// scrolled to.
	if m.AutoTiling && m.UseScrollingLayout && state.ScrollStrip != nil {
		m.GetOrCreateScrollingLayout().ViewportX = state.ScrollStrip.ViewportX
	}

	// A window created while nothing was attached has never been placed by
	// anyone, and RestoredFromState below suppresses the first retile, so without
	// this it would render as a full-size box over the restored layout.
	m.placeUnplacedWindows(state, m.Windows)

	// A zoomed pane came in holding the box of whichever client zoomed it, at
	// that client's size. The flag is session state and the rectangle is not, so
	// it is recomputed here. It has to be here, because RestoredFromState
	// below suppresses the first retile, which is the only other thing that
	// would have looked.
	if zw := m.zoomedWindow(); zw != nil {
		if m.zoomUsesLayout(zw) {
			// The layout owns the rectangle, and the retile below is suppressed
			// on a restore, so this is the one that has to run: without it the
			// pane keeps whatever rectangle the restore left it with and the
			// camera is never pointed at anything.
			m.zoomRelayout = true
			m.TileAllWindows()
		} else {
			m.applyZoomRect(zw, false)
		}
	}

	// A popup came in the same way and is answered the same way: the mark and
	// the asked-for size are the session's, the box is this client's.
	m.applyPopupRects(false)

	m.MarkAllDirty()
	m.LogInfo("[RESTORE] Restored session state: %d windows, FocusedWindow=%d, AutoTiling=%v, Workspace=%d", len(m.Windows), m.FocusedWindow, m.AutoTiling, m.CurrentWorkspace)

	// Mark that we restored from state. This prevents the first resize from retiling
	// and allows the layout to be preserved as the user left it.
	m.RestoredFromState = true

	// Start in terminal mode so input goes to the focused terminal immediately
	// and mouse events are forwarded to it. Staying in window management mode
	// meant typing did nothing until a click.
	if len(m.Windows) > 0 && m.FocusedWindow >= 0 {
		m.ChooseMode(TerminalMode, ModeCauseRestore)
	}

	return nil
}

// stateUnarranged reports whether anybody has ever laid this session out.
//
// The daemon has no viewport, so a window it creates on its own carries a
// placeholder box and says so with Unplaced. The first client push replaces
// that box with real coordinates and clears the flag. A session whose every
// window is still Unplaced has therefore never been arranged by a client, which
// is what tells a fresh session the daemon pre-populated apart from a session
// the user built. An empty session is unarranged for the same reason.
func stateUnarranged(state *session.SessionState) bool {
	for i := range state.Windows {
		if !state.Windows[i].Unplaced {
			return false
		}
	}
	return true
}

// ApplyStateSync applies a state the daemon sent on its own account: a
// mutation of its own, or the reconcile answer to this client's push. A peer's
// push goes through ApplyStateSyncFrom, which is told whose push it is.
func (m *OS) ApplyStateSync(state *session.SessionState) error {
	return m.ApplyStateSyncFrom(state, "")
}

// ApplyStateSyncFrom applies a state update, from the daemon or from the peer
// named by sourceID. This handles window creation, deletion, and property
// updates.
//
// The origin decides one thing: whether the tiling topology in the state is
// news. The daemon never computes a tree, so a tree arrives either because a
// peer built it, or because the daemon is echoing what some client last
// pushed, this client included. See adoptTopology below.
func (m *OS) ApplyStateSyncFrom(state *session.SessionState, sourceID string) error {
	defer m.adoptFocusReport()
	if state == nil {
		return nil
	}
	// A state older than one already applied, or handed out before the daemon
	// had this client's newest push, is older than what this client shows.
	// Applying it would undo a change here that every other client keeps. See
	// TUIClient.AcceptState.
	if m.DaemonClient != nil && !m.DaemonClient.AcceptState(state) {
		return nil
	}
	fromPeer := sourceID != ""
	// A renumber goes first, so everything below reads the windows and the
	// workspace maps under the numbers the state uses.
	m.adoptWorkspaceRenumbering(state)
	// A switch made elsewhere (tuios select-workspace, another client this
	// one follows) slides like one made here. The workspace being left is
	// kept before anything below changes it. See workspace_slide.go.
	if to := clampWorkspace(state.CurrentWorkspace); to != m.CurrentWorkspace {
		m.beginWorkspaceSlide(m.CurrentWorkspace, to)
	}

	// The daemon now holds what arrived here, which is not necessarily what
	// this client last pushed, so the record of that push no longer describes
	// the daemon and must not be allowed to suppress the next one.
	m.forgetSyncedState()

	// The round trip has landed. Whatever this client asked the daemon to open
	// or close, it is about to learn the answer, so the snapshot it holds from
	// here on is current and may be pushed again. This is also what stops an
	// intent sent from somewhere other than an input (a tape command, say)
	// from leaving the guard set with no push behind it to spend it.
	m.daemonWindowIntent = false

	// Nothing may be pushed while this is being applied. See applyingPeerSync:
	// a layout worked out here because this client disagreed with the arriving
	// one is a local display decision, not news, and sending it is the edge that
	// would close the loop.
	m.applyingPeerSync = true
	m.syncAnswerOwed = false
	m.turnsWithinSync = nil
	// The trees are held to the same rule: a tree this sync reworks is a local
	// display decision unless the sync owes an answer. See treeDerived.
	treeOps := m.treeOpsOn()
	var unsentBefore map[int]bool
	if treeOps {
		unsentBefore = m.unsentTrees()
	}
	defer func() {
		m.applyingPeerSync = false
		// The trees sent from here on were worked out from this state, except
		// the ones the user had changed before it arrived.
		m.treeAnswerBase, m.treeAnswerUser = state.Version, unsentBefore
		defer func() { m.treeAnswerBase, m.treeAnswerUser = 0, nil }()
		if m.syncAnswerOwed {
			m.syncAnswerOwed = false
			// One push for the whole sync, after it has been applied, so the
			// answer that goes out is the settled one rather than a rectangle
			// from the middle of the fold.
			m.SyncStateToDaemon()
		}
		if treeOps {
			m.noteDerivedTrees(unsentBefore)
			// What is left unsent is a change the user made, or a tree for a
			// workspace the session holds none for. Neither is an argument
			// with the state just applied, so neither waits for the next key.
			m.sendTreeOps()
		}
	}()
	// Runs before the answer above is pushed, which then says whether this
	// client moved the focus or the tiling mode away from what the daemon
	// gave it.
	defer m.noteStateGiven(state)

	// Which window was focused before any of this was applied. It is read here
	// rather than beside the focus adoption below because the window list is
	// rebuilt in between, which leaves the old index pointing at whatever
	// happens to sit there now.
	focusBefore := ""
	if m.FocusedWindow >= 0 && m.FocusedWindow < len(m.Windows) {
		focusBefore = m.Windows[m.FocusedWindow].ID
	}
	// A drag holds its pane by index too, and for the same reason it is
	// read before the rebuild. See followHeldPanes.
	held := m.heldPanes()

	// Build maps for efficient lookup
	incomingByID := make(map[string]*session.WindowState)
	for i := range state.Windows {
		ws := &state.Windows[i]
		incomingByID[ws.ID] = ws
	}

	existingByID := make(map[string]*terminal.Window)
	for _, w := range m.Windows {
		existingByID[w.ID] = w
	}

	// Build new window list in the order specified by incoming state
	newWindows := make([]*terminal.Window, 0, len(state.Windows))
	var created []*terminal.Window
	// Windows whose float state this sync moved. A float is a structural layout
	// change, and the tree that carries it is only adopted from some syncs (see
	// adoptTopology below), so the structural half of the peer's toggle is
	// mirrored here once the whole list has been applied.
	var floated, unfloated []*terminal.Window
	// Panes this sync took out of zoom. Zoom is shared and its rectangle is not,
	// so the pane has to be given a rectangle here; the one it was holding is a
	// zoom box, and nothing else in the sync says what should replace it. See
	// applyZoomState.
	var unzoomed []*terminal.Window
	var minimized, restored bool

	for _, ws := range state.Windows {
		if existingWindow, exists := existingByID[ws.ID]; exists {
			// Update existing window
			wasFloating := existingWindow.IsFloating
			wasZoomed := existingWindow.Zoomed
			wasMinimized := existingWindow.Minimized
			m.updateWindowFromState(existingWindow, &ws)
			if wasMinimized != existingWindow.Minimized {
				if existingWindow.Minimized {
					minimized = true
				} else {
					restored = true
				}
			}
			if existingWindow.IsFloating != wasFloating {
				if existingWindow.IsFloating {
					floated = append(floated, existingWindow)
				} else {
					unfloated = append(unfloated, existingWindow)
				}
			}
			if wasZoomed && !existingWindow.Zoomed {
				unzoomed = append(unzoomed, existingWindow)
			}
			newWindows = append(newWindows, existingWindow)
			delete(existingByID, ws.ID) // Mark as handled
		} else {
			// Create new window from another client
			newWindow := m.createWindowFromSync(&ws)
			if newWindow != nil {
				newWindows = append(newWindows, newWindow)
				created = append(created, newWindow)
			}
		}
	}

	// Close windows that were deleted by other client
	var removed []int
	for _, w := range existingByID {
		removed = append(removed, m.GetWindowIntID(w.ID))
		m.closeWindowFromSync(w)
	}

	// Update window list
	m.Windows = newWindows
	if !m.followHeldPanes(held) {
		// Registered after the answer's defer above, so it runs first: the
		// gesture is over before the answer says where the panes are.
		defer m.endLostGesture()
	}

	// MultifocusSet is keyed by window ID and survives the rebuild for windows
	// that still exist; prune IDs no longer present in the synced window list.
	if len(m.MultifocusSet) > 0 {
		present := make(map[string]bool, len(m.Windows))
		for _, w := range m.Windows {
			present[w.ID] = true
		}
		for id := range m.MultifocusSet {
			if !present[id] {
				delete(m.MultifocusSet, id)
			}
		}
		if len(m.MultifocusSet) == 0 {
			m.MultifocusSet = nil
		}
	}

	// Against a daemon that takes the BSP trees as ops, the trees need no gate
	// here: see adoptSessionTrees. What follows is for the scrolling columns,
	// which are still pushed whole (they become an op of their own next), and
	// for the trees against a daemon too old to take ops.
	//
	// Those are computed by clients, never by the daemon's own mutations. The
	// daemon only stores what a client last synced and echoes it back. So a
	// state the daemon sends on its own account that is not strictly newer than
	// the one this client already applied carries this client's own layout,
	// often lagging a change this client has since made: the reconcile answer
	// to a push that raced a daemon-side window creation is the usual case.
	// Adopting that echo wipes the fresh layout. Version counts daemon-side
	// mutations only, so it is the right gate for those: adopt from the daemon
	// only when it has advanced past what this client last saw.
	//
	// A peer's push is the other source, and Version says nothing about it: a
	// client push never advances Version, by design, so what a peer built
	// arrives at the version this client already holds. The broadcast never
	// comes back to its sender, so a state named as a peer's is by construction
	// another client's layout and never an echo of this one's. It is adopted.
	//
	// What this does not settle: two clients changing it inside one round trip
	// of each other, where the later push wins. The trees left that regime by
	// becoming an op; the columns leave it the same way.
	newerState := state.Version > m.DaemonStateVersion
	adoptTopology := newerState || fromPeer

	// Update global state. The name is the daemon's, and a push is how a
	// rename reaches this client. The dock's commands are told too, since
	// they get the name as TUIOS_SESSION.
	renamed := state.Name != "" && m.SessionName != "" && state.Name != m.SessionName
	m.SessionName = state.Name
	if renamed {
		m.SyncDockContext()
	}
	m.adoptSessionLabels(state)
	m.DaemonStateVersion = state.Version
	// A workspace switch adopted from a sync moves which panes are laid out, and
	// the panes it brings on screen were last laid out whenever their workspace
	// was last shown here, under whatever shared-borders setting was in force
	// then. The rectangles in the sync are right, so nothing reads as stale, and
	// the only thing wrong is the border allowance each pane keeps: two rows and
	// two columns of every guest on the workspace, on this client alone. It is
	// the same shape as geometryChanged below, so it is folded into the same
	// retile.
	previousWorkspace := m.CurrentWorkspace
	m.CurrentWorkspace = clampWorkspace(state.CurrentWorkspace)
	m.MasterRatio = state.MasterRatio
	tilingWasOn := m.AutoTiling
	m.AutoTiling = state.AutoTiling
	// A scratch group on the screen stays while the session is still on the
	// workspace it was shown over. The tiling mode the push carries is that
	// workspace's. See BuildSessionState.
	if session.IsScratchWorkspace(previousWorkspace) {
		if m.CurrentWorkspace == max(m.scratchBase, 1) {
			m.scratchBaseTiling = m.AutoTiling
			m.CurrentWorkspace, m.AutoTiling = previousWorkspace, true
		} else {
			m.scratchBaseTiling = m.AutoTiling
			m.leaveScratchWorkspace()
		}
	}
	workspaceChanged := previousWorkspace != m.CurrentWorkspace
	m.adoptWorkspaceMasterRatio(state)
	m.adoptWorkspaceStackRatio(state)
	m.adoptWorkspaceMasterSplits(state)
	m.adoptWorkspaceLayoutMode(state)
	m.adoptWorkspaceHasCustom(state)
	masterRetile := m.adoptWorkspaceMasterLayout(state)

	// Update focused window index
	m.FocusedWindow = -1
	if state.FocusedWindowID != "" {
		for i, w := range m.Windows {
			if w.ID == state.FocusedWindowID {
				m.FocusedWindow = i
				break
			}
		}
	}
	focusAfter := ""
	if m.FocusedWindow >= 0 {
		focusAfter = m.Windows[m.FocusedWindow].ID
	}
	focusChanged := focusAfter != focusBefore
	m.takeFocusEnter(focusChanged)

	// The folded turns, now that the focus is the one this sync names.
	for _, w := range m.turnsWithinSync {
		if m.windowByID(w.ID) == w {
			m.noteAgentTurnWithin(w)
		}
	}
	m.turnsWithinSync = nil

	// Terminal mode with nothing focused is a dead end: keystrokes have no
	// terminal to reach. Closing is the daemon's job, so the drop back to window
	// management after the last window closes happens here.
	if m.FocusedWindow < 0 && m.Mode == TerminalMode {
		m.ChooseMode(WindowManagementMode, ModeCauseNoPane)
	}

	// Update workspace focus map
	m.WorkspaceFocus = make(map[int]int)
	for workspace, windowID := range state.WorkspaceFocus {
		for i, w := range m.Windows {
			if w.ID == windowID {
				m.WorkspaceFocus[workspace] = i
				break
			}
		}
	}
	m.FocusHistory = session.CloneFocusHistory(state.FocusHistory)

	// Update BSP state. Against a daemon too old for tree ops, adopt the
	// window->int-ID map on the same terms as the tree it keys (see
	// adoptTopology), and even then merge rather than replace:
	// a window this client has already mapped keeps its int ID, so a stale echo
	// that omits it (or an already applied one) cannot strip the mapping and
	// force GetWindowIntID to hand out a fresh number. A churned int ID orphans
	// the window's node in the tree, which TileAllWindows then rebuilds from
	// scratch with the spiral scheme, discarding any forced split direction.
	//
	// With tree ops the session's numbering is never taken: adoptSessionTrees
	// reads each leaf through it to a window ID and gives the window this
	// client's own number.
	if !treeOps && adoptTopology && state.WindowToBSPID != nil {
		if m.WindowToBSPID == nil {
			m.WindowToBSPID = make(map[string]int, len(state.WindowToBSPID))
		}
		for id, intID := range state.WindowToBSPID {
			if _, ok := m.WindowToBSPID[id]; !ok {
				m.WindowToBSPID[id] = intID
			}
		}
		// Keep the reverse map consistent with the merge; GetWindowByIntID trusts
		// it as a fast path before falling back to a linear scan.
		m.BSPIDToWindowID = make(map[int]string, len(m.WindowToBSPID))
		for id, intID := range m.WindowToBSPID {
			m.BSPIDToWindowID[intID] = id
		}
	}
	// Never rewind the BSP ID allocator. The counter only has to be unique
	// locally, and taking a lower value from a sync hands the next window an int
	// ID an existing window already holds, which silently merges the two in every
	// tree and layout keyed by it. That is reachable now that a window can appear
	// through a sync rather than only through local creation.
	m.NextBSPWindowID = max(m.NextBSPWindowID, state.NextBSPWindowID)
	m.TilingScheme = layout.AutoScheme(state.TilingScheme)
	m.ApplyLayoutModeName(state.LayoutMode)
	m.adoptSidebarState(state)
	// A peer that showed or hid the rail moved the panes' box. See
	// adoptSidebarVisibility.
	sidebarRetile := m.adoptSidebarVisibility(state)
	// Adopted after the layout mode it is folded together with, and before the
	// staleness check below, which has to run against the inputs the session
	// agrees on rather than the ones this client walked in with.
	geometryChanged := m.adoptPaneGeometry(state)

	// Update BSP trees. With tree ops, from every state that got this far:
	// AcceptState has already dropped any built before this client's own ops
	// landed, and adoptSessionTrees keeps a change not yet sent. Against an
	// older daemon, from a strictly newer daemon state or from a peer, so a
	// lagging echo of this client's own tree cannot clobber the one it just
	// computed (see adoptTopology above).
	treeRetile := false
	if treeOps {
		// A tree replaced on the workspace on screen is laid out again below
		// when the BSP layout is the one drawing it. The custom-layout flag
		// does not hold this back the way it holds back workspaceRetile: a
		// BSP resize sets the flag, but it moves the tree, and the tree it
		// moved is the one that just arrived.
		treeRetile = m.adoptSessionTrees(state) && m.UseBSPLayout && !m.UseScrollingLayout
	} else if adoptTopology && state.WorkspaceTrees != nil && state.AutoTiling {
		m.WorkspaceTrees = make(map[int]*layout.BSPTree)
		for ws, serialized := range state.WorkspaceTrees {
			if serialized != nil {
				layoutSerialized := &layout.SerializedBSPTree{
					Root:         convertSessionBSPNode(serialized.Root),
					AutoScheme:   serialized.AutoScheme,
					DefaultRatio: serialized.DefaultRatio,
				}
				m.WorkspaceTrees[ws] = layoutSerialized.Deserialize()
			}
		}
	}
	// The scrolling columns, on the same terms as the trees. Nil is a peer that
	// did not say, which leaves this client's columns alone.
	// With the columns as ops the session's are taken from every state, for
	// each workspace that holds no unsent change of this client's. See
	// scroll_columns_sync.go.
	stripMoved := false
	if state.WorkspaceScrollColumns != nil && state.AutoTiling {
		switch {
		case m.scrollOpsOn():
			before := colsKey(m.scrollColumnsState()[m.CurrentWorkspace])
			adopted := m.columnsToAdopt(state.WorkspaceScrollColumns)
			m.adoptScrollColumns(adopted)
			m.noteDerivedColumns(adopted)
			stripMoved = colsKey(m.scrollColumnsState()[m.CurrentWorkspace]) != before
		case adoptTopology:
			m.adoptScrollColumns(state.WorkspaceScrollColumns)
		}
	}

	// Mirror the structural half of a float toggled elsewhere. The peer that
	// floated a pane removed it from its own tiling structure and retiled. Its
	// push carries the tree without the leaf and a peer's tree is adopted above,
	// so this is usually already done; it stays for a state that arrives with
	// no tree to adopt, where this client's tree would still hold the leaf and,
	// left there, the tiled panes never fill the box again and every sync reads
	// as a stale layout. RemoveWindow
	// ignores an id a tree does not hold, so every tree is asked, the way
	// adoptSyncedWindows handles a closed pane. A pane tiled again is re-added
	// where this client would add one of its own; on another workspace the
	// tree catches up when that workspace next tiles.
	for _, w := range floated {
		intID := m.GetWindowIntID(w.ID)
		for _, tree := range m.WorkspaceTrees {
			if tree != nil {
				tree.RemoveWindow(intID)
			}
		}
		if m.UseScrollingLayout {
			m.ScrollingOnWindowRemoved(intID)
		}
		// A floating pane draws its own frame, as liftFromLayout gives it on
		// the client that floated it. settleBorderMode skips a floating pane,
		// so without this the peer kept the pane borderless and drew it as
		// tiled: the two clients disagreed on which pane floats.
		w.SetTiled(false)
	}
	for _, w := range unfloated {
		if w.Workspace != m.CurrentWorkspace || !m.AutoTiling {
			continue
		}
		if m.UseScrollingLayout {
			m.ScrollingOnWindowAdded(w)
			continue
		}
		// Master-stack places panes by order, not by the tree, and
		// AddWindowToBSPTree would lay them out as BSP. The peer that tiled
		// the pane placed it, and its rectangles arrive in this sync.
		if !m.UseBSPLayout {
			continue
		}
		if tree := m.WorkspaceTrees[m.CurrentWorkspace]; tree != nil {
			intID := m.GetWindowIntID(w.ID)
			if !slices.Contains(tree.GetAllWindowIDs(), intID) {
				m.AddWindowToBSPTree(w)
			}
		}
	}
	// A pane tiled again takes the border the other tiled panes have, as it
	// does on the client that tiled it.
	if len(unfloated) > 0 {
		m.settleBorderMode(m.CurrentWorkspace)
	}

	// Input mode is not synced: it is per-viewer. Applying another client's mode
	// here would yank this client between window-management and terminal mode
	// whenever anyone else switched.

	// A window the daemon created carries a nominal box, not a position: the
	// daemon has no viewport and says so with Unplaced rather than guessing.
	// Placing it is this client's job and has to happen whether or not tiling is
	// on, because with tiling off nothing else will ever move it and it would
	// render full-screen over everything.
	placedWindows := m.placeUnplacedWindows(state, created)
	placed := len(placedWindows) > 0
	if m.AutoTiling {
		// A pane the client is placing for the first time is a pane appearing, and
		// the layout below is what decides where it appears from. Set only under
		// tiling, and only here rather than inside the placing loop, so the restore
		// path (which adopts a whole session at once and suppresses the retile
		// that would consume these) cannot leave the flag on every pane for
		// whenever the next retile happens to run.
		for _, w := range placedWindows {
			w.Opening = true
		}
	}

	// A pane arriving is the event the launcher's type-it-out path waits on, so
	// it is answered here rather than polled for. It is answered outside the
	// switch below and not inside it: which layout the user has running decides
	// whether a new pane needs retiling, and has nothing to say about whether a
	// command line was waiting for it. Seeding from inside the tiling branch
	// meant Tab typed nothing at all for anyone with tiling off.
	m.seedAdoptedWindows(created)

	// A sync that changes which windows exist also has to be absorbed by the
	// layout, not just by the window list: a new window needs a slot in the
	// tiling structure and a closed one leaves its tile behind. Retiling is what
	// turns a daemon-side lifecycle change into something the renderer has
	// actually absorbed.
	//
	// placed is still consulted separately from created and removed, because the
	// two are not the same question: a window can arrive in this client's list on
	// a sync that places it and a sync that does not, and it is the placing that
	// the layout has to absorb. It no longer fires on the daemon's repeat
	// broadcasts of a creation, which placeUnplacedWindows now declines to act on;
	// before it did, and this branch existed to fold a pane the repeat had
	// teleported back out of its tile into the layout again.
	switch {
	case m.AutoTiling && (len(created) > 0 || len(removed) > 0 || placed):
		m.adoptSyncedWindows(created, removed, placed, focusBefore)
	case placed:
		// Untiled, so there is nothing to retile, but the geometry this client
		// just chose is news to the daemon. A new TML surface goes in front,
		// even when the focus stays where it was.
		m.RaiseNewSurfaces(placedWindows)
		m.SyncStateToDaemon()
	}

	// A pane this client has just placed, and that the sync has focused, has to
	// be the pane the zoom is on.
	//
	// A zoomed workspace shows one pane. Focus arrives here by assignment
	// rather than through FocusWindow, so the handover that key presses get
	// never ran: a pane created while zoomed was focused underneath somebody
	// else's zoom, which is a pane you are typing into and cannot see.
	//
	// Only for a pane this client placed. A peer moving its focus says nothing
	// about where this client's zoom should be, and dragging the zoom around on
	// every sync is the bug ZoomFollowsFocus is careful not to be. See the note
	// there about focus applied by sync.
	// After the retile rather than before it, because the retile is where a
	// forced split (ctrl+b | and ctrl+b -) inserts the pane on the side it was
	// asked for. Retiling ahead of it would insert the pane through the tree's
	// repair path instead and lose the direction.
	//
	// It needs no push of its own: a push inside a sync is held and sent once
	// at the end (see applyingPeerSync), and that one carries whatever this
	// leaves behind.
	if placed {
		for _, w := range placedWindows {
			if m.FocusedWindow >= 0 && m.FocusedWindow < len(m.Windows) && m.Windows[m.FocusedWindow] == w {
				m.ZoomFollowsFocus(m.FocusedWindow)
				break
			}
		}
	}

	// The strip as the session has it, taken before the retile below rather than
	// after it: that retile lays the strip out from the offset and the focused
	// column, so giving it the session's answers first is one pass over the
	// panes instead of two, and on a workspace switch, which is the case that
	// retiles, the strip it lays out is then the one this sync named. A sync
	// that moved neither leaves it alone.
	//
	// And after adoptSyncedWindows above, deliberately. That retile is a
	// recompute, not a decision, and a recompute can move the strip's offset as
	// a side effect; the session's offset written over it here is what keeps
	// that side effect off the wire, because the push this sync owes carries
	// what the session said and not what the retile happened to leave. The
	// offset stays a snapshot field a retile can write, so this ordering is the
	// only thing telling the two apart. The end state is an op, "the user
	// scrolled the strip to X", after which a recompute has nothing to say.
	m.adoptScrollStrip(state.ScrollStrip, focusChanged, focusChanged && slices.ContainsFunc(created, func(w *terminal.Window) bool {
		return w.ID == focusAfter
	}))

	// A sync carries the peer's pane rectangles, and a rectangle is not shared
	// state: it is what the peer's own render size and the shared tree came to
	// between them. Adopting it is right for a pane this client has never
	// placed, and wrong the moment the two clients are not the same size.
	//
	// So the adopted geometry is checked against the box tiling is supposed to
	// fill, in both directions. The check used to ask only whether a pane
	// overflowed the viewport, which catches a peer that is larger and misses a
	// peer that is smaller entirely: 30-column panes sit happily inside a
	// 120-column screen, so a client whose session had just grown back adopted
	// the departing peer's cramped layout and kept it. On screen that is a
	// full-width dock with the panes still huddled in the corner, which is what
	// "the borders don't come back" looks like.
	// geometryChanged forces the retile the staleness check cannot always see:
	// flipping shared borders with the gap pinned changes every tiled pane's
	// guest grid without moving a single rectangle.
	//
	// Zoom is answered on the same terms and in the same settlement. The flag
	// arrived in this sync and the box it implies is this client's own, so
	// applyZoomState recomputes it here rather than letting the peer's
	// rectangle through; and a pane the sync took out of zoom is handed back to
	// the layout, which is what zoomRetile says. One settlement for both, so a
	// pane the unzoom returns to the tiling is told the tiled size once instead
	// of being told the pre-zoom size on the way there.

	// A workspace switch adopted from a sync retiles for the border allowance (see
	// workspaceChanged above), and a workspace holding a custom layout is the one
	// case where that is wrong: the rectangles a user arranged arrive in this same
	// sync, and the retile replaces them with the tiler's. SwitchToWorkspace
	// already gives a local switch the other answer (settle the border mode, move
	// nothing), and this gives that answer to the switch that arrives over the
	// wire. Without it the flag reaching this client saves nothing: the client
	// whose user pressed the key keeps the layout and every peer retiles it away.
	workspaceRetile := workspaceChanged
	if workspaceRetile && m.AutoTiling && m.WorkspaceHasCustom[m.CurrentWorkspace] {
		workspaceRetile = false
		m.settleBorderMode(m.CurrentWorkspace)
	}

	zoomRetile := false
	m.settleSizes(func() {
		// A popup that arrived in this sync, and every popup already open, is
		// centred against this client's own bounds. Unconditional for the reason
		// applyZoomState is: the box moves when the region does, not only when
		// the flag changes.
		m.applyPopupRects(false)
		zoomRetile = m.applyZoomState(unzoomed)
		// Tiling switched by a peer. The rectangles arrive in this sync, but the
		// border each pane draws is this client's own flag, and nothing else
		// here writes it: a peer turning tiling off left every pane on this
		// client borderless, with no dividers between them, until something
		// happened to retile. Off clears the flag everywhere, the way the local
		// switch does; on settles it where the layout can say what it should be.
		switch {
		case tilingWasOn && !m.AutoTiling:
			for _, w := range m.Windows {
				w.SetTiled(false)
			}
		case !tilingWasOn && m.AutoTiling:
			m.settleBorderMode(m.CurrentWorkspace)
		}
		if m.AutoTiling && len(m.Windows) > 0 && len(created) == 0 && len(removed) == 0 &&
			(geometryChanged || workspaceRetile || zoomRetile || treeRetile || masterRetile || sidebarRetile ||
				m.tiledLayoutStale() || (treeOps && m.bspRectsOffTree())) {
			m.TileAllWindows()
		}
		// Floating panes keep their own rectangles, so a rail that opened
		// over them only has to keep them in view.
		if sidebarRetile && !m.AutoTiling {
			m.ClampWindowsToView()
		}
	})

	// A tree or a zoom the daemon changed itself (swap-window, resize-window,
	// zoom-window) moved the panes, and the push this sync owes carries
	// no rectangles of a layout this client did not make. The daemon's copy
	// of the rectangles is then the old layout's, which list-windows and
	// herdr's pane.layout report, so the new ones are sent. Every client of
	// the session lays the tree out in the same box, so they agree.
	//
	// Only for a change the daemon made (SessionState.DaemonLayout). A tree
	// op of another client reaches this client with no source too, ahead of
	// that client's push. Pushing on it sent this client's older snapshot,
	// which landed after that push and undid it: a pane moved to another
	// workspace went back, and a minimise or a float was lost.
	if state.DaemonLayout > m.daemonLayoutSeen {
		m.daemonLayoutSeen = state.DaemonLayout
		if treeRetile || zoomRetile {
			m.SyncStateToDaemon()
		}
	}
	// The same for a strip the session changed on the workspace on screen:
	// the daemon writes no rectangles for it while a TUI is attached
	// (arrange_engine.go flush), so the ones this client laid it out at are
	// sent, or list-windows reports the strip as it was.
	if stripMoved && m.AutoTiling && m.UseScrollingLayout {
		m.SyncStateToDaemon()
	}

	// A pane a switch to an empty workspace asked for has arrived.
	m.settlePaneRequests()

	// After the sizes settle, so a pane primed here takes its snapshot at
	// the size it is shown at.
	m.reconcilePaneStreams()

	if minimized {
		m.notifyDockWindowVisibility(session.EventWindowMinimized)
	}
	if restored {
		m.notifyDockWindowVisibility(session.EventWindowRestored)
	}

	// A focus this sync moved was moved somewhere else: by another client, a
	// verb or the daemon. The daemon fires the hook for it and this client
	// stays silent on session-side hooks (see firesHere), so FocusWindow's
	// notice never happens here. A dock component watching the focus is drawn
	// by this client and has to refresh in it, whichever side moved the focus.
	// Last, so the rail section is told the pane and the size this sync left.
	if focusChanged {
		m.NotifyDockEvent(string(hooks.AfterFocusChange))
	}

	m.MarkAllDirty()
	return nil
}

// adoptWorkspaceMasterRatio takes the session's per-workspace master ratios onto
// this client.
//
// Entries are merged rather than replacing the map. Nothing ever removes one, so
// a merge loses nothing, and a sync that lags a ratio this client has just moved
// cannot take that ratio away again. A state that says nothing (a peer too old
// to send the field, or a client that had tiling off) leaves what this client
// holds alone, which is what makes the field additive: MasterRatio still carries
// the ratio in force on the workspace the state names, and RestoreWorkspaceLayout
// still falls back to the configured ratio for a workspace nobody has a value
// for, exactly as it did before this existed.
func (m *OS) adoptWorkspaceMasterRatio(state *session.SessionState) {
	if m.WorkspaceMasterRatio == nil {
		m.WorkspaceMasterRatio = make(map[int]float64, len(state.WorkspaceMasterRatio))
	}
	maps.Copy(m.WorkspaceMasterRatio, state.WorkspaceMasterRatio)
}

// adoptWorkspaceStackRatio is adoptWorkspaceMasterRatio for the stack ratios,
// merged on the same terms: a state that says nothing leaves what this client
// holds alone, and an entry that is present wins.
func (m *OS) adoptWorkspaceStackRatio(state *session.SessionState) {
	if len(state.WorkspaceStackRatio) == 0 {
		return
	}
	if m.WorkspaceStackRatio == nil {
		m.WorkspaceStackRatio = make(map[int]float64, len(state.WorkspaceStackRatio))
	}
	maps.Copy(m.WorkspaceStackRatio, state.WorkspaceStackRatio)
}

// adoptWorkspaceMasterSplits is adoptWorkspaceStackRatio for the splits of the
// other master-stack panes, merged on the same terms.
func (m *OS) adoptWorkspaceMasterSplits(state *session.SessionState) {
	if len(state.WorkspaceMasterSplits) == 0 {
		return
	}
	if m.WorkspaceMasterSplits == nil {
		m.WorkspaceMasterSplits = make(map[int]layout.MasterSplits, len(state.WorkspaceMasterSplits))
	}
	for ws, sp := range state.WorkspaceMasterSplits {
		m.WorkspaceMasterSplits[ws] = sp.Clone()
	}
}

// adoptWorkspaceLayoutMode takes the session's per-workspace layout modes onto
// this client, merged on the same terms as the ratios beside it: a state that
// says nothing about a workspace leaves what this client holds alone, and an
// entry that is present wins. An older peer that never sends the field changes
// nothing, which is what makes it additive.
func (m *OS) adoptWorkspaceLayoutMode(state *session.SessionState) {
	if len(state.WorkspaceLayoutModes) == 0 {
		return
	}
	if m.WorkspaceLayoutMode == nil {
		m.WorkspaceLayoutMode = make(map[int]string, len(state.WorkspaceLayoutModes))
	}
	maps.Copy(m.WorkspaceLayoutMode, state.WorkspaceLayoutModes)
}

// adoptWorkspaceHasCustom takes the session's custom-layout flags onto this
// client.
//
// Merged rather than replacing the map, exactly as the ratios beside it are: a
// state that says nothing about a workspace (an older peer, or a client that
// never heard of it) leaves what this client holds alone, which is what makes
// the field additive and what lets a workspace nobody has an entry for still
// mean "the tiler owns it", as it did before this existed. An entry that is
// present wins, false included, because a client that stopped a workspace being
// custom is saying so.
func (m *OS) adoptWorkspaceHasCustom(state *session.SessionState) {
	if m.WorkspaceHasCustom == nil {
		m.WorkspaceHasCustom = make(map[int]bool, len(state.WorkspaceHasCustom))
	}
	maps.Copy(m.WorkspaceHasCustom, state.WorkspaceHasCustom)
}

// adoptSidebarState takes the rail as the session has it. A zero width is a
// client with no preference of its own rather than a request to narrow the
// rail, so it is left alone; the collapsed flag is adopted as it stands.
//
// Adopting it can change what this client keeps for its own chrome, which the
// session's reserve is settled from. Announcing that is the caller's job and
// not this one's: nothing may be sent from inside a sync, so the announce
// happens once the sync has been applied. See the StateSyncMsg case in
// update.go.
func (m *OS) adoptSidebarState(state *session.SessionState) {
	// The width is deliberately not taken. It is this viewer's preference, not
	// the session's: it says how much of this screen the rail may have, and it
	// already has a home of its own in the sidebar state file, whose whole
	// argument is that these are preferences of this user's sidebar rather than
	// session data.
	//
	// Adopting it made the rail a property of whatever you were looking at. Hop
	// to a session on another machine and the rail changed width, because you
	// inherited the width whoever last used that session left it at. Nothing
	// about your screen changed, so nothing about your rail should.
	//
	// Two clients with different rails is not a problem the session has to
	// solve. Each announces its own chrome and the daemon settles the pane box
	// against all of them, so the cost of disagreeing is a band of empty ground
	// for the client with the narrower rail, which is a fair price for a rail
	// that stays where you put it.
	m.SidebarCollapsed = state.SidebarCollapsed
}

// updateWindowFromState updates an existing window with state from sync
func (m *OS) updateWindowFromState(w *terminal.Window, ws *session.WindowState) {
	// An unplaced box is the daemon saying it had to write a number somewhere,
	// not a position anyone chose (see placeUnplacedWindows), and this client has
	// already answered that question: a window that reaches this function exists
	// here, so it was placed when it arrived. The answer simply has not reached
	// the daemon yet, because the daemon re-broadcasts the creating state after
	// any mutation that follows it, and that broadcast still carries the flag.
	//
	// So the geometry in it is not news, it is the question being asked again.
	// Adopting it drops a full-size pane on top of an otherwise clean split a few
	// frames after the pane opened. Placing the window a second time would
	// repair the geometry only by throwing the pane back to the raw placement
	// box mid-animation. Declining the box here is what makes placing once
	// correct.
	// The zoomed rectangle is declined for a second reason: it is the content
	// region of whichever client zoomed the pane, at that client's size, and a
	// rectangle is not shared state (see the retile at the end of
	// ApplyStateSync). The flag is adopted below and applyZoomState recomputes
	// the box against this client's own bounds.
	// A popup's box is declined for the same reason, and it is a stronger case:
	// the box is derived entirely from the size the caller asked for and this
	// client's content region, so a peer's rectangle carries nothing this client
	// could want. See popupRect.
	adoptGeometry := !ws.Unplaced && !ws.Zoomed && !ws.Popup
	// A pane the pointer is dragging belongs to the pointer until the drop.
	// See LiveWindowDrag. The daemon's rectangle is not taken as the slot
	// either: it can lag this client's own layout, and the slot the drop uses
	// is the one the layout pass records (noteDragSlot).
	if adoptGeometry && w == m.LiveWindowDrag() {
		adoptGeometry = false
	}

	// A pane that is sliding is drawn where its animation has it, and the
	// animation lands it on the target and resizes the guest once when it
	// gets there. The rectangle in a sync is a target, not a frame: writing it
	// on the window drew the pane at that rectangle for one frame, the next
	// tick of the animation put it back mid-slide, and the guest was resized
	// twice on the way. So a sliding pane is turned toward the sync's
	// rectangle instead. That is nothing at all when the sync is this
	// client's own layout coming back, which is the usual case: the push
	// carries each animation's target. See BuildSessionState.
	if adoptGeometry {
		if anim := m.snapInFlight(w); anim != nil {
			anim.Retarget(ws.X, ws.Y, ws.Width, ws.Height, 0, m.layoutClock())
			adoptGeometry = false
		}
	}

	// Check if size changed
	sizeChanged := adoptGeometry && (w.Width != ws.Width || w.Height != ws.Height)

	// Update all properties
	//
	// A watched pane's title comes from its own output, which this client reads
	// as it arrives. A sync was built earlier, so its title can be older: it put
	// the last title back, and the pane kept it until the program set another.
	// A state change sends a sync, so a title that changed the agent's state
	// lost this race often. Only a pane this client does not watch takes it.
	if !w.DaemonMode || w.PTYID == "" || !m.SubscribedPTYs[w.PTYID] {
		w.SetTitle(ws.Title)
	}
	adoptWindowHost(w, ws.Host)
	m.takeDaemonCwd(w, ws)
	m.takeDaemonDnD(w, ws)
	m.noteHostEnded(ws)
	m.noteHostKeysLost(ws)
	w.HostLink = ws.HostLink
	w.ScreenStopped = ws.ScreenStopped
	w.Recording = ws.Recording
	w.CustomName = ws.CustomName
	if adoptGeometry {
		w.X = ws.X
		w.Y = ws.Y
		w.Width = ws.Width
		w.Height = ws.Height
	}
	w.Z = ws.Z
	w.Workspace = ws.Workspace
	w.Minimized = ws.Minimized
	w.MinimizedAt = ws.MinimizedAt
	// A float is layout intent: without it this client tiles the pane a peer
	// floated back into the box and destroys the float everywhere.
	w.IsFloating = ws.IsFloating
	// Zoom is layout intent too, and the caller watches for it changing so the
	// rectangle can be recomputed here rather than adopted. See applyZoomState.
	w.Zoomed = ws.Zoomed
	// A popup is layout intent too. Its box is declined above for the reason the
	// zoom box is, and applyPopupRects recomputes it here.
	w.IsPopup = ws.Popup
	w.IsScratch = ws.Scratch
	w.ScratchName = ws.ScratchName
	w.Rail = ws.Rail
	w.Stack, w.StackIndex = ws.Stack, ws.StackIndex
	w.Kind, w.URI = ws.Kind, ws.URI
	w.PopupWidth = ws.PopupWidth
	w.PopupHeight = ws.PopupHeight
	w.PopupDim = ws.PopupDim
	w.PreZoomX = ws.PreZoomX
	w.PreZoomY = ws.PreZoomY
	w.PreZoomWidth = ws.PreZoomW
	w.PreZoomHeight = ws.PreZoomH
	w.PreMinimizeX = ws.PreMinimizeX
	w.PreMinimizeY = ws.PreMinimizeY
	w.PreMinimizeWidth = ws.PreMinimizeW
	w.PreMinimizeHeight = ws.PreMinimizeH
	// A pane this client streams has its screen flag set by its own emulator,
	// at the byte the program switched screens. The daemon's copy is only what
	// some client last pushed, and a client pushes on input, not when a program
	// switches screens. A program started with `tuios new-window -- prog`
	// takes the alternate screen after the last push, so every later broadcast
	// carried the normal screen. Adopting it flipped the flag back mid-stream,
	// and the graphics passthrough read that as the program having left the
	// alternate screen: it deleted the program's images, and a program that
	// sends frames only on damage never placed them again.
	if !m.SubscribedPTYs[w.PTYID] {
		w.SetAltScreen(ws.IsAltScreen)
	}
	fromState, fromQuiet, fromKind := w.AgentState, w.AgentQuiet, w.AgentKind
	prevSeq := w.AgentCompletionSeq
	copyAgentWire(w, ws)
	// A silent pane is drawn as unknown, the state it is shown as. See
	// session.WindowState.ShownAgentState.
	shown := string(ws.ShownAgentState())
	if shown == w.AgentState && ws.CompletionSeq > prevSeq {
		// A whole turn fell between two snapshots. See noteAgentTurnWithin.
		// Inside a sync it waits for the sync's focus. See turnsWithinSync.
		if m.applyingPeerSync {
			m.turnsWithinSync = append(m.turnsWithinSync, w)
		} else {
			m.noteAgentTurnWithin(w)
		}
	}
	// Last, and it adopts AgentState itself: an alert raised from here reads the
	// message and harness above, which have to be the ones that arrived with the
	// state rather than the ones it replaced.
	m.noteAgentState(w, shown)
	m.noteQuietLifted(w, fromState, fromQuiet, fromKind)
	m.markHostProgramStatus()
	w.ForegroundCmd = ws.ForegroundCmd
	m.noteMachineOffer(w, ws.SSHOffer)
	// The shell's pid, as the daemon that spawned it knows it, and the only
	// second source a daemon-backed pane has for the directory it reports over
	// OSC 7. A locally spawned pane records its own at spawn time, so the daemon
	// has nothing to say about one and must not clear it: only a pane with a
	// daemon PTY takes this. Zero is "nobody knows", which leaves the pane
	// exactly as it was. See session.WindowState.ShellPID.
	if w.PTYID != "" {
		w.ShellPgid = ws.ShellPID
	}

	if renderTraceEnabled && !sizeChanged {
		traceSync(w, ws.IsAltScreen, false, w.Width, w.Height, "SetAltScreen; no resize")
	}

	if sizeChanged {
		// Resize the emulator and tell the daemon, through the one function that
		// does both and records what the PTY was told.
		//
		// Doing the two halves by hand here is what broke a new pane's size: this
		// path resized the real PTY without touching the announcement record, so
		// the record still named the size the pane had before. The retile that
		// followed asked for that same size again, Window.Resize saw its own
		// record already matching and announced nothing, and the emulator went to
		// the pane's size while the shell stayed at the size this line had just
		// given it. A whole-screen pane then ran an 80x24 shell.
		//
		// Window.Resize also holds the window's I/O lock across the emulator
		// resize, which this path needs and which is easy to drop when the call
		// is spelled out by hand: Terminal has no lock of its own, the daemon
		// outputWriter goroutine writes the cell buffer under ioMu and the
		// renderer reads it under RLockIO, and resizing reallocates every line in
		// that buffer. An unlocked resize tears the buffer out from under a
		// concurrent write or render and the pane composites as empty cells,
		// which renderTerminal then caches; an idle shell emits nothing to
		// re-dirty it, so the pane stays blank.
		//
		// This path is reached on every daemon state sync, and any input in a
		// daemon session syncs state, so a focus change is the common trigger.
		w.Resize(ws.Width, ws.Height)

		// While a tape is building a layout, re-fetch the pane's content from the
		// daemon after the resize. Resizing the local emulator reflows whatever
		// cells the client already held, but those can be stale or empty: when a
		// pane is split, the SOURCE pane shrinks and re-syncs here, and if its
		// output landed while the client was mid-build (so the render tick dropped
		// it) the local buffer is blank and the reflow keeps it blank, with an
		// idle shell emitting nothing to re-dirty it. The daemon holds the
		// authoritative screen, so pull it. Gated to script playback so an
		// interactive resize drag (which syncs sizes rapidly) never pays for a
		// per-motion round-trip.
		if m.ScriptMode && w.DaemonMode && w.PTYID != "" && m.DaemonClient != nil {
			if state, err := m.DaemonClient.GetTerminalState(w.PTYID, m.SnapshotScrollback, m.snapshotHave(w)); err == nil && state != nil {
				m.restoreTerminalContent(w, state)
			}
			w.HasNewOutput.Store(true)
		}

		w.InvalidateCache()
		w.MarkContentDirty()

		if renderTraceEnabled {
			traceSync(w, ws.IsAltScreen, true, w.ContentWidth(), w.ContentHeight(),
				"SetAltScreen; Terminal.Resize under LockIO; cache invalidated")
		}
	}
}

// adoptWindowState copies the daemon's view of a window onto a freshly built
// live one. Restoring a session and adopting a window the daemon pushed are the
// same copy, and it lives here so the two cannot drift: the agents section went
// empty for the session you were attached to because the restore path knew
// about the layout fields and not the agent ones, which are the only way agent
// state reaches the session this client owns.
func adoptWindowState(window *terminal.Window, ws session.WindowState) {
	window.CustomName = ws.CustomName
	window.Workspace = ws.Workspace
	window.Minimized = ws.Minimized
	window.MinimizedAt = ws.MinimizedAt
	// A float is layout intent, not a rectangle: a peer that does not know a
	// pane floats tiles it back into the box. See WindowState.IsFloating.
	window.IsFloating = ws.IsFloating
	// Zoom is the same kind of intent, and the same rule: the flag is adopted
	// and the rectangle it implies is this client's to compute. See
	// WindowState.Zoomed.
	window.Zoomed = ws.Zoomed
	// A popup is a float with a lifetime, and the same split applies: the mark
	// and the asked-for size are adopted, the box is recomputed. See
	// WindowState.Popup.
	window.IsPopup = ws.Popup
	window.IsScratch = ws.Scratch
	window.ScratchName = ws.ScratchName
	window.Rail = ws.Rail
	window.Stack, window.StackIndex = ws.Stack, ws.StackIndex
	window.Kind, window.URI = ws.Kind, ws.URI
	window.PopupWidth = ws.PopupWidth
	window.PopupHeight = ws.PopupHeight
	window.PopupDim = ws.PopupDim
	window.PreZoomX = ws.PreZoomX
	window.PreZoomY = ws.PreZoomY
	window.PreZoomWidth = ws.PreZoomW
	window.PreZoomHeight = ws.PreZoomH
	window.PreMinimizeX = ws.PreMinimizeX
	window.PreMinimizeY = ws.PreMinimizeY
	window.PreMinimizeWidth = ws.PreMinimizeW
	window.PreMinimizeHeight = ws.PreMinimizeH
	window.SetAltScreen(ws.IsAltScreen) // also drives mouse event forwarding
	window.AgentState = string(ws.ShownAgentState())
	copyAgentWire(window, &ws)
	window.ForegroundCmd = ws.ForegroundCmd
	// The shell's pid, as the daemon that spawned it knows it, and the only
	// second source a daemon-backed pane has for the directory it reports over
	// OSC 7. A locally spawned pane records its own at spawn time, so the daemon
	// has nothing to say about one and must not clear it: only a pane with a
	// daemon PTY takes this. Zero is "nobody knows", which leaves the pane
	// exactly as it was. See session.WindowState.ShellPID.
	if window.PTYID != "" {
		window.ShellPgid = ws.ShellPID
	}
}

// newWindowFromState builds a live daemon window from the daemon's record of
// it. Restoring a session and adopting a window a sync pushed build the window
// the same way, so both call this and add only what differs: the restore
// suppresses callbacks until the content is back, and the sync wires the PTY.
func (m *OS) newWindowFromState(ws *session.WindowState) *terminal.Window {
	window := terminal.NewDaemonWindow(
		ws.ID,
		ws.Title,
		ws.X, ws.Y,
		ws.Width, ws.Height,
		ws.Z,
		ws.PTYID,
		m.PTYDataChan,
		m.Settings.ScrollbackLines,
	)
	if m.streamTap != nil {
		// The tap's renderer keeps the history and draws the screen: this
		// copy only needs what the model reads (title, cwd, alternate screen,
		// notifications, the clipboard), not a second full parse.
		window.DiscardScrollback()
		window.KeepModesOnly()
	}
	adoptWindowHost(window, ws.Host)
	m.takeDaemonCwd(window, ws)
	m.takeDaemonDnD(window, ws)
	m.noteHostEnded(ws)
	m.noteHostKeysLost(ws)
	window.HostLink = ws.HostLink
	window.ScreenStopped = ws.ScreenStopped
	window.Recording = ws.Recording

	caps := m.hostCaps()
	if caps.CellWidth > 0 && caps.CellHeight > 0 {
		window.SetCellPixelDimensions(caps.CellWidth, caps.CellHeight)
	}

	adoptWindowState(window, *ws)
	m.noteMachineOffer(window, ws.SSHOffer)

	m.installPassthroughs(window)
	m.setupCwdWatch(window)
	return window
}

// createWindowFromSync creates a new window from sync state
func (m *OS) createWindowFromSync(ws *session.WindowState) *terminal.Window {
	// Safety check for empty IDs
	if ws.ID == "" || ws.PTYID == "" {
		return nil
	}

	window := m.newWindowFromState(ws)

	// Set up PTY handlers if we have a daemon client
	if m.DaemonClient != nil {
		m.wireDaemonPTY(window, func() { m.primePaneFromDaemon(window) })
		window.EnableCallbacks()
	}

	// Every window a daemon session shows now arrives through here, including the
	// ones this user asked for, so this is where the new-window hook belongs.
	m.FireHook(hooks.AfterNewWindow, window.ID, window.Title())

	return window
}

// closeWindowFromSync tears down a window the daemon has removed from the window
// set. This is now the only teardown a daemon session performs, including for a
// close the user asked for, so it has to release everything the window is
// referenced from and not just its PTY subscription: an animation still holding
// the pointer keeps the whole window alive and keeps animating a window that is
// gone, and a stale BSP id mapping hands a later window an id this one still
// owns.
func (m *OS) closeWindowFromSync(w *terminal.Window) {
	m.clearNvimNavigation(w.ID)
	m.dndWindowClosed(w.ID)
	m.pipSourceClosed(w)
	if m.DaemonClient != nil && w.PTYID != "" {
		m.unsubscribeFromPTY(w)
	}

	if m.WindowToBSPID != nil {
		intID := m.GetWindowIntID(w.ID)
		delete(m.WindowToBSPID, w.ID)
		if m.BSPIDToWindowID != nil {
			delete(m.BSPIDToWindowID, intID)
		}
	}

	if m.SixelPassthrough != nil {
		m.SixelPassthrough.ClearWindow(w.ID)
	}
	m.kittySymbols.forget(w.ID)
	if m.KittyPassthrough != nil {
		m.KittyPassthrough.OnWindowClose(w.ID)
		if data := m.KittyPassthrough.FlushPending(); len(data) > 0 {
			m.KittyPassthrough.WriteToHost(data)
		}
	}

	if len(m.Animations) > 0 {
		kept := make([]*ui.Animation, 0, len(m.Animations))
		for _, anim := range m.Animations {
			if anim.Window != w {
				kept = append(kept, anim)
			}
		}
		m.Animations = kept
	}

	w.Close()
}

// placeUnplacedWindows gives a position and size to every window in firstSeen
// that the daemon marked Unplaced, and returns the ones it placed.
//
// The daemon creates windows but has no viewport to place them in, so it hands
// over a nominal box and says the box is not a decision. Only a client can turn
// that into a position, and it does so with exactly the rule it uses for a window
// it was asked for directly. The flag is cleared implicitly: the client's next
// sync never sets Unplaced, so placing a window and pushing the result is what
// tells the daemon the question has been answered.
//
// firstSeen is the set of windows this client has only just learned about, and
// it is a restriction, not a hint: a window outside it is left alone even while
// the daemon still calls it unplaced. The daemon re-broadcasts the creating
// state after a following mutation, a focus change or a PTY resize, and that
// broadcast still carries Unplaced until this client's placing push has landed.
// Placing again on that echo teleports a pane the client has already placed and
// tiled back to the raw placement box a few frames in, which tears a newly
// opened pane out of its open animation and restarts it from the middle of the
// screen. Answering the question once is also all the daemon
// ever asked for.
func (m *OS) placeUnplacedWindows(state *session.SessionState, firstSeen []*terminal.Window) []*terminal.Window {
	byID := make(map[string]*terminal.Window, len(firstSeen))
	for _, w := range firstSeen {
		byID[w.ID] = w
	}

	var placed []*terminal.Window
	for i := range state.Windows {
		if !state.Windows[i].Unplaced {
			continue
		}
		w := byID[state.Windows[i].ID]
		if w == nil {
			continue
		}
		// A popup is not placed where a new pane would be. Its box is the one
		// the caller asked for, centred, and computing it here rather than
		// letting the generic placement run and correcting it afterwards is
		// what stops the popup being drawn once at half the screen before it
		// settles.
		x, y, width, height := m.NewWindowPlacement()
		if w.IsPopup {
			x, y, width, height = m.popupRect(w)
		} else if bw, bh, tiled, ok := m.newPaneBox(w); ok && w.Workspace == m.CurrentWorkspace && !w.IsFloating {
			// The box the layout is about to give it, which is the size
			// the daemon started its process at when this client asked for
			// the window. The floating placement box first and the tile
			// after were two resizes of a shell that was still starting,
			// and zsh drew its prompt twice (#1205).
			width, height = bw, bh
			w.Tiled = tiled
		}
		w.X, w.Y = x, y
		// Resize rather than assigning the size and telling the daemon by hand:
		// it resizes the emulator and announces the same number downstream, and
		// it records that number as the size the PTY now has. Announcing without
		// recording is what left a new pane's shell at the placement box: this
		// loop runs again on a repeat of the creating sync, shrinking the real
		// PTY back down, and the retile that follows asked for a size the stale
		// record already claimed to have sent, so nothing reached the shell.
		//
		// Resize also holds the window's I/O lock across the emulator resize,
		// which this path needs: the emulator has no lock of its own, the daemon
		// outputWriter goroutine writes its cell buffer under ioMu and the
		// renderer reads it under RLockIO, and resizing reallocates every line in
		// that buffer. Resizing unlocked tore the buffer out from under an
		// in-flight write and the pane composited as empty cells, which
		// renderTerminal then cached; an idle shell emits nothing to re-dirty it,
		// so the pane stayed blank.
		//
		// Every window this loop touches is newly created by the daemon and is
		// already subscribed by the time the placing sync arrives, so a pane
		// that has printed anything at all (a shell prompt is enough) has output
		// in flight here.
		w.Resize(width, height)
		w.InvalidateCache()
		placed = append(placed, w)
	}
	return placed
}

// adoptSyncedWindows brings the tiling layout in line with a window set that a
// state sync just changed, then retiles.
//
// The BSP path needs no help placing a window it has not seen: TileAllWindows
// already inserts windows missing from the tree and rebuilds a tree still
// holding windows that are gone. The scrolling layout has no such repair, so its
// columns are added and removed here before the retile.
//
// The resulting geometry is this client's, derived from its own viewport, so it
// is pushed back: the daemon's copy of the layout is whatever a client last told
// it, and after a daemon-side lifecycle change that copy is a layout for a
// different set of windows.
//
// placed is true when this sync re-placed a window the daemon still had marked
// Unplaced. It forces a retile on its own because a re-placed window has been
// knocked out of the tiling layout back to a raw placement box, which the tree
// path cannot detect from created/removed alone (the window already exists in
// the tree); only re-running the layout folds it back in.
func (m *OS) adoptSyncedWindows(created []*terminal.Window, removed []int, placed bool, focusBefore string) {
	if len(created) == 0 && len(removed) == 0 && !placed {
		return
	}

	if m.UseScrollingLayout {
		for _, intID := range removed {
			m.ScrollingOnWindowRemoved(intID)
		}
		for _, w := range created {
			if w.Workspace == m.CurrentWorkspace && !w.Minimized && !w.IsFloating {
				m.ScrollingOnWindowAdded(w)
			}
		}
		// A split recorded for the BSP tree has no side in the strip: the
		// new pane takes the column after the focused one, like any other.
		// Clear it, or it would split some later pane after a switch to BSP.
		if len(created) > 0 {
			m.CancelPendingSplit()
		}
	} else {
		// A pane closed on the daemon has to leave the tree here, the way the
		// scrolling layout above is told. Leaving it in meant the tree held a leaf
		// for a window that no longer existed, and TileAllWindows, finding an id it
		// cannot place, throws the entire tree away and chain-inserts every window
		// at 0.5 under the spiral scheme: closing one pane reshuffled every other
		// pane on the workspace and lost every ratio the user had dragged. Which
		// tree holds the leaf is the closed window's own workspace, not
		// necessarily the current one, and RemoveWindow ignores an id it does not
		// have, so this asks all of them.
		for _, tree := range m.WorkspaceTrees {
			if tree == nil {
				continue
			}
			for _, intID := range removed {
				tree.RemoveWindow(intID)
			}
		}
		for ws, tree := range m.WorkspaceTrees {
			if tree != nil && tree.IsEmpty() {
				m.WorkspaceTrees[ws] = nil
			}
		}

		// A new window splits the pane that was focused when it was asked
		// for, on the side a split key or a preselection recorded. Insert it
		// before TileAllWindows runs, which would otherwise split the last
		// pane in the tree with the scheme's direction, whatever had focus.
		// Only a single new window is a split; anything else clears a
		// recorded request and falls back.
		if len(created) == 1 {
			m.insertSyncedWindow(created[0], focusBefore)
		} else if len(created) > 1 {
			m.CancelPendingSplit()
		}
	}

	m.TileAllWindows()
	m.SyncStateToDaemon()
}

// insertSyncedWindow puts a daemon-created pane into the BSP tree by splitting
// the pane that was focused when it was asked for. A split key (ctrl+b | / -)
// or a preselection records the side and the pane before the request, because
// the daemon makes the window and it arrives through a state sync. A window
// asked for from outside the client takes the client's preselection here
// instead. Without either the tree's scheme picks the axis. The recorded
// request is cleared whether or not it applies. TileAllWindows runs afterwards
// and, finding every window already in the tree, only re-applies the layout.
//
// focusBefore is the focus before the sync that brought the window, which is
// the shared focus every client of the session holds, so a peer that did not
// ask for the window splits the same pane.
func (m *OS) insertSyncedWindow(win *terminal.Window, focusBefore string) {
	dir := m.pendingSplitDir
	targetID := m.pendingSplitTarget
	m.CancelPendingSplit()
	// A window this client did not ask for, such as one from tuios
	// new-window in a script (issue #1228), has no recorded split. This
	// client's preselection still belongs to the pane focusBefore names, so it
	// decides the side, and is spent only once it has placed a window. A split
	// this client recorded keeps priority: addDaemonWindow already moved the
	// preselection into it.
	fromPreselection := false
	if targetID == "" && dir == layout.PreselectionNone && m.PreselectionDir != layout.PreselectionNone {
		dir = m.PreselectionDir
		fromPreselection = true
	}
	if targetID == "" {
		targetID = focusBefore
	}

	if win == nil || targetID == "" || !m.UseBSPLayout || m.UseScrollingLayout {
		return
	}
	if win.Workspace != m.CurrentWorkspace || win.Minimized || win.IsFloating {
		return
	}
	tree := m.WorkspaceTrees[m.CurrentWorkspace]
	if tree == nil || tree.IsEmpty() {
		return
	}
	windowIntID := m.GetWindowIntID(win.ID)
	if tree.HasWindow(windowIntID) {
		return // already in the tree, from a peer's layout
	}
	targetIntID := m.GetWindowIntID(targetID)
	if !tree.HasWindow(targetIntID) {
		return
	}
	tree.AddWindow(windowIntID, targetIntID, dir, m.GetBSPBounds(), m.separatorGap())
	if dir != layout.PreselectionNone && fromPreselection {
		m.PreselectionDir = layout.PreselectionNone
	}
}

// convertSessionBSPNode converts session.SerializedBSPNode to layout.SerializedNode
func convertSessionBSPNode(node *session.SerializedBSPNode) *layout.SerializedNode {
	if node == nil {
		return nil
	}
	return &layout.SerializedNode{
		WindowID:   node.WindowID,
		SplitType:  node.SplitType,
		SplitRatio: node.SplitRatio,
		Left:       convertSessionBSPNode(node.Left),
		Right:      convertSessionBSPNode(node.Right),
	}
}

// RestoreTerminalStates fetches and restores terminal content (screen + scrollback)
// from the daemon for all windows. This should be called after RestoreFromState().
func (m *OS) RestoreTerminalStates() error {
	if m.DaemonClient == nil {
		return nil
	}

	for _, w := range m.Windows {
		if w.DaemonMode && w.PTYID != "" {
			// The pane's kitty images come with its text, for a client that
			// draws them. See kitty_replay.go.
			var state *session.TerminalState
			var graphics []session.KittyReplay
			var sixels []session.SixelReplay
			var err error
			if m.drawsImages() {
				state, graphics, sixels, err = m.DaemonClient.GetTerminalStateWithGraphics(w.PTYID, m.SnapshotScrollback, m.snapshotHave(w))
			} else {
				state, err = m.DaemonClient.GetTerminalState(w.PTYID, m.SnapshotScrollback, m.snapshotHave(w))
			}
			if err != nil {
				m.LogError("Failed to get terminal state for PTY %s: %v", shortID(w.PTYID), err)
				continue
			}

			if state != nil && w.Terminal != nil {
				// Restore IsAltScreen flag and emulator state
				// The snapshot's own bounds, before any of it is written,
				// as primePaneFromDaemon does. A window built at the layout's
				// size is wider or taller than the snapshot as often as not.
				w.ResizeEmulatorToSnapshot(state.Width, state.Height)
				m.replaySixels(w, state, sixels)
				m.restoreTerminalContent(w, state)
				m.replayKittyGraphics(w, graphics)
				// Remembered for the subscribe that SetupPTYOutputHandlers is
				// about to make, so the stream resumes where this snapshot
				// ends. The two halves are in different functions because the
				// attach sequence restores every window before wiring any of
				// them, and the position has to survive the gap.
				if m.RestoredStreamSeq == nil {
					m.RestoredStreamSeq = make(map[string]int64)
				}
				m.RestoredStreamSeq[w.PTYID] = state.Seq
				m.LogInfo("Restored terminal state for window %s (%dx%d, %d scrollback lines)",
					shortID(w.ID), state.Width, state.Height, state.ScrollbackLen)

				// The daemon PTY is already this size. Seed it as announced so a
				// same-size retile does not re-announce and SIGWINCH the shell,
				// which would repaint its prompt over the screen just restored.
				w.SeedAnnouncedSize(state.Width, state.Height)

				// Note: Resize to trigger redraw is done in TriggerAltScreenRedraws()
				// which is called AFTER SetupPTYOutputHandlers sets up DaemonResizeFunc
			}
		}
	}

	return nil
}

// SyncDaemonPTYDimensions ensures all daemon PTYs are resized to match their window dimensions.
// This must be called AFTER SetupPTYOutputHandlers so that DaemonResizeFunc is available.
// This fixes the issue where PTY dimensions become out of sync after detach/reattach.
func (m *OS) SyncDaemonPTYDimensions() {
	m.settleSizes(func() { m.syncDaemonPTYDimensions() })
}

// syncDaemonPTYDimensions is SyncDaemonPTYDimensions with the announcements already held.
//
// A pane sliding to its slot is left to the slide. The slide moves the
// rectangle without telling the guest and tells it the end size once when it
// lands (ui.Animation.settle). Its rectangle here is a frame of the slide, a
// size the pane never rests at, and telling it cost the guest a SIGWINCH for
// that size and a second one when the slide landed.
func (m *OS) syncDaemonPTYDimensions() {
	for _, w := range m.Windows {
		if w.DaemonMode && w.DaemonResizeFunc != nil && m.snapInFlight(w) == nil {
			termWidth := w.ContentWidth()
			termHeight := w.ContentHeight()

			// The daemon PTY already carries the announced size (seeded on restore,
			// updated by any retile above). Re-sending it resizes the real PTY,
			// which SIGWINCHes the shell into repainting its prompt. A switch that
			// does not change a pane's size must send zero of those.
			if aw, ah := w.AnnouncedSize(); termWidth == aw && termHeight == ah {
				continue
			}

			// Resize daemon PTY to match window dimensions
			if err := w.DaemonResizeFunc(termWidth, termHeight); err != nil {
				m.LogWarn("Failed to sync PTY dimensions for window %s: %v", shortID(w.ID), err)
			} else {
				w.SeedAnnouncedSize(termWidth, termHeight)
				m.LogInfo("Synced daemon PTY dimensions for window %s (%dx%d)",
					shortID(w.ID), termWidth, termHeight)
			}

			// Ensure local VT emulator dimensions also match. Same rule as
			// updateWindowFromState: the emulator buffer is shared with the
			// output goroutine and the renderer, so a resize needs ioMu.
			//
			// A subscribed pane is sized by its stream instead, so that the
			// bytes the daemon produced before it heard this are laid out at
			// the width the daemon laid them out at. See Window.Resize.
			if w.Terminal != nil && !w.StreamOwnsSize() {
				w.LockIO()
				// Re-check under the lock; Close() nils Terminal while holding it.
				if w.Terminal != nil {
					w.Terminal.Resize(termWidth, termHeight)
				}
				w.UnlockIO()
			}
		}
	}
}

// TriggerAltScreenRedraws forces alt screen apps to redraw.
// This must be called AFTER SetupPTYOutputHandlers so that DaemonResizeFunc is available.
// For alt screen apps (vim, htop, etc.), this invalidates caches and triggers re-render.
func (m *OS) TriggerAltScreenRedraws() {
	for _, w := range m.Windows {
		if w.DaemonMode && w.IsAltScreen() {
			// Invalidate all caches to force re-render from fresh state
			w.InvalidateCache()
			w.MarkContentDirty()

			m.LogInfo("Invalidated caches for alt screen window %s", shortID(w.ID))
		}
	}

	// Mark all windows dirty to force full redraw
	m.MarkAllDirty()
}

// restoreTerminalContent populates a window's terminal with content from daemon
// state. What it does to the emulator is session.ApplyTerminalState, which is
// the reading half of the wire contract and lives beside the writing half; what
// is left here is the window around it.
//
// Everything it does to the emulator happens under the window's I/O lock. The
// emulator has no lock of its own; the daemon outputWriter goroutine writes its
// cell buffer under ioMu and the renderer reads it under RLockIO. Restoring is
// a mode switch plus a blit of roughly a screenful of cells, and on the paths
// that reach it with the pane already subscribed (an in-flight resize during
// tape playback, and every attach before the subscribe order below was fixed)
// that ran straight into live output: torn cells on screen, and a RestoreModes
// racing a mode change from the guest leaving mouse tracking or bracketed paste
// set from whichever side landed last.
//
// Ordering against a live subscription is a separate matter from the lock and
// is handled by the callers, which restore before they subscribe.
func (m *OS) restoreTerminalContent(w *terminal.Window, state *session.TerminalState) {
	if w.Terminal == nil || state == nil {
		return
	}

	// Anything still queued for this pane's emulator was produced before the
	// snapshot about to be applied, so applying it afterwards paints it twice.
	// A pane coming back from a workspace switch had a batch in flight from the
	// subscription it had already left, and the line at the seam came back
	// duplicated.
	w.DiscardPendingOutput()

	// Before the apply, which packs the state in place.
	m.tapSnapshot(w.PTYID, state)

	w.LockIO()
	// Re-check under the lock; Close() nils Terminal while holding it.
	session.ApplyTerminalState(w.Terminal, state)
	// Under the lock: it reads the emulator's numbering the apply just set.
	w.NoteDaemonHistory(state.ScrollbackBase, state.ScrollbackEpoch, state.ScrollbackNumbered)
	w.UnlockIO()

	if state.IsAltScreen {
		m.LogInfo("Restored alt screen mode for window %s", shortID(w.ID))
	}
	if len(state.Modes) > 0 {
		m.LogInfo("Restored %d terminal modes for window %s", len(state.Modes), shortID(w.ID))
	}

	// Set the window's IsAltScreen flag for mouse event forwarding
	w.SetAltScreen(state.IsAltScreen)
	m.LogInfo("Set window IsAltScreen=%v for window %s", state.IsAltScreen, shortID(w.ID))

	if renderTraceEnabled {
		note := "restore: SetAltScreen only"
		if state.IsAltScreen {
			note = "restore: RestoreAltScreenMode(true) + SetAltScreen"
		}
		traceSync(w, state.IsAltScreen, false, state.Width, state.Height, note)
	}

	// Mark content as dirty to trigger rendering
	w.MarkContentDirty()

	// DON'T re-enable callbacks here. They will be enabled after buffered output settles.
	// See EnableCallbacksMsg which is sent after 500ms delay
}

// SetupPTYOutputHandlers sets up PTY output handlers for all daemon-mode windows.
// This should be called after RestoreFromState() when attaching to a session.
// Only subscribes to PTYs for windows in the current workspace (visibility optimization).
func (m *OS) SetupPTYOutputHandlers() error {
	if m.DaemonClient == nil {
		m.LogInfo("[SETUP] SetupPTYOutputHandlers: no daemon client")
		return nil
	}

	// Always reset subscribed PTYs to prevent stale entries from previous sessions
	m.SubscribedPTYs = make(map[string]bool)
	// The same for requests for panes: they were made before this attach.
	m.paneRequests = nil

	m.LogInfo("[SETUP] SetupPTYOutputHandlers: setting up handlers for %d windows", len(m.Windows))

	for i, w := range m.Windows {
		m.LogInfo("[SETUP] Window %d: DaemonMode=%v, PTYID=%s, Workspace=%d", i, w.DaemonMode, w.PTYID, w.Workspace)
		if w.DaemonMode && w.PTYID != "" {
			m.wireDaemonPTY(w, func() { m.subscribeToPTY(w, m.RestoredStreamSeq[w.PTYID]) })
		}
	}

	return nil
}

// wireDaemonPTY connects a daemon window to its PTY: input and resizes go to
// the daemon, the response reader answers DA queries and other terminal
// responses, and the window is queued for exit when its PTY closes.
//
// subscribe starts the output stream. It runs only for a window in the current
// workspace, because windows in other workspaces are subscribed when the user
// switches to them. It runs before the exit handler is registered, which is
// the order both callers have always used. Attaching and adopting a synced
// window start the stream differently, so each caller passes its own.
func (m *OS) wireDaemonPTY(window *terminal.Window, subscribe func()) {
	ptyID := window.PTYID

	window.DaemonWriteFunc = func(data []byte) error {
		// Keys typed while the client waits for a new daemon are dropped,
		// and the wait note says so. See daemon_reconnect.go.
		if m.daemonWaiting.Load() {
			return nil
		}
		return m.DaemonClient.WritePTY(ptyID, data)
	}
	window.DaemonResizeFunc = func(width, height int) error {
		return m.DaemonClient.ResizePTY(ptyID, width, height)
	}

	// The daemon's emulator answers the guest's kitty uploads. This one's
	// answers would be drained, and it must not open the files they name.
	if window.Terminal != nil {
		window.Terminal.SetKittyUploadAnswers(false)
	}
	window.StartDaemonResponseReader()

	if window.Workspace == m.CurrentWorkspace {
		subscribe()
	}

	// Registered regardless of workspace: a hidden window's process can exit too.
	windowID := window.ID
	m.DaemonClient.OnPTYClosed(ptyID, func() {
		m.queueWindowExit(windowID)
	})
}

// holdPanePrimeForTest lets the end-to-end tests hold a pane's priming. The
// hold_pane_prime knob names a file, and while it exists the client waits here
// before it takes the daemon's copy of the screen. A test uses it to put a
// shell's first output into that copy rather than the live stream, the order a
// fast shell gets by itself. Ordinary runs pay one map read per priming.
func holdPanePrimeForTest() {
	if hold := testknob.String("hold_pane_prime"); hold != "" {
		testknob.WaitWhile(hold, 2*time.Millisecond, time.Minute)
	}
}

// primePaneFromDaemon fills a pane's local emulator with the daemon's copy of
// the screen and then starts the live stream, in that order.
//
// The order is the point of the function existing. Subscribing first meant the
// output goroutine was already writing the emulator while the snapshot was
// blitted into it on the UI goroutine: a torn buffer, and a pane showing a
// mixture of stale snapshot and live output, since the blit writes cells that
// are by definition older than anything arriving live. Restoring first costs
// only the output emitted between the state request and the subscribe, which is
// one round trip and cannot be interleaved into the wrong frame.
//
// Both call sites route through here so the ordering is stated once.
func (m *OS) primePaneFromDaemon(window *terminal.Window) {
	if m.DaemonClient == nil || window.PTYID == "" {
		return
	}
	holdPanePrimeForTest()

	// Everything already queued for this emulator is applied before the
	// snapshot is fetched, not thrown away. The pane is unsubscribed by the
	// time it is primed, so the queue is finite and this returns. Discarding
	// it looked safe because the snapshot is newer than anything queued, but a
	// snapshot carries a bounded scrollback window and the queue can hold far
	// more than that: a pane that outpaced its client came back with its
	// history frozen at wherever the client had got to, a hole down to the
	// snapshot's window, and the screen at the end.
	window.DrainPendingOutput()

	state, err := m.DaemonClient.GetTerminalState(window.PTYID, m.SnapshotScrollback, m.snapshotHave(window))
	if err != nil || state == nil {
		m.subscribeToPTY(window, 0)
		return
	}

	// The pane may have been resized while it was hidden, by another client or
	// by the daemon. Window.Resize measures against what this client last
	// announced, which still says the size this client gave the pane, so it
	// sees nothing to do and the pane comes back at a size the daemon is not
	// at. The snapshot carries what the daemon actually is, so seed the record
	// from that and let the resize happen before the snapshot is taken for
	// real: reconciling after would blit cells laid out at one width into an
	// emulator about to reflow at another.
	if state.Width != window.ContentWidth() || state.Height != window.ContentHeight() {
		window.SeedAnnouncedSize(state.Width, state.Height)
		window.Resize(window.Width, window.Height)
		if fresh, err := m.DaemonClient.GetTerminalState(window.PTYID, m.SnapshotScrollback, m.snapshotHave(window)); err == nil && fresh != nil {
			state = fresh
		}
	}

	// The snapshot's own bounds, before any of it is written. The reconcile
	// above only fires when the daemon disagrees with this client's layout; an
	// emulator can be at a third size, because a resize the stream carried is
	// dropped along with the output a restore discards, and nothing else brings
	// a streamed pane's grid back down.
	window.ResizeEmulatorToSnapshot(state.Width, state.Height)

	m.restoreTerminalContent(window, state)
	m.subscribeToPTY(window, state.Seq)
}

// subscribeToPTY subscribes to PTY output for a window. fromSeq is the stream
// position the window's emulator has just been restored to, so the daemon sends
// what came after the snapshot rather than history the snapshot already shows.
// Safe to call multiple times: it will not double-subscribe.
func (m *OS) subscribeToPTY(window *terminal.Window, fromSeq int64) {
	if m.DaemonClient == nil || window.PTYID == "" {
		return
	}

	ptyID := window.PTYID

	// Check if already subscribed
	if m.SubscribedPTYs[ptyID] {
		return
	}

	m.LogInfo("[SUBSCRIBE] Subscribing to PTY %s for window %s", shortID(ptyID), shortID(window.ID))
	// Registered before the subscribe, so the first resize the daemon announces
	// cannot arrive with nothing listening for it.
	tap := m.streamTap
	if tap == nil {
		m.DaemonClient.OnPTYResized(ptyID, window.ResizeFromStream)
	} else {
		m.DaemonClient.OnPTYResized(ptyID, func(w, h int) {
			tap.Resized(ptyID, w, h)
			window.ResizeFromStream(w, h)
		})
		if fromSeq == 0 {
			tap.Snapshot(ptyID, nil)
		}
	}
	window.SetStreamOwnsSize(true)
	// A subscribe that follows a restored snapshot is told to the daemon: a
	// rolled catch-up must replay the tail on top of the snapshot, not clear
	// it (issue #123). The only path that subscribes with fromSeq zero is the
	// no-snapshot fallback, so fromSeq > 0 is exactly "a snapshot was applied".
	// A tap whose renderer kept the pane's emulator asks for the stream from
	// where that emulator stopped. The bytes up to fromSeq are already in this
	// model's emulator, by the snapshot, so they go to the tap only.
	from, skip := fromSeq, int64(0)
	if r, ok := tap.(StreamResumer); ok && fromSeq > 0 {
		if at := r.ResumeFrom(ptyID, fromSeq); at > 0 && at < fromSeq {
			from, skip = at, fromSeq-at
		}
	}
	// Lines of the pane's history this client does not hold are read from
	// the daemon by number. See terminal.Window.SetHistorySource.
	if m.DaemonClient.HasFeature(session.FeatureRemoteHistory) {
		client := m.DaemonClient
		window.SetHistorySource(func(before int64, max int) (*snapshot.HistoryPage, error) {
			return client.ReadHistory(ptyID, before, max)
		})
	} else {
		window.SetHistorySource(nil)
	}
	// Before the subscribe, which tells the daemon whether to send frames.
	m.takeFrames(window, ptyID, tap != nil)
	// The daemon's graphics marks, reported once the host took the frame
	// before each. See kitty_host_held.go.
	if kp := m.KittyPassthrough; kp != nil && m.DaemonClient.HasFeature(session.FeatureGraphicsHold) {
		client := m.DaemonClient
		kp.SetTakenReporter(window.ID, newMarkReport(func(mark uint64) {
			_ = client.ReportPTYGraphicsTaken(ptyID, mark)
		}))
		client.OnPTYGraphicsMark(ptyID, func(mark uint64) {
			window.AfterOutput(func() { kp.FrameMarked(window.ID, mark) })
		})
	}
	err := m.DaemonClient.SubscribePTY(ptyID, from, from > 0, func(data []byte) {
		if tap != nil {
			tap.Output(ptyID, data)
		}
		if skip > 0 {
			n := min(skip, int64(len(data)))
			skip -= n
			data = data[n:]
			if len(data) == 0 {
				return
			}
		}
		window.WriteOutputAsync(data)
	})
	if err != nil {
		window.SetStreamOwnsSize(false)
		m.LogError("Failed to subscribe to PTY %s: %v", shortID(ptyID), err)
	} else {
		m.SubscribedPTYs[ptyID] = true
		m.LogInfo("[SUBSCRIBE] Successfully subscribed to PTY %s", shortID(ptyID))
	}

}

// unsubscribeFromPTY unsubscribes from PTY output for a window.
func (m *OS) unsubscribeFromPTY(window *terminal.Window) {
	if m.DaemonClient == nil || window.PTYID == "" {
		return
	}

	ptyID := window.PTYID

	// Check if actually subscribed
	if !m.SubscribedPTYs[ptyID] {
		return
	}
	// The pinned pane is drawn in the picture-in-picture view wherever it
	// is, so its stream stays open. Unpinning it, or its closing, clears the
	// pin first and lets this through. See pip.go.
	if m.pipKeepsStream(window) || m.cockpitKeepsStream(window) || m.railPaneKeepsStream(window) {
		return
	}

	m.LogInfo("[UNSUBSCRIBE] Unsubscribing from PTY %s for window %s", shortID(ptyID), shortID(window.ID))
	m.DaemonClient.UnsubscribePTY(ptyID)
	window.SetLagReporter(nil)
	window.SetDrawnReporter(nil)
	delete(m.SubscribedPTYs, ptyID)
	// With no stream to be ordered against, the layout sizes the pane again, as
	// it does for a pane that has never been subscribed.
	window.SetStreamOwnsSize(false)
}

// SubscribeWorkspaceWindows subscribes to PTY output for all windows in the specified workspace.
// Also fetches terminal state for windows that need to be populated.
func (m *OS) SubscribeWorkspaceWindows(workspace int) {
	if m.DaemonClient == nil {
		return
	}

	m.LogInfo("[WORKSPACE] Subscribing to windows in workspace %d", workspace)

	for _, w := range m.Windows {
		if w.DaemonMode && w.PTYID != "" && w.Workspace == workspace {
			// Only subscribe if not already subscribed
			if !m.SubscribedPTYs[w.PTYID] {
				m.primePaneFromDaemon(w)
			}
		}
	}
}

// reconcilePaneStreams streams exactly the panes on the shown workspace: it
// primes and subscribes each one that is not streamed yet, and unsubscribes
// every other one. The pinned pane keeps its stream; see unsubscribeFromPTY.
//
// A local workspace switch moves the streams itself (SwitchToWorkspace). A
// sync can move the shown workspace too, and so can the move of a pane
// between workspaces: focus-window on a pane on another workspace, a switch
// made on another client, move-window from the command line. Those changes
// arrive as state, and before this ran nothing moved the streams for them.
// The pane brought on screen was never subscribed and showed nothing it
// printed, and the panes taken off screen went on streaming.
func (m *OS) reconcilePaneStreams() {
	if m.DaemonClient == nil {
		return
	}
	for _, w := range m.Windows {
		if w == nil || !w.DaemonMode || w.PTYID == "" {
			continue
		}
		if w.Workspace == m.CurrentWorkspace {
			if !m.SubscribedPTYs[w.PTYID] {
				m.primePaneFromDaemon(w)
			}
			continue
		}
		m.unsubscribeFromPTY(w)
	}
}

// UnsubscribeWorkspaceWindows unsubscribes from PTY output for all windows in the specified workspace.
func (m *OS) UnsubscribeWorkspaceWindows(workspace int) {
	if m.DaemonClient == nil {
		return
	}

	m.LogInfo("[WORKSPACE] Unsubscribing from windows in workspace %d", workspace)

	for _, w := range m.Windows {
		if w.DaemonMode && w.PTYID != "" && w.Workspace == workspace {
			m.unsubscribeFromPTY(w)
		}
	}
}

// SyncStateToDaemon sends the current state to the daemon.
// This should be called after state-changing operations.
//
// A state that says exactly what the last one said is not sent. The callers are
// unconditional on purpose (the input handler syncs after every keystroke,
// every click and every wheel event, so that nothing a user does can go
// unrecorded), and the great majority of those events change nothing the
// daemon holds. Each one that is sent costs the daemon a merge and every other
// attached client a full state application and a redraw, which is what made
// typing on one client visibly disturb another.
//
// Suppressed at the source rather than filtered at each consumer: the daemon
// has its own guard for the same reason, but a message not sent is the only one
// that costs nothing anywhere.
func (m *OS) SyncStateToDaemon() {
	if m.DaemonClient == nil || !m.IsDaemonSession {
		return
	}

	// A sync being applied is not a moment to speak. Whatever wanted to be sent
	// was worked out from a peer's state, and sending it back is what turns two
	// clients that disagree into two clients that argue. The one thing inside a
	// sync that genuinely has news (a window this client placed because the
	// daemon could not) says so here and is sent once the sync is applied.
	if m.applyingPeerSync {
		m.syncAnswerOwed = true
		return
	}

	// A window this client asked the daemon to open or close is not in the
	// snapshot below, because the client does not open or close windows: it
	// sends the intent and waits. So the snapshot describes the window set as it
	// was before the mutation, and it loses the race to the daemon's own change
	// every time: the daemon reconciles it as stale and keeps the rectangles in
	// it, which are a layout for a window set that no longer exists. That layout
	// then becomes canonical and reaches every client, and nothing downstream
	// can tell it from a current one: the panes of the older, smaller set span
	// the box exactly, so the staleness check that measures them against the box
	// is satisfied by them alone and no client retiles. The pane that was to be
	// split for the new one stays at its full width.
	//
	// The intent itself is what carries this client's request, and the answer
	// comes back as a state push. There is nothing here to add to it, so the
	// snapshot is dropped rather than sent. Dropping it costs nothing: syncedFP
	// is left alone, so whatever this state does say is sent by the next push.
	if m.daemonWindowIntent {
		m.daemonWindowIntent = false
		return
	}

	// A workspace the session has no shape for gets this client's configured
	// one, ahead of the push. See seedMasterLayout.
	m.seedMasterLayout()
	// The same for whether the rail is shown. See seedSidebar.
	m.seedSidebar()

	state := m.BuildSessionState()
	// A daemon that takes the trees as ops is sent them that way, ahead of the
	// push, and the push leaves them out: a push without trees says nothing
	// about them. The numbering goes with them, because it is only this
	// client's, and it means nothing to the session without them. An op that
	// cannot be sent leaves the push unsent too, because the socket is gone.
	if m.treeOpsOn() {
		if !m.sendTreeOps() {
			return
		}
		state.WorkspaceTrees = nil
		state.WindowToBSPID = nil
		state.NextBSPWindowID = 0
	}
	// The columns go the same way. See scroll_columns_sync.go.
	if m.scrollOpsOn() {
		if !m.sendScrollColumnOps() {
			return
		}
		state.WorkspaceScrollColumns = nil
	}
	fp := session.StateFingerprint(state)
	if m.syncedFPSet && m.syncedFP == fp {
		return
	}
	// Set after the fingerprint: it says how the push relates to the last
	// one, not what the state is.
	key := focusKey(state)
	state.FocusUnmoved = m.focusGivenSet && key == m.focusGiven
	tiling := tilingKey(state)
	state.TilingUnmoved = m.tilingGivenSet && tiling == m.tilingGiven
	state.FocusByCommand = m.commandDriving || m.commandFocusMoved

	if err := m.DaemonClient.UpdateState(state); err != nil {
		m.LogError("Failed to sync state to daemon: %v", err)
		// Not recorded: the daemon does not hold what could not reach it, so
		// the next sync must be free to send the same thing again.
		return
	}
	m.syncedFP, m.syncedFPSet = fp, true
	m.layoutGenPushed = state.LayoutGen
	m.focusGiven, m.focusGivenSet = key, true
	m.tilingGiven, m.tilingGivenSet = tiling, true
	m.commandFocusMoved = false
}

// tilingKey is what a state says of the session's tiling mode.
func tilingKey(state *session.SessionState) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%t|%s", state.AutoTiling, state.LayoutMode)
	for _, ws := range slices.Sorted(maps.Keys(state.WorkspaceLayoutModes)) {
		fmt.Fprintf(&b, "|%d=%s", ws, state.WorkspaceLayoutModes[ws])
	}
	return b.String()
}

// focusKey is what a state says of the session's focus: the workspace, the
// focused window, each workspace's focus and the strip offset.
func focusKey(state *session.SessionState) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%s", state.CurrentWorkspace, state.FocusedWindowID)
	for _, w := range slices.Sorted(maps.Keys(state.WorkspaceFocus)) {
		fmt.Fprintf(&b, "|%d=%s", w, state.WorkspaceFocus[w])
	}
	if s := state.ScrollStrip; s != nil {
		fmt.Fprintf(&b, "|x%d", s.ViewportX)
	}
	return b.String()
}

// noteStateGiven records the focus and the tiling mode a state from the
// daemon gave this client. A push that still shows them says they did not
// change here. See SessionState.FocusUnmoved and TilingUnmoved.
func (m *OS) noteStateGiven(state *session.SessionState) {
	m.focusGiven, m.focusGivenSet = focusKey(state), true
	m.tilingGiven, m.tilingGivenSet = tilingKey(state), true
}

// warnOnBuildMismatch says so when the daemon is running a different build of
// tuios from this client. The two still speak, so this is a note and not a
// refusal, but it is the difference between "the fix does not work" and "the
// fix is not installed on both sides", and nothing else says it out loud.
//
// Where this client can restart the daemon, the note is the way to do it: a
// click on it, or prefix+j, opens the restart dialog, and esc puts it off for
// the rest of this run. It stays until it is answered.
func (m *OS) warnOnBuildMismatch() {
	if m.DaemonClient == nil || !m.IsDaemonSession || m.restartLater {
		return
	}
	clientBuild, daemonBuild := m.DaemonClient.BuildMismatch()
	if clientBuild == "" {
		return
	}
	m.LogWarn("Build mismatch: client %s, daemon %s", clientBuild, daemonBuild)
	if !m.DaemonRestartAvailable() {
		m.ShowNotification("The daemon runs "+daemonBuild+" and this window runs "+clientBuild+
			". Run 'tuios restart-server' on the machine that runs the daemon.", "warning", 0)
		return
	}
	// Two short sentences, so the notice fits the dock of a 100-column
	// terminal with release versions: what is wrong, then the way out. This
	// window's version is in the dialog. The whole notice is the click
	// target, and draws underlined for it; the key is the jump key as it is
	// bound now.
	how := "Click it to restart it."
	if key := contextMenuHint(m.KeybindRegistry, "prefix_jump_notif", &m.Settings, m.Mode); key != "" {
		how = key + " restarts it."
	}
	m.ShowNotificationFrom("The daemon runs "+daemonBuild+". "+how, "warning", 0, NotifTarget{DaemonRestart: true})
	if n := len(m.Notifications); n > 0 && isRestartNotice(m.Notifications[n-1].Target) {
		m.Notifications[n-1].Sticky = true
	}
}

// announceRestart says the restart worked, on the first frame of the client
// a restart from the app started.
func (m *OS) announceRestart() {
	if !m.afterRestart || m.DaemonClient == nil {
		return
	}
	m.afterRestart = false
	m.ShowNotification("The daemon restarted on "+m.DaemonClient.DaemonVersion()+". Your session is back.",
		"success", 2*m.Settings.NotificationDuration)
}

// AnnounceLayoutReserve tells the daemon what this client keeps for its own
// chrome, so the session can settle on a reserve that fits every client. It
// sends only when the answer has moved, and it says it through the message that
// already carries this client's viewport, so the two halves of "what box do the
// panes go in" cannot disagree for a frame.
//
// settleChrome calls it after every message, so every path that can move the
// chrome is covered: a key, a click, a palette entry, a config reload, a tape,
// a set-config from the command line, and a peer showing or hiding the rail.
// The answer is a pure function of this client's own state, so a call that
// finds it unmoved costs one comparison and sends nothing.
//
// The daemon answers with a session resize, and the layout this client works
// out from that answer is pushed. See the SessionResizeMsg case in update.go.
func (m *OS) AnnounceLayoutReserve() {
	if m.DaemonClient == nil || !m.IsDaemonSession {
		return
	}
	if !m.DaemonClient.SetOwnLayoutReserve(m.OwnLayoutReserve()) {
		return
	}
	if err := m.DaemonClient.NotifyTerminalSize(m.Width, m.Height); err != nil {
		m.LogError("Failed to announce layout reserve: %v", err)
	}
}

// settleChrome runs after every message. When the chrome this client draws
// moved (the rail shown, hidden, folded, widened or moved to the other side,
// or the dock moved or hidden) it lays the panes out again if they no longer
// fill their box, and tells the daemon. A move that came with a new viewport
// is left to the resize path, which lays out and announces for itself.
func (m *OS) settleChrome() {
	m.syncSidebarToSession()
	r := m.OwnLayoutReserve()
	w, h := m.GetRenderWidth(), m.GetRenderHeight()
	seen := m.chromeSeen
	m.chromeSeen.reserve, m.chromeSeen.width, m.chromeSeen.height = r, w, h
	if r == seen.reserve {
		return
	}
	if w == seen.width && h == seen.height && w > 0 && len(m.Windows) > 0 {
		if !m.AutoTiling {
			m.ClampWindowsToView()
		} else if m.tiledLayoutStale() {
			m.TileAllWindows()
		}
	}
	m.AnnounceLayoutReserve()
}

// forgetSyncedState drops the record of what was last pushed, so the next sync
// is sent whatever it says. Anything that can leave the daemon holding a state
// this client did not put there calls it: a state arriving from elsewhere, or a
// reconnect to a daemon that never saw the last push.
func (m *OS) forgetSyncedState() {
	m.syncedFPSet = false
}

// SendInputToDaemon sends input to a daemon-managed PTY.
func (m *OS) SendInputToDaemon(window *terminal.Window, data []byte) error {
	if m.DaemonClient == nil || !window.DaemonMode {
		return nil
	}

	return m.DaemonClient.WritePTY(window.PTYID, data)
}

// adoptWindowHost records which machine a window's process runs on.
//
// Unlike the directory beside it, this is taken from the daemon without
// argument. A directory has two possible sources that can disagree, the
// shell's own announcement and the daemon's reading of the process, and the
// fresher one has to win. Where the process runs has one source: the daemon
// that started it. Nothing on the client can learn it any other way and
// nothing on the client may overrule it.
func adoptWindowHost(w *terminal.Window, host string) {
	if w == nil {
		return
	}
	w.SetHost(host)
}

// startedByFromWire splits a window's started_by into its session and window,
// both empty when no pane started it.
func startedByFromWire(ref *session.PaneRef) (sessionName, window string) {
	if ref == nil {
		return "", ""
	}
	return ref.Session, ref.Window
}

// copyAgentWire copies a pane's agent fields from the daemon's state onto w,
// for a pane made from the state and for one the state updates. AgentState is
// left to the caller: a new pane takes the shown state as it is, and an update
// first checks for a turn that fell between two snapshots. The slices and maps
// w already holds are reused where the values match.
func copyAgentWire(w *terminal.Window, ws *session.WindowState) {
	w.AgentMessage = ws.AgentMessage
	w.AgentReason = ws.AgentReason
	w.AgentKind = ws.AgentKind
	w.AgentHarness = ws.AgentHarness
	w.StartedBySession, w.StartedByWindow = startedByFromWire(ws.StartedBy)
	w.AgentChild = ws.AgentLink != nil
	w.AgentMeta = agentMetaFromWire(w.AgentMeta, ws.AgentMeta)
	w.AgentQueued = ws.AgentQueued
	w.AgentDraftHeld = ws.AgentDraftHeld
	w.AgentSettled = ws.AgentSettled
	w.AgentQuiet = ws.AgentQuiet
	w.AgentSubagents = ws.AgentSubagents
	w.AgentSubagentList = subagentsFromWire(w.AgentSubagentList, ws.AgentSubagentList)
	w.ProgramStatus = programStatusFromWire(w.ProgramStatus, ws.ProgramStatus)
	w.AgentStateAt = ws.AgentStateAt
	w.AgentCompletionSeq = ws.CompletionSeq
}

// focusedWindowID is the id of the focused window, as a push names it, or ""
// with none.
func (m *OS) focusedWindowID() string {
	if m.FocusedWindow >= 0 && m.FocusedWindow < len(m.Windows) {
		return m.Windows[m.FocusedWindow].ID
	}
	return ""
}

// noteHostEnded tells the person, once per window, that a pane on another
// machine ended and cannot come back, with the machine and why. The daemon
// says so in the state it pushes (HostLink "ended", HostEnded), so a client
// that attaches after the pane ended is told too. Without this the window
// went away, or stopped answering, with nothing said.
func (m *OS) noteHostEnded(ws *session.WindowState) {
	if ws.HostEnded == "" || m.hostEndedTold[ws.ID] {
		return
	}
	if m.hostEndedTold == nil {
		m.hostEndedTold = make(map[string]bool)
	}
	m.hostEndedTold[ws.ID] = true
	name := ws.CustomName
	if name == "" {
		name = ws.Title
	}
	if name == "" {
		name = "A pane"
	}
	m.ShowNotification(printableTitle(name)+" on "+printableTitle(ws.Host)+" ended: "+ws.HostEnded+".", "warning", m.Settings.NotificationDuration)
}

// noteHostKeysLost tells the person that keys typed into a pane on another
// machine did not reach it, once for each time the daemon dropped them with
// the link. The daemon does not send them again later, where they could run
// a command the person no longer means, so the person has to know to type
// them again. The first count a client sees is taken as known, so attaching
// does not report an old loss.
func (m *OS) noteHostKeysLost(ws *session.WindowState) {
	seen, known := m.hostKeysLostSeen[ws.ID]
	if m.hostKeysLostSeen == nil {
		m.hostKeysLostSeen = make(map[string]int)
	}
	m.hostKeysLostSeen[ws.ID] = ws.HostKeysLost
	if !known || ws.HostKeysLost <= seen {
		return
	}
	name := ws.CustomName
	if name == "" {
		name = ws.Title
	}
	if name == "" {
		name = "the pane"
	}
	m.ShowNotification("Some keys did not reach "+printableTitle(name)+" on "+printableTitle(ws.Host)+". The link dropped.", "warning", m.Settings.NotificationDuration)
}
