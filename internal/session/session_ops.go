package session

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/panescope"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
	"github.com/google/uuid"
)

const defaultWorkspaces = 9

func (s *SessionState) workspaceBound() int {
	if s.NumWorkspaces > 0 {
		return s.NumWorkspaces
	}
	return defaultWorkspaces
}

func findWindowStateIndex(windows []WindowState, target string) (int, error) {
	return findWindowIndex(windows, target, true)
}

func findWindowIndex(windows []WindowState, target string, allowTitle bool) (int, error) {
	if target == "" {
		return -1, errfmt.Errorf("empty window target")
	}

	for i := range windows {
		if windows[i].ID == target {
			return i, nil
		}
	}

	if idx, ok := WindowIndexTarget(target, len(windows)); ok {
		return idx, nil
	}

	for i, byName := range []func(w WindowState) bool{
		func(w WindowState) bool { return w.CustomName == target },
		func(w WindowState) bool { return w.Title == target },
	} {
		if i > 0 && !allowTitle {
			return -1, errNoWindowFast
		}
		nameIdx, nameCount := -1, 0
		for j := range windows {
			if byName(windows[j]) {
				nameIdx = j
				nameCount++
			}
		}
		if nameCount == 1 {
			return nameIdx, nil
		}
		if nameCount > 1 {
			return -1, errfmt.Errorf("ambiguous window name %q matches %d windows: %s. Use the id, or rename one with set-window --name", target, nameCount,
				describeWindows(windows, byName))
		}
	}

	prefixIdx, prefixCount := -1, 0
	for i := range windows {
		if strings.HasPrefix(windows[i].ID, target) {
			prefixIdx = i
			prefixCount++
		}
	}
	if prefixCount == 1 {
		return prefixIdx, nil
	}
	if prefixCount > 1 {
		return -1, errfmt.Errorf("ambiguous window ID prefix %q matches %d windows: %s. Use more of the id", target, prefixCount,
			describeWindows(windows, func(w WindowState) bool { return strings.HasPrefix(w.ID, target) }))
	}

	return -1, errfmt.Errorf("no window found matching %q", target)
}

var errNoWindowFast = errfmt.Errorf("window lookup needs live state")

// WindowIndexTarget reports whether a window target is an all-digit position
// into a window list of the given length, and which position. Both resolvers
// share it so an index means the same thing attached and detached.
func WindowIndexTarget(target string, count int) (int, bool) {
	if target == "" || len(target) > 4 {
		return -1, false
	}
	idx := 0
	for _, r := range target {
		if r < '0' || r > '9' {
			return -1, false
		}
		idx = idx*10 + int(r-'0')
	}
	if idx >= count {
		return -1, false
	}
	return idx, true
}

func firstVisibleOnWorkspace(windows []WindowState, workspace int) string {
	for i := range windows {
		if windows[i].Workspace == workspace && !windows[i].Minimized {
			return windows[i].ID
		}
	}
	return ""
}

func columnBeside(state *SessionState, workspace int, closed string) string {
	if !state.AutoTiling || !state.scrollingWorkspace(workspace) {
		return ""
	}
	shown := func(id string) bool {
		return slices.ContainsFunc(state.Windows, func(w WindowState) bool {
			return w.ID == id && w.Workspace == workspace && tiledPane(&w)
		})
	}
	var cols []SerializedScrollColumn
	at := -1
	for _, col := range state.WorkspaceScrollColumns[workspace] {
		had := slices.Index(col.Windows, closed)
		kept := SerializedScrollColumn{Active: col.Active}
		for _, id := range col.Windows {
			if shown(id) {
				kept.Windows = append(kept.Windows, id)
			}
		}
		if had >= 0 {
			if had < kept.Active {
				kept.Active--
			}
			at = len(cols)
			if len(kept.Windows) == 0 {
				at = max(at-1, 0)
			}
		}
		if len(kept.Windows) > 0 {
			cols = append(cols, kept)
		}
	}
	if at < 0 || at >= len(cols) {
		return ""
	}
	return cols[at].Windows[min(max(cols[at].Active, 0), len(cols[at].Windows)-1)]
}

func focusAfterClose(state *SessionState, workspace int, closed string) string {
	if id := columnBeside(state, workspace, closed); id != "" {
		return id
	}
	if state.FocusHistory != nil {
		history := state.FocusHistory[workspace]
		kept := history[:0]
		for _, id := range history {
			if id == closed {
				continue
			}
			for _, w := range state.Windows {
				if w.ID == id && w.Workspace == workspace && !w.Minimized {
					kept = append(kept, id)
					break
				}
			}
		}
		if len(kept) > 0 {
			state.FocusHistory[workspace] = kept
			return kept[0]
		}
		delete(state.FocusHistory, workspace)
	}
	return firstVisibleOnWorkspace(state.Windows, workspace)
}

// AddDaemonWindow spawns a fresh PTY and appends a canonical window for it to
// the session state, focusing it on the current workspace. onExit (may be nil)
// is invoked with the PTY ID when the shell process exits. It returns a copy of
// the created window state. This is the headless equivalent of the TUI creating
// a new window; geometry is a nominal full-size box that a client re-tiles on
// attach.
func (s *Session) AddDaemonWindow(title string, onExit func(ptyID string)) (WindowState, error) {
	return s.AddDaemonWindowWith(NewWindowOptions{Title: title, Focus: true}, onExit)
}

