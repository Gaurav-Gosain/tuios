package app

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/fnv"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

type sidebarRenderCache struct {
	valid      bool
	sig        uint64
	lines      []string
	doneUntil  time.Time
	panel      string
	w          int
	hits       []sidebarRowHit
	sessionIDs []string
	hostIDs    []string
	nav        []sidebarNavRow
	sections   [sidebarSectionCount][2]int
	stripRows  []sidebarStripRow
	shimmer    []shimmerSpan
}

func (c *sidebarRenderCache) invalidate() { c.valid = false }

func (c *sidebarRenderCache) doneExpired(now time.Time) bool {
	return !c.doneUntil.IsZero() && !now.Before(c.doneUntil)
}

func (m *OS) expireSidebarDone(now time.Time) bool {
	expired := false
	for _, c := range [...]*sidebarRenderCache{&m.sidebarCache, &m.secondarySidebarCache} {
		if c.doneExpired(now) {
			c.doneUntil = time.Time{}
			expired = true
		}
	}
	if expired {
		m.sidebarCache.invalidate()
		m.secondarySidebarCache.invalidate()
	}
	return expired
}

func (m *OS) sidebarPanel() (string, int) {
	lines, w := m.sidebarPanelLines()
	if lines == nil {
		return "", w
	}
	if m.sidebarCache.valid && m.sidebarCache.panel != "" {
		return m.sidebarCache.panel, w
	}
	panel := strings.Join(lines, "\n")
	if m.sidebarCache.valid {
		m.sidebarCache.panel = panel
	}
	return panel, w
}

var railTimeNow = time.Now

var railPaneTitle = (*terminal.Window).Title

func (m *OS) paneTitle(w *terminal.Window) string {
	if w != nil && m.panePrivate(w.ID) {
		return privateLabel
	}
	if m.railNow.IsZero() {
		return railPaneTitle(w)
	}
	if t, ok := m.railTitles[w.ID]; ok {
		return t
	}
	t := railPaneTitle(w)
	if m.railTitles == nil {
		m.railTitles = make(map[string]string, len(m.Windows))
	}
	m.railTitles[w.ID] = t
	return t
}

func (m *OS) railClock() time.Time {
	if m.railNow.IsZero() {
		return railTimeNow()
	}
	return m.railNow
}

func (m *OS) sidebarPanelLines() ([]string, int) {
	m.railNow = railTimeNow()
	defer func() {
		m.railNow = time.Time{}
		clear(m.railTitles)
	}()
	animating := m.SidebarMarqueeKey != "" || m.SidebarDrag.Dragging
	var ext railGens
	if railCheckPath != "" {
		ext = m.railExternalGens()
	}
	sig := m.sidebarSignature()
	if m.sidebarCache.doneExpired(m.railClock()) {
		m.sidebarCache.invalidate()
	}
	if !animating && m.sidebarCache.valid && m.sidebarCache.sig == sig {
		m.checkRailCache(ext)
		m.SidebarHits = append(m.SidebarHits[:0], m.sidebarCache.hits...)
		m.SidebarSessionIDs = append(m.SidebarSessionIDs[:0], m.sidebarCache.sessionIDs...)
		m.SidebarHostIDs = append(m.SidebarHostIDs[:0], m.sidebarCache.hostIDs...)
		m.SidebarNav = append(m.SidebarNav[:0], m.sidebarCache.nav...)
		m.sidebarSectionY = m.sidebarCache.sections
		m.sidebarStripRows = append(m.sidebarStripRows[:0], m.sidebarCache.stripRows...)
		m.motion.rail = append(m.motion.rail[:0], m.sidebarCache.shimmer...)
		m.putRailHits()
		return m.sidebarCache.lines, m.sidebarCache.w
	}

	m.tickStats.Rail++
	m.sidebarCache.doneUntil = time.Time{}
	lines, w := m.sidebarPanelLinesForTree(m.BuildSessionTree())

	m.sidebarCache = sidebarRenderCache{
		valid:      !animating,
		sig:        sig,
		doneUntil:  m.sidebarCache.doneUntil,
		lines:      lines,
		w:          w,
		hits:       append([]sidebarRowHit(nil), m.SidebarHits...),
		sessionIDs: append([]string(nil), m.SidebarSessionIDs...),
		hostIDs:    append([]string(nil), m.SidebarHostIDs...),
		nav:        append([]sidebarNavRow(nil), m.SidebarNav...),
		sections:   m.sidebarSectionY,
		stripRows:  append([]sidebarStripRow(nil), m.sidebarStripRows...),
		shimmer:    append([]shimmerSpan(nil), m.motion.rail...),
	}
	return lines, w
}

