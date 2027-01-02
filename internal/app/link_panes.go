package app

import (
	"slices"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type paneEdits struct {
	before  *session.SessionState
	opening map[string]*openingInput
	closed  map[string]bool
	renamed map[string]string
}

type openingInput struct {
	mu     sync.Mutex
	pieces [][]byte
	size   int
	send   func([]byte) error
}

func (q *openingInput) write(data []byte) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.send != nil {
		return q.send(data)
	}
	if q.size+len(data) > unsentMax {
		return session.ErrPasteTooLarge
	}
	q.size += len(data)
	q.pieces = append(q.pieces, slices.Clone(data))
	return nil
}

func (q *openingInput) bind(send func([]byte) error) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.send = send
	for _, piece := range q.pieces {
		if err := send(piece); err != nil {
			return err
		}
	}
	q.pieces = nil
	return nil
}

func (m *OS) previewPanes() bool {
	c := m.DaemonClient
	return m.IsDaemonSession && c != nil && (m.AttachedHost != "" || c.DaemonElsewhere() || (m.WindowModeOff() && len(m.Windows) == 0)) && c.HasFeature(session.FeaturePaneRequests) && !c.IsViewOnly()
}

func (m *OS) openingPane(id string) bool {
	return m.paneEdits != nil && m.paneEdits.opening[id] != nil
}

func (m *OS) startPaneEdit(p session.ExecuteCommandPayload) error {
	if err := m.DaemonClient.SendPaneRequest(p); err != nil {
		m.paneRefused()
		return err
	}
	if m.paneEdits == nil {
		m.paneEdits = &paneEdits{before: m.BuildSessionState(), opening: map[string]*openingInput{}, closed: map[string]bool{}, renamed: map[string]string{}}
	}
	return nil
}

func (m *OS) openLinkedPane(p session.ExecuteCommandPayload) error {
	id := createID()
	p.RequestID = id
	target, dir := m.pendingSplitTarget, m.pendingSplitDir
	if target != "" && !m.openingPane(target) && m.AutoTiling && m.UseBSPLayout && !m.UseScrollingLayout {
		if w := m.windowByID(target); w != nil && !w.IsFloating {
			for side := layout.SideLeft; side <= layout.SideDown; side++ {
				if side.Preselection() == dir {
					p.Split = &session.SplitPlacement{Target: target, Side: side}
				}
			}
		}
	}
	if err := m.startPaneEdit(p); err != nil {
		m.dropInput()
		return err
	}
	q := &openingInput{}
	m.paneEdits.opening[id] = q
	x, y, width, height := m.NewWindowPlacement()
	if p.Cols > 0 && p.Rows > 0 {
		width, height = p.Cols+2, p.Rows+2
	}
	ws := session.WindowState{ID: id, Title: "Opening pane", X: x, Y: y, Width: width, Height: height, Workspace: p.Workspace, Z: len(m.Windows)}
	if len(p.Args) > 0 {
		ws.CustomName = p.Args[0]
	}
	w := m.newWindowFromState(&ws)
	w.DaemonWriteFunc = q.write
	w.FramePastes = m.DaemonClient.HasFeature(session.FeaturePasteFrames)
	m.CancelPendingSplit()
	m.SplitTargetWindowID, m.PreselectionDir = target, dir
	m.placeNewWindow(w, false)
	m.SplitTargetWindowID = ""
	m.MarkAllDirty()
	return nil
}

func (m *OS) editLinkedPane(verb, id, name string) error {
	if !m.openingPane(id) {
		args := []string{id}
		if verb == "RenameWindow" {
			args = append(args, name)
		}
		if err := m.startPaneEdit(session.ExecuteCommandPayload{CommandType: verb, Args: args}); err != nil {
			return err
		}
	}
	if verb == "CloseWindow" {
		m.paneEdits.closed[id] = true
		delete(m.paneEdits.renamed, id)
	} else {
		m.paneEdits.renamed[id] = name
	}
	return nil
}

func (m *OS) paneRefused() {
	m.ShowNotification("The daemon could not apply the pane change.", "warning", m.Settings.NotificationWarningDuration)
}

func (m *OS) bindPaneID(old, id string) {
	if n, ok := m.WindowToBSPID[old]; ok {
		delete(m.WindowToBSPID, old)
		m.WindowToBSPID[id] = n
		m.BSPIDToWindowID[n] = id
	}
	for _, ids := range m.FocusHistory {
		for i, v := range ids {
			if v == old {
				ids[i] = id
			}
		}
	}
	for k, v := range m.paneKeysDown {
		if v == old {
			m.paneKeysDown[k] = id
		}
	}
	for _, ptr := range []*string{&m.RenameTargetID, &m.SessionCloseWindow, &m.focusReportedID} {
		if *ptr == old {
			*ptr = id
		}
	}
	if m.heldFor != nil && m.heldFor.Pane == old {
		m.heldFor.Pane = id
	}
	if m.MultifocusSet[old] {
		delete(m.MultifocusSet, old)
		m.MultifocusSet[id] = true
	}
}

func requestedPane(state *session.SessionState, request string) *session.WindowState {
	var found *session.WindowState
	for i := range state.Windows {
		w := &state.Windows[i]
		if w.OpenRequest == request {
			if found != nil || w.PTYID == "" || w.ID == "" {
				return nil
			}
			found = w
		}
	}
	return found
}