// NewWindowOptions says where a daemon-created window goes and what its shell
// starts in. The zero value is the historical behaviour of AddDaemonWindow
// except for Focus, which every existing caller wants and passes explicitly.
type NewWindowOptions struct {
	openRequest string
	// Title is the window's name. Empty takes the generated default.
	Title string
	// Cwd is the directory the shell starts in. Empty inherits the daemon's,
	// which is what every window did before this existed.
	Cwd string
	// CallerCwd is the folder of the pane process that asked for the window,
	// "" for a caller in no pane. With no Cwd it is inherited in place of the
	// focused pane's folder. See Daemon.callerCwd.
	CallerCwd string
	// Workspace is the workspace to place the window on. Zero means whichever
	// workspace is current, so a caller that does not care keeps the old
	// behaviour.
	Workspace int
	// Focus says whether to focus the new window. A caller opening a pane to
	// work in later wants it created without stealing the focus from the pane
	// the user is in.
	Focus bool
	// Command, when non-empty, is an argv exec'd as the window's process in
	// place of a shell. The daemon execs it itself because it is the side that
	// spawns the PTY; sending bytes for a shell to re-parse instead would make
	// the command's meaning depend on which shell answered.
	Command []string
	// Host asks for the window's process on another machine, named as it is in
	// the [hosts] config table. Empty is this machine, which is every window
	// unless someone asked otherwise. See hosted_pane.go.
	Host string
	// Name is the window's custom name, the one the dock and the rail show.
	//
	// It is set here rather than by a rename afterwards for the same reason the
	// workspace is: two mutations are two state pushes, and a client that adopts
	// the window on the first one sees it unnamed. That is not only a frame of
	// the wrong title. The launcher's type-it-out path waits for a pane by the
	// name it asked for, and adopting it unnamed meant the match never happened
	// on any later push either, because a window is only ever new once.
	Name string
	// Popup makes the window a popup: a floating pane that closes when its
	// command exits. It is set at creation for the reason the workspace is. A
	// window created plain and marked afterwards is an ordinary pane for as long
	// as the two calls take, and an attached client tiles it in that gap.
	Popup bool
	// PopupWidth and PopupHeight are the size the caller asked for, as written.
	// See WindowState.PopupWidth. They mean nothing unless Popup is set.
	PopupWidth  string
	PopupHeight string
	// PopupDim is the optional daemon-owned dim override, including zero.
	PopupDim *config.PopupDim
	// Scratch marks the popup as the session's scratch terminal. See
	// WindowState.Scratch. It means nothing unless Popup is set.
	Scratch bool
	// ScratchName is the scratch pane's name. See WindowState.ScratchName.
	ScratchName string
	// Rail makes the window the session's rail pane, keyed by this command
	// line. See WindowState.Rail. The window goes on a free scratch-range
	// workspace and its process starts at RailWidth by RailHeight cells.
	Rail                  string
	RailWidth, RailHeight int
	id                    string
	under                 *HeldUnder
	stdout                *os.File
	extraFiles            []*os.File
	keepOpen              bool
	direct                *directAgent
	launch                *AgentLaunch
	agentStart            *AgentStart
	opener                *paneOpener
	verb                  string
	grantsBy              string
	startsAgent           bool
	madeFolder            bool
	bear                  func(opts *NewWindowOptions, ptyID, dir string) error
	closeOnExit           bool
	// Env is KEY=VALUE pairs the process gets on top of the daemon's own
	// environment, from a caller that passed its own (fan, start-agent). The
	// TUIOS_ variables are set after it, so it cannot change them. It is not
	// saved: a window a restore brings back starts with the daemon's
	// environment. A window on another machine ignores it.
	Env []string
	// FocusIfShown focuses the window only when its workspace is the one the
	// session shows, never changes the current workspace, and does not count
	// as a focus move. See ExecuteCommandPayload.FocusIfShown. It means
	// nothing with Focus set.
	FocusIfShown bool
	focusAskedBy string
	caller       *connState
	closeAskedBy string
	closeIf      func(WindowState) error
	// TabKey names the workspace by its tab key, which follows it through a
	// renumber, when the caller read the workspace's number before one it
	// may not have seen. Zero names it by Workspace alone. See
	// ExecuteCommandPayload.TabKey.
	TabKey int
	// Grants is what the window's process may do through tuios, nil for the
	// default of [agents.permissions]. It is in force before the process
	// starts, and it is saved with the window. See pane_grants.go.
	Grants *Grants
	// Bounded says a pane without admin asked for the window, and Bound is
	// the folder that pane's files grant reaches ("" for none). The new
	// window starts inside Bound: a folder it inherits from the focused pane
	// that is outside it is replaced by Bound, and with no Bound the window
	// gets no start folder, so its files grant reaches nothing. A caller
	// checks an explicit Cwd against Bound first (Daemon.childWindowBound).
	Bounded bool
	Bound   string
	// Kind and URI make a window a renderer draws natively. See
	// WindowState.Kind. With no Command, its program is the placeholder.
	Kind string
	URI  string
	// Split puts the window beside a pane in the split tree of that pane's
	// workspace, in the same change that adds it, so no client ever holds
	// the window without its place. Workspace must be the pane's.
	Split *SplitPlacement
	// Cols and Rows are the content size the client that asked will give the
	// pane, zero when it did not say. The process starts at that size. A
	// shell started at the session's size and then resized once the client
	// placed the pane took a SIGWINCH while it was still starting, and zsh
	// then drew its prompt twice (#1205). A popup ignores them: it has a
	// size of its own.
	Cols, Rows int
	// ShellIntegration is auto or off for this pane's shell, "" for [shell]
	// integration. It means nothing for a window that runs a command. It is
	// not saved: a restored pane follows the config.
	ShellIntegration string
}

// WindowKinds are the kinds a window can be. Empty is "terminal".
var WindowKinds = []string{"terminal", "view", "web", "app"}

