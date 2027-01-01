package session

import (
	"maps"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

func hasWindow(windows []WindowState, id string) bool {
	for _, w := range windows {
		if w.ID == id {
			return true
		}
	}
	return false
}

func clearLiveAgent(w *WindowState) {
	w.AgentState = AgentStateNone
	w.AgentLastActivity, w.AgentActivityAt = "", 0
	w.AgentMessage = ""
	w.AgentKind = ""
	w.AgentStateAt = 0
	w.AgentHarness = ""
	w.AgentMeta = nil
	w.AgentQueued = 0
	w.AgentWaitsOn = ""
	w.AgentDraftHeld = false
	w.AgentSettled = false
	w.AgentQuiet, w.AgentTalked = false, false
	w.AgentSubagents = 0
	w.AgentSubagentList = nil
	w.ForegroundCmd = ""
	w.SSHOffer = nil
	w.ProgramStatus = nil
}

type restoreWindowJob struct {
	sess           *Session
	sessionName    string
	window         WindowState
	ptyWidth       int
	ptyHeight      int
	bear           func(ptyID, dir string) error
	onExit         func(ptyID string)
	loadHist       bool
	pty            *PTY
	historySavedAt time.Time
	err            error
}

type preparedSessionRestore struct {
	state    *SessionState
	sess     *Session
	restored SessionState
	saved    map[string]*WindowState
	jobs     []*restoreWindowJob
}

func runRestoreWindowJobs(jobs []*restoreWindowJob) {
	if len(jobs) == 0 {
		return
	}
	runOne := func(j *restoreWindowJob) {
		w := &j.window
		switch {
		case w.Host != "":
			j.pty, j.err = j.sess.restoreRemotePTY(w.ID, w.Host, j.ptyWidth, j.ptyHeight, w.Cwd, w.Workspace, j.onExit)
		case w.Kind != "" && w.Kind != "terminal":
			j.pty, j.err = j.sess.restorePlaceholderPTY(w.ID, j.ptyWidth, j.ptyHeight, w.Cwd, w.Kind, w.URI, w.Workspace, j.bear, j.onExit)
		default:
			var hist *savedHistory
			if j.loadHist {
				hist = loadWindowHistory(j.sessionName, w.ID)
				if hist != nil {
					j.historySavedAt = hist.SavedAt
				}
			}
			j.pty, j.err = j.sess.restorePTY(w.ID, j.ptyWidth, j.ptyHeight, w.Cwd, j.bear, hist, w.Workspace, j.onExit)
		}
	}
	workers := min(len(jobs), min(max(runtime.GOMAXPROCS(0), 2), 8))
	if workers <= 1 {
		for _, j := range jobs {
			runOne(j)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				idx := int(next.Add(1) - 1)
				if idx >= len(jobs) {
					return
				}
				runOne(jobs[idx])
			}
		}()
	}
	wg.Wait()
}

func (d *Daemon) restoreAllSessions() {
	clearProgramResumeFiles()
	names, err := ListResurrectableSessions()
	if err != nil {
		LogError("Failed to list resurrectable sessions: %v", err)
		return
	}

	prepared := make([]*preparedSessionRestore, 0, len(names))
	var allJobs []*restoreWindowJob
	for _, name := range names {
		if d.manager.GetSession(name) != nil {
			continue
		}
		state, err := d.loadSavedSession(name)
		if err != nil {
			logPrintf("Skipping resurrection of %q: %v", name, err)
			continue
		}
		d.olderRan = d.olderRan || !state.MessageLog
		if len(state.Windows) == 0 {
			logPrintf("Discarding saved state for %q: it has no windows", name)
			RemoveResurrectionState(name)
			continue
		}
		prep, existing, err := d.prepareSessionRestore(state)
		if err != nil {
			LogError("Failed to restore session %q: %v", name, err)
			continue
		}
		if existing != nil {
			continue
		}
		prepared = append(prepared, prep)
		allJobs = append(allJobs, prep.jobs...)
	}

	runRestoreWindowJobs(allJobs)

	for _, prep := range prepared {
		_, offers := d.finishSessionRestore(prep)
		d.pendingResumes = append(d.pendingResumes, offers...)
		logPrintf("Restored session %q (%d windows)", prep.state.Name, len(prep.state.Windows))
	}
}

func (d *Daemon) restoreSession(state *SessionState) (*Session, error) {
	sess, offers, err := d.restoreSessionOffers(state)
	if err != nil {
		return nil, err
	}
	d.wakeMessages(sess, true)
	d.applyResumeOffers(offers)
	return sess, nil
}