func (m *OS) sidebarSignature() uint64 {
	const prime = fnv.Prime64
	h := fnv.Offset64

	h = fnv.MixU(h, m.host.gen)
	h = fnv.MixU(h, theme.Generation())

	h = fnv.MixI(h, m.GetSidebarWidth())
	h = fnv.MixI(h, m.ViewUsableHeight())
	h = fnv.MixI(h, m.viewReserve().Top)
	h = fnv.MixI(h, m.GetRenderWidth())
	h = fnv.MixS(h, m.Settings.SidebarPosition)
	h = fnv.MixS(h, m.Settings.SidebarSections)
	h = fnv.MixI(h, m.SidebarSectionSplit)
	h = fnv.MixS(h, m.Settings.SidebarAgentRow.Fingerprint)
	h = fnv.MixB(h, m.sidebarSplit.Active)
	h = fnv.MixB(h, m.Settings.SidebarShowGlyphs)
	h = fnv.MixB(h, m.Settings.SidebarShowCounts)
	h = fnv.MixB(h, m.Settings.SidebarFilesButton)
	h = fnv.MixU(h, m.AgentMail.Gen)
	h = fnv.MixU(h, m.Inbox.Gen)
	h = fnv.MixB(h, m.Inbox.Live)

	h = fnv.MixB(h, m.Settings.UseASCIIOnly)
	h = fnv.MixB(h, m.Settings.NoNerdFont)
	h = fnv.MixS(h, m.Settings.BorderStyle)

	h = fnv.MixI(h, m.SidebarScroll[sidebarSectionSessions])
	h = fnv.MixI(h, m.SidebarScroll[sidebarSectionTerminals])
	h = fnv.MixI(h, m.SidebarScroll[sidebarSectionAgents])
	h = fnv.MixB(h, m.sidebarAgentAnchor.Valid)
	h = fnv.MixI(h, m.sidebarAgentAnchor.Offset)
	h = fnv.MixS(h, m.sidebarAgentAnchor.SessionID)
	h = fnv.MixS(h, m.sidebarAgentAnchor.WindowID)
	h = fnv.MixI(h, m.FocusedWindow)
	h = fnv.MixB(h, m.SidebarHoverActive)
	h = fnv.MixI(h, m.SidebarHoverX)
	h = fnv.MixI(h, m.SidebarHoverY)

	h = fnv.MixS(h, m.SidebarPeek)

	h = fnv.MixS(h, m.Settings.SidebarSections)
	h = fnv.MixB(h, m.Settings.SidebarFileIcons)
	h = fnv.MixB(h, m.Settings.SidebarFileIconColors)
	h = fnv.MixI(h, int(m.filesView.Show))
	h = fnv.MixS(h, m.filesView.Dir)
	h = fnv.MixS(h, m.filesView.Origin)
	h = fnv.MixS(h, m.filesView.Host)
	h = fnv.MixS(h, m.filesView.Err)
	h = fnv.MixB(h, m.filesView.Loading)
	h = fnv.MixI(h, m.SidebarScroll[sidebarSectionFiles])
	h = fnv.MixU(h, m.filesView.Gen)
	h = fnv.MixB(h, m.Settings.SidebarFilesGitStatus)
	h = fnv.MixU(h, m.railGit.gen)
	h = fnv.MixS(h, m.fileDragHeldKey())
	h = fnv.MixS(h, m.Settings.SidebarFilesStyle)
	h = fnv.MixU(h, m.filesTree.gen)
	if m.filesTreeOn() {
		h = fnv.MixS(h, m.sidebarCurrentSessionID())
	}
	if m.sidebarDrawing {
		h = fnv.MixU(h, m.railCustomSecond.gen)
		h = fnv.MixS(h, m.secondaryRailCustomConfig().ResolvedSource())
	} else {
		h = fnv.MixU(h, m.railCustom.gen)
		h = fnv.MixS(h, m.railCustomConfig().ResolvedSource())
	}
	h = fnv.MixI(h, m.SidebarScroll[sidebarSectionCustom])
	h = fnv.MixU(h, m.railPaneView.gen)
	h = fnv.MixB(h, m.RailPaneFocused())
	h = fnv.MixB(h, m.railPaneView.stopped)
	h = fnv.MixS(h, m.railPaneView.err)
	h = fnv.MixS(h, m.railPaneView.windowID)
	if !m.sidebarDrawing && m.UserConfig != nil {
		pane := m.railPaneConfig()
		h = fnv.MixS(h, pane.Command)
		h = fnv.MixS(h, pane.Title)
		h = fnv.MixI(h, pane.Height)
	}
	h = fnv.MixI(h, m.SidebarScroll[sidebarSectionGit])
	h = fnv.MixU(h, m.gitView.gen)
	h = fnv.MixI(h, m.SidebarScroll[sidebarSectionProjects])
	h = fnv.MixU(h, m.projects.gen)
	if sidebarLayoutHas(sidebarSectionProjects, &m.Settings) {
		for _, w := range m.Windows {
			h = fnv.MixS(h, firstNonEmptyStr(w.Cwd, w.DaemonCwd))
		}
	}

	h = fnv.MixB(h, m.agentsOn())
	h = fnv.MixS(h, m.sidebarAgentsFilter())
	h = fnv.MixS(h, m.sidebarAgentsSort())
	h = fnv.MixB(h, m.sidebarAgentsUnfolded)
	h = fnv.MixU(h, uint64(m.Settings.SidebarDoneHold))
	h = fnv.MixI(h, int(m.Settings.SidebarAgentRestFold/time.Second))
	if m.Settings.SidebarAgentRestFold > 0 && m.SidebarAgentsSeen {
		h = fnv.MixI(h, int(sidebarFoldClock().Unix()/60))
	}
	sv := m.Settings.SidebarSubagents
	h = fnv.MixB(h, sv.Rows)
	h = fnv.MixB(h, sv.Tree)
	h = fnv.MixS(h, sv.Collapse)
	h = fnv.MixB(h, sv.Fields.Mark)
	h = fnv.MixB(h, sv.Fields.Name)
	h = fnv.MixB(h, sv.Fields.Type)
	h = fnv.MixB(h, sv.Fields.Time)
	h = fnv.MixB(h, sv.Fields.Note)
	h = fnv.MixI(h, sv.MaxRows)
	h = fnv.MixB(h, sv.Hide)
	h = fnv.MixI(h, int(sv.HideAfter/time.Millisecond))
	h = fnv.MixI(h, m.sidebarSubagentFoldGen)
	var hideNow time.Time
	if sv.Hide {
		hideNow = time.Now()
	}

	h = fnv.MixB(h, m.sidebarRailFocused())
	h = fnv.MixI(h, m.SidebarCursor)
	h = fnv.MixB(h, m.sidebarCursorWantSet)
	if target, ok := m.sidebarCursorTarget(); ok && m.sidebarRailFocused() {
		h = fnv.MixI(h, int(target.Kind))
		h = fnv.MixS(h, target.SessionID)
		h = fnv.MixS(h, target.WindowID)
	} else {
		h = fnv.MixI(h, -1)
	}

	h = fnv.MixB(h, m.Settings.SidebarShowNumbers)
	h = fnv.MixS(h, m.Settings.RailRowStyle)
	h = fnv.MixS(h, m.Settings.RailHeaderStyle)
	h = fnv.MixS(h, m.Settings.RailHeaderCase)
	h = fnv.MixB(h, m.Settings.RailRoomy)

	h = fnv.MixI(h, m.CurrentWorkspace)
	for _, ws := range m.pendingWorkspaceOrder {
		h = fnv.MixI(h, ws)
	}
	h = fnv.MixB(h, m.dockWorkspaceDrag.Dragging)
	for _, ws := range m.dockWorkspaceDrag.Order {
		h = fnv.MixI(h, ws)
	}

	var wsFold uint64
	for ws, name := range m.WorkspaceNames {
		e := uint64(1469598103934665603) ^ uint64(ws)
		e *= prime
		for i := range len(name) {
			e ^= uint64(name[i])
			e *= prime
		}
		wsFold ^= e
	}
	h = fnv.MixU(h, wsFold)

	h = fnv.MixB(h, m.UseScrollingLayout && m.AutoTiling)
	var stripFold uint64
	if m.UseScrollingLayout && m.AutoTiling {
		for ws, sl := range m.WorkspaceScrollingLayouts {
			if sl == nil {
				continue
			}
			e := uint64(1469598103934665603) ^ uint64(ws)
			e *= prime
			for _, col := range sl.Columns {
				for _, id := range col.WindowIDs {
					if _, ok := m.BSPIDToWindowID[id]; ok {
						e ^= uint64(id)
						e *= prime
					}
				}
				e ^= 0x3f
				e *= prime
			}
			stripFold ^= e
		}
	}
	h = fnv.MixU(h, stripFold)

	h = fnv.MixS(h, m.SessionName)
	for _, o := range m.SidebarOrder {
		h = fnv.MixS(h, o)
	}
	attached := m.attachedMachine()
	h = fnv.MixB(h, m.sessionOrderPending(attached))
	h = fnv.MixB(h, m.sessionOrderFromDaemon(attached))

	var repoFold uint64
	for repo, collapsed := range m.SidebarCollapsedRepos {
		if !collapsed {
			continue
		}
		e := uint64(1469598103934665603)
		for i := range len(repo) {
			e ^= uint64(repo[i])
			e *= prime
		}
		repoFold ^= e
	}
	h = fnv.MixU(h, repoFold)

	h = fnv.MixS(h, m.AttachedHost)
	for _, host := range m.SidebarHostOrder {
		h = fnv.MixS(h, host)
	}
	var hostFold uint64
	for host, collapsed := range m.SidebarCollapsedHosts {
		if !collapsed {
			continue
		}
		e := uint64(1469598103934665603)
		for i := range len(host) {
			e ^= uint64(host[i])
			e *= prime
		}
		hostFold ^= e
	}
	h = fnv.MixU(h, hostFold)
	var hostOrder uint64
	for host, order := range m.SidebarHostSessionOrder {
		e := uint64(1469598103934665603)
		for _, s := range append([]string{host}, order...) {
			for i := range len(s) {
				e ^= uint64(s[i])
				e *= prime
			}
			e ^= 0x2f
			e *= prime
		}
		hostOrder ^= e
	}
	h = fnv.MixU(h, hostOrder)
	if m.SessionWorktree != nil {
		h = fnv.MixS(h, m.SessionWorktree.Repo)
		h = fnv.MixS(h, m.SessionWorktree.Branch)
		h = fnv.MixB(h, m.SessionWorktree.Gone)
		h = fnv.MixB(h, m.SessionWorktree.Locked)
		h = fnv.MixB(h, m.SessionWorktree.LockStale)
		h = fnv.MixS(h, m.SessionWorktree.PR.Badge())
		if s := m.SessionWorktree.Setup; s != nil {
			h = fnv.MixS(h, s.State)
		}
	} else {
		h = fnv.MixI(h, -1)
	}
	h = fnv.MixS(h, m.SessionSpace)
	h = fnv.MixS(h, m.SessionNote)

	if m.DaemonClient != nil {
		h = fnv.MixU(h, m.DaemonClient.CacheGen())
	}

	h = fnv.MixB(h, m.linkedRailAgents())
	h = fnv.MixU(h, m.federationGen)
	h = fnv.MixU(h, m.rexGen)
	if len(m.FederationHosts) > 0 {
		now := m.railClock()
		for _, fh := range m.FederationHosts {
			h = fnv.MixS(h, hostDownLabel(fh.Status, fh.LastOK, now))
		}
	}

	h = fnv.MixB(h, m.ShowAccentPicker)
	if m.ShowAccentPicker {
		h = fnv.MixI(h, int(m.AccentPickerTarget))
		h = fnv.MixS(h, m.AccentPickerTargetID)
		preview, ok := m.accentPreview(m.AccentPickerTarget, m.AccentPickerTargetID)
		if !ok {
			h = fnv.MixI(h, -1)
		} else {
			h = fnv.MixU(h, preview.fold())
		}
	}

	h = fnv.MixB(h, m.Settings.SessionColors)
	if m.Settings.SessionColors {
		h = fnv.MixS(h, m.SessionAccent)
	}

	h = fnv.MixS(h, m.sessionTitle(m.SessionName))
	for _, w := range m.Windows {
		if w == nil {
			continue
		}
		h = fnv.MixS(h, w.ID)
		h = fnv.MixS(h, m.railTitleShown(w))
		h = fnv.MixS(h, m.paneIconName(w))
		h = fnv.MixS(h, w.AgentState)
		h = fnv.MixU(h, w.AgentCompletionSeq)
		if m.Settings.SidebarDoneHold > 0 {
			h = fnv.MixU(h, uint64(w.AgentStateAt))
		}
		h = fnv.MixS(h, w.AgentHarness)
		h = fnv.MixS(h, w.AgentMessage)
		h = fnv.MixS(h, w.AgentKind)
		if n := len(w.AgentMeta); n > 0 {
			h = fnv.MixI(h, n)
			for _, t := range w.AgentMeta {
				h = fnv.MixS(h, t.Key)
				h = fnv.MixS(h, t.Value)
			}
		}
		if w.AgentWaitsOn != "" {
			h = fnv.MixS(h, w.AgentWaitsOn)
		}
		if w.AgentQueued > 0 {
			h = fnv.MixI(h, w.AgentQueued)
		}
		if w.AgentDraftHeld {
			h = fnv.MixI(h, 1)
		}
		if w.AgentSettled {
			h = fnv.MixS(h, "settled")
		}
		if w.AgentQuiet {
			h = fnv.MixS(h, "quiet")
		}
		h = fnv.MixS(h, w.Cwd)
		h = fnv.MixS(h, w.DaemonCwd)
		h = fnv.MixS(h, w.DaemonBranch)
		if w.AgentSubagents > 0 {
			h = fnv.MixI(h, w.AgentSubagents)
		}
		if n := len(w.AgentSubagentList); n > 0 {
			h = fnv.MixI(h, n)
			for _, sa := range w.AgentSubagentList {
				h = fnv.MixS(h, sa.ID)
				h = fnv.MixS(h, sa.State)
				h = fnv.MixS(h, sa.Description)
				h = fnv.MixS(h, sa.Type)
				h = fnv.MixS(h, sa.Now)
				h = fnv.MixS(h, sa.Last)
				h = fnv.MixI(h, sa.Tools)
				h = fnv.MixS(h, sa.Result)
				if sv.Hide {
					h = fnv.MixB(h, sidebarSubagentHidden(sv, sa, hideNow))
				}
				if sa.EndedAt == 0 {
					h = fnv.MixI(h, int(agentElapsedBucket(sa.StartedAt)))
				} else {
					h = fnv.MixI(h, int((sa.EndedAt-sa.StartedAt)/int64(time.Minute)))
				}
			}
		}
		if n := len(w.ProgramStatus); n > 0 {
			h = fnv.MixI(h, n)
			for _, r := range w.ProgramStatus {
				h = fnv.MixS(h, r.ID)
				h = fnv.MixS(h, r.State)
				h = fnv.MixS(h, r.App)
				h = fnv.MixI(h, r.Progress)
				h = fnv.MixS(h, r.Title)
				h = fnv.MixS(h, r.Msg)
			}
		}
		h = fnv.MixI(h, int(agentElapsedBucket(w.AgentStateAt)))
		h = fnv.MixI(h, w.Workspace)
		if accent, ok := m.WindowAccent(w.ID); ok {
			h = fnv.MixU(h, accent.fold())
		} else {
			h = fnv.MixI(h, -1)
		}
	}

	var seenFold uint64
	for id, seen := range m.SidebarAgentSeen {
		if !seen {
			continue
		}
		e := uint64(1469598103934665603)
		for i := range len(id) {
			e ^= uint64(id[i])
			e *= prime
		}
		seenFold ^= e
	}
	h = fnv.MixU(h, seenFold)
	var seqFold uint64
	for id, seq := range m.SidebarAgentSeenSeq {
		e := uint64(1469598103934665603) ^ seq
		for i := range len(id) {
			e ^= uint64(id[i])
			e *= prime
		}
		seqFold ^= e
	}
	h = fnv.MixU(h, seqFold)

	return h
}