// PlaceholderCommand is the program of a window a renderer draws natively:
// it prints one line that says what the window shows, for a terminal
// client, and then waits without echoing what is typed.
func PlaceholderCommand(kind, uri string) []string {
	return []string{"/bin/sh", "-c", `stty -echo 2>/dev/null; printf '\033[2m%s pane\033[0m  %s\n' "$1" "$2"; exec sleep 2147483647`, "tuios-" + kind, kind, uri}
}

// AddDaemonWindowWith creates a daemon-owned window with explicit placement.
//
// Placement has to happen at creation rather than as a move afterwards: a
// window created on the current workspace and moved is visible on the wrong
// workspace for as long as the two calls take, which an attached client renders.
func (s *Session) AddDaemonWindowWith(opts NewWindowOptions, onExit func(ptyID string)) (WindowState, error) {
	if opts.Kind == "terminal" {
		opts.Kind = ""
	}
	if opts.Kind != "" && len(opts.Command) == 0 {
		opts.Command = PlaceholderCommand(opts.Kind, opts.URI)
	}
	if opts.Scratch {
		opts.Popup = false
	}
	title := opts.Title
	width, height := s.Size()
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}

	ptyWidth := max(width-2, 1)
	ptyHeight := max(height-2, 1)
	if opts.Popup {
		ptyWidth, ptyHeight = popupContentSize(width, height, s.LayoutReserve(), opts.PopupWidth, opts.PopupHeight)
		width, height = ptyWidth+2, ptyHeight+2
	} else if opts.Cols > 0 && opts.Rows > 0 {
		ptyWidth, ptyHeight = min(opts.Cols, ptyWidth+2), min(opts.Rows, ptyHeight+2)
		width, height = ptyWidth+2, ptyHeight+2
	}
	if opts.Rail != "" && opts.RailWidth > 0 && opts.RailHeight > 0 {
		ptyWidth, ptyHeight = opts.RailWidth, opts.RailHeight
		width, height = ptyWidth+2, ptyHeight+2
	}

	windowID := cmp.Or(opts.id, uuid.New().String())
	if title == "" {
		title = "Terminal " + windowID[:8]
	}
	if opts.Workspace != 0 {
		if st := s.GetState(); !st.workspaceAccepts(opts.Workspace) {
			return WindowState{}, errfmt.Errorf("workspace %d out of range (1-%d)", opts.Workspace, st.workspaceBound())
		}
	}

	cwd := opts.Cwd
	if cwd == "" && opts.Host == "" {
		cwd = s.inheritedCwd(opts.CallerCwd)
	}
	if cwd == "" && opts.Host == "" {
		cwd = s.StartDir()
	}
	noStartDir := false
	if opts.Bounded && opts.Host == "" {
		switch {
		case opts.Bound == "":
			noStartDir = true
		case cwd == "" || !pathUnder(realPath(cwd), opts.Bound):
			cwd = opts.Bound
		default:
			cwd = realPath(cwd)
		}
	}

	added := make(chan struct{})
	var addedOnce sync.Once
	s.startingWindows.Store(windowID, added)
	markAdded := func() {
		addedOnce.Do(func() {
			s.startingWindows.Delete(windowID)
			close(added)
		})
	}
	defer markAdded()
	if onExit != nil {
		exit := onExit
		onExit = func(ptyID string) {
			<-added
			exit(ptyID)
		}
	}

	spawn := ptySpawn{
		windowID: windowID, cwd: cwd, command: opts.Command, env: opts.Env, host: opts.Host,
		onExit: onExit, stdout: opts.stdout, extraFiles: opts.extraFiles, grants: opts.Grants, keepOpen: opts.keepOpen, direct: opts.direct,
		workspace: opts.Workspace, noStartDir: noStartDir, closeOnExit: opts.closeOnExit,
		shellIntegration: opts.ShellIntegration,
	}
	if opts.bear != nil {
		spawn.bear = func(ptyID, dir string) error { return opts.bear(&opts, ptyID, dir) }
	}
	s.stateMu.RLock()
	first := s.state == nil || len(s.state.Windows) == 0
	s.stateMu.RUnlock()
	var detected *WorktreeInfo
	if first {
		detectIn := cwd
		if detectIn == "" && opts.Host == "" {
			detectIn, _ = os.Getwd()
		}
		if info, main, ok := worktree.DetectWithin(detectIn, worktreeDetectWait); ok {
			detected = &WorktreeInfo{Info: info, Main: main}
		}
	}
	pty, err := s.createPTY(ptyWidth, ptyHeight, spawn)
	if err != nil {
		return WindowState{}, err
	}
	if s.config != nil && s.config.CellSize != nil {
		if w, h, ok := s.config.CellSize(s.ID); ok {
			_ = pty.UpdatePixelDimensions(w, h)
		}
	}
	if windowSpawnedHook != nil {
		windowSpawnedHook(pty)
	}

	var win WindowState
	var split *layoutEdit
	var sizes []paneSize
	box := layout.Rect{}
	if opts.Split != nil {
		box = s.layoutBox()
	}
	err = s.mutateState(func(state *SessionState) error {
		scratch, scratchName := false, ""
		if opts.Scratch {
			key := WindowState{ScratchName: opts.ScratchName}.ScratchKey()
			for i := range state.Windows {
				if w := &state.Windows[i]; w.Scratch && w.ScratchKey() == key {
					return ErrScratchExists
				}
			}
			scratch, scratchName = true, scratchNameIf(opts)
			opts.Workspace = freeScratchWorkspace(state)
		} else if IsScratchWorkspace(opts.Workspace) {
			name, ok := scratchNameOnWorkspace(state, opts.Workspace)
			if !ok {
				return errNoScratchGroup(opts.Workspace)
			}
			scratch, scratchName = true, name
		}
		if opts.Rail != "" {
			for i := range state.Windows {
				if state.Windows[i].Rail != "" {
					return ErrRailPaneExists
				}
			}
			opts.Workspace = freeScratchWorkspace(state)
		}
		if first && (state.Worktree == nil || !state.Worktree.Managed) {
			state.Worktree = detected
		}
		if state.WorkspaceFocus == nil {
			state.WorkspaceFocus = make(map[int]string)
		}
		workspace := state.CurrentWorkspace
		if workspace < 1 {
			workspace = 1
			state.CurrentWorkspace = 1
		}
		if opts.Workspace != 0 {
			workspace = opts.Workspace
		}
		if opts.TabKey > 0 {
			if at := state.WorkspaceForTabKey(opts.TabKey); at > 0 {
				workspace = at
			}
		}
		if opts.FocusIfShown && !scratch && hasPanes(state, workspace) {
			return ErrWorkspaceHasPane
		}

		win = WindowState{
			OpenRequest: opts.openRequest,
			ID:          windowID,
			Title:       title,
			CustomName:  opts.Name,
			X:           0,
			Y:           0,
			Width:       width,
			Height:      height,
			Workspace:   workspace,
			PTYID:       pty.ID,
			Host:        opts.Host,
			ShellPID:    pty.ShellPID(),
			Unplaced:    true,
			Popup:       opts.Popup,
			IsFloating:  opts.Popup,
			PopupWidth:  opts.PopupWidth,
			PopupHeight: opts.PopupHeight,
			PopupDim:    opts.PopupDim,
			Scratch:     scratch,
			ScratchName: scratchName,
			Rail:        opts.Rail,
			Kind:        opts.Kind,
			URI:         opts.URI,
		}
		opts.opener.mark(&win)
		if opts.Host == "" {
			win.Grants, win.GrantsBy, win.Under = grantNamesPtr(opts.Grants), opts.grantsBy, opts.under
			win.AgentLaunch = opts.launch
			win.AgentStart = opts.agentStart
			if opts.direct != nil {
				win.AgentFlags = opts.direct.flags
				win.AgentLaunch = opts.direct.launch
			}
		}
		if opts.Split != nil {
			split = newLayoutEdit(state, box)
			if !split.tree(workspace).HasWindow(split.leaf(opts.Split.Target)) {
				return errSplitNotTiled
			}
		}
		state.Windows = append(state.Windows, win)
		if split != nil {
			t := split.tree(workspace)
			t.SplitWindowAt(split.leaf(windowID), split.leaf(opts.Split.Target), opts.Split.Side, opts.Split.Share)
			split.commit()
			s.noteTreeOpLocked(state.Version+1, "", workspace)
			state.DaemonLayout = state.Version + 1
			if opts.Split.Place {
				sizes = split.place()
				win = state.Windows[len(state.Windows)-1]
			}
		}
		state.WorkspaceFocus[workspace] = windowID
		if opts.Focus {
			s.markFocusIntentLocked()
			s.focusAskedBy = opts.focusAskedBy
			state.FocusedWindowID = windowID
			if !IsScratchWorkspace(workspace) {
				state.CurrentWorkspace = workspace
			}
			state.FocusHistory = RecordFocus(state.FocusHistory, workspace, windowID)
		} else if opts.FocusIfShown {
			if workspace == state.CurrentWorkspace {
				state.FocusedWindowID = windowID
				state.FocusHistory = RecordFocus(state.FocusHistory, workspace, windowID)
			}
			s.focusNeutral = true
		}
		return nil
	})
	markAdded()
	s.resizePanes(sizes)
	if err != nil {
		_ = s.ClosePTY(pty.ID)
		return WindowState{}, err
	}
	s.limitChild(&win)
	return win, nil
}