func (d *Daemon) restoreSessionOffers(state *SessionState) (*Session, []resumeOffer, error) {
	prep, existing, err := d.prepareSessionRestore(state)
	if err != nil {
		return nil, nil, err
	}
	if existing != nil {
		return existing, nil, nil
	}
	runRestoreWindowJobs(prep.jobs)
	sess, offers := d.finishSessionRestore(prep)
	return sess, offers, nil
}

func (d *Daemon) prepareSessionRestore(state *SessionState) (*preparedSessionRestore, *Session, error) {
	if state == nil || state.Name == "" {
		return nil, nil, errfmt.Errorf("cannot restore session from empty state")
	}

	if existing := d.manager.GetSession(state.Name); existing != nil {
		return nil, existing, nil
	}
	if wt := state.Worktree; wt != nil && (wt.JudgeSession != "" || wt.JudgeWindow != "") {
		w := *wt
		w.JudgeSession, w.JudgeWindow = "", ""
		state.Worktree = &w
	}
	if wt := state.Worktree; wt != nil && wt.Setup != nil && (wt.Setup.State == SetupRunning || wt.Setup.State == SetupPending) {
		w, s := *wt, *wt.Setup
		s.State, s.Note = SetupFailed, "The daemon restarted before the setup finished."
		w.Setup = &s
		state.Worktree = &w
	}

	if len(state.Windows) == 0 {
		return nil, nil, errfmt.Errorf("saved state for session %q has no windows, there is nothing to restore", state.Name)
	}

	width, height := state.Width, state.Height
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}

	d.sessionOrderMu.Lock()
	sess, err := d.manager.CreateSession(state.Name, &SessionConfig{restoreID: state.SessionID, restoring: true, Space: state.Space, Rank: d.restoredRankLocked(state.Rank), Global: state.Global}, width, height)
	d.sessionOrderMu.Unlock()
	if err != nil {
		return nil, nil, err
	}

	sess.SetStartDir(state.StartDir)
	if state.KittyGraphics || state.SixelGraphics {
		sess.SetGraphicsCapabilities(state.KittyGraphics, state.SixelGraphics)
	}
	if state.LastUsed > 0 {
		sess.setLastUsed(time.Unix(0, state.LastUsed))
	}

	sessionID := sess.ID
	onExit := func(ptyID string) {
		d.notifyPTYClosed(sessionID, ptyID)
	}

	restored := *state
	restored.KittyGraphics, restored.SixelGraphics = false, false
	restored.Windows = make([]WindowState, len(state.Windows))
	copy(restored.Windows, state.Windows)
	restored.WorkspaceFocus = maps.Clone(state.WorkspaceFocus)
	restored.WorkspaceMasterRatio = maps.Clone(state.WorkspaceMasterRatio)
	restored.WorkspaceStackRatio = maps.Clone(state.WorkspaceStackRatio)
	restored.WorkspaceMasterSplits = cloneMasterSplits(state.WorkspaceMasterSplits)
	restored.WorkspaceMasterLayout = maps.Clone(state.WorkspaceMasterLayout)
	restored.WorkspaceHasCustom = maps.Clone(state.WorkspaceHasCustom)
	restored.WorkspaceLayoutModes = maps.Clone(state.WorkspaceLayoutModes)
	restored.applyLegacyWorkspaceOrder()
	sess.publishTabKeys(maps.Clone(restored.WorkspaceTabKeys))

	histEnabled := d.manager.HistoryPolicy().Enabled
	saved := make(map[string]*WindowState, len(restored.Windows))
	jobs := make([]*restoreWindowJob, 0, len(restored.Windows))
	for i := range restored.Windows {
		w := &restored.Windows[i]

		if !w.restores() {
			debugLog("[DEBUG] dropping restored window %s: a popup, a rail pane or a TML surface does not come back", shortID(w.ID))
			continue
		}
		if w.Scratch {
			w.Popup, w.IsFloating, w.Minimized = false, false, false
			if !IsScratchWorkspace(w.Workspace) {
				w.Workspace = legacyScratchWorkspace(&restored, w.ScratchKey())
			}
		}

		ptyWidth := max(w.Width-2, 1)
		ptyHeight := max(w.Height-2, 1)

		if w.Host != "" {
			w.Kind, w.URI = "", ""
			w.AgentSessionID = ""
			w.AgentSessionHarness = ""
			w.AgentFlags = nil
			w.AgentLaunch, w.AgentStart, w.OpenerLimit = nil, nil, nil
		}

		cp := *w
		saved[w.ID] = &cp
		w.ProgramResume = nil
		if w.Host == "" {
			d.manager.keepProofs(w.ID, w.PaneProofs)
		}
		w.PaneProofs = nil

		clearLiveAgent(w)

		sess.noteStartDir(w.ID, w.StartDir)
		var bear func(ptyID, dir string) error
		if w.Host == "" {
			bear = d.bearAgain(sess, *w)
		}
		jobs = append(jobs, &restoreWindowJob{
			sess:        sess,
			sessionName: state.Name,
			window:      *w,
			ptyWidth:    ptyWidth,
			ptyHeight:   ptyHeight,
			bear:        bear,
			onExit:      onExit,
			loadHist:    histEnabled,
		})
	}
	return &preparedSessionRestore{
		state:    state,
		sess:     sess,
		restored: restored,
		saved:    saved,
		jobs:     jobs,
	}, nil, nil
}

