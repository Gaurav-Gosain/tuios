package session

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
	"github.com/google/uuid"
)

// defaultWorkspaces bounds the workspace indices the daemon-side state
// operations accept when the session state does not say how many it has. State
// written by a client that reports its workspace count uses that instead, so the
// bound is the session's own rather than a number this package guesses.
const defaultWorkspaces = 9

// workspaceBound returns how many workspaces this state has, for the range check
// on the operations that take a workspace index.
func (s *SessionState) workspaceBound() int {
	if s.NumWorkspaces > 0 {
		return s.NumWorkspaces
	}
	return defaultWorkspaces
}

// These daemon-side operations mutate a session's canonical SessionState
// directly, so mutating control verbs (create/close/focus/rename/move a window,
// switch workspace, minimize/restore) work with no TUI client attached. When a
// TUI client is attached the daemon keeps routing those verbs to it unchanged;
// these methods are the headless path. The TUI, on its next attach, rebuilds
// from this same state (the resurrection restore path), so a window created
// headless shows up when a client later connects.
//
// Every mutation here runs inside Session.mutateState, which diffs the state
// before and after and raises the window lifecycle events. None of these
// operations emits an event itself: the diff is the single emit site shared with
// the TUI's UpdateState path, which is what makes the events fire exactly once
// and identically on both paths.