const worktreeDetectWait = 2 * time.Second

var windowSpawnedHook func(*PTY)

// ErrWorkspaceHasPane is the refusal of a FocusIfShown window on a workspace
// that has a pane already. The caller treats it as a success that did
// nothing. See ExecuteCommandPayload.FocusIfShown.
var ErrWorkspaceHasPane = errors.New("the workspace has a pane already")

// ErrRailPaneExists is the refusal of a second rail pane in a session.
var ErrRailPaneExists = errors.New("this session already has a rail pane")

// ErrScratchExists is the refusal of a second scratch terminal in a session.
var ErrScratchExists = errors.New("this session already has a scratch terminal of this name. Press its key to show it")

func scratchNameIf(opts NewWindowOptions) string {
	if !opts.Scratch || opts.ScratchName == "scratch" {
		return ""
	}
	return opts.ScratchName
}

// RestartDaemonWindow replaces the PTY of the window matching target with a
// fresh process while keeping the same window ID, workspace, and layout slot.
func (s *Session) RestartDaemonWindow(target string, onExit func(ptyID string)) error {
	return s.restartDaemonWindow(target, nil, onExit)
}

func (s *Session) restartDaemonWindow(target string, bear func(ptyID, dir string) error, onExit func(ptyID string)) error {
	state := s.GetState()
	idx, err := findWindowStateIndex(state.Windows, target)
	if err != nil {
		return err
	}
	w := state.Windows[idx]
	windowID := w.ID
	oldPTYID := w.PTYID
	oldPTY := s.GetPTY(oldPTYID)
	width := max(w.Width-2, 1)
	height := max(w.Height-2, 1)
	if oldPTY != nil {
		if cols, rows := oldPTY.Size(); cols > 0 && rows > 0 {
			width, height = cols, rows
		}
	}
	ws := w.Workspace
	cwd := s.windowRestartDir(windowID, oldPTYID, w.AgentSessionID)

	added := make(chan struct{})
	defer close(added)
	wrappedExit := onExit
	if onExit != nil {
		exit := onExit
		wrappedExit = func(ptyID string) {
			<-added
			exit(ptyID)
		}
	}
	spawn := ptySpawn{
		windowID:   windowID,
		cwd:        cwd,
		bear:       bear,
		noStartDir: true,
		onExit:     wrappedExit,
		workspace:  ws,
	}
	pty, err := s.createPTY(width, height, spawn)
	if err != nil {
		return err
	}
	if err := s.mutateState(func(state *SessionState) error {
		idx, err := findWindowStateIndex(state.Windows, windowID)
		if err != nil {
			return err
		}
		pane := &state.Windows[idx]
		if pane.PTYID != oldPTYID {
			return errfmt.Errorf("window %s changed while restarting", windowID)
		}
		if oldPTY != nil {
			oldPTY.replaced.Store(true)
		}
		s.markPTYReplaced(oldPTYID)
		clearLiveAgent(pane)
		pane.AgentFlags, pane.AgentStart = nil, pane.AgentStart.idle(false)
		delete(s.agentHarnessPIDs, windowID)
		pane.PTYID = pty.ID
		pane.ShellPID = pty.ShellPID()
		return nil
	}); err != nil {
		_ = s.ClosePTY(pty.ID)
		return err
	}
	if oldPTYID != "" {
		_ = s.ClosePTY(oldPTYID)
	}
	return nil
}