func (d *Daemon) finishSessionRestore(prep *preparedSessionRestore) (*Session, []resumeOffer) {
	state, sess, restored, saved := prep.state, prep.sess, prep.restored, prep.saved
	kept := restored.Windows[:0]
	for _, j := range prep.jobs {
		w := j.window
		if j.err != nil {
			LogError("Dropping restored window %s, its shell could not be respawned: %v", shortID(w.ID), j.err)
			continue
		}
		w.PTYID = j.pty.ID
		if !j.historySavedAt.IsZero() {
			sess.history.setMark(w.ID, historyMark{ptyID: j.pty.ID, seq: -1, savedAt: j.historySavedAt})
		}
		w.ShellPID = j.pty.ShellPID()
		kept = append(kept, w)
	}
	restored.Windows = kept

	if restored.FocusedWindowID != "" && !hasWindow(kept, restored.FocusedWindowID) {
		restored.FocusedWindowID = ""
	}
	for ws, id := range restored.WorkspaceFocus {
		if !hasWindow(kept, id) {
			delete(restored.WorkspaceFocus, ws)
		}
	}

	var offers []resumeOffer
	ids := make(map[string]*WindowState, len(kept))
	grants := make(map[string][]string)
	leads := make(map[string]leadKinds)
	startedBy := make(map[string]*PaneRef)
	agentLinks := make(map[string]*AgentLink)
	openedBy := make(map[string]string)
	unders := make(map[string]*HeldUnder)
	linkLeads := make(map[string]*LinkLead)
	chainDepths := make(map[string]int)
	delegations := make(map[string]*Delegation)
	var notes map[string]string
	for i := range kept {
		w := &kept[i]
		if w.Note != "" {
			if notes == nil {
				notes = make(map[string]string)
			}
			notes[w.ID] = w.Note
		}
		if w.Grants != nil {
			grants[w.ID] = w.Grants
		}
		if k := savedLeadKinds(w.LeadAnswers); k != 0 && w.Host == "" {
			leads[w.ID] = k
		}
		if w.StartedBy != nil {
			startedBy[w.ID] = w.StartedBy
		}
		if w.AgentLink != nil {
			agentLinks[w.ID] = w.AgentLink
		}
		if w.OpenedBy != "" {
			openedBy[w.ID] = w.OpenedBy
		}
		if w.Under != nil {
			unders[w.ID] = w.Under
		}
		if w.LinkLead != nil {
			linkLeads[w.ID] = w.LinkLead
		}
		if w.ChainDepth != 0 {
			chainDepths[w.ID] = w.ChainDepth
		}
		if w.Delegation != nil {
			delegations[w.ID] = restoredDelegation(w.Delegation)
		}
		if w.AgentSessionID != "" {
			ids[w.ID] = saved[w.ID]
		}
		if o, ok := d.resumeOfferFor(state.Name, saved[w.ID]); ok {
			offers = append(offers, o)
		} else if o, ok := d.programOfferFor(state.Name, saved[w.ID]); ok {
			offers = append(offers, o)
			if pty := sess.GetPTY(w.PTYID); pty != nil {
				pty.offered.Store(o.program)
			}
		}
	}

	scratchPanes := map[string]scratchPane{}
	views := map[string][2]string{}
	for i := range kept {
		w := &kept[i]
		if w.Scratch {
			scratchPanes[w.ID] = scratchPane{name: w.ScratchName, workspace: w.Workspace}
		}
		if w.Kind != "" || w.URI != "" {
			views[w.ID] = [2]string{w.Kind, w.URI}
		}
	}

	tabKeys, nextTabKey := restored.WorkspaceTabKeys, restored.NextWorkspaceTabKey
	masterLayouts := restored.WorkspaceMasterLayout
	sess.UpdateState(&restored)
	sess.MarkRestored()
	sess.RestoreMasterLayouts(masterLayouts)
	sess.RestoreWorkspaceTabKeys(tabKeys, nextTabKey)
	d.restoreTasks(sess, state.Tasks, state.NextTaskID)
	sess.RestoreSidebar(state.Sidebar)
	sess.RestoreNotes(state.Note, notes)
	if len(scratchPanes) > 0 {
		sess.markRestoredScratch(scratchPanes)
	}
	if len(views) > 0 {
		sess.markRestoredViews(views)
	}

	if wt := restoredWorktree(state.Worktree); wt != nil {
		_ = sess.SetWorktree(wt)
	} else if len(kept) > 0 {
		cwd := kept[0].Cwd
		if pty := sess.GetPTY(kept[0].PTYID); pty != nil {
			if live, ok := pty.ProcessCwd(); ok {
				cwd = live
			}
		}
		sess.refreshWorktree(cwd)
	}

	if len(ids) > 0 {
		_ = sess.mutateState(func(st *SessionState) error {
			for i := range st.Windows {
				if saved, ok := ids[st.Windows[i].ID]; ok {
					st.Windows[i].AgentSessionID = saved.AgentSessionID
					st.Windows[i].AgentSessionHarness = saved.AgentSessionHarness
					st.Windows[i].AgentFlags = saved.AgentFlags
					st.Windows[i].AgentLaunch = saved.AgentLaunch
				}
			}
			return nil
		})
	}
	_ = sess.mutateState(func(st *SessionState) error {
		for i := range st.Windows {
			if start := saved[st.Windows[i].ID].AgentStart; start != nil {
				st.Windows[i].AgentStart = start.idle(true)
			}
			st.Windows[i].OpenerLimit, st.Windows[i].GrantsBy = saved[st.Windows[i].ID].OpenerLimit, saved[st.Windows[i].ID].GrantsBy
		}
		return nil
	})
	if len(grants) > 0 {
		_ = sess.mutateState(func(st *SessionState) error {
			for i := range st.Windows {
				if g, ok := grants[st.Windows[i].ID]; ok {
					st.Windows[i].Grants = grantNamesPtr(savedGrants(g))
					st.Windows[i].LostGrants = saved[st.Windows[i].ID].LostGrants
				}
			}
			return nil
		})
	}
	for id, k := range leads {
		if d.manager.grants.setLead(id, k) {
			sess.saveLeadAnswers(id, k)
		}
	}
	if len(startedBy) > 0 || len(agentLinks) > 0 || len(chainDepths) > 0 || len(openedBy) > 0 || len(unders) > 0 || len(linkLeads) > 0 || len(delegations) > 0 {
		_ = sess.mutateState(func(st *SessionState) error {
			for i := range st.Windows {
				if ref, ok := startedBy[st.Windows[i].ID]; ok {
					st.Windows[i].StartedBy = ref
				}
				if link, ok := agentLinks[st.Windows[i].ID]; ok {
					st.Windows[i].AgentLink = link
				}
				if by, ok := openedBy[st.Windows[i].ID]; ok {
					st.Windows[i].OpenedBy = by
				}
				if u, ok := unders[st.Windows[i].ID]; ok {
					st.Windows[i].Under = u
				}
				if lead, ok := linkLeads[st.Windows[i].ID]; ok {
					st.Windows[i].LinkLead = lead
				}
				if depth, ok := chainDepths[st.Windows[i].ID]; ok {
					st.Windows[i].ChainDepth = depth
				}
				if dl, ok := delegations[st.Windows[i].ID]; ok {
					st.Windows[i].Delegation = dl
				}
			}
			return nil
		})
	}
	d.settleRestored(sess, state.Windows, kept)
	return sess, offers
}

func restoredWorktree(saved *WorktreeInfo) *WorktreeInfo {
	if saved == nil || !saved.Managed {
		return nil
	}
	wt := *saved
	if wt.LaunchedFromID == "" {
		wt.LaunchedFrom = ""
	}
	if PromptWaiting(wt.PromptStatus) {
		wt.PromptStatus = PromptNotSent
		wt.PromptNote = "The daemon restarted before the prompt was typed. Send the prompt with send-text."
	}
	return &wt
}

type scratchPane struct {
	name      string
	workspace int
}

func legacyScratchWorkspace(state *SessionState, key string) int {
	for i := range state.Windows {
		if w := &state.Windows[i]; w.Scratch && w.ScratchKey() == key && IsScratchWorkspace(w.Workspace) {
			return w.Workspace
		}
	}
	return freeScratchWorkspace(state)
}

func (w *WindowState) restores() bool {
	return (!w.Popup || w.Scratch) && w.Rail == "" && w.Kind != WindowKindTML
}
