package session

import (
	"maps"
	"slices"
)

type lifecycleWindow struct {
	id                     string
	ptyID                  string
	title                  string
	customName             string
	foreground             string
	workspace              int
	minimized              bool
	agentState             AgentState
	shownState             AgentState
	waitsOn                string
	agentReason            string
	agentQuiet             bool
	agentTalked            bool
	agentHarness           string
	agentMessage           string
	agentStateAt           int64
	agentKind              string
	completionSeq          uint64
	program                bool
	worktree, agentSession string
	convHarness, cwd       string
	convFlags, convLeft    []string
	convLaunch             *AgentLaunch
	link                   childLink
	x, y, w, h             int
	zoomed, floating       bool
}

type lifecycleSnapshot struct {
	windows       []lifecycleWindow
	index         map[string]int
	focused       string
	workspace     int
	wsNames       map[int]string
	displayName   string
	accent, space string
	width, height int
}

func (s lifecycleSnapshot) find(hint int, id string) (int, bool) {
	if hint < len(s.windows) && s.windows[hint].id == id {
		return hint, true
	}
	if len(s.index) == 0 {
		for i := range s.windows {
			s.index[s.windows[i].id] = i
		}
	}
	i, ok := s.index[id]
	return i, ok
}

func snapshotLifecycle(state *SessionState) lifecycleSnapshot {
	snap := lifecycleSnapshot{index: make(map[string]int)}
	if state == nil {
		return snap
	}
	snap.focused = state.FocusedWindowID
	snap.displayName = state.DisplayName
	snap.accent, snap.space = state.Accent, state.Space
	snap.workspace = state.CurrentWorkspace
	snap.width, snap.height = state.Width, state.Height
	if len(state.WorkspaceNames) > 0 {
		snap.wsNames = maps.Clone(state.WorkspaceNames)
		maps.DeleteFunc(snap.wsNames, func(ws int, _ string) bool { return IsScratchWorkspace(ws) })
	}
	snap.windows = make([]lifecycleWindow, 0, len(state.Windows))
	worktree := managedWorktreePath(state.Worktree)
	for i := range state.Windows {
		w := &state.Windows[i]
		snap.windows = append(snap.windows, lifecycleWindow{
			id:            w.ID,
			ptyID:         w.PTYID,
			title:         w.Title,
			customName:    w.CustomName,
			foreground:    w.ForegroundCmd,
			workspace:     w.Workspace,
			minimized:     w.Minimized,
			agentState:    w.AgentState,
			shownState:    w.ShownAgentState(),
			waitsOn:       w.ShownWaitsOn(),
			agentReason:   w.AgentReason,
			agentQuiet:    w.AgentQuiet,
			agentTalked:   w.AgentTalked,
			agentHarness:  w.AgentHarness,
			agentMessage:  w.AgentMessage,
			agentStateAt:  w.AgentStateAt,
			agentKind:     agentBlockedBy(*w),
			completionSeq: w.CompletionSeq,
			program:       len(w.ProgramStatus) > 0,
			worktree:      worktree,
			agentSession:  w.AgentSessionID,
			convHarness:   resumeHarnessOf(*w),
			convFlags:     resumeFlagsOf(*w, resumeHarnessOf(*w)),
			convLaunch:    resumeLaunchOf(*w),
			convLeft:      resumeLeftOf(*w),
			cwd:           w.Cwd,
			link:          childLinkOf(w),
			x:             w.X,
			y:             w.Y,
			w:             w.Width,
			h:             w.Height,
			zoomed:        w.Zoomed,
			floating:      w.IsFloating,
		})
	}
	return snap
}

//go:noinline
func nextSessionEvent(events *[]SessionEvent, typ string) *SessionEvent {
	s := *events
	if len(s) == cap(s) {
		s = append(s, SessionEvent{})
	} else {
		s = s[:len(s)+1]
		clear(s[len(s)-1:])
	}
	*events = s
	ev := &s[len(s)-1]
	ev.Type = typ
	return ev
}