// CloseDaemonWindow removes the window matching target from the session state
// and closes its PTY. It moves focus to another window in the same workspace
// when the closed window was focused. It returns the closed window's ID.
//
// by names who asked, and goes to the log with the window, so a pane that is
// gone is one grep: "closed, asked for by" and its short ID.
func (s *Session) CloseDaemonWindow(target, by string) (string, error) {
	return s.closeDaemonWindow(target, by, s.ClosePTY, nil)
}

func (s *Session) closeDaemonWindow(target, by string, closePTY func(string) error, onlyIf func(WindowState) error) (string, error) {
	var closed WindowState
	err := s.mutateState(func(state *SessionState) error {
		idx, err := findWindowStateIndex(state.Windows, target)
		if err != nil {
			return err
		}
		if onlyIf != nil {
			if err := onlyIf(state.Windows[idx]); err != nil {
				return err
			}
		}

		closed = s.removeWindowLocked(state, idx)
		s.dropPaneStatesLocked(closed.ID)
		return nil
	})
	if err != nil {
		return "", err
	}
	s.dropPaneStores(closed.ID)

	if by == "" {
		by = "an unnamed caller"
	}
	LogBasic("Window %s %q (PTY %s) in session %s closed, asked for by %s",
		shortID(closed.ID), windowLabelOf(&closed), shortID(closed.PTYID), s.Name(), by)
	if closed.PTYID != "" {
		endRest := s.restOfChild(&closed)
		_ = closePTY(closed.PTYID)
		go endRest()
	}
	return closed.ID, nil
}

func (s *Session) restOfChild(closed *WindowState) func() {
	pty := s.GetPTY(closed.PTYID)
	if closed.Host != "" || pty == nil || pty.proc == nil {
		return func() {}
	}
	keep := ""
	if s.childPTY(closed) == nil {
		keep = "no agent opened the pane for another agent"
	} else if s.config != nil && s.config.KeepLeftovers != nil && s.config.KeepLeftovers() {
		keep = "daemon.stop_leftovers is off"
	}
	return panescope.EndRest(pty.proc.Pid, keep, sessionsAt, LogBasic)
}

func (s *Session) childPTY(w *WindowState) *PTY {
	pty := s.GetPTY(w.PTYID)
	if w.AgentLink == nil || w.StartedBy == nil || w.Host != "" || pty == nil || pty.proc == nil {
		return nil
	}
	return pty
}

func (s *Session) limitChild(w *WindowState) {
	pty := s.childPTY(w)
	if pty == nil || s.config == nil || s.config.AgentMemory == nil {
		return
	}
	most := s.config.AgentMemory()
	if most == 0 {
		return
	}
	mb, window := strconv.FormatUint(most>>20, 10), shortID(w.ID)
	go panescope.Limit(pty.proc.Pid, most, func(ended uint64) {
		pty.limitHit.Store(time.Now().UnixNano())
		LogBasic("Window %s in session %s reached its memory limit of %s MB (daemon.agent_memory_mb). Programs that the system ended: %d", window, s.Name(), mb, ended)
		pty.queueFaultNotice([]byte("\r\n\x1b[1mtuios: this pane reached its memory limit of " + mb + " MB, so the system ended " + strconv.FormatUint(ended, 10) + " of its programs. To change the limit, set daemon.agent_memory_mb.\x1b[m\r\n"))
	}, LogBasic)
}

func sessionsAt(socket string) (int, error) {
	deadline := time.Now().Add(2 * time.Second)
	c, err := dialVerbClientAt(socket, "", deadline)
	if err != nil {
		return 0, err
	}
	defer func() { _ = c.Close() }()
	raw, err := c.CallWithTimeout("list-sessions", nil, time.Until(deadline))
	if err != nil {
		return 0, err
	}
	var out struct {
		Sessions *[]struct{} `json:"sessions"`
	}
	if err := jsonx.Unmarshal(raw, &out); err != nil {
		return 0, err
	}
	if out.Sessions == nil {
		return 0, errors.New("the daemon listed no sessions field")
	}
	return len(*out.Sessions), nil
}

func (s *Session) dropPaneStatesLocked(id string) {
	delete(s.agentClaims, id)
	delete(s.agentHarnessPIDs, id)
	delete(s.agentSharedGuards, id)
	delete(s.askShows, id)
	delete(s.agentTurns, id)
	delete(s.agentSubagents, id)
	delete(s.completionSeen, id)
	delete(s.completionAt, id)
}