// findWindowStateIndex resolves a window target string to an index into
// state.Windows. It matches, in order: an exact window ID, the position that
// list-windows prints when the target is all digits and in range, an exact
// CustomName, an exact Title, then a unique window ID prefix. It returns -1
// when there is no match, and an error when a name or prefix is ambiguous.
func findWindowStateIndex(windows []WindowState, target string) (int, error) {
	if target == "" {
		return -1, errfmt.Errorf("empty window target")
	}

	// Exact ID.
	for i := range windows {
		if windows[i].ID == target {
			return i, nil
		}
	}

	// The index list-windows prints. It is the position in the slice, so it is
	// what a caller reading that output will reach for first. An out-of-range
	// number falls through: a long digit run can still be a valid id prefix.
	if idx, ok := WindowIndexTarget(target, len(windows)); ok {
		return idx, nil
	}

	// Exact name, before the id prefix. A window id is a uuid, so any name
	// made only of hex digits ("db", "cafe", "a1") is also a prefix of an id
	// some of the time, about once in 256 windows for a two letter name. With
	// the prefix tried first, a target naming one window reached whichever
	// other window's id happened to start with it, and set-agent-state on
	// "db" reported success for a pane that was never touched. A name is what
	// a person typed on purpose; an id prefix that is also somebody's name is
	// a coincidence.
	//
	// A name given with set-window or new-window wins over a title, which the
	// program in the window sets and can change at any time, so a window's own
	// name cannot be shadowed by another window's title.
	for _, byName := range []func(w WindowState) bool{
		func(w WindowState) bool { return w.CustomName == target },
		func(w WindowState) bool { return w.Title == target },
	} {
		nameIdx, nameCount := -1, 0
		for i := range windows {
			if byName(windows[i]) {
				nameIdx = i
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

	// Unique ID prefix.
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

// firstVisibleOnWorkspace returns the ID of the first window in slice order that
// sits on the given workspace and is not minimized, or "" when the workspace has
// no such window.
//
// This is the focus-repair rule, and it is deliberately the same rule the
// renderer applies (OS.FocusNextVisibleWindow): first in order, minimized
// windows skipped, no focus at all when nothing visible remains. The daemon used
// to take the first window on the workspace whether or not it was minimized,
// which put focus on a window sitting in the dock while a visible one went
// unfocused. TestDaemonFocusRepairAfterClose pins every case.
func firstVisibleOnWorkspace(windows []WindowState, workspace int) string {
	for i := range windows {
		if windows[i].Workspace == workspace && !windows[i].Minimized {
			return windows[i].ID
		}
	}
	return ""
}

func focusAfterClose(state *SessionState, workspace int, closed string) string {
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
	// stdout, when set, is the process's standard output in place of the PTY.
	// See createPTY. It is unexported: only the popup verb's capture sets it.
	stdout *os.File
	// extraFiles, when set, are open files the process inherits as fd 3 and
	// up. It is unexported: only verify-fan's status pipe sets it, and only
	// for a local process on a platform that passes them (not Windows).
	extraFiles []*os.File
	// keepOpen keeps the window after its process exits and writes a line
	// with the exit status under the last output. See keep_open.go. It is
	// unexported: only new-window and a client's NewWindow with KeepOpen set
	// it, and the caller's onExit must not close the window for it to mean
	// anything.
	keepOpen bool
	// modeChecked says the caller already held Command's permission mode to
	// the parent agent's (clampChildMode), so addWindowFor does not read it
	// again. start-agent sets it.
	modeChecked bool
	// closeOnExit is new-window's close_on_exit: the daemon closes the
	// window when its process exits. It is unexported, like keepOpen: the
	// caller's onExit does the closing, and this only tells the PTY that its
	// exit is not a person's close (see PTY.ownShell).
	closeOnExit bool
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
	// focusAskedBy is the push origin of the client connection that asked
	// for the window, empty for none. With Focus set, the focus move counts
	// as that client's own. See pushOwnsFocusLocked.
	focusAskedBy string
	// caller is the connection that ran the command, for an Action that
	// runs as a layout op through its verbs (daemon_actions.go). Nil runs
	// none of those.
	caller *connState
	// closeAskedBy names who asked for a CloseWindow command, for the line
	// the close writes to the log (see CloseDaemonWindow).
	closeAskedBy string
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
	// A scratch pane is an ordinary tiled window on its group's workspace, not
	// a popup. See scratch_workspace.go.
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

	// WindowState dimensions are the outer window box (including the border);
	// the shell gets the inner content size, matching restoreSession.
	ptyWidth := max(width-2, 1)
	ptyHeight := max(height-2, 1)
	// A popup starts at the box a client will give it, so its command reads
	// its real size when it starts. A program that reads its size once and
	// then acts on it (a nested tuios client, a pager) otherwise starts at
	// the whole session's size and is told the real one only after a client
	// has placed the popup.
	//
	// The window's box is the popup's box too: the daemon sizes a PTY by
	// its window's box, and the session's box would undo this at once.
	if opts.Popup {
		ptyWidth, ptyHeight = popupContentSize(width, height, s.LayoutReserve(), opts.PopupWidth, opts.PopupHeight)
		width, height = ptyWidth+2, ptyHeight+2
	} else if opts.Cols > 0 && opts.Rows > 0 {
		// The box is the PTY's plus a border, for the reason a popup's is.
		// The PTY is never larger than the session.
		ptyWidth, ptyHeight = min(opts.Cols, ptyWidth+2), min(opts.Rows, ptyHeight+2)
		width, height = ptyWidth+2, ptyHeight+2
	}
	// The rail pane starts at the size of the section it is drawn in, so its
	// program draws its first frame for the rail and not for the session.
	if opts.Rail != "" && opts.RailWidth > 0 && opts.RailHeight > 0 {
		ptyWidth, ptyHeight = opts.RailWidth, opts.RailHeight
		width, height = ptyWidth+2, ptyHeight+2
	}

	windowID := uuid.New().String()
	if title == "" {
		// The same default the renderer used when it still created windows
		// itself, so a window looks the same however it was asked for.
		title = "Terminal " + windowID[:8]
	}
	// Reject the workspace before spawning anything: a PTY created for a window
	// that then fails to be placed is a process nothing owns.
	if opts.Workspace != 0 {
		if st := s.GetState(); !st.workspaceAccepts(opts.Workspace) {
			return WindowState{}, errfmt.Errorf("workspace %d out of range (1-%d)", opts.Workspace, st.workspaceBound())
		}
	}

	// A caller that named a directory gets it. One that did not inherits the
	// focused pane's, which is what appearance.new_window_inherit_cwd asks for;
	// with the setting off, or with nothing to inherit, this stays empty and
	// the shell starts where the daemon did.
	cwd := opts.Cwd
	// Inheriting is the focused pane's directory, and that is a path on this
	// machine. Handing it to another machine would start the shell somewhere
	// unrelated on the rare occasion the path happens to exist there, so a
	// window with a host inherits nothing and starts where its own shell would.
	if cwd == "" && opts.Host == "" {
		cwd = s.inheritedCwd(opts.CallerCwd)
	}
	// With nothing to inherit, use the directory set when the session was
	// created. A local path, so a window with a host skips it
	// for the reason above.
	if cwd == "" && opts.Host == "" {
		cwd = s.StartDir()
	}
	// A pane without admin cannot start a window whose folder is wider than
	// its own, by cd before the call or by the focused pane's folder.
	noStartDir := false
	if opts.Bounded && opts.Host == "" {
		switch {
		case opts.Bound == "":
			noStartDir = true
		case cwd == "" || !pathUnder(realPath(cwd), opts.Bound):
			cwd = opts.Bound
		default:
			// The process starts in the resolved folder, and that is the
			// folder recorded for it: a link repointed after this check
			// moves neither.
			cwd = realPath(cwd)
		}
	}

	// A command can exit before its window is in the state: one that fails
	// at once does. onExit finds the window by its PTY (close_on_exit and
	// plugin panes close it that way), so it waits until the window is
	// added or refused. Without the wait it found nothing, and the window
	// stayed open around a dead process.
	added := make(chan struct{})
	var addedOnce sync.Once
	markAdded := func() { addedOnce.Do(func() { close(added) }) }
	defer markAdded()
	if onExit != nil {
		exit := onExit
		onExit = func(ptyID string) {
			<-added
			exit(ptyID)
		}
	}

	pty, err := s.createPTY(ptyWidth, ptyHeight, ptySpawn{
		windowID: windowID, cwd: cwd, command: opts.Command, env: opts.Env, host: opts.Host,
		onExit: onExit, stdout: opts.stdout, extraFiles: opts.extraFiles, grants: opts.Grants, keepOpen: opts.keepOpen,
		workspace: opts.Workspace, noStartDir: noStartDir, closeOnExit: opts.closeOnExit,
		shellIntegration: opts.ShellIntegration,
	})
	if err != nil {
		return WindowState{}, err
	}
	// createPTY started the pane with the session's cell, so this writes
	// nothing unless the cell changed while the pane started.
	if s.config != nil && s.config.CellSize != nil {
		if w, h, ok := s.config.CellSize(s.ID); ok {
			_ = pty.UpdatePixelDimensions(w, h)
		}
	}
	if windowSpawnedHook != nil {
		windowSpawnedHook(pty)
	}

	// The session's directory is its first window's, so the first window is
	// the one that can make this a worktree session. Detection runs here,
	// before the mutation, so the window and the record reach clients in one
	// push rather than two.
	first := len(s.GetState().Windows) == 0
	var detected *WorktreeInfo
	if first {
		detectIn := cwd
		if detectIn == "" {
			detectIn, _ = pty.ProcessCwd()
		}
		if info, main, ok := worktree.DetectEither(detectIn); ok {
			detected = &WorktreeInfo{Info: info, Main: main}
		}
	}

	var win WindowState
	var split *layoutEdit
	var sizes []paneSize
	box := layout.Rect{}
	if opts.Split != nil {
		box = s.layoutBox()
	}
	err = s.mutateState(func(state *SessionState) error {
		// One scratch terminal per session, checked under the state lock so
		// two calls that race cannot both add one.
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
			// A split inside a scratch group joins the group.
			name, ok := scratchNameOnWorkspace(state, opts.Workspace)
			if !ok {
				return errNoScratchGroup(opts.Workspace)
			}
			scratch, scratchName = true, name
		}
		// One rail pane per session, checked under the state lock for the
		// reason the scratch check is. It goes on a workspace nobody is on.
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
		// The pane a switch to an empty workspace asks for is one per
		// workspace, whatever asked: a second client that switched too, or a
		// request sent again after the first one was slow. Checked under the
		// state lock, so two that race cannot both add one.
		if opts.FocusIfShown && !scratch && hasPanes(state, workspace) {
			return ErrWorkspaceHasPane
		}

		win = WindowState{
			ID:         windowID,
			Title:      title,
			CustomName: opts.Name,
			X:          0,
			Y:          0,
			Width:      width,
			Height:     height,
			Workspace:  workspace,
			PTYID:      pty.ID,
			// The machine the process is on. Empty for a window of this
			// daemon's own, which is what makes the field free for every
			// session that is not global.
			Host: opts.Host,
			// Stamped here as well as on the detector's poll, because the pid is
			// already in hand and a pane that waits a poll for it is a pane the
			// rail cannot check for two seconds. The poll stays the authority: it
			// corrects this and clears it when the shell goes.
			ShellPID: pty.ShellPID(),
			// The daemon has no viewport, so this box is a placeholder that keeps
			// the PTY a usable size until a client places the window properly.
			Unplaced: true,
			// A popup is always floating. The daemon marks it here rather than
			// leaving the client to infer it, because every peer reads the float
			// as layout intent and a peer that missed it tiles the popup away.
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
		// A window on another machine holds what that machine gives it.
		if opts.Host == "" {
			win.Grants = grantNamesPtr(opts.Grants)
		}
		if opts.Split != nil {
			// The tree is opened before the window joins the state, so the
			// window goes in beside its pane and not where the scheme puts
			// a pane the tree has not heard of.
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
		// The workspace's own focus points at the new window either way: it is
		// the only sensible thing to focus when that workspace is next shown.
		// Session focus moves only when the caller asked for it, so a pane opened
		// to work in later does not pull the user out of what they are doing.
		state.WorkspaceFocus[workspace] = windowID
		if opts.Focus {
			s.markFocusIntentLocked()
			s.focusAskedBy = opts.focusAskedBy
			state.FocusedWindowID = windowID
			// A scratch workspace is never the session's current one: a
			// client shows it over the workspace it is on.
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
		// The shell started for a window that was refused has no owner.
		_ = s.ClosePTY(pty.ID)
		return WindowState{}, err
	}
	return win, nil
}

// windowSpawnedHook, when set, runs after AddDaemonWindowWith has spawned the
// window's process and before it adds the window to the state. Test-only.
var windowSpawnedHook func(*PTY)

// ErrWorkspaceHasPane is the refusal of a FocusIfShown window on a workspace
// that has a pane already. The caller treats it as a success that did
// nothing. See ExecuteCommandPayload.FocusIfShown.
var ErrWorkspaceHasPane = errors.New("the workspace has a pane already")

// ErrRailPaneExists is the refusal of a second rail pane in a session.
var ErrRailPaneExists = errors.New("this session already has a rail pane")

// ErrScratchExists is the refusal of a second scratch terminal in a session.
var ErrScratchExists = errors.New("this session already has a scratch terminal of this name. Press its key to show it")

// scratchNameIf is the name a new window keeps, empty for any window that is
// not a scratch pane and for the built-in scratch terminal.
func scratchNameIf(opts NewWindowOptions) string {
	if !opts.Scratch || opts.ScratchName == "scratch" {
		return ""
	}
	return opts.ScratchName
}

// CloseDaemonWindow removes the window matching target from the session state
// and closes its PTY. It moves focus to another window in the same workspace
// when the closed window was focused. It returns the closed window's ID.
//
// by names who asked, and goes to the log with the window, so a pane that is
// gone is one grep: "closed, asked for by" and its short ID.
func (s *Session) CloseDaemonWindow(target, by string) (string, error) {
	return s.closeDaemonWindow(target, by, s.ClosePTY)
}

// closeDaemonWindow is CloseDaemonWindow with the call that closes the pane
// given, so a caller that holds the pane lifecycle lock can pass one that does
// not take it again.
func (s *Session) closeDaemonWindow(target, by string, closePTY func(string) error) (string, error) {
	var closed WindowState
	err := s.mutateState(func(state *SessionState) error {
		idx, err := findWindowStateIndex(state.Windows, target)
		if err != nil {
			return err
		}

		closed = s.removeWindowLocked(state, idx)
		// The window is gone, so nothing owns its agent state any more. The
		// detector sweeps stale claims on its own tick too, but only when it is
		// running, and a claim can now come from a source that is not the detector.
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
		shortID(closed.ID), windowLabelOf(closed), shortID(closed.PTYID), s.Name(), by)
	// Close the PTY outside the state lock.
	if closed.PTYID != "" {
		_ = closePTY(closed.PTYID)
	}
	return closed.ID, nil
}

// dropPaneStatesLocked drops what the session keeps for a window under
// stateMu once the window is gone: its agent claim, harness process, shared
// guard, the question it showed, its turn, its subagents and the completion it
// last saw. The caller holds stateMu, inside a mutation. Whether the agent
// detector runs makes no difference: it sweeps the first three on its own tick
// too, and it is the only thing that does.
func (s *Session) dropPaneStatesLocked(id string) {
	delete(s.agentClaims, id)
	delete(s.agentHarnessPIDs, id)
	delete(s.agentSharedGuards, id)
	delete(s.askShows, id)
	delete(s.agentTurns, id)
	delete(s.agentSubagents, id)
	delete(s.completionSeen, id)
}

// dropPaneStores drops what the session keeps for a closed window under its
// own locks: a held state, the idle gate, the folders its agents started in
// and the start folder. The caller does not hold stateMu.
func (s *Session) dropPaneStores(id string) {
	s.dropAgentHold(id)
	s.idle.forget(id)
	s.startDirs.Delete(id)
	s.agentDirsMu.Lock()
	delete(s.agentDirs, id)
	s.agentDirsMu.Unlock()
}

// removeWindowLocked takes the window at idx out of the window set, repairs
// the focus it held, and returns it. The caller holds stateMu, inside a
// mutation. Closing a window and moving it to another session both leave
// through here.
func (s *Session) removeWindowLocked(state *SessionState, idx int) WindowState {
	gone := state.Windows[idx]
	workspace := gone.Workspace
	state.Windows = append(state.Windows[:idx], state.Windows[idx+1:]...)
	defer func() {
		// The person was working zoomed, so the zoom goes to the pane that
		// takes the focus. With no pane left there is nothing to zoom.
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
	// A window that is gone keeps no BSP number. The map is replaced whole,
	// never written into, as snapshots share it (see snapshotStateLocked).
	// NextBSPWindowID does not go back, so the number is not given out again,
	// and placeTree drops a leaf whose window is gone.
	if _, ok := state.WindowToBSPID[gone.ID]; ok {
		ids := maps.Clone(state.WindowToBSPID)
		delete(ids, gone.ID)
		state.WindowToBSPID = ids
	}

	// Repair focus if we removed the focused window.
	if state.FocusedWindowID == gone.ID {
		state.FocusedWindowID = focusAfterClose(state, workspace, gone.ID)
	}
	if state.WorkspaceFocus != nil && state.WorkspaceFocus[workspace] == gone.ID {
		delete(state.WorkspaceFocus, workspace)
		if state.FocusedWindowID != "" {
			// Only re-point the workspace focus at a window that is actually on it.
			for i := range state.Windows {
				if state.Windows[i].ID == state.FocusedWindowID && state.Windows[i].Workspace == workspace {
					state.WorkspaceFocus[workspace] = state.FocusedWindowID
					break
				}
			}
		}
	}
	// The last pane on the workspace on screen takes the person back
	// to where they came from. See empty_workspace.go.
	s.returnFromEmptyLocked(state, workspace)
	return gone
}

// FocusDaemonWindow makes the window matching target the focused window,
// switching the current workspace to that window's workspace.
func (s *Session) FocusDaemonWindow(target string) error {
	return s.mutateState(func(state *SessionState) error {
		idx, err := findWindowStateIndex(state.Windows, target)
		if err != nil {
			return err
		}
		win := state.Windows[idx]
		s.markFocusIntentLocked()
		state.FocusedWindowID = win.ID
		// A scratch pane takes the focus without its workspace becoming the
		// session's: a client that sees the focus on a scratch pane shows the
		// group over the workspace it is on (OS.syncScratchView).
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
		// Collect indices of windows on the current workspace, in slice order.
		var order []int
		current := -1
		for i := range state.Windows {
			if state.Windows[i].Workspace != state.CurrentWorkspace {
				continue
			}
			// The cycle never lands on a hidden scratch terminal.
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

// setStartedBy records ref as the pane that started window, and depth as
// window's depth (agent_depth.go).
func (s *Session) setStartedBy(window string, ref *PaneRef, depth int) {
	_ = s.mutateState(func(state *SessionState) error {
		idx, err := findWindowStateIndex(state.Windows, window)
		if err != nil {
			return err
		}
		state.Windows[idx].StartedBy = ref
		state.Windows[idx].ChainDepth = depth
		return nil
	})
}

// renameStartedBy follows a session rename in the started_by of this
// session's panes, and in the root of their agent links. It changes nothing,
// and publishes nothing, when no pane names the old session.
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
			// The link is shared with older copies of the state, so it is
			// replaced, never written in place.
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
	return s.mutateState(func(state *SessionState) error {
		if ws < 1 || ws > state.workspaceBound() {
			return errfmt.Errorf("workspace %d out of range (1-%d)", ws, state.workspaceBound())
		}
		idx, err := findWindowStateIndex(state.Windows, target)
		if err != nil {
			return err
		}
		// A scratch pane stays in its group: moved off its workspace, the
		// group would lose it.
		if state.Windows[idx].Scratch {
			return errScratchPaneStays
		}
		oldWorkspace := state.Windows[idx].Workspace
		state.Windows[idx].Workspace = ws

		// If the moved window held its old workspace's focus, drop it there.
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

// FollowDaemonWindow shows the workspace window id is on and focuses it: a
// move's follow. The daemon numbers workspaces with no gap, so a move past
// an empty workspace lands lower than the number asked for, and the follow
// goes where the window is, not to that number.
func (s *Session) FollowDaemonWindow(id string) error {
	state := s.GetState()
	i, err := findWindowStateIndex(state.Windows, id)
	if err != nil {
		return err
	}
	if err := s.SwitchDaemonWorkspace(state.Windows[i].Workspace); err != nil {
		return err
	}
	return s.FocusDaemonWindow(id)
}

// SwitchDaemonWorkspace sets the current workspace, restoring that workspace's
// last-focused window when one is recorded.
func (s *Session) SwitchDaemonWorkspace(ws int) error {
	return s.mutateState(func(state *SessionState) error {
		if ws < 1 || ws > state.workspaceBound() {
			return errfmt.Errorf("workspace %d out of range (1-%d)", ws, state.workspaceBound())
		}
		s.markFocusIntentLocked()
		state.CurrentWorkspace = ws
		// The pane focused there last, while it is still there and shown;
		// else the first shown pane of the workspace, as the TUI's
		// SwitchToWorkspace. A focus left on a window of another workspace
		// sent the next key and the next action to a pane out of view
		// (parity gap 1). A workspace with no shown pane keeps the focus it
		// had: an attached TUI reads no focus as "leave terminal mode", and
		// a switch back would then type into the window manager.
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
		// A focus left on a scratch pane would show its group over the
		// workspace just selected: the selection means the workspace.
		unfocusScratchLocked(state)
		return nil
	})
}

// markRestoredScratch marks the window id as the session's scratch terminal,
// hidden. A restore calls it: a push cannot set the mark, so the restore sets
// it on canonical state after the push. See daemon_resurrect.go.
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
			// A hidden group holds no focus, or the first client would show it.
			if state.FocusedWindowID == w.ID {
				state.FocusedWindowID = ""
			}
		}
		return nil
	})
}

// markRestoredViews puts back the kind and uri of restored windows a renderer
// draws natively. They are daemon-owned like the scratch mark, so UpdateState
// keeps only what canonical state already has, and a new session has none.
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
		// An empty target is the focused window, read under the state lock:
		// read before it, two presses at once both named the same window,
		// and the second hid nothing.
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
		state.Windows[idx].Minimized = minimized
		// A minimized pane does not keep the focus: it goes to the first
		// pane still shown on the workspace, as the TUI's MinimizeWindow
		// does (FocusNextVisibleWindow). Kept on the hidden pane, a second
		// minimize_window hid nothing, and two pressed at once hid one pane.
		if minimized && state.FocusedWindowID == state.Windows[idx].ID {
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
		return nil
	})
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

// errWindowHasNoURI refuses a uri for a window that draws a terminal or a
// TML surface.
var errWindowHasNoURI = errors.New("the window is a terminal or a TML surface, which has no uri to change. Only a web, view or app window has one")

// windowURIProblem says what is wrong with a window's uri, or "". The
// placeholder of a native window prints it into a terminal, so it holds no
// control character, and it is at most 8 KiB.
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

// describeWindows lists the windows match accepts as index, short id and name,
// for an error that has to say which windows a target could have meant.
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
