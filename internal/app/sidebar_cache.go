package app

import (
	"strings"
	"time"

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

type sigHash uint64

func (h *sigHash) u(v uint64) {
	const prime = 1099511628211
	x := uint64(*h)
	for range 8 {
		x ^= v & 0xff
		x *= prime
		v >>= 8
	}
	*h = sigHash(x)
}

func (h *sigHash) i(v int) { h.u(uint64(v)) }

func (h *sigHash) b(b bool) {
	if b {
		h.u(1)
	} else {
		h.u(2)
	}
}

func (h *sigHash) s(s string) {
	const prime = 1099511628211
	h.u(uint64(len(s)))
	x := uint64(*h)
	for i := range len(s) {
		x ^= uint64(s[i])
		x *= prime
	}
	*h = sigHash(x)
}

func (m *OS) sidebarSignature() uint64 {
	const prime = 1099511628211
	sig := sigHash(1469598103934665603)

	sig.u(m.host.gen)
	sig.u(theme.Generation())

	sig.i(m.GetSidebarWidth())
	sig.i(m.ViewUsableHeight())
	sig.i(m.viewReserve().Top)
	sig.i(m.GetRenderWidth())
	sig.s(m.Settings.SidebarPosition)
	sig.s(m.Settings.SidebarSections)
	sig.i(m.SidebarSectionSplit)
	sig.s(m.Settings.SidebarAgentRow.Fingerprint)
	sig.b(m.sidebarSplit.Active)
	sig.b(m.Settings.SidebarShowGlyphs)
	sig.b(m.Settings.SidebarShowCounts)
	sig.b(m.Settings.SidebarFilesButton)
	sig.u(m.AgentMail.Gen)
	sig.u(m.Inbox.Gen)
	sig.b(m.Inbox.Live)

	sig.b(m.Settings.UseASCIIOnly)
	sig.b(m.Settings.NoNerdFont)
	sig.s(m.Settings.BorderStyle)

	sig.i(m.SidebarScroll[sidebarSectionSessions])
	sig.i(m.SidebarScroll[sidebarSectionTerminals])
	sig.i(m.SidebarScroll[sidebarSectionAgents])
	sig.b(m.sidebarAgentAnchor.Valid)
	sig.i(m.sidebarAgentAnchor.Offset)
	sig.s(m.sidebarAgentAnchor.SessionID)
	sig.s(m.sidebarAgentAnchor.WindowID)
	sig.i(m.FocusedWindow)
	sig.b(m.SidebarHoverActive)
	sig.i(m.SidebarHoverX)
	sig.i(m.SidebarHoverY)

	sig.s(m.SidebarPeek)

	sig.s(m.Settings.SidebarSections)
	sig.b(m.Settings.SidebarFileIcons)
	sig.b(m.Settings.SidebarFileIconColors)
	sig.i(int(m.filesView.Show))
	sig.s(m.filesView.Dir)
	sig.s(m.filesView.Origin)
	sig.s(m.filesView.Host)
	sig.s(m.filesView.Err)
	sig.b(m.filesView.Loading)
	sig.i(m.SidebarScroll[sidebarSectionFiles])
	sig.u(m.filesView.Gen)
	sig.b(m.Settings.SidebarFilesGitStatus)
	sig.u(m.railGit.gen)
	sig.s(m.fileDragHeldKey())
	sig.s(m.Settings.SidebarFilesStyle)
	sig.u(m.filesTree.gen)
	if m.filesTreeOn() {
		sig.s(m.sidebarCurrentSessionID())
	}
	if m.sidebarDrawing {
		sig.u(m.railCustomSecond.gen)
		sig.s(m.secondaryRailCustomConfig().ResolvedSource())
	} else {
		sig.u(m.railCustom.gen)
		sig.s(m.railCustomConfig().ResolvedSource())
	}
	sig.i(m.SidebarScroll[sidebarSectionCustom])
	sig.u(m.railPaneView.gen)
	sig.b(m.RailPaneFocused())
	sig.b(m.railPaneView.stopped)
	sig.s(m.railPaneView.err)
	sig.s(m.railPaneView.windowID)
	if !m.sidebarDrawing && m.UserConfig != nil {
		pane := m.railPaneConfig()
		sig.s(pane.Command)
		sig.s(pane.Title)
		sig.i(pane.Height)
	}
	sig.i(m.SidebarScroll[sidebarSectionGit])
	sig.u(m.gitView.gen)
	sig.i(m.SidebarScroll[sidebarSectionProjects])
	sig.u(m.projects.gen)
	if sidebarLayoutHas(sidebarSectionProjects, &m.Settings) {
		for _, w := range m.Windows {
			sig.s(firstNonEmptyStr(w.Cwd, w.DaemonCwd))
		}
	}

	sig.b(m.agentsOn())
	sig.s(m.sidebarAgentsFilter())
	sig.s(m.sidebarAgentsSort())
	sig.b(m.sidebarAgentsUnfolded)
	sig.u(uint64(m.Settings.SidebarDoneHold))
	sig.i(int(m.Settings.SidebarAgentRestFold / time.Second))
	if m.Settings.SidebarAgentRestFold > 0 && m.SidebarAgentsSeen {
		sig.i(int(sidebarFoldClock().Unix() / 60))
	}
	sv := m.Settings.SidebarSubagents
	sig.b(sv.Rows)
	sig.b(sv.Tree)
	sig.s(sv.Collapse)
	sig.b(sv.Fields.Mark)
	sig.b(sv.Fields.Name)
	sig.b(sv.Fields.Type)
	sig.b(sv.Fields.Time)
	sig.b(sv.Fields.Note)
	sig.i(sv.MaxRows)
	sig.b(sv.Hide)
	sig.i(int(sv.HideAfter / time.Millisecond))
	sig.i(m.sidebarSubagentFoldGen)
	var hideNow time.Time
	if sv.Hide {
		hideNow = time.Now()
	}

	sig.b(m.sidebarRailFocused())
	sig.i(m.SidebarCursor)
	sig.b(m.sidebarCursorWantSet)
	if target, ok := m.sidebarCursorTarget(); ok && m.sidebarRailFocused() {
		sig.i(int(target.Kind))
		sig.s(target.SessionID)
		sig.s(target.WindowID)
	} else {
		sig.i(-1)
	}

	sig.b(m.Settings.SidebarShowNumbers)
	sig.s(m.Settings.RailRowStyle)
	sig.s(m.Settings.RailHeaderStyle)
	sig.s(m.Settings.RailHeaderCase)
	sig.b(m.Settings.RailRoomy)

	sig.i(m.CurrentWorkspace)
	for _, ws := range m.pendingWorkspaceOrder {
		sig.i(ws)
	}
	sig.b(m.dockWorkspaceDrag.Dragging)
	for _, ws := range m.dockWorkspaceDrag.Order {
		sig.i(ws)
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
	sig.u(wsFold)

	sig.b(m.UseScrollingLayout && m.AutoTiling)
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
	sig.u(stripFold)

	sig.s(m.SessionName)
	for _, o := range m.SidebarOrder {
		sig.s(o)
	}
	attached := m.attachedMachine()
	sig.b(m.sessionOrderPending(attached))
	sig.b(m.sessionOrderFromDaemon(attached))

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
	sig.u(repoFold)

	sig.s(m.AttachedHost)
	for _, h := range m.SidebarHostOrder {
		sig.s(h)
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
	sig.u(hostFold)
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
	sig.u(hostOrder)
	if m.SessionWorktree != nil {
		sig.s(m.SessionWorktree.Repo)
		sig.s(m.SessionWorktree.Branch)
		sig.b(m.SessionWorktree.Gone)
		sig.b(m.SessionWorktree.Locked)
		sig.b(m.SessionWorktree.LockStale)
		sig.s(m.SessionWorktree.PR.Badge())
		if s := m.SessionWorktree.Setup; s != nil {
			sig.s(s.State)
		}
	} else {
		sig.i(-1)
	}
	sig.s(m.SessionSpace)
	sig.s(m.SessionNote)

	if m.DaemonClient != nil {
		sig.u(m.DaemonClient.CacheGen())
	}

	sig.u(m.federationGen)
	sig.u(m.rexGen)
	if len(m.FederationHosts) > 0 {
		now := m.railClock()
		for _, h := range m.FederationHosts {
			sig.s(hostDownLabel(h.Status, h.LastOK, now))
		}
	}

	sig.b(m.ShowAccentPicker)
	if m.ShowAccentPicker {
		sig.i(int(m.AccentPickerTarget))
		sig.s(m.AccentPickerTargetID)
		preview, ok := m.accentPreview(m.AccentPickerTarget, m.AccentPickerTargetID)
		if !ok {
			sig.i(-1)
		} else {
			sig.u(preview.fold())
		}
	}

	sig.b(m.Settings.SessionColors)
	if m.Settings.SessionColors {
		sig.s(m.SessionAccent)
	}

	sig.s(m.sessionTitle(m.SessionName))
	for _, w := range m.Windows {
		if w == nil {
			continue
		}
		sig.s(w.ID)
		sig.s(m.railTitleShown(w))
		sig.s(m.paneIconName(w))
		sig.s(w.AgentState)
		sig.u(w.AgentCompletionSeq)
		if m.Settings.SidebarDoneHold > 0 {
			sig.u(uint64(w.AgentStateAt))
		}
		sig.s(w.AgentHarness)
		sig.s(w.AgentMessage)
		sig.s(w.AgentKind)
		if n := len(w.AgentMeta); n > 0 {
			sig.i(n)
			for _, t := range w.AgentMeta {
				sig.s(t.Key)
				sig.s(t.Value)
			}
		}
		if w.AgentWaitsOn != "" {
			sig.s(w.AgentWaitsOn)
		}
		if w.AgentQueued > 0 {
			sig.i(w.AgentQueued)
		}
		if w.AgentDraftHeld {
			sig.i(1)
		}
		if w.AgentSettled {
			sig.s("settled")
		}
		if w.AgentQuiet {
			sig.s("quiet")
		}
		sig.s(w.Cwd)
		sig.s(w.DaemonCwd)
		sig.s(w.DaemonBranch)
		if w.AgentSubagents > 0 {
			sig.i(w.AgentSubagents)
		}
		if n := len(w.AgentSubagentList); n > 0 {
			sig.i(n)
			for _, sa := range w.AgentSubagentList {
				sig.s(sa.ID)
				sig.s(sa.State)
				sig.s(sa.Description)
				sig.s(sa.Type)
				sig.s(sa.Now)
				sig.s(sa.Last)
				sig.i(sa.Tools)
				sig.s(sa.Result)
				if sv.Hide {
					sig.b(sidebarSubagentHidden(sv, sa, hideNow))
				}
				if sa.EndedAt == 0 {
					sig.i(int(agentElapsedBucket(sa.StartedAt)))
				} else {
					sig.i(int((sa.EndedAt - sa.StartedAt) / int64(time.Minute)))
				}
			}
		}
		if n := len(w.ProgramStatus); n > 0 {
			sig.i(n)
			for _, r := range w.ProgramStatus {
				sig.s(r.ID)
				sig.s(r.State)
				sig.s(r.App)
				sig.i(r.Progress)
				sig.s(r.Title)
				sig.s(r.Msg)
			}
		}
		sig.i(int(agentElapsedBucket(w.AgentStateAt)))
		sig.i(w.Workspace)
		if accent, ok := m.WindowAccent(w.ID); ok {
			sig.u(accent.fold())
		} else {
			sig.i(-1)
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
	sig.u(seenFold)
	var seqFold uint64
	for id, seq := range m.SidebarAgentSeenSeq {
		e := uint64(1469598103934665603) ^ seq
		for i := range len(id) {
			e ^= uint64(id[i])
			e *= prime
		}
		seqFold ^= e
	}
	sig.u(seqFold)

	return uint64(sig)
}