func (s *Session) dropPaneStores(id string) {
	s.dropAgentHold(id)
	s.idle.forget(id)
	s.transcripts.mu.Lock()
	delete(s.transcripts.past, id)
	s.transcripts.mu.Unlock()
	s.startDirs.Delete(id)
	s.agentDirsMu.Lock()
	delete(s.agentDirs, id)
	s.agentDirsMu.Unlock()
}

func (s *Session) removeWindowLocked(state *SessionState, idx int) WindowState {
	gone := state.Windows[idx]
	workspace := gone.Workspace
	state.Windows = append(state.Windows[:idx], state.Windows[idx+1:]...)
	defer func() {
		if !gone.Zoomed || gone.Popup || state.FocusedWindowID == "" {
			return
		}
		for i := range state.Windows {
			if w := &state.Windows[i]; w.ID == state.FocusedWindowID && w.Workspace == workspace && !w.Popup {
				w.Zoomed = true
			}
		}
	}()
	state.FocusHistory = RemoveFocus(state.FocusHistory, gone.ID)
	if _, ok := state.WindowToBSPID[gone.ID]; ok {
		ids := maps.Clone(state.WindowToBSPID)
		delete(ids, gone.ID)
		state.WindowToBSPID = ids
	}

	if state.FocusedWindowID == gone.ID {
		state.FocusedWindowID = focusAfterClose(state, workspace, gone.ID)
		if state.FocusedWindowID == "" && IsScratchWorkspace(workspace) {
			state.FocusedWindowID = focusAfterClose(state, state.CurrentWorkspace, gone.ID)
		}
	}
	if state.WorkspaceFocus != nil && state.WorkspaceFocus[workspace] == gone.ID {
		delete(state.WorkspaceFocus, workspace)
		if state.FocusedWindowID != "" {
			for i := range state.Windows {
				if state.Windows[i].ID == state.FocusedWindowID && state.Windows[i].Workspace == workspace {
					state.WorkspaceFocus[workspace] = state.FocusedWindowID
					break
				}
			}
		}
	}
	s.returnFromEmptyLocked(state, workspace)
	return gone
}

// FocusDaemonWindow makes the window matching target the focused window,
// switching the current workspace to that window's workspace.
func (s *Session) FocusDaemonWindow(target string) error {
	return s.focusDaemonWindowFor(target, "")
}

func (s *Session) focusDaemonWindowFor(target, askedBy string) error {
	return s.mutateState(func(state *SessionState) error {
		idx, err := findWindowStateIndex(state.Windows, target)
		if err != nil {
			return err
		}
		win := state.Windows[idx]
		s.markFocusIntentLocked()
		s.focusAskedBy = askedBy
		state.FocusedWindowID = win.ID
		if !IsScratchWorkspace(win.Workspace) {
			state.CurrentWorkspace = win.Workspace
		}
		if state.WorkspaceFocus == nil {
			state.WorkspaceFocus = make(map[int]string)
		}
		state.WorkspaceFocus[win.Workspace] = win.ID
		state.FocusHistory = RecordFocus(state.FocusHistory, win.Workspace, win.ID)
		return nil
	})
}

// CycleDaemonFocus moves focus to the next (delta > 0) or previous (delta < 0)
// window on the current workspace, wrapping around. It is a no-op when the
// current workspace has fewer than two windows.
func (s *Session) CycleDaemonFocus(delta int) error {
	return s.mutateState(func(state *SessionState) error {
		var order []int
		current := -1
		for i := range state.Windows {
			if state.Windows[i].Workspace != state.CurrentWorkspace {
				continue
			}
			if state.Windows[i].Scratch && state.Windows[i].Minimized {
				continue
			}
			if state.Windows[i].ID == state.FocusedWindowID {
				current = len(order)
			}
			order = append(order, i)
		}
		if len(order) == 0 {
			return errfmt.Errorf("no windows on workspace %d", state.CurrentWorkspace)
		}
		if current == -1 {
			current = 0
		}

		step := 1
		if delta < 0 {
			step = -1
		}
		next := ((current+step)%len(order) + len(order)) % len(order)
		win := state.Windows[order[next]]
		s.markFocusIntentLocked()
		state.FocusedWindowID = win.ID
		if state.WorkspaceFocus == nil {
			state.WorkspaceFocus = make(map[int]string)
		}
		state.WorkspaceFocus[state.CurrentWorkspace] = win.ID
		state.FocusHistory = RecordFocus(state.FocusHistory, state.CurrentWorkspace, win.ID)
		return nil
	})
}

func (s *Session) renameStartedBy(old, name string) {
	hit := false
	for _, w := range s.GetState().Windows {
		if w.StartedBy != nil && w.StartedBy.Session == old || w.AgentLink != nil && w.AgentLink.Root.Session == old {
			hit = true
			break
		}
	}
	if !hit {
		return
	}
	_ = s.mutateState(func(state *SessionState) error {
		for i := range state.Windows {
			if ref := state.Windows[i].StartedBy; ref != nil && ref.Session == old {
				state.Windows[i].StartedBy = &PaneRef{Session: name, Window: ref.Window}
			}
			if l := state.Windows[i].AgentLink; l != nil && l.Root.Session == old {
				moved := *l
				moved.Root.Session = name
				state.Windows[i].AgentLink = &moved
			}
		}
		return nil
	})
}

// RenameDaemonWindow sets the CustomName of the window matching target.
func (s *Session) RenameDaemonWindow(target, name string) error {
	return s.mutateState(func(state *SessionState) error {
		idx, err := findWindowStateIndex(state.Windows, target)
		if err != nil {
			return err
		}
		state.Windows[idx].CustomName = ClampDisplayText(name)
		return nil
	})
}

// MoveDaemonWindowToWorkspace moves the window matching target to workspace ws.
func (s *Session) MoveDaemonWindowToWorkspace(target string, ws int) error {
	return s.moveDaemonWindowToWorkspaceFor(target, ws, "")
}

