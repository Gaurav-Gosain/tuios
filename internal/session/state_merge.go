package session

import (
	"maps"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

func retainDaemonExclusive(incoming, canonical *SessionState) {
	if incoming.Options == nil {
		incoming.Options = canonical.Options
	}
	if incoming.DisplayName == "" {
		incoming.DisplayName = canonical.DisplayName
	}
	if incoming.Accent == "" {
		incoming.Accent = canonical.Accent
	}
	incoming.Note = canonical.Note
	incoming.MarkedPane = canonical.MarkedPane
	incoming.IconNames = nil
	incoming.Restored = canonical.Restored
	incoming.WorkspaceMasterLayout = canonical.WorkspaceMasterLayout
	incoming.Sidebar = canonical.Sidebar
	incoming.Global = canonical.Global
	incoming.Space = canonical.Space
	incoming.Rank = canonical.Rank
	incoming.Worktree = canonical.Worktree
	incoming.WindowMoves = canonical.WindowMoves
	incoming.Tasks, incoming.NextTaskID = canonical.Tasks, canonical.NextTaskID
	if incoming.WorkspaceNames == nil {
		incoming.WorkspaceNames = canonical.WorkspaceNames
	}
	incoming.WorkspaceAccents = canonical.WorkspaceAccents
	if incoming.FocusHistory == nil {
		incoming.FocusHistory = canonical.FocusHistory
	}
	incoming.WorkspaceTabKeys = canonical.WorkspaceTabKeys
	incoming.NextWorkspaceTabKey = canonical.NextWorkspaceTabKey
	incoming.WorkspaceOrder = nil
	if incoming.ResurrectionVersion == 0 {
		incoming.ResurrectionVersion = canonical.ResurrectionVersion
	}
	if incoming.WorkspaceTrees == nil {
		incoming.WorkspaceTrees = canonical.WorkspaceTrees
		incoming.WindowToBSPID = canonical.WindowToBSPID
		incoming.NextBSPWindowID = canonical.NextBSPWindowID
	}
	if incoming.PaneGeometry == nil {
		incoming.PaneGeometry = canonical.PaneGeometry
	}
	if incoming.ScrollStrip == nil {
		incoming.ScrollStrip = canonical.ScrollStrip
	}
	if len(canonical.WorkspaceMasterRatio) > 0 {
		if incoming.WorkspaceMasterRatio == nil {
			incoming.WorkspaceMasterRatio = make(map[int]float64, len(canonical.WorkspaceMasterRatio))
		}
		for ws, ratio := range canonical.WorkspaceMasterRatio {
			if _, ok := incoming.WorkspaceMasterRatio[ws]; !ok {
				incoming.WorkspaceMasterRatio[ws] = ratio
			}
		}
	}
	if len(canonical.WorkspaceStackRatio) > 0 {
		if incoming.WorkspaceStackRatio == nil {
			incoming.WorkspaceStackRatio = make(map[int]float64, len(canonical.WorkspaceStackRatio))
		}
		for ws, ratio := range canonical.WorkspaceStackRatio {
			if _, ok := incoming.WorkspaceStackRatio[ws]; !ok {
				incoming.WorkspaceStackRatio[ws] = ratio
			}
		}
	}
	if len(canonical.WorkspaceMasterSplits) > 0 {
		if incoming.WorkspaceMasterSplits == nil {
			incoming.WorkspaceMasterSplits = make(map[int]layout.MasterSplits, len(canonical.WorkspaceMasterSplits))
		}
		for ws, sp := range canonical.WorkspaceMasterSplits {
			if _, ok := incoming.WorkspaceMasterSplits[ws]; !ok {
				incoming.WorkspaceMasterSplits[ws] = sp.Clone()
			}
		}
	}

	if len(canonical.WorkspaceHasCustom) > 0 {
		if incoming.WorkspaceHasCustom == nil {
			incoming.WorkspaceHasCustom = make(map[int]bool, len(canonical.WorkspaceHasCustom))
		}
		for ws, custom := range canonical.WorkspaceHasCustom {
			if _, ok := incoming.WorkspaceHasCustom[ws]; !ok {
				incoming.WorkspaceHasCustom[ws] = custom
			}
		}
	}

	if len(canonical.WorkspaceLayoutModes) > 0 {
		if incoming.WorkspaceLayoutModes == nil {
			incoming.WorkspaceLayoutModes = make(map[int]string, len(canonical.WorkspaceLayoutModes))
		}
		for ws, mode := range canonical.WorkspaceLayoutModes {
			if _, ok := incoming.WorkspaceLayoutModes[ws]; !ok {
				incoming.WorkspaceLayoutModes[ws] = mode
			}
		}
	}

	var index map[string]int
	var absent WindowState
	for i := range incoming.Windows {
		w := &incoming.Windows[i]
		cw, held := &absent, false
		if i < len(canonical.Windows) && canonical.Windows[i].ID == w.ID {
			cw, held = &canonical.Windows[i], true
		} else if len(canonical.Windows) > 0 {
			if index == nil {
				index = make(map[string]int, len(canonical.Windows))
				for j := range canonical.Windows {
					index[canonical.Windows[j].ID] = j
				}
			}
			if j, ok := index[w.ID]; ok {
				cw, held = &canonical.Windows[j], true
			}
		}
		carryDaemonOwned(w, cw, held, len(canonical.Windows) > 0)
	}
}

func carryDaemonOwned(w, cw *WindowState, held, sessionHasWindows bool) {
	w.OpenRequest = cw.OpenRequest
	w.minimizeChange, w.workspaceChange = cw.minimizeChange, cw.workspaceChange
	if sessionHasWindows {
		w.MinimizedAt = cw.MinimizedAt
	}
	if cw.Cwd != "" || w.Cwd == "" {
		w.Cwd = cw.Cwd
	}
	if held && cw.PTYID != "" {
		w.PTYID = cw.PTYID
	}
	if cw.ShellPID != 0 || w.ShellPID == 0 {
		w.ShellPID = cw.ShellPID
	}
	if cw.Host != "" || w.Host == "" {
		w.Host = cw.Host
	}
	w.StartDir = cw.StartDir
	w.Note = cw.Note
	w.ForegroundCmd = cw.ForegroundCmd
	w.SSHOffer = cw.SSHOffer
	if cw.CompletionSeq > w.CompletionSeq {
		w.CompletionSeq = cw.CompletionSeq
	}
	w.Kind, w.URI = cw.Kind, cw.URI
	w.Rail = cw.Rail
	w.Scratch, w.ScratchName = cw.Scratch, ""
	if cw.Scratch {
		w.ScratchName = cw.ScratchName
	}
	switch {
	case cw.Scratch && IsScratchWorkspace(cw.Workspace):
		w.Workspace = cw.Workspace
	case IsScratchWorkspace(w.Workspace) && held:
		w.Workspace = cw.Workspace
	}
	w.PopupDim = nil
	if cw.Popup {
		w.PopupDim = cw.PopupDim
		w.Popup = true
		w.IsFloating = true
		if !cw.Scratch || w.PopupWidth == "" {
			w.PopupWidth = cw.PopupWidth
		}
		if !cw.Scratch || w.PopupHeight == "" {
			w.PopupHeight = cw.PopupHeight
		}
	}
	w.AgentKind, w.AgentSessionID, w.AgentSessionHarness, w.AgentFlags = cw.AgentKind, cw.AgentSessionID, cw.AgentSessionHarness, cw.AgentFlags
	w.AgentLaunch, w.AgentStart, w.OpenerLimit = cw.AgentLaunch, cw.AgentStart, cw.OpenerLimit
	w.AgentLastActivity, w.AgentActivityAt = cw.AgentLastActivity, cw.AgentActivityAt
	w.AgentState, w.AgentMessage, w.AgentHarness, w.AgentStateAt = cw.AgentState, cw.AgentMessage, cw.AgentHarness, cw.AgentStateAt
	w.AgentReason = ""
	if cw.AgentState != AgentStateNone || cw.AgentMessage != "" || cw.AgentHarness != "" || cw.AgentStateAt != 0 {
		w.AgentReason = cw.AgentReason
	}
	w.AgentMeta = nil
	if len(cw.AgentMeta) > 0 {
		w.AgentMeta = cw.AgentMeta
	}
	w.AgentQueued, w.AgentDraftHeld, w.AgentSettled, w.AgentQuiet = cw.AgentQueued, cw.AgentDraftHeld, cw.AgentSettled, cw.AgentQuiet
	w.AgentTalked, w.AgentSubagents = cw.AgentTalked, cw.AgentSubagents
	w.AgentSubagentList = nil
	if len(cw.AgentSubagentList) != 0 {
		w.AgentSubagentList = cw.AgentSubagentList
	}
	w.AgentWaitsOn = cw.AgentWaitsOn
	w.ProgramStatus, w.Grants = cw.ProgramStatus, cw.Grants
	w.LeadAnswers = cw.LeadAnswers
	w.PaneProofs = cw.PaneProofs
	w.ProgramResume = cw.ProgramResume
	w.StartedBy, w.AgentLink, w.Delegation = cw.StartedBy, cw.AgentLink, cw.Delegation
	w.ChainDepth, w.LinkLead, w.OpenedBy = cw.ChainDepth, cw.LinkLead, cw.OpenedBy
	w.LostGrants, w.GrantsBy, w.Under = cw.LostGrants, cw.GrantsBy, cw.Under
}

func keepDaemonZoom(incoming, canonical *SessionState) {
	for i := range incoming.Windows {
		w := &incoming.Windows[i]
		if cw, ok := findWindowState(canonical, w.ID); ok {
			w.Zoomed = cw.Zoomed
			w.PreZoomX, w.PreZoomY, w.PreZoomW, w.PreZoomH = cw.PreZoomX, cw.PreZoomY, cw.PreZoomW, cw.PreZoomH
		}
	}
}

func keepDaemonStacks(incoming, canonical *SessionState) {
	for i := range incoming.Windows {
		w := &incoming.Windows[i]
		if cw, ok := findWindowState(canonical, w.ID); ok && (cw.Stack != "" || w.Stack != "") {
			w.Stack, w.StackIndex, w.Minimized = cw.Stack, cw.StackIndex, cw.Minimized
		}
	}
}

type paneChange struct {
	version int
	origin  string
}

func (c paneChange) missedBy(push *SessionState) bool {
	if push.BaseVersion == 0 {
		return true
	}
	if c.origin == "" {
		return c.version > push.BaseVersion
	}
	return c.origin != push.PushOrigin && c.version >= push.BaseVersion
}

func (s *Session) notePaneChangesLocked(before lifecycleSnapshot, origin string) {
	change := paneChange{version: s.state.Version, origin: origin}
	for i := range s.state.Windows {
		w := &s.state.Windows[i]
		j, ok := before.find(i, w.ID)
		if !ok || before.windows[j].minimized != w.Minimized {
			w.minimizeChange = change
		}
		if s.renumberedAt == s.state.Version && s.renumberedAt != 0 {
			w.workspaceChange = paneChange{version: s.renumberedAt}
		} else if !ok || before.windows[j].workspace != w.Workspace {
			w.workspaceChange = change
		}
	}
}

func reconcileStale(incoming, canonical *SessionState, hasLivePTY func(ptyID string) bool) {
	canonicalByID := make(map[string]*WindowState, len(canonical.Windows))
	for i := range canonical.Windows {
		canonicalByID[canonical.Windows[i].ID] = &canonical.Windows[i]
	}

	seen := make(map[string]bool, len(incoming.Windows))
	kept := incoming.Windows[:0]
	for i := range incoming.Windows {
		win := incoming.Windows[i]
		cw, ok := canonicalByID[win.ID]
		if !ok {
			continue
		}
		win.CustomName = cw.CustomName
		if cw.workspaceChange.missedBy(incoming) {
			win.Workspace = cw.Workspace
		}
		if canonical.AutoTiling && cw.Workspace != canonical.CurrentWorkspace && incoming.BaseVersion < canonical.DaemonLayout && tiledPane(cw) {
			win.X, win.Y, win.Width, win.Height = cw.X, cw.Y, cw.Width, cw.Height
		}
		if win.Stack == "" && cw.Stack == "" && cw.minimizeChange.missedBy(incoming) {
			win.Minimized = cw.Minimized
			win.PreMinimizeX, win.PreMinimizeY = cw.PreMinimizeX, cw.PreMinimizeY
			win.PreMinimizeW, win.PreMinimizeH = cw.PreMinimizeW, cw.PreMinimizeH
		}
		seen[win.ID] = true
		kept = append(kept, win)
	}
	incoming.Windows = kept

	for i := range canonical.Windows {
		win := canonical.Windows[i]
		if seen[win.ID] {
			continue
		}
		if win.PTYID != "" && !hasLivePTY(win.PTYID) {
			continue
		}
		incoming.Windows = append(incoming.Windows, win)
	}

	if canonical.CurrentWorkspace != incoming.CurrentWorkspace {
		incoming.ScrollStrip = canonical.ScrollStrip
	}

	incoming.FocusedWindowID = canonical.FocusedWindowID
	incoming.CurrentWorkspace = canonical.CurrentWorkspace
	if canonical.WorkspaceFocus != nil {
		incoming.WorkspaceFocus = maps.Clone(canonical.WorkspaceFocus)
	}
	if canonical.FocusHistory != nil {
		incoming.FocusHistory = CloneFocusHistory(canonical.FocusHistory)
	}
}

// CloneFocusHistory returns an independent copy of a workspace MRU map.
func CloneFocusHistory(history map[int][]string) map[int][]string {
	if history == nil {
		return nil
	}
	clone := make(map[int][]string, len(history))
	for workspace, ids := range history {
		clone[workspace] = slices.Clone(ids)
	}
	return clone
}

// RecordFocus places id at the front of workspace's MRU history.
func RecordFocus(history map[int][]string, workspace int, id string) map[int][]string {
	const maxFocusHistory = 16

	if id == "" {
		return history
	}
	if history == nil {
		history = make(map[int][]string)
	}
	items := history[workspace]
	kept := items[:0]
	for _, candidate := range items {
		if candidate != id {
			kept = append(kept, candidate)
		}
	}
	items = append([]string{id}, kept...)
	if len(items) > maxFocusHistory {
		items = items[:maxFocusHistory]
	}
	history[workspace] = items
	return history
}

// RemoveFocus removes id from every MRU history.
func RemoveFocus(history map[int][]string, id string) map[int][]string {
	if history == nil {
		return nil
	}
	for workspace, items := range history {
		kept := items[:0]
		for _, candidate := range items {
			if candidate != id {
				kept = append(kept, candidate)
			}
		}
		if len(kept) == 0 {
			delete(history, workspace)
		} else {
			history[workspace] = kept
		}
	}
	return history
}

type focusView struct {
	window    string
	workspace int
	perWS     map[int]string
	history   map[int][]string
	strip     *ScrollStripState
}

func focusViewOf(s *SessionState) focusView {
	if s == nil {
		return focusView{}
	}
	return focusView{
		window:    s.FocusedWindowID,
		workspace: s.CurrentWorkspace,
		perWS:     maps.Clone(s.WorkspaceFocus),
		history:   CloneFocusHistory(s.FocusHistory),
		strip:     s.ScrollStrip,
	}
}

func (f focusView) sameFocus(g focusView) bool {
	return f.window == g.window && f.workspace == g.workspace && maps.Equal(f.perWS, g.perWS)
}

func keepSessionFocus(incoming, canonical *SessionState) bool {
	theirs := focusViewOf(canonical)
	if theirs.window != "" {
		found := false
		for i := range incoming.Windows {
			if w := &incoming.Windows[i]; w.ID == theirs.window {
				found = w.Workspace == theirs.workspace
				break
			}
		}
		if !found {
			return false
		}
	}
	mine := focusViewOf(incoming)
	strip := theirs.strip
	if strip == nil {
		strip = mine.strip
	}
	if mine.sameFocus(theirs) && sameStrip(mine.strip, strip) {
		return false
	}
	incoming.FocusedWindowID = theirs.window
	incoming.CurrentWorkspace = theirs.workspace
	incoming.WorkspaceFocus = theirs.perWS
	incoming.FocusHistory = theirs.history
	incoming.ScrollStrip = strip
	return true
}

func keepSessionTiling(incoming, canonical *SessionState) bool {
	if incoming.AutoTiling == canonical.AutoTiling && incoming.LayoutMode == canonical.LayoutMode &&
		maps.Equal(incoming.WorkspaceLayoutModes, canonical.WorkspaceLayoutModes) {
		return false
	}
	incoming.AutoTiling, incoming.LayoutMode = canonical.AutoTiling, canonical.LayoutMode
	incoming.WorkspaceLayoutModes = maps.Clone(canonical.WorkspaceLayoutModes)
	return true
}

func sameStrip(a, b *ScrollStripState) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func keepClientFocus(incoming *SessionState, mine focusView) {
	if mine.window != "" {
		found := false
		for i := range incoming.Windows {
			if w := &incoming.Windows[i]; w.ID == mine.window {
				found = w.Workspace == mine.workspace
				break
			}
		}
		if !found {
			return
		}
	}
	incoming.FocusedWindowID = mine.window
	incoming.CurrentWorkspace = mine.workspace
	incoming.WorkspaceFocus = mine.perWS
	incoming.FocusHistory = mine.history
	incoming.ScrollStrip = mine.strip
}

func stampMinimizedLocked(state *SessionState, now int64) (stamped bool) {
	if state == nil {
		return false
	}
	for i := range state.Windows {
		w := &state.Windows[i]
		switch {
		case !w.Minimized:
			w.MinimizedAt = 0
		case w.MinimizedAt == 0:
			w.MinimizedAt = now
			now++
			stamped = true
		}
	}
	return stamped
}