func diffLifecycle(before, after lifecycleSnapshot) []SessionEvent {
	var events []SessionEvent

	for i := range before.windows {
		w := &before.windows[i]
		if _, ok := after.find(i, w.id); !ok {
			ev := nextSessionEvent(&events, EventWindowClosed)
			ev.Window, ev.PTYID = w.id, w.ptyID
			ev.hookTitle, ev.hookWorkspace = w.displayTitle(), w.workspace
			ev.hookPrevState, ev.link = w.agentState.Name(), w.link
		}
	}

	for i := range after.windows {
		w := &after.windows[i]
		if _, ok := before.find(i, w.id); !ok {
			ev := nextSessionEvent(&events, EventWindowCreated)
			ev.Window, ev.PTYID = w.id, w.ptyID
			ev.Title, ev.hookTitle, ev.hookWorkspace = w.displayTitle(), w.displayTitle(), w.workspace
		}
	}

	for i := range after.windows {
		w := &after.windows[i]
		prevIdx, ok := before.find(i, w.id)
		if !ok {
			continue
		}
		prev := &before.windows[prevIdx]

		if w.customName != prev.customName {
			ev := nextSessionEvent(&events, EventWindowRetitled)
			ev.Window, ev.Title = w.id, w.customName
		}
		if w.foreground != prev.foreground {
			ev := nextSessionEvent(&events, EventWindowForeground)
			ev.Window, ev.PTYID, ev.Title = w.id, w.ptyID, w.foreground
		}
		if w.workspace != prev.workspace {
			ev := nextSessionEvent(&events, EventWindowMoved)
			ev.Window, ev.PTYID, ev.Workspace = w.id, w.ptyID, w.workspace
		}
		if w.minimized != prev.minimized {
			evType := EventWindowRestored
			if w.minimized {
				evType = EventWindowMinimized
			}
			ev := nextSessionEvent(&events, evType)
			ev.Window, ev.PTYID = w.id, w.ptyID
		}
		endedJob := jobEnded(prev.waitsOn, w.waitsOn, w.agentState)
		stateChanged := w.agentState != prev.agentState || w.shownState != prev.shownState || endedJob
		if stateChanged || attentionDetailChanged(w, prev) {
			evType := eventAttentionDetail
			state := w.agentState
			prevState := prev.agentState
			prevSeq := w.completionSeq
			if stateChanged {
				evType = EventAgentState
				state = w.shownState
				if endedJob {
					prevState = AgentStateWorking
				}
				prevSeq = prev.completionSeq
			}
			ev := nextSessionEvent(&events, evType)
			ev.Window, ev.PTYID = w.id, w.ptyID
			ev.State, ev.Reason = state.Name(), w.agentReason
			ev.hookTitle, ev.hookWorkspace = w.displayTitle(), w.workspace
			ev.hookPrevState, ev.hookHarness = prevState.Name(), w.agentHarness
			ev.hookMessage, ev.hookKind = w.agentMessage, w.agentKind
			ev.hookWorktree, ev.hookAgentSession = w.worktree, w.agentSession
			ev.link, ev.hookProgram = w.link, w.program
			ev.agentQuiet, ev.agentTalked = w.agentQuiet, w.agentTalked
			ev.completionSeq, ev.prevCompletionSeq = w.completionSeq, prevSeq
		}
	}

	for i := range after.windows {
		w := &after.windows[i]
		if j, ok := before.find(i, w.id); ok && before.windows[j].agentHarness != w.agentHarness {
			ev := nextSessionEvent(&events, eventAgentHarness)
			ev.Window, ev.PTYID = w.id, w.ptyID
		}
	}

	var renamed []int
	for ws, name := range after.wsNames {
		if before.wsNames[ws] != name {
			renamed = append(renamed, ws)
		}
	}
	for ws := range before.wsNames {
		if _, ok := after.wsNames[ws]; !ok {
			renamed = append(renamed, ws)
		}
	}
	slices.Sort(renamed)
	for _, ws := range renamed {
		ev := nextSessionEvent(&events, EventWorkspaceRenamed)
		ev.Workspace, ev.Title = ws, after.wsNames[ws]
	}

	if after.displayName != before.displayName || after.accent != before.accent || after.space != before.space {
		ev := nextSessionEvent(&events, EventSessionLabelled)
		ev.Title = after.displayName
	}

	events = append(events, layoutChanges(before, after)...)

	if after.workspace != before.workspace && after.workspace > 0 && !IsScratchWorkspace(after.workspace) {
		ev := nextSessionEvent(&events, EventWorkspaceSwitched)
		ev.Workspace, ev.hookPrevWorkspace = after.workspace, before.workspace
	}

	if after.focused != before.focused && after.focused != "" {
		ev := nextSessionEvent(&events, EventWindowFocused)
		ev.Window = after.focused
		for idx := len(after.windows) - 1; idx >= 0; idx-- {
			if after.windows[idx].id != after.focused {
				continue
			}
			ev.PTYID = after.windows[idx].ptyID
			ev.hookTitle = after.windows[idx].displayTitle()
			ev.hookWorkspace = after.windows[idx].workspace
			break
		}
	}

	return events
}

func layoutChanges(before, after lifecycleSnapshot) []SessionEvent {
	var changed map[int]bool
	mark := func(ws int) {
		if ws > 0 && !IsScratchWorkspace(ws) {
			if changed == nil {
				changed = map[int]bool{}
			}
			changed[ws] = true
		}
	}
	for i := range before.windows {
		w := &before.windows[i]
		j, ok := after.find(i, w.id)
		if !ok {
			mark(w.workspace)
			continue
		}
		n := &after.windows[j]
		if n.workspace != w.workspace {
			mark(w.workspace)
			mark(n.workspace)
			continue
		}
		if n.x != w.x || n.y != w.y || n.w != w.w || n.h != w.h ||
			n.zoomed != w.zoomed || n.floating != w.floating || n.minimized != w.minimized {
			mark(n.workspace)
		}
	}
	for i := range after.windows {
		if _, ok := before.find(i, after.windows[i].id); !ok {
			mark(after.windows[i].workspace)
		}
	}
	if (before.width != after.width || before.height != after.height) && after.width > 0 && after.height > 0 {
		for i := range after.windows {
			mark(after.windows[i].workspace)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	wss := make([]int, 0, len(changed))
	for k := range changed {
		wss = append(wss, k)
	}
	slices.Sort(wss)
	events := make([]SessionEvent, 0, len(wss))
	for _, ws := range wss {
		events = append(events, SessionEvent{Type: EventLayoutChanged, Workspace: ws})
	}
	return events
}

func attentionDetailChanged(w, prev *lifecycleWindow) bool {
	if w.agentState != AgentStateNeedsInput && w.agentState != AgentStateErrored {
		return false
	}
	return w.agentKind != prev.agentKind || w.agentMessage != prev.agentMessage ||
		w.agentHarness != prev.agentHarness || w.workspace != prev.workspace ||
		w.displayTitle() != prev.displayTitle() || w.program != prev.program
}

func (w *lifecycleWindow) displayTitle() string {
	if w.customName != "" {
		return w.customName
	}
	return w.title
}