func (s *Session) moveDaemonWindowToWorkspaceFor(target string, ws int, askedBy string) error {
	return s.mutateState(func(state *SessionState) error {
		s.focusAskedBy = askedBy
		if ws < 1 || ws > state.workspaceBound() {
			return errfmt.Errorf("workspace %d out of range (1-%d)", ws, state.workspaceBound())
		}
		idx, err := findWindowStateIndex(state.Windows, target)
		if err != nil {
			return err
		}
		if state.Windows[idx].Scratch {
			return errScratchPaneStays
		}
		oldWorkspace := state.Windows[idx].Workspace
		state.Windows[idx].Workspace = ws

		if state.WorkspaceFocus != nil && state.WorkspaceFocus[oldWorkspace] == state.Windows[idx].ID {
			delete(state.WorkspaceFocus, oldWorkspace)
		}
		return nil
	})
}

// SetDaemonWorkspaceName sets workspace ws's optional label, or clears it when
// name is empty. Clearing deletes the entry rather than storing an empty string,
// so an unnamed workspace leaves no trace in serialized state and reads back the
// way it did before workspaces could be named.
func (s *Session) SetDaemonWorkspaceName(ws int, name string) error {
	return s.mutateState(func(state *SessionState) error {
		if ws < 1 || ws > state.workspaceBound() {
			return errfmt.Errorf("workspace %d out of range (1-%d)", ws, state.workspaceBound())
		}
		if name == "" {
			delete(state.WorkspaceNames, ws)
			return nil
		}
		if state.WorkspaceNames == nil {
			state.WorkspaceNames = make(map[int]string)
		}
		state.WorkspaceNames[ws] = name
		return nil
	})
}

// SetDaemonWorkspaceAccent sets the colour of workspace ws's tab, or clears
// it when accent is empty. The value is recorded as given, as a session's
// accent is: a client that cannot read it draws the tab as if it had none.
func (s *Session) SetDaemonWorkspaceAccent(ws int, accent string) error {
	return s.mutateState(func(state *SessionState) error {
		if ws < 1 || ws > state.workspaceBound() {
			return errfmt.Errorf("workspace %d out of range (1-%d)", ws, state.workspaceBound())
		}
		if accent == "" {
			delete(state.WorkspaceAccents, ws)
			return nil
		}
		if state.WorkspaceAccents == nil {
			state.WorkspaceAccents = make(map[int]string)
		}
		state.WorkspaceAccents[ws] = accent
		return nil
	})
}

// FollowDaemonWindow shows the workspace window id is on and focuses it: a
// move's follow. The daemon numbers workspaces with no gap, so a move past
// an empty workspace lands lower than the number asked for, and the follow
// goes where the window is, not to that number.
func (s *Session) FollowDaemonWindow(id string) error {
	return s.followDaemonWindowFor(id, "")
}

func (s *Session) followDaemonWindowFor(id, askedBy string) error {
	state := s.GetState()
	i, err := findWindowStateIndex(state.Windows, id)
	if err != nil {
		return err
	}
	if err := s.switchDaemonWorkspaceFor(state.Windows[i].Workspace, askedBy); err != nil {
		return err
	}
	return s.focusDaemonWindowFor(id, askedBy)
}

// SwitchDaemonWorkspace sets the current workspace, restoring that workspace's
// last-focused window when one is recorded.
func (s *Session) SwitchDaemonWorkspace(ws int) error {
	return s.switchDaemonWorkspaceFor(ws, "")
}

func (s *Session) switchDaemonWorkspaceFor(ws int, askedBy string) error {
	return s.mutateState(func(state *SessionState) error {
		if ws < 1 || ws > state.workspaceBound() {
			return errfmt.Errorf("workspace %d out of range (1-%d)", ws, state.workspaceBound())
		}
		s.markFocusIntentLocked()
		s.focusAskedBy = askedBy
		state.CurrentWorkspace = ws
		focus := ""
		if f, ok := state.WorkspaceFocus[ws]; ok {
			if i, err := findWindowStateIndex(state.Windows, f); err == nil && state.Windows[i].Workspace == ws && !state.Windows[i].Minimized {
				focus = f
			}
		}
		if focus == "" {
			for _, w := range state.Windows {
				if w.Workspace == ws && !w.Minimized {
					focus = w.ID
					break
				}
			}
		}
		if focus != "" {
			state.FocusedWindowID = focus
			state.FocusHistory = RecordFocus(state.FocusHistory, ws, focus)
		}
		unfocusScratchLocked(state)
		return nil
	})
}

func (s *Session) markRestoredScratch(panes map[string]scratchPane) {
	_ = s.mutateState(func(state *SessionState) error {
		for i := range state.Windows {
			w := &state.Windows[i]
			p, ok := panes[w.ID]
			if !ok {
				continue
			}
			w.Scratch, w.ScratchName, w.Workspace = true, p.name, p.workspace
			w.Popup, w.IsFloating, w.Minimized = false, false, false
			if state.FocusedWindowID == w.ID {
				state.FocusedWindowID = ""
			}
		}
		return nil
	})
}

func (s *Session) markRestoredViews(views map[string][2]string) {
	_ = s.mutateState(func(state *SessionState) error {
		for i := range state.Windows {
			w := &state.Windows[i]
			if v, ok := views[w.ID]; ok {
				w.Kind, w.URI = v[0], v[1]
			}
		}
		return nil
	})
}

// RestoreFocusedDaemonWindow clears the minimized flag of the focused
// window. A stack's title row keeps its flag: it says which member is open.
func (s *Session) RestoreFocusedDaemonWindow() {
	_ = s.mutateState(func(state *SessionState) error {
		for i := range state.Windows {
			w := &state.Windows[i]
			if w.ID == state.FocusedWindowID && w.Minimized && w.Stack == "" {
				w.Minimized = false
			}
		}
		return nil
	})
}