func (m *OS) settlePaneEdits(state *session.SessionState) *session.SessionState {
	edits := m.paneEdits
	m.paneEdits = nil
	refused := false
	for id := range edits.closed {
		if edits.opening[id] == nil && slices.ContainsFunc(state.Windows, func(w session.WindowState) bool { return w.ID == id }) {
			refused = true
		}
	}
	for id, name := range edits.renamed {
		if edits.opening[id] == nil && !slices.ContainsFunc(state.Windows, func(w session.WindowState) bool { return w.ID == id && w.CustomName == name }) {
			refused = true
		}
	}
	for id, q := range edits.opening {
		real := requestedPane(state, id)
		if real == nil {
			refused = true
			if w := m.GetFocusedWindow(); w != nil && w.ID == id {
				m.dropInput()
			}
			continue
		}
		pty := real.PTYID
		if err := q.bind(func(data []byte) error { return m.writeToPane(pty, data) }); err != nil {
			m.sayNotSent()
		}
		if edits.closed[id] {
			if m.editLinkedPane("CloseWindow", real.ID, "") != nil {
				refused = true
			}
			continue
		}
		if i := m.windowIndexByID(id); i >= 0 {
			w, glide := m.Windows[i], m.snapInFlight(m.Windows[i])
			m.bindPaneID(id, real.ID)
			confirmed := *real
			confirmed.X, confirmed.Y, confirmed.Width, confirmed.Height = w.X, w.Y, w.Width, w.Height
			if glide != nil {
				confirmed.X, confirmed.Y, confirmed.Width, confirmed.Height = glide.EndX, glide.EndY, glide.EndWidth, glide.EndHeight
			}
			confirmed.Workspace, confirmed.Zoomed, confirmed.CustomName = w.Workspace, w.Zoomed, w.CustomName
			w.Close()
			m.Windows[i] = m.createWindowFromSync(&confirmed)
			if glide != nil {
				next := m.Windows[i]
				next.X, next.Y, next.Width, next.Height = w.X, w.Y, w.Width, w.Height
				glide.Window = next
			}
		}
		if name, ok := edits.renamed[id]; ok {
			if m.editLinkedPane("RenameWindow", real.ID, name) != nil {
				refused = true
			}
		}
	}
	if m.paneEdits != nil {
		m.paneEdits.before = edits.before
	}
	if refused {
		m.noteSessionTrees()
		m.paneRefused()
		return state
	}
	next := *state
	next.Windows = slices.Clone(state.Windows)
	local := m.BuildSessionState()
	mergePaneLayout(edits.before, local, &next, len(edits.opening) > 0)
	return &next
}

func mergePaneLayout(before, local, next *session.SessionState, opened bool) {
	byID := make(map[string]*session.WindowState, len(local.Windows))
	for i := range local.Windows {
		w := &local.Windows[i]
		byID[w.ID] = w
	}
	prior := make(map[string]*session.WindowState, len(before.Windows))
	for i := range before.Windows {
		w := &before.Windows[i]
		prior[w.ID] = w
	}
	for i := range next.Windows {
		w := &next.Windows[i]
		here, was := byID[w.ID], prior[w.ID]
		if here == nil {
			continue
		}
		if was == nil || here.Workspace != was.Workspace {
			w.Workspace = here.Workspace
		}
		if was == nil || here.Zoomed != was.Zoomed {
			w.Zoomed = here.Zoomed
			w.PreZoomX, w.PreZoomY, w.PreZoomW, w.PreZoomH = here.PreZoomX, here.PreZoomY, here.PreZoomW, here.PreZoomH
		}
		if was == nil || here.Minimized != was.Minimized {
			w.Minimized = here.Minimized
		}
		if was == nil || here.IsFloating != was.IsFloating {
			w.IsFloating = here.IsFloating
		}
		if was == nil || here.X != was.X || here.Y != was.Y || here.Width != was.Width || here.Height != was.Height {
			w.X, w.Y, w.Width, w.Height = here.X, here.Y, here.Width, here.Height
			w.Unplaced = false
		}
		if was == nil || here.Z != was.Z {
			w.Z = here.Z
		}
	}
	if opened || before.CurrentWorkspace != local.CurrentWorkspace || before.FocusedWindowID != local.FocusedWindowID {
		if slices.ContainsFunc(next.Windows, func(w session.WindowState) bool { return w.ID == local.FocusedWindowID }) || local.FocusedWindowID == "" {
			next.FocusedWindowID, next.CurrentWorkspace = local.FocusedWindowID, local.CurrentWorkspace
			next.FocusHistory, next.WorkspaceFocus = local.FocusHistory, local.WorkspaceFocus
		}
	}
	if before.MasterRatio != local.MasterRatio {
		next.MasterRatio, next.WorkspaceMasterRatio = local.MasterRatio, local.WorkspaceMasterRatio
	}
	if before.TilingScheme != local.TilingScheme {
		next.TilingScheme = local.TilingScheme
	}
	if tilingKey(before) != tilingKey(local) {
		next.AutoTiling, next.LayoutMode, next.WorkspaceLayoutModes = local.AutoTiling, local.LayoutMode, local.WorkspaceLayoutModes
	}
}

func (m *OS) pendingPaneInput() map[string][][]byte {
	if m.paneEdits == nil {
		return nil
	}
	held := make(map[string][][]byte, len(m.paneEdits.opening))
	for id, q := range m.paneEdits.opening {
		q.mu.Lock()
		held[id] = slices.Clone(q.pieces)
		q.mu.Unlock()
	}
	return held
}

func (m *OS) resumePaneInput(held map[string][][]byte) {
	for request, pieces := range held {
		w := m.windowByID(m.restoredPanes[request])
		if w == nil || w.PTYID == "" {
			m.paneRefused()
			m.dropInput()
			continue
		}
		m.bindPaneID(request, w.ID)
		for _, data := range pieces {
			if m.writeToPane(w.PTYID, data) != nil {
				m.sayNotSent()
				break
			}
		}
		if m.GetFocusedWindow() != w && len(held) == 1 && len(pieces) != 0 {
			m.FocusWindow(m.windowIndexByID(w.ID))
		}
	}
}