// SetDaemonWindowMinimized sets the minimized flag on the window matching
// target, or on the focused window when target is empty.
func (s *Session) SetDaemonWindowMinimized(target string, minimized bool) error {
	return s.mutateState(func(state *SessionState) error {
		id := target
		if id == "" {
			focused, err := focusedWindowID(state)
			if err != nil {
				return err
			}
			id = focused
		}
		idx, err := findWindowStateIndex(state.Windows, id)
		if err != nil {
			return err
		}
		if w := &state.Windows[idx]; w.Stack != "" && w.Minimized != minimized {
			if minimized {
				handOverStackLocked(state, idx)
			}
			leaveStackLocked(state, idx)
			s.stackOpAt = state.Version + 1
		}
		minimizeWindowLocked(state, idx, minimized)
		return nil
	})
}

func stackMembersLocked(state *SessionState, key string, ws int) []int {
	var out []int
	for i := range state.Windows {
		if w := &state.Windows[i]; w.Stack == key && w.Workspace == ws {
			out = append(out, i)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return state.Windows[out[i]].StackIndex < state.Windows[out[j]].StackIndex })
	return out
}

func handOverStackLocked(state *SessionState, idx int) {
	w := &state.Windows[idx]
	members := stackMembersLocked(state, w.Stack, w.Workspace)
	at := slices.Index(members, idx)
	next := -1
	for i := 1; i < len(members) && next < 0; i++ {
		for _, j := range []int{at + i, at - i} {
			if j >= 0 && j < len(members) && state.Windows[members[j]].Minimized && next < 0 {
				next = members[j]
			}
		}
	}
	if next < 0 {
		return
	}
	nw := &state.Windows[next]
	nw.Minimized = false
	from, okFrom := state.WindowToBSPID[w.ID]
	to, okTo := state.WindowToBSPID[nw.ID]
	tree := state.WorkspaceTrees[w.Workspace]
	if !okFrom || !okTo || tree == nil {
		return
	}
	swapped := RemapTree(tree, func(n int) (int, bool) {
		switch n {
		case from:
			return to, true
		case to:
			return 0, false
		}
		return n, true
	})
	trees := maps.Clone(state.WorkspaceTrees)
	trees[w.Workspace] = swapped
	state.WorkspaceTrees = trees
}

func leaveStackLocked(state *SessionState, idx int) {
	w := &state.Windows[idx]
	key, ws := w.Stack, w.Workspace
	w.Stack, w.StackIndex = "", 0
	if rest := stackMembersLocked(state, key, ws); len(rest) == 1 {
		r := &state.Windows[rest[0]]
		r.Stack, r.StackIndex, r.Minimized = "", 0, false
	}
}

// SetDaemonWindowStack puts a window in the stack key at index, or takes it
// out of its stack when key is empty. With minimized set it also minimizes
// or restores the window, in the same change, so a client never sees a
// stack member that is both hidden and laid out.
func (s *Session) SetDaemonWindowStack(target, key string, index int, minimized *bool) error {
	return s.mutateState(func(state *SessionState) error {
		idx, err := findWindowStateIndex(state.Windows, target)
		if err != nil {
			return err
		}
		s.stackOpAt = state.Version + 1
		w := &state.Windows[idx]
		w.Stack, w.StackIndex = key, index
		if key == "" {
			w.StackIndex = 0
		}
		if minimized != nil {
			minimizeWindowLocked(state, idx, *minimized)
		}
		return nil
	})
}

func minimizeWindowLocked(state *SessionState, idx int, minimized bool) {
	state.Windows[idx].Minimized = minimized
	if !minimized || state.FocusedWindowID != state.Windows[idx].ID {
		return
	}
	ws := state.Windows[idx].Workspace
	state.FocusedWindowID = ""
	for _, w := range state.Windows {
		if w.Workspace == ws && !w.Minimized {
			state.FocusedWindowID = w.ID
			break
		}
	}
	if state.WorkspaceFocus != nil {
		if state.FocusedWindowID == "" {
			delete(state.WorkspaceFocus, ws)
		} else {
			state.WorkspaceFocus[ws] = state.FocusedWindowID
		}
	}
}

// SetDaemonWindowURI changes what a window of a native kind (web, view, app)
// shows, as its renderer moved to another page. A terminal or a TML window
// has no uri to change.
func (s *Session) SetDaemonWindowURI(target, uri string) error {
	return s.mutateState(func(state *SessionState) error {
		idx, err := findWindowStateIndex(state.Windows, target)
		if err != nil {
			return err
		}
		w := &state.Windows[idx]
		if w.Kind == "" || w.Kind == "terminal" || w.Kind == WindowKindTML {
			return errWindowHasNoURI
		}
		w.URI = uri
		return nil
	})
}

var errWindowHasNoURI = errors.New("the window is a terminal or a TML surface, which has no uri to change. Only a web, view or app window has one")

func windowURIProblem(uri string) string {
	if len(uri) > 8<<10 {
		return "uri is at most 8 KiB"
	}
	for _, r := range uri {
		if r < 0x20 || r == 0x7f || r >= 0x80 && r < 0xa0 {
			return "uri holds a control character"
		}
	}
	return ""
}

func describeWindows(windows []WindowState, match func(WindowState) bool) string {
	var parts []string
	for i := range windows {
		if !match(windows[i]) {
			continue
		}
		name := windows[i].CustomName
		if name == "" {
			name = windows[i].Title
		}
		parts = append(parts, fmt.Sprintf("%d %s (%s)", i, shortWindowID(windows[i].ID), name))
	}
	return strings.Join(parts, ", ")
}
