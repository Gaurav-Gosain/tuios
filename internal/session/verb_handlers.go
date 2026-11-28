package session

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
	"github.com/google/uuid"
	"tuios.dev/vt"
)

// routedVerbTimeout bounds how long a verb routed to an attached TUI waits for
// that client's result before failing with command_failed.
const routedVerbTimeout = 10 * time.Second

// decodeParams unmarshals a request's params into v, returning an invalid_params
// error on failure. Empty params decode to the zero value of v.
func decodeParams(params json.RawMessage, v any) *verbError {
	if len(params) == 0 {
		return nil
	}
	if err := jsonx.Unmarshal(params, v); err != nil {
		return hintedVerbError(ErrVerbInvalidParams, "could not decode params: "+err.Error(), &VerbHint{
			Verb:   "list-verbs",
			Detail: "Call list-verbs to get this verb's parameter schema, including each parameter's type.",
		})
	}
	return nil
}

// resolveVerbSession resolves a session name to a live session, or a
// session_not_found error whose hint lists the sessions that do exist and
// suggests the closest name. An empty name is the caller's own session, or
// the most recently active one for a caller in no pane (findTargetSession).
func (d *Daemon) resolveVerbSession(cs *connState, name string) (*Session, *verbError) {
	sess := d.findTargetSession(cs, name)
	if sess != nil {
		return sess, nil
	}

	available := d.sessionNames()
	if name == "" {
		return nil, hintedVerbError(ErrVerbSessionNotFound, "no sessions exist", &VerbHint{
			Param:   "session",
			Command: "tuios new --detach",
			Detail:  "The daemon is running but holds no sessions. Create one, or restore a saved one with 'tuios resurrect'.",
		})
	}
	return nil, hintedVerbError(ErrVerbSessionNotFound, "session "+name+" not found", &VerbHint{
		Param:      "session",
		Command:    "tuios ls",
		DidYouMean: closestMatch(name, available),
		Available:  available,
		Detail:     "the name matches no live session. A session that was killed is gone. One that was never started may still have saved state ('tuios resurrect').",
	})
}

// mapResolveErr classifies a window/PTY resolution error into a stable code and
// attaches the remedy for that class. sess may be nil when the caller has no
// session context, in which case the available-window list is omitted.
//
// With a session it reads the session's state (GetState) for the window list,
// so it must not run under the state lock. A mutateState function that fails
// to resolve a window keeps the error and maps it after mutateState returns:
// sync.RWMutex is not reentrant, and a call from inside the lock blocks that
// goroutine for good with the lock held, so the whole daemon stops answering
// (#1477).
func mapResolveErr(err error, sess *Session) *verbError {
	msg := err.Error()

	// A command that genuinely needs a renderer is its own class: the caller has
	// to attach a client, not fix a parameter.
	if _, ok := errors.AsType[errNeedsClient](err); ok {
		hint := &VerbHint{
			Command: "tuios attach",
			Detail:  "This command changes what is drawn on screen, so it only runs with a client attached. Attach to the session, then retry.",
		}
		if sess != nil {
			hint.Command = "tuios attach " + sess.Name()
		}
		return hintedVerbError(ErrVerbNeedsClient, msg, hint)
	}

	switch {
	case strings.Contains(msg, "no windows"):
		return hintedVerbError(ErrVerbNoWindows, msg, &VerbHint{
			Verb:    "new-window",
			Command: "tuios run-command NewWindow",
			Detail:  "The session exists but holds no windows. Create one before addressing a window.",
		})
	case strings.Contains(msg, "has no PTY"), strings.Contains(msg, "is gone"):
		return hintedVerbError(ErrVerbPTYNotFound, msg, &VerbHint{
			Verb:   "list-windows",
			Detail: "The window exists but its shell has already exited, so there is nothing to write to. Close it or create a new window.",
		})
	default:
		hint := &VerbHint{
			Param:   "window",
			Verb:    "list-windows",
			Command: "tuios list-windows",
			Detail:  "the window target matched no window. A window is addressable by its id, a unique id prefix, the index list-windows prints, or its exact name.",
		}
		if strings.Contains(msg, "ambiguous window") {
			// The code stays window_not_found, which callers already handle:
			// the target did not name one window. The detail says why.
			hint.Detail = "the window target matched more than one window, listed in the message. Pass the id, or give the windows different names with set-window --name."
		}
		if sess != nil {
			state := sess.GetState()
			hint.Command = "tuios list-windows " + sessionArg(sess)
			hint.Available = windowChoices(state)
			hint.DidYouMean = closestMatch(targetFromError(msg), windowTargets(state))
		}
		return hintedVerbError(ErrVerbWindowNotFound, msg, hint)
	}
}

// targetFromError extracts the window target from a resolution error message so
// a did-you-mean suggestion can be computed. Every resolution error quotes the
// target it failed on (`no window found matching "build"`), so the first quoted
// run is the target. A message without one yields no target and therefore no
// suggestion, which is the safe outcome.
func targetFromError(msg string) string {
	_, rest, ok := strings.Cut(msg, `"`)
	if !ok {
		return ""
	}
	target, _, ok := strings.Cut(rest, `"`)
	if !ok {
		return ""
	}
	return target
}

// commonParams are the fields shared by session/window-targeted verbs.
type commonParams struct {
	Session string `json:"session"`
	Window  string `json:"window"`
}

func (d *Daemon) verbListSessions(_ *connState, _ json.RawMessage) (any, *verbError) {
	return map[string]any{
		"type":     "session_list",
		"sessions": d.listSessions(),
	}, nil
}

// verbListClients exposes the daemon's current connections to protocol clients.
func (d *Daemon) verbListClients(_ *connState, _ json.RawMessage) (any, *verbError) {
	return map[string]any{
		"type":    "client_list",
		"clients": d.listClients(),
	}, nil
}

func (d *Daemon) verbSessionInfo(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	hasClient := d.findTUIClient(sess.ID) != nil
	data := buildSessionInfoData(sess, sess.GetState(), hasClient, d.sessionHostFocus(sess.ID))
	data["type"] = "session_info"
	// Before any client was measured the session has no policy in force, and
	// the one it is set to is the honest answer.
	if data["window_size"] == "" {
		data["window_size"] = d.sessionWindowSize(sess)
	}
	return data, nil
}

func (d *Daemon) verbListWindows(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		// Rail lists the rail pane too. See WindowState.Rail.
		Rail bool `json:"rail"`
		// Foreground reads each pane's foreground process group for the
		// call. See pane_foreground.go.
		Foreground bool `json:"foreground"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	state := sess.GetState()
	data := buildWindowListData(state)
	data["type"] = "window_list"
	// The shell a new pane runs, by base name, so a reader can say what a
	// pane at its prompt is running: foreground_cmd is omitted there.
	if sh := sess.getShell(); sh != "" {
		data["shell"] = filepath.Base(sh)
	}
	addShellFacts(sess, data)
	addPaneMeta(sess, data)
	addResumable(d, state, data)
	if !p.Rail {
		dropRailPane(data)
	}
	if p.Foreground {
		// Each entry keeps its index, which is the state's.
		windows, _ := data["windows"].([]map[string]any)
		for _, w := range windows {
			if i, ok := w["index"].(int); ok && i >= 0 && i < len(state.Windows) {
				d.addForeground(cs, sess, &state.Windows[i], w)
			}
		}
	}
	return data, nil
}

// dropRailPane takes the rail pane out of a window list. It is not a pane
// the user placed, and a script that counts panes or walks them must not
// trip over it. It runs after every addition that pairs list entries with
// state.Windows by position, and each entry keeps its index, which is the
// state's, so a target read from the list still names the same window.
func dropRailPane(data map[string]any) {
	windows, _ := data["windows"].([]map[string]any)
	kept := windows[:0]
	for _, w := range windows {
		if _, rail := w["rail"]; !rail {
			kept = append(kept, w)
		}
	}
	if len(kept) == len(windows) {
		return
	}
	data["windows"] = kept
	data["total"] = len(kept)
}

// addResumable marks each pane whose agent conversation a restart would offer
// back, with the harness it belongs to. restart-server lists them before it
// asks.
func addResumable(d *Daemon, state *SessionState, data map[string]any) {
	windows, _ := data["windows"].([]map[string]any)
	for i := range min(len(windows), len(state.Windows)) {
		if o, ok := d.resumeOfferFor(state.Name, state.Windows[i]); ok {
			windows[i]["agent_resumable"] = o.harness
		}
	}
}

// verbGetWindow describes one window. It is what tuios get-window calls, so
// the command is a read like list-windows rather than a message of the client
// protocol, which only admin may send. It answers the way the client
// protocol's GetWindow did: an attached client describes the window, with its
// cursor and process fields, and with none attached the daemon gives the
// window's list-windows entry. The window is resolved here either way, so a
// target that matches nothing is the same error attached or not.
func (d *Daemon) verbGetWindow(cs *connState, params json.RawMessage) (any, *verbError) {
	var p commonParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	state := sess.GetState()
	target := p.Window
	if target == "" {
		id, err := focusedWindowID(state)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		target = id
	}
	idx, err := findWindowStateIndex(state.Windows, target)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	if tui := d.findTUIClient(sess.ID); tui != nil {
		res, err := d.routeToTUISync(tui, uuid.New().String(), &RemoteCommandPayload{
			CommandType: "tape_command",
			TapeCommand: "GetWindow",
			TapeArgs:    []string{state.Windows[idx].ID},
		}, routedVerbTimeout)
		if err == nil && res.Success && res.Data != nil {
			data := maps.Clone(res.Data)
			data["type"] = "window"
			// The daemon reads the foreground itself, so these fields are
			// the same with a client attached and with none.
			d.addForeground(cs, sess, &state.Windows[idx], data)
			return data, nil
		}
		// A client that does not answer does not stop the read: the
		// daemon's own record of the window follows.
	}
	data := windowStateToData(state, idx)
	if pty := sess.GetPTY(state.Windows[idx].PTYID); pty != nil {
		maps.Copy(data, shellFactsData(pty.ShellFacts()))
		addOnePaneMeta(pty, data)
	}
	d.addForeground(cs, sess, &state.Windows[idx], data)
	data["type"] = "window"
	return data, nil
}

func (d *Daemon) verbNewWindow(cs *connState, params json.RawMessage) (any, *verbError) {
	var p newWindowParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	return d.openWindow(cs, &p, nil)
}

// newWindowParams are new-window's params. split-window takes them too.
type newWindowParams struct {
	Session   string   `json:"session"`
	Name      string   `json:"name"`
	Workspace int      `json:"workspace"`
	Cwd       string   `json:"cwd"`
	Focus     *bool    `json:"focus"`
	Command   []string `json:"command"`
	Host      string   `json:"host"`
	Grants    []string `json:"grants"`
	// Env is set in the new pane's process, checked as start-agent
	// checks its env.
	Env map[string]string `json:"env"`
	// CloseOnExit closes the window when its process exits, also with no
	// client attached. An attached client closes a command window on
	// exit already. A detached session keeps it until something closes
	// it, which is right for a shell and wrong for tuios xpanes -ss.
	CloseOnExit bool `json:"close_on_exit"`
	// KeepOpen keeps the window after its process exits, with a line
	// that shows the exit status. See keep_open.go.
	KeepOpen bool `json:"keep_open"`
	// Wait holds the call until the process exits and answers with its
	// exit status. Timeout bounds the wait in milliseconds, 0 for none.
	Wait    bool `json:"wait"`
	Timeout int  `json:"timeout"`
	// Kind and URI make a window a renderer draws natively.
	Kind string `json:"kind"`
	URI  string `json:"uri"`
	// Cols and Rows are the size the caller will give the pane, so its
	// program starts at it: a shell that printed its prompt at the
	// session's nominal size and was then narrowed redrew it, and the
	// reflowed prompt stayed on the screen twice (QA-011). A split takes
	// its own estimate when they are 0.
	Cols int `json:"cols"`
	Rows int `json:"rows"`
	// ShellIntegration is auto or off for this pane's shell, "" for
	// [shell] integration.
	ShellIntegration string `json:"shell_integration"`
}

// openWindow is new-window. With split, the window goes beside a pane in the
// split tree, on the pane's workspace (see verbSplitWindow).
func (d *Daemon) openWindow(cs *connState, p *newWindowParams, split *splitAsk) (any, *verbError) {
	if p.Kind != "" && !slices.Contains(WindowKinds, p.Kind) {
		return nil, invalidParam("kind", "kind is terminal, view, web or app")
	}
	if p.Kind != "" && p.Kind != "terminal" && p.URI == "" {
		return nil, invalidParam("uri", "a "+p.Kind+" window needs uri, what it shows")
	}
	if why := windowURIProblem(p.URI); why != "" {
		return nil, invalidParam("uri", why)
	}
	if p.KeepOpen && p.CloseOnExit {
		return nil, invalidParam("keep_open", "keep_open and close_on_exit cannot be used together")
	}
	if p.Timeout < 0 {
		return nil, invalidParam("timeout", "timeout is milliseconds, 0 for no limit")
	}
	if p.Cols < 0 || p.Rows < 0 {
		return nil, invalidParam("cols", "cols and rows are the pane's size in cells, or 0 for the session's")
	}
	if p.ShellIntegration != "" && !slices.Contains(config.ShellIntegrationModes, p.ShellIntegration) {
		return nil, invalidParam("shell_integration", "shell_integration is auto or off")
	}
	if p.Wait && p.Host != "" && p.Host != "local" {
		return nil, invalidParam("wait", "wait reads the exit status, and a window on another machine does not report one")
	}
	grants, verr := d.launchGrants(cs, p.Grants)
	if verr != nil {
		return nil, verr
	}
	env, _, verr := callerEnv(cs, p.Env)
	if verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	if p.Workspace < 0 {
		return nil, invalidParam("workspace", "workspace is a workspace number, e.g. 2. Omit it for the calling pane's workspace, else the one the session shows")
	}
	// From inside a pane of this session, the default is the pane's own
	// workspace (#1494). Outside every pane it stays the one the session shows.
	var placement *SplitPlacement
	cols, rows := p.Cols, p.Rows
	if split != nil {
		var splitCols, splitRows int
		if placement, splitCols, splitRows, verr = d.splitTarget(cs, sess, p, split); verr != nil {
			return nil, verr
		}
		if cols == 0 && rows == 0 {
			cols, rows = splitCols, splitRows
		}
	}
	if p.Workspace == 0 {
		p.Workspace = d.callerWorkspaceIn(cs, sess)
	}
	// A window on another machine. The name is checked against the [hosts]
	// table here rather than at the spawn, so a typo is a parameter error that
	// names the machines available instead of a link failure twenty seconds
	// later. "local" is accepted and means this machine, which is the default.
	if verr := checkWindowHost(d, &p.Host); verr != nil {
		return nil, verr
	}
	// After checkWindowHost, so "local" and this machine's own name are
	// this machine.
	if len(env) > 0 && p.Host != "" {
		return nil, invalidParam("env", "env names variables of this machine, so it cannot go to a window on another machine")
	}
	// A directory that cannot be entered is refused rather than quietly ignored.
	// A window on another machine is the exception: the path is that machine's
	// to judge, and checking it against this filesystem would refuse a
	// directory that exists there and accept one that does not.
	if p.Host == "" {
		if verr := checkWindowCwd(p.Cwd); verr != nil {
			return nil, verr
		}
	}
	// An empty argv head would only fail later inside exec with a message that
	// names nothing; refuse it as the parameter mistake it is.
	if len(p.Command) > 0 && p.Command[0] == "" {
		return nil, invalidParam("command", "command[0] is the program to exec and cannot be empty")
	}
	// Focusing is the historical behaviour and stays the default, because a
	// caller opening a pane usually means to use it. Passing false is how an
	// agent opens one to work in later without pulling the user out of the pane
	// they are in.
	focus := p.Focus == nil || *p.Focus

	// Creating runs against daemon state whether or not a client is attached: the
	// PTY and the window set are the daemon's. An attached renderer learns of the
	// window from the state push and places it, so there is no round trip to the
	// client that can time out and no second creation path to keep in step.
	//
	// A kept-open window is not reported closed: that report is what makes an
	// attached client close the window. The exit status is kept before
	// anything can close the window and drop the PTY that holds it, for a
	// caller that waits (see popupExit).
	exitStatus := newPopupExit()
	onExit := func(ptyID string) {
		if pty := sess.GetPTY(ptyID); pty != nil {
			exitStatus.recordPTY(pty)
		}
		if p.KeepOpen {
			return
		}
		d.notifyPTYClosed(sess.ID, ptyID)
		if p.CloseOnExit {
			d.closeWindowOfPTY(sess, ptyID, false)
		}
	}
	win, bverr, err := d.addWindowFor(cs, "new-window", sess, NewWindowOptions{
		keepOpen:    p.KeepOpen,
		closeOnExit: p.CloseOnExit,
		Title:       p.Name,
		Cwd:         p.Cwd,
		CallerCwd:   d.callerCwd(cs),
		Workspace:   p.Workspace,
		Focus:       focus,
		Command:     p.Command,
		Name:        p.Name,
		Host:        p.Host,
		Grants:      grants,
		Env:         env,
		Kind:        p.Kind,
		URI:         p.URI,
		Split:       placement,
		Cols:        cols,
		Rows:        rows,

		ShellIntegration: p.ShellIntegration,
	}, onExit)
	if bverr != nil {
		return nil, bverr
	}
	if errors.Is(err, errSplitNotTiled) {
		return nil, invalidParam("window", err.Error())
	}
	if errors.Is(err, ErrScratchExists) {
		return nil, invalidParam("scratch", err.Error())
	}
	if err != nil {
		return nil, newWindowErr(err, sess, p.Workspace)
	}

	displayName := win.Title
	if p.Name != "" {
		displayName = p.Name
	}

	// The pane that asked for the window opened it. The typing rule reads
	// that while the agent features are off.
	d.notePaneCreator(cs, win.ID)

	// With a client attached, answer once the client has placed the window
	// and sized its terminal. A program started in the pane straight after
	// the call otherwise starts at the nominal size and gets a resize while
	// it draws, which some programs (glow's pager) never recover from.
	if win.Unplaced && d.findTUIClient(sess.ID) != nil {
		win.Unplaced = !d.awaitPlacement(sess, win.ID, win.PTYID, newWindowPlaceWait)
	}

	if p.Wait {
		// Held from here, so the signal can be read after a client closed
		// the window. Nil when the window is gone already.
		pty := sess.GetPTY(win.PTYID)
		code, exited := d.waitPopupExit(sess, win, time.Duration(p.Timeout)*time.Millisecond, exitStatus)
		if !exited {
			if d.ctx.Err() != nil {
				return nil, newVerbError(ErrVerbInternal, "daemon is shutting down")
			}
			return nil, hintedVerbError(ErrVerbTimeout, "the window's program still runs after the wait ended", &VerbHint{
				Command: "tuios wait-for window-exit -w " + win.ID,
				Detail:  "The program still runs in the window. Wait for it with the command shown, or raise timeout.",
			})
		}
		pty.awaitExitNote()
		res := map[string]any{
			"type":      "window_exited",
			"window_id": win.ID,
			"name":      displayName,
			"workspace": win.Workspace,
			"pty_id":    win.PTYID,
			"exit_code": code,
		}
		sig := exitStatus.exitSignal()
		if pty != nil {
			sig = pty.ExitSignal()
		}
		if sig > 0 {
			res["signal"] = sig
		}
		if p.KeepOpen {
			res["keep_open"] = true
		}
		return res, nil
	}

	// The result says where the window went, not just that one was made. A
	// caller that asked for a workspace has to be able to confirm it without a
	// second call, and unplaced is the honest answer to "what size is it": the
	// box is a placeholder until a client with a viewport places it.
	//
	// keep_open is echoed only when set: a caller that asked for it and does
	// not see it back is talking to a daemon that does not know it.
	out := map[string]any{
		"type":      "window_created",
		"window_id": win.ID,
		"name":      displayName,
		"workspace": win.Workspace,
		"pty_id":    win.PTYID,
		"focused":   focus,
		"unplaced":  win.Unplaced,
		// Omitted for a window on this machine, so the ordinary result keeps
		// the shape it has always had.
		"host": win.Host,
	}
	if p.KeepOpen {
		out["keep_open"] = true
	}
	if split != nil {
		d.splitDone(sess, out, placement, win.ID, split)
	}
	return out, nil
}

// newWindowPlaceWait bounds how long new-window waits for an attached client
// to place the window it made. A client places a window on its next frame, so
// the limit is only reached when the client is stuck; the call then answers
// unplaced, as it did before it waited at all.
const newWindowPlaceWait = time.Second

// placeSettle is how long, after the client placed a window, new-window waits
// for the pane's terminal to take the new size. The client sends the size
// after the geometry, so the two land a moment apart.
const placeSettle = 250 * time.Millisecond

// awaitPlacement waits until an attached client has placed a window (cleared
// Unplaced) and then, briefly, until the pane's terminal size changes from the
// nominal one it was created with. It reports whether the window was placed.
func (d *Daemon) awaitPlacement(sess *Session, windowID, ptyID string, limit time.Duration) bool {
	var pty *PTY
	var cols, rows int
	if ptyID != "" {
		if pty = sess.GetPTY(ptyID); pty != nil {
			cols, rows = pty.Size()
		}
	}
	gone := false
	placed := sess.WaitState(limit, func(st *SessionState) bool {
		w, ok := findWindowState(st, windowID)
		gone = !ok
		return gone || !w.Unplaced
	})
	if !placed || gone {
		return false
	}
	// The size is the terminal's, not the session state's, so no state
	// change wakes this short wait.
	settle := time.Now().Add(placeSettle)
	for pty != nil && time.Now().Before(settle) {
		if c, r := pty.Size(); c != cols || r != rows {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true
}

// verbPopup opens a popup: a floating pane that runs one command and closes
// when the command exits.
//
// Creation goes through the same daemon-side path new-window uses, because a
// popup is a window and there is no second way to make one. What the daemon
// adds is the mark, the float and the size the caller asked for; where the box
// lands is the attached client's answer, exactly as it is for any window the
// daemon creates (see WindowState.Unplaced).
//
// It needs an attached client, which new-window does not. The difference is what
// a popup is for: it is a thing on a screen for the length of one command, and
// opening one on a session nobody is looking at runs a program in a box no one
// can see or type into. Refusing says so while the caller can still do something
// about it.
func (d *Daemon) verbPopup(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session   string           `json:"session"`
		Name      string           `json:"name"`
		Cwd       string           `json:"cwd"`
		Width     string           `json:"width"`
		Height    string           `json:"height"`
		Dim       *config.PopupDim `json:"dim"`
		Command   []string         `json:"command"`
		Workspace int              `json:"workspace"`
		// Wait keeps the call open until the command exits; CaptureStdout
		// returns what it printed to standard output. See popup_wait.go.
		Wait          bool `json:"wait"`
		CaptureStdout bool `json:"capture_stdout"`
		Timeout       int  `json:"timeout"`
		// Scratch opens the session's scratch terminal: a shell when no
		// command is named, marked so toggle_scratch shows and hides it.
		Scratch bool `json:"scratch"`
		// ScratchName names the scratch pane. Empty is the built-in one.
		ScratchName string `json:"scratch_name"`
		// CwdFrom names a window whose folder the popup starts in, read
		// from its process now: a client's copy of a window's folder can be
		// a read older than the last cd. Cwd is the folder when that read
		// gives none, and what a daemon that predates CwdFrom uses.
		CwdFrom string `json:"cwd_from"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	// The scratch terminal runs the user's shell unless told otherwise, so it
	// is the one popup that needs no command.
	if (len(p.Command) == 0 || p.Command[0] == "") && !p.Scratch {
		return nil, invalidParam("command", "a popup runs one command and closes when it exits, so name the command to run")
	}
	if len(p.Command) > 0 && p.Command[0] == "" {
		return nil, invalidParam("command", "the command's first word is empty. Name the program to run")
	}
	if p.CaptureStdout && !p.Wait {
		return nil, invalidParam("capture_stdout", "capture_stdout returns the output when the command exits, so it needs wait")
	}
	if p.CaptureStdout && runtime.GOOS == "windows" {
		return nil, invalidParam("capture_stdout", "capture_stdout is not supported on Windows, where the console carries the output. Redirect inside the popup instead")
	}
	if p.Timeout < 0 {
		return nil, invalidParam("timeout", "timeout is milliseconds and cannot be negative")
	}
	if err := ValidatePopupSize(p.Width); err != nil {
		return nil, invalidParam("width", err.Error())
	}
	if err := ValidatePopupSize(p.Height); err != nil {
		return nil, invalidParam("height", err.Error())
	}
	if p.Dim != nil && (p.Dim.Percent < 0 || p.Dim.Percent > config.PopupDimMax) {
		return nil, invalidParam("dim", "dim must be an integer from 0 to 90")
	}
	if p.Workspace < 0 {
		return nil, invalidParam("workspace", "workspace is a workspace number, e.g. 2. Omit it for the current one")
	}
	if p.CwdFrom != "" {
		if win, ok := findWindowState(sess.GetState(), p.CwdFrom); ok && win.Host == "" {
			if cwd := sess.windowCwd(p.CwdFrom); cwd != "" {
				p.Cwd = cwd
			}
		}
		// A caller that names only cwd_from (guios's scratch) gets the
		// session's start directory when the read gives none, as a new
		// window from cwd_from does.
		if p.Cwd == "" {
			p.Cwd = sess.StartDir()
		}
	}
	// The same refusal new-window makes, for the same reason: a directory that
	// cannot be entered would leave the command running in the wrong place with
	// nothing in the reply to say so.
	if p.Cwd != "" {
		info, err := os.Stat(p.Cwd)
		switch {
		case err != nil:
			return nil, invalidParam("cwd", "cannot start a popup in "+echoName(p.Cwd)+": "+err.Error())
		case !info.IsDir():
			return nil, invalidParam("cwd", echoName(p.Cwd)+" is not a directory")
		}
	}
	// A scratch terminal on a scratch workspace is a tiled pane, not a box
	// on a screen: it waits for a client to show it, as a pane on another
	// workspace does. guios opens one with no TUI attached.
	if !d.hasTUIClient(sess) && !p.Scratch {
		return nil, hintedVerbError(ErrVerbNeedsClient,
			"a popup is drawn on a screen, so it needs an attached client",
			&VerbHint{
				Command: "tuios attach " + sess.Name(),
				Detail:  "the daemon has no viewport, so it cannot place a popup nobody is displaying. Attach a client and retry.",
			})
	}

	// One scratch terminal per session. The toggle shows the one there is,
	// so a second is only ever a double press that raced the first. This
	// early check spares a shell; AddDaemonWindowWith makes the check that
	// holds, under the state lock.
	if p.Scratch {
		want := WindowState{ScratchName: p.ScratchName}.ScratchKey()
		for _, w := range sess.GetState().Windows {
			if w.Scratch && w.ScratchKey() == want {
				return nil, invalidParam("scratch", ErrScratchExists.Error())
			}
		}
	}

	// The daemon closes a popup itself when its command exits. The attached
	// client closes it too when it hears the exit, but only a client attached
	// to the popup's session hears it (see notifyPTYClosed). A popup whose
	// command moved that client to another session, which is what a
	// sessionizer does, exited with nobody left to hear it, and stayed in the
	// session it was opened from as an empty box (#479).
	//
	// The close removes the PTY, and a caller that waits reads the exit status
	// from the PTY. So the status is kept here before the close is queued, and
	// waitPopupExit falls back to it when the PTY is already gone.
	exitStatus := newPopupExit()
	onExit := func(ptyID string) {
		d.notifyPTYClosed(sess.ID, ptyID)
		if pty := sess.GetPTY(ptyID); pty != nil {
			if code, ok := pty.ExitStatus(); ok {
				exitStatus.record(code)
			}
		}
		d.closeWindowOfPTY(sess, ptyID, true)
	}
	opts := NewWindowOptions{
		Title:       p.Name,
		Cwd:         p.Cwd,
		Workspace:   p.Workspace,
		Focus:       true,
		Command:     p.Command,
		Name:        p.Name,
		Popup:       true,
		PopupWidth:  p.Width,
		PopupHeight: p.Height,
		PopupDim:    p.Dim,
		Scratch:     p.Scratch,
		ScratchName: p.ScratchName,
	}
	var capture *popupCapture
	if p.CaptureStdout {
		r, w, err := os.Pipe()
		if err != nil {
			return nil, newVerbError(ErrVerbInternal, "cannot make a pipe for the popup's output: "+err.Error())
		}
		opts.stdout = w
		capture = newPopupCapture(r)
		release := d.pipes.hold("a popup in session " + sess.Name() + " is capturing its command's output")
		go func() {
			<-capture.done
			release()
		}()
	}
	win, bverr, err := d.addWindowFor(cs, "popup", sess, opts, onExit)
	if bverr != nil {
		// Nothing started, so this is the only write end: closing it ends
		// the read and releases the hold.
		if opts.stdout != nil {
			_ = opts.stdout.Close()
		}
		return nil, bverr
	}
	// The process holds its own copy of the write end once it has started,
	// so the daemon's copy is closed here, and the read ends when the process
	// and its children have closed theirs. On a failed start this also ends
	// the read.
	if opts.stdout != nil {
		_ = opts.stdout.Close()
	}
	// A second press that raced the first past the early check above. The
	// same answer, so the client shows the pane that is there.
	if errors.Is(err, ErrScratchExists) {
		return nil, invalidParam("scratch", err.Error())
	}
	if err != nil {
		return nil, newWindowErr(err, sess, p.Workspace)
	}

	displayName := win.Title
	if p.Name != "" {
		displayName = p.Name
	}
	if p.Wait {
		if popupBeforeWaitHook != nil {
			popupBeforeWaitHook(sess, win)
		}
		code, exited := d.waitPopupExit(sess, win, time.Duration(p.Timeout)*time.Millisecond, exitStatus)
		if !exited {
			return nil, hintedVerbError(ErrVerbTimeout, "the popup was still open when the wait ended", &VerbHint{
				Command: "tuios wait-for window-exit -w " + win.ID,
				Detail:  "The popup is still on the screen and its command still runs. Wait for it with the command shown, or raise timeout.",
			})
		}
		// A scratch pane whose command ended is closed before the answer
		// goes out, not later when the PTY close is handled. The caller
		// reports the exit and the person presses the key again at once, and
		// a pane still in the state then answered that press with "already
		// has a scratch terminal", or was shown and hidden, dead, instead of
		// starting the command again. An error means it is closed already.
		if p.Scratch {
			_, _ = sess.CloseDaemonWindow(win.ID, "the daemon, as the scratch popup's command ended")
		}
		res := map[string]any{
			"type":      "popup_result",
			"window_id": win.ID,
			"name":      displayName,
			"exit_code": code,
		}
		if capture != nil {
			out, truncated := capture.finish()
			res["stdout"] = out
			res["stdout_truncated"] = truncated
		}
		return res, nil
	}
	return map[string]any{
		"type":      "popup_opened",
		"window_id": win.ID,
		"name":      displayName,
		"workspace": win.Workspace,
		"pty_id":    win.PTYID,
		// The size the popup will use, with the default filled in, so a caller
		// that named none learns what it got instead of reading back its own
		// silence.
		"width":  cmp.Or(win.PopupWidth, PopupDefaultWidth),
		"height": cmp.Or(win.PopupHeight, PopupDefaultHeight),
	}, nil
}

// newWindowErr classifies a creation failure. An out-of-range workspace is a bad
// parameter the caller can correct; anything else came from spawning the shell.
func newWindowErr(err error, sess *Session, ws int) *verbError {
	// A window that could not be opened on another machine has nothing to do
	// with window targets. mapResolveErr below is for the failures of naming a
	// window, and its fallback hint says the target matched nothing and lists
	// the windows that exist, which on a link failure is advice about the
	// wrong problem printed under a message about the right one.
	//
	// A link that is down has a code of its own, so a caller can say the
	// machine is unavailable instead of printing the link's state word.
	if down, ok := errors.AsType[*federation.UnreachableError](err); ok {
		msg := down.Host + " is unavailable."
		if down.Reason != "" {
			msg += " " + down.Reason
		}
		return newVerbError(ErrVerbHostUnreachable, msg)
	}
	if msg := err.Error(); strings.Contains(msg, "tuios on ") || strings.Contains(msg, "host ") {
		return newVerbError(ErrVerbInternal, msg)
	}
	if strings.Contains(err.Error(), "out of range") {
		return hintedVerbError(ErrVerbInvalidParams, err.Error(), &VerbHint{
			Param:  "workspace",
			Verb:   "list-workspaces",
			Detail: fmt.Sprintf("this session has workspaces 1 to %d. %d is outside that range.", sess.GetState().workspaceBound(), ws),
		})
	}
	return mapResolveErr(err, sess)
}

func (d *Daemon) verbCloseWindow(cs *connState, params json.RawMessage) (any, *verbError) {
	var p commonParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}

	var args []string
	if p.Window != "" {
		args = []string{p.Window}
	}

	// Closing runs against daemon state whether or not a client is attached: the
	// window set and the PTY are the daemon's, and an attached renderer is told
	// through the state push that the mutation raises. There is no second
	// implementation to keep in step and no round trip to the client to fail.
	onExit := func(ptyID string) { d.notifyPTYClosed(sess.ID, ptyID) }
	by := d.askerOf(cs) + " (close-window)"
	if _, err := d.executeDaemonCommandEnv(sess, "CloseWindow", args, NewWindowOptions{closeAskedBy: by}, onExit); err != nil {
		return nil, mapResolveErr(err, sess)
	}
	return map[string]any{"type": "ok"}, nil
}

// closeWindowOfPTY closes the window whose PTY is ptyID, off the caller's
// goroutine: an exit callback can run where the state lock is held, and
// closing the window closes the PTY whose exit is being reported. A window
// that an attached client closed first is gone already, which is fine. With
// popupOnly set, a window that is not a popup is left open.
func (d *Daemon) closeWindowOfPTY(sess *Session, ptyID string, popupOnly bool) {
	d.goTracked(func() {
		// A pane moved to another session closes there.
		if holder := d.sessionHoldingPTY(ptyID); holder != nil {
			sess = holder
		}
		for _, w := range sess.GetState().Windows {
			if w.PTYID == ptyID {
				if popupOnly && !w.Popup {
					return
				}
				_, _ = sess.CloseDaemonWindow(w.ID, "the daemon, as the pane's process exited")
				return
			}
		}
	})
}

// verbCloseWorkspace closes every pane on one workspace. A scratch pane is
// left alone unless the workspace named is a scratch workspace: a scratch
// group is closed only when it is the target.
func (d *Daemon) verbCloseWorkspace(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session   string `json:"session"`
		Workspace int    `json:"workspace"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	state := sess.GetState()
	ws := p.Workspace
	if ws == 0 {
		ws = state.CurrentWorkspace
	}
	if !state.workspaceAccepts(ws) {
		return nil, invalidParam("workspace", fmt.Sprintf("workspace %d does not exist. Use a number from 1 to %d", ws, state.workspaceBound()))
	}
	ids := WindowsToCloseOnWorkspace(state.Windows, ws)
	closed := make([]string, 0, len(ids))
	by := d.askerOf(cs) + " (close-workspace)"
	for _, id := range ids {
		if _, err := sess.CloseDaemonWindow(id, by); err != nil {
			// A window that closed on its own meanwhile is not a failure.
			if _, gone := findWindowStateIndex(sess.GetState().Windows, id); gone != nil {
				continue
			}
			return nil, mapResolveErr(err, sess)
		}
		closed = append(closed, id)
	}
	return map[string]any{"type": "workspace_closed", "workspace": ws, "closed": closed}, nil
}

// WindowsToCloseOnWorkspace is the windows close-workspace closes on ws, in
// window order: every window there, and scratch panes only on a scratch
// workspace.
func WindowsToCloseOnWorkspace(windows []WindowState, ws int) []string {
	var ids []string
	for _, w := range windows {
		if w.Workspace != ws || (w.Scratch && !IsScratchWorkspace(ws)) {
			continue
		}
		ids = append(ids, w.ID)
	}
	return ids
}

func (d *Daemon) verbSendKeys(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
		Keys    string `json:"keys"`
		Literal bool   `json:"literal"`
		Raw     bool   `json:"raw"`
		Repeat  int    `json:"repeat"`
		// AllowBlocked lets a pane send keys to a pane on needs_input
		// (typingBlocked).
		AllowBlocked bool `json:"allow_blocked"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Keys == "" {
		return nil, invalidParam("keys", `keys is required, e.g. "Down" or "ctrl+c"`)
	}
	if p.Repeat < 0 || p.Repeat > maxSendKeysRepeat {
		return nil, invalidParam("repeat", fmt.Sprintf("repeat must be between 1 and %d, got %d", maxSendKeysRepeat, p.Repeat))
	}
	repeat := max(p.Repeat, 1)
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}

	// Parse before anything is sent, so a misspelled key fails whole on either
	// route instead of arriving as its letters.
	var parsed []sendKey
	if !p.Literal && !p.Raw {
		var err error
		if parsed, err = parseSendKeys(p.Keys, repeat); err != nil {
			return nil, sendKeysParseError(err, sess, p.Window)
		}
	}

	if paneTypesRaw(cs) && hasPrefixKey(parsed) {
		// The prefix key drives the window manager through the attached
		// client, and a pane's keys never go through the client.
		return nil, hintedVerbError(ErrVerbForbidden, "send-keys with PREFIX is refused from a pane: a pane's keys go to a pane's terminal, never to the window manager", &VerbHint{
			Param:   "keys",
			Verb:    "focus-window",
			Command: "tuios focus-window <window>",
			Detail:  "Nothing was sent. Use the verbs for window-manager actions: focus-window, new-window, close-window, split-window or set-layout. Then send keys without PREFIX, with -w naming the pane.",
		})
	}
	if p.Window == "" && paneTypesRaw(cs) {
		// The keys go to the focused pane's terminal. Pin it now, so the
		// pane checked is the pane written to.
		if id, err := focusedWindowID(sess.GetState()); err == nil {
			p.Window = id
		}
	}
	if verr := d.recheckTyping(cs, "send-keys", sess, p.Window); verr != nil {
		return nil, verr
	}
	if verr := d.recheckBlocked(cs, "send-keys", sess, p.Window, p.AllowBlocked); verr != nil {
		return nil, verr
	}

	// Where the keys go. Keys for a named window go to that window's
	// terminal, attached or not: the attached client reads keys as the
	// person's and hands them to the focused window, which is not the one
	// the caller named. With no window, an attached client gets them, so the
	// prefix and the window manager's keys work the way the person's do. A
	// pane without admin always writes to a terminal: window-manager keys
	// would let it do what only admin may (paneTypesRaw).
	tui := d.findTUIClient(sess.ID)
	if p.Window != "" && hasPrefixKey(parsed) && tui != nil && !paneTypesRaw(cs) {
		return nil, hintedVerbError(ErrVerbInvalidParams,
			fmt.Sprintf("PREFIX goes to the window manager, which acts on the focused window, not on window %q", p.Window),
			&VerbHint{
				Param:   "window",
				Command: "tuios focus-window " + p.Window,
				Detail:  "Leave out the window to send window-manager keys, after focus-window if they should act on a particular window. Keys for a program in a window take no PREFIX.",
			})
	}
	if p.Window == "" && !p.Literal && tui != nil && !paneTypesRaw(cs) {
		var keys string
		count := len(parsed)
		if p.Raw {
			keys = strings.Repeat(p.Keys, repeat)
			count = utf8.RuneCountInString(keys)
		} else {
			canonical, err := sendKeysCanonical(parsed)
			if err != nil {
				return nil, invalidParam("keys", err.Error())
			}
			keys = canonical
		}
		res, err := d.routeToTUISync(tui, uuid.New().String(), &RemoteCommandPayload{
			CommandType: "send_keys",
			Keys:        keys,
			Raw:         p.Raw,
		}, routedVerbTimeout)
		if err != nil {
			return nil, newVerbError(ErrVerbCommandFailed, err.Error())
		}
		if !res.Success {
			return nil, newVerbError(ErrVerbCommandFailed, res.Message)
		}
		return map[string]any{"type": "ok", "sent_to": "client", "keys": count}, nil
	}

	keys := p.Keys
	if (p.Literal || p.Raw) && repeat > 1 {
		keys = strings.Repeat(p.Keys, repeat)
	}
	win, err := d.writeKeysToWindow(sess, p.Window, keys, p.Literal, p.Raw, parsed)
	if err != nil {
		var unknown errUnknownKey
		if errors.As(err, &unknown) || strings.Contains(err.Error(), "prefix key") || strings.Contains(err.Error(), "unsupported") {
			return nil, sendKeysParseError(err, sess, p.Window)
		}
		if errors.Is(err, errPaneReconnecting) {
			return nil, ptyWriteError(err)
		}
		return nil, mapResolveErr(err, sess)
	}
	count := len(parsed)
	if parsed == nil {
		count = utf8.RuneCountInString(keys)
	}
	return map[string]any{
		"type":      "ok",
		"sent_to":   "window",
		"window_id": win.ID,
		"window":    windowDisplayName(win),
		"keys":      count,
	}, nil
}

// sendKeysParseError is the verb error for keys that do not parse, naming the
// window they were meant for so a caller driving several can tell which call
// failed.
func sendKeysParseError(err error, sess *Session, target string) *verbError {
	msg := err.Error()
	if target != "" {
		msg = fmt.Sprintf("send-keys to window %q: %s", target, msg)
	}
	hint := &VerbHint{
		Param:    "keys",
		Accepted: KeyNames(),
		Command:  "tuios send-keys --help",
		Detail:   "A key is one of the names listed, a single character, or either of those after ctrl+, alt+ or shift+. Keys are split on spaces and commas; text to type goes through send-text.",
	}
	if unknown, ok := errors.AsType[errUnknownKey](err); ok {
		hint.DidYouMean = unknown.didYouMean
	}
	return hintedVerbError(ErrVerbInvalidParams, msg, hint)
}

// windowDisplayName is the name a window shows: its custom name, else its title.
func windowDisplayName(w WindowState) string {
	if w.CustomName != "" {
		return w.CustomName
	}
	return w.Title
}

func (d *Daemon) verbSendText(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
		Text    string `json:"text"`
		Paste   bool   `json:"paste"`
		Submit  bool   `json:"submit"`
		// AllowBlocked lets a pane type into a pane on needs_input
		// (typingBlocked).
		AllowBlocked bool `json:"allow_blocked"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}

	// Literal text is always safe to write to a PTY whether or not a TUI is
	// attached (the TUI just renders the PTY's output), so send-text goes
	// straight to the daemon-owned PTY.
	pty, err := d.resolvePTYForTarget(sess, p.Window)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	if verr := d.recheckTyping(cs, "send-text", sess, p.Window); verr != nil {
		return nil, verr
	}
	if verr := d.recheckBlocked(cs, "send-text", sess, p.Window, p.AllowBlocked); verr != nil {
		return nil, verr
	}
	if p.Submit {
		// The prompt path ask-agent types with: one paste, a wait for the
		// program to take it in, and the harness's own submit key.
		window := p.Window
		if window == "" {
			window, _ = focusedWindowID(sess.GetState())
		} else if idx, err := findWindowStateIndex(sess.GetState().Windows, window); err == nil {
			window = sess.GetState().Windows[idx].ID
		}
		// The pane is checked again right before the submit key: it can
		// come to a prompt while the paste is taken in, and the Enter
		// would answer it.
		ctx := withSubmitGuard(d.ctx, func() *verbError {
			if verr := d.recheckTyping(cs, "send-text", sess, window); verr != nil {
				return verr
			}
			return d.recheckBlocked(cs, "send-text", sess, window, p.AllowBlocked)
		})
		if _, err := submitPrompt(ctx, pty, p.Text, d.inputProfileFor(sess, window)); err != nil {
			return nil, ptyWriteError(err)
		}
		return map[string]any{"type": "ok"}, nil
	}
	text := p.Text
	if p.Paste {
		// A paste: sanitized as every paste into a pane is, and bracketed
		// when the pane's program asked for bracketed paste.
		text = vt.SanitizePaste(text)
		if text != "" && pty.BracketedPasteOn() {
			text = bracketedPasteStart + text + bracketedPasteEnd
		}
	}
	if _, err := pty.Write([]byte(text)); err != nil {
		return nil, ptyWriteError(err)
	}
	return map[string]any{"type": "ok"}, nil
}

// ptyWriteError is the verb error for a write a pane refused. A pane on
// another machine whose link is being restored refuses writes, which is
// host_unreachable: the text was not typed, and waiting is the remedy.
// paneBusyError is the verb error for a large input refused because the pane
// has not read the last one. See PTY.Write.
func paneBusyError(err error) *verbError {
	return newVerbError(ErrVerbBusy, err.Error()+". Nothing was typed. Try again when the pane reads its input.")
}

// promptWriteError is the verb error for a prompt or keys a pane did not
// take: busy when the pane has not read the last large input, internal
// otherwise.
func promptWriteError(err error) *verbError {
	if ve := (*verbError)(nil); errors.As(err, &ve) {
		// A submit guard refused (withSubmitGuard).
		return ve
	}
	if errors.Is(err, errPaneInputBusy) {
		return paneBusyError(err)
	}
	return newVerbError(ErrVerbInternal, err.Error())
}

func ptyWriteError(err error) *verbError {
	if ve := (*verbError)(nil); errors.As(err, &ve) {
		// A submit guard refused (withSubmitGuard).
		return ve
	}
	if errors.Is(err, errPaneInputBusy) {
		return paneBusyError(err)
	}
	if ended := (*remotePaneEndedError)(nil); errors.As(err, &ended) {
		return paneEndedError(ended)
	}
	if errors.Is(err, errPaneReconnecting) {
		return hintedVerbError(ErrVerbHostUnreachable, err.Error(), &VerbHint{
			Command: "tuios list-windows",
			Detail:  "Nothing was typed. The window's process is still running on the other machine; host_link and host_link_until in list-windows say until when it waits for the link.",
		})
	}
	return newVerbError(ErrVerbInternal, err.Error())
}

func (d *Daemon) verbCapturePane(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session    string   `json:"session"`
		Window     string   `json:"window"`
		Source     string   `json:"source"`     // visible | recent
		Styled     bool     `json:"styled"`     // include ANSI styling
		Scrollback bool     `json:"scrollback"` // alias for source=recent
		ANSI       bool     `json:"ansi"`       // alias for styled
		Lines      int      `json:"lines"`      // if >0, keep only the last N lines
		Start      int      `json:"start"`      // 1-based inclusive region start
		End        int      `json:"end"`        // 1-based inclusive region end
		Resolved   bool     `json:"resolved"`   // resolve SGR index colours to 24-bit RGB
		Palette    []string `json:"palette"`    // 16 hex colours to resolve against (default: xterm)
		Unwrap     bool     `json:"unwrap"`     // join the rows the terminal soft-wrapped
		Trim       bool     `json:"trim"`       // drop the blank lines at the end
		Commands   int      `json:"commands"`   // the last N shell commands, under lines in total
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if verr := validateCaptureSource(p.Source); verr != nil {
		return nil, verr
	}
	if p.Commands < 0 {
		return nil, invalidParam("commands", "commands is how many of the last shell commands to capture, 1 or more")
	}
	if p.Commands > 0 {
		switch {
		case p.Source != "" && p.Source != "recent":
			return nil, invalidParam("commands", "commands reads the scrollback, so it takes no source other than recent")
		case p.Start > 0 || p.End > 0:
			return nil, invalidParam("commands", "commands takes no start or end. Use lines for the most lines to keep")
		case p.Unwrap:
			return nil, invalidParam("commands", "commands takes no unwrap")
		}
		p.Scrollback = true
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}

	win, pty, verr := d.resolveWindowPTY(sess, p.Window)
	if verr != nil {
		return nil, verr
	}

	if win.Kind == WindowKindTML && p.Source != captureLastCommand {
		// The PTY runs only the placeholder line, so the surface is drawn
		// instead, whatever source, scrollback or commands asked for: a
		// surface has no history. See tml_capture.go.
		if out, verr := d.captureTMLPane(win, pty, p.Styled || p.ANSI || p.Resolved, p.Resolved, p.Palette, p.Trim, p.Start, p.End, p.Lines); verr != nil || out != nil {
			return out, verr
		}
	}

	if p.Source == captureLastCommand {
		return captureLastCommandOutput(sess, pty, p.Window, p.Styled || p.ANSI || p.Resolved, p.Unwrap, p.Trim, p.Start, p.End, p.Lines)
	}

	scrollback := p.Scrollback || p.Source == "recent"
	// Resolved implies styling: resolving has nothing to act on without the
	// escape sequences, and the reply must admit what the content carries
	// instead of reporting styled=false beside a rewritten capture.
	ansi := p.Styled || p.ANSI || p.Resolved
	var palette [16]color.Color
	if p.Resolved {
		var verr *verbError
		if palette, verr = paletteFromParams(p.Palette); verr != nil {
			return nil, verr
		}
	}
	var content string
	var meta paneMeta
	// commandMarks is set by a commands capture: true when the pane's marks
	// cut the capture into commands, false when it fell back to lines.
	var commandMarks *bool
	var commandList []map[string]any
	commandsAvailable := 0
	omitted := -1
	if p.Commands > 0 {
		ceiling := p.Lines
		if ceiling <= 0 {
			ceiling = defaultCommandCeiling
		}
		rows, blocks, m, ok := pty.captureCommandRows(ansi)
		commandMarks = &ok
		if ok {
			meta, commandsAvailable = m, len(blocks)
			content, omitted, commandList = captureCommands(rows, blocks, p.Commands, ceiling)
			if p.Resolved {
				content = ResolveSGR(content, palette)
			}
		} else {
			// No marks to cut by: the last ceiling lines, as lines gives.
			p.Lines = ceiling
		}
	}
	byCommands := commandMarks != nil && *commandMarks
	switch {
	case byCommands:
		// Built above.
	case p.Resolved:
		content, meta = pty.CaptureContentResolvedMeta(scrollback, palette, p.Unwrap)
	default:
		content, meta = pty.CaptureContentMeta(scrollback, ansi, p.Unwrap)
	}
	if p.Trim {
		content = trimCapture(content)
	}
	if !byCommands {
		// Counted before the cut, so the caller can tell a capture that
		// lines shortened from one that held everything.
		if p.Lines > 0 && p.Start <= 0 && p.End <= 0 {
			omitted = max(captureLineCount(content)-p.Lines, 0)
		}
		content = sliceCaptureLines(content, p.Start, p.End, p.Lines)
	}

	source := p.Source
	if source == "" {
		if scrollback {
			source = "recent"
		} else {
			source = "visible"
		}
	}
	out := map[string]any{
		"type":         "pane_content",
		"content":      content,
		"source":       source,
		"styled":       ansi,
		"resolved":     p.Resolved,
		"history_rows": meta.HistoryRows,
		"revision":     meta.Revision,
	}
	// Echoed only when asked for, so a caller can tell a daemon that knows
	// them from one that ignored them.
	if p.Unwrap {
		out["unwrapped"] = true
	}
	if p.Trim {
		out["trimmed"] = true
	}
	if omitted >= 0 {
		out["lines_omitted"] = omitted
	}
	if commandMarks != nil {
		out["command_marks"] = *commandMarks
		if *commandMarks {
			out["commands"] = commandList
			out["commands_available"] = commandsAvailable
		}
	}
	// A revision counts from 0 again when the daemon restarts, so it is a
	// cache key only beside the daemon start it came from.
	if d.events != nil {
		out["boot_id"] = d.events.bootIdentity()
	}
	return out, nil
}

func (d *Daemon) verbResize(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
		Width   int    `json:"width"`
		Height  int    `json:"height"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Width <= 0 || p.Height <= 0 {
		return nil, invalidParam("width", "width and height must both be positive")
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	pty, err := d.resolvePTYForTarget(sess, p.Window)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	if err := pty.Resize(p.Width, p.Height); err != nil {
		return nil, newVerbError(ErrVerbInternal, err.Error())
	}
	// A pane on another machine takes its size there. Resize only queues it,
	// so the client loop never waits on the link, and the verb waits for the
	// answer here, so it says "resized" only when the far machine took it.
	if rp, ok := pty.pty.(*remotePane); ok {
		w, h := pty.Size()
		ctx, cancel := context.WithTimeout(context.Background(), remotePaneResizeBudget+time.Second)
		err := rp.resizeWait(ctx, w, h)
		cancel()
		if rerr := (*remoteResizeError)(nil); errors.As(err, &rerr) {
			return nil, newVerbError(ErrVerbHostUnreachable, rerr.Error())
		}
		if err != nil {
			return nil, ptyWriteError(err)
		}
	}
	return map[string]any{"type": "resized", "width": p.Width, "height": p.Height}, nil
}

func (d *Daemon) verbKillSession(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Session == "" {
		return nil, hintedVerbError(ErrVerbInvalidParams,
			"session is required (kill-session never guesses which session to destroy)",
			&VerbHint{Param: "session", Command: "tuios ls", Available: d.sessionNames()})
	}
	if err := d.manager.DeleteSession(p.Session); err != nil {
		// An old name is never followed to a kill. The caller hears the new
		// name and can kill by it on purpose.
		if renamed, ok := d.manager.ResolveSession(p.Session); ok && renamed != nil {
			return nil, hintedVerbError(ErrVerbSessionNotFound, RenamedSessionMessage(p.Session, renamed.Name()), &VerbHint{
				Param:   "session",
				Command: "tuios kill-session " + renamed.Name(),
				Detail:  "The session has a new name. Kill it by the new name.",
			})
		}
		available := d.sessionNames()
		return nil, hintedVerbError(ErrVerbSessionNotFound, err.Error(), &VerbHint{
			Param:      "session",
			Command:    "tuios ls",
			DidYouMean: closestMatch(p.Session, available),
			Available:  available,
		})
	}
	return map[string]any{"type": "ok"}, nil
}

func (d *Daemon) verbSetSessionName(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Name    string `json:"name"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	name := strings.TrimSpace(p.Name)
	if err := sess.SetDisplayName(name); err != nil {
		return nil, newVerbError(ErrVerbInternal, "could not set session name: "+err.Error())
	}
	// session is the identity the caller addressed and keeps addressing; the
	// rename only changed display_name.
	return map[string]any{"type": "session_name_set", "session": sess.Name(), "display_name": name}, nil
}

func (d *Daemon) verbSetSessionAccent(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Accent  string `json:"accent"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	accent := strings.TrimSpace(p.Accent)
	if err := sess.SetAccent(accent); err != nil {
		return nil, newVerbError(ErrVerbInternal, "could not set session accent: "+err.Error())
	}
	return map[string]any{"type": "session_accent_set", "session": sess.Name(), "accent": accent}, nil
}

func (d *Daemon) verbSetWorkspaceName(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session   string `json:"session"`
		Workspace int    `json:"workspace"`
		Name      string `json:"name"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Workspace == 0 {
		return nil, invalidParam("workspace", "workspace is required and is the workspace number, e.g. 1")
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	name := strings.TrimSpace(p.Name)
	if err := sess.SetDaemonWorkspaceName(p.Workspace, name); err != nil {
		return nil, invalidParam("workspace", err.Error())
	}
	return map[string]any{"type": "workspace_name_set", "workspace": p.Workspace, "name": name}, nil
}

func (d *Daemon) verbSetWorkspaceOrder(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Order   []int  `json:"order"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if len(p.Order) == 0 {
		return nil, invalidParam("order", "order is required and is the workspace numbers in the order to show them, e.g. [3,1,2]")
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	moved, err := sess.RenumberWorkspaces(p.Order)
	if err != nil {
		return nil, invalidParam("order", err.Error())
	}
	// workspace_order stays in the answer for a caller written against the
	// display order, and is always null: the numbering is the order.
	// renumbered says where each workspace went, by its old number.
	renumbered := make(map[string]int, len(moved))
	for from, to := range moved {
		renumbered[strconv.Itoa(from)] = to
	}
	return map[string]any{"type": "workspace_order_set", "workspace_order": nil, "renumbered": renumbered}, nil
}

func (d *Daemon) verbSetAgentState(cs *connState, params json.RawMessage) (any, *verbError) {
	res, verr := d.setAgentState(cs, params, false)
	d.noteSharedServerHook(params, verr)
	return res, verr
}

// setAgentState is set-agent-state. ownPane says the caller is the pane the
// report is about, for a caller with no connection to place: the herdr
// socket's report from a pane for itself.
func (d *Daemon) setAgentState(cs *connState, params json.RawMessage, ownPane bool) (any, *verbError) {
	// The herdr socket calls this handler directly, past admitVerb.
	if !d.agentsEnabled() {
		return nil, agentsDisabledError()
	}
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
		State   string `json:"state"`
		Message string `json:"message"`
		Source  string `json:"source"`
		Harness string `json:"harness"`
		// The fields below are what a hook reporter adds. Every one is
		// optional, and a caller that sends none of them is handled exactly as
		// before they existed.
		Kind           string  `json:"kind"`
		AgentSessionID string  `json:"agent_session_id"`
		TranscriptPath string  `json:"transcript_path"`
		TranscriptLeaf *string `json:"transcript_leaf"`
		IfState        string  `json:"if_state"`
		SubagentID     string  `json:"subagent_id"`
		IfSubagentID   string  `json:"if_subagent_id"`
		HarnessPID     int     `json:"harness_pid"`
		// SessionStart marks a conversation's SessionStart. See
		// AgentReport.SessionStart.
		SessionStart bool `json:"session_start"`
		// Notification marks a report read from a notification the harness
		// sends once. See AgentReport.event.
		Notification bool `json:"notification"`
		// AgentCwd is the folder the harness reported for its session. The
		// first one for a session is kept as the agent's start folder. See
		// noteReportedAgentDir.
		AgentCwd string `json:"agent_cwd"`
		// Activity is one hook event for the pane's activity ring. It is
		// recorded when the report passes the identity guard, whether or not
		// the state part applies. See agent_activity.go.
		Activity *AgentActivityReport `json:"activity"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if verr := checkActivityReport(p.Activity, activityEvents); verr != nil {
		return nil, verr
	}
	if verr := d.checkTranscriptSelection(p.Harness, p.TranscriptPath, p.TranscriptLeaf); verr != nil {
		return nil, verr
	}
	if p.State == "" {
		return nil, invalidParam("state", "state is required, one of: "+strings.Join(AgentStateNames, ", "))
	}
	state, ok := ParseAgentState(p.State)
	if !ok {
		return nil, hintedVerbError(ErrVerbInvalidParams, "unknown agent state "+echoName(p.State), &VerbHint{
			Param:      "state",
			DidYouMean: closestMatch(p.State, AgentStateNames),
			Available:  AgentStateNames,
			Detail:     "state names the pane's agent state. Use none to clear it.",
		})
	}
	// An omitted source is a report, so a caller written before sources existed
	// keeps the authority it had.
	source, ok := ParseAgentSource(p.Source)
	if !ok {
		return nil, hintedVerbError(ErrVerbInvalidParams, "unknown agent state source "+echoName(p.Source), &VerbHint{
			Param:      "source",
			DidYouMean: closestMatch(p.Source, AgentSourceNames),
			Available:  AgentSourceNames,
			Detail:     "source says where the state came from and decides which of two competing reports wins. Omit it to report for yourself.",
		})
	}
	if p.Kind == AgentKindUsageLimit {
		// errored with kind usage_limit is how a usage limit was reported
		// before limit_reached was a state of its own. It still works, and
		// lands as limit_reached, so every reader sees one state for a limit.
		if state != AgentStateErrored && state != AgentStateLimitReached {
			return nil, invalidParam("kind", "kind usage_limit describes a limit_reached or errored state, and this report is "+state.Name())
		}
		state, p.Kind = AgentStateLimitReached, ""
	}
	if p.Kind != "" && p.Kind != AgentKindUsageLimit {
		if p.Kind != harness.PromptKindApproval && p.Kind != harness.PromptKindQuestion && p.Kind != harness.PromptKindAuth {
			return nil, hintedVerbError(ErrVerbInvalidParams, "unknown kind "+echoName(p.Kind), &VerbHint{
				Param:     "kind",
				Available: agentKindNames,
				Detail:    "kind says what a needs_input state waits for.",
			})
		}
		if state != AgentStateNeedsInput {
			return nil, invalidParam("kind", "kind describes a needs_input state, and this report is "+state.Name())
		}
	}
	if p.SubagentID != "" {
		if !integration.ValidSubagentID(p.SubagentID) {
			return nil, invalidParam("subagent_id", "subagent_id is 1 to "+strconv.Itoa(integration.SubagentIDMax)+" letters, digits, '_', '.', ':', '@' or '-'")
		}
		if state != AgentStateNeedsInput {
			return nil, invalidParam("subagent_id", "subagent_id names the subagent a needs_input state waits on, and this report is "+state.Name())
		}
	}
	if p.IfSubagentID != "" && !integration.ValidSubagentID(p.IfSubagentID) {
		return nil, invalidParam("if_subagent_id", "if_subagent_id is 1 to "+strconv.Itoa(integration.SubagentIDMax)+" letters, digits, '_', '.', ':', '@' or '-'")
	}
	var ifState []AgentState
	for name := range strings.SplitSeq(p.IfState, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		st, ok := ParseAgentState(name)
		if !ok {
			return nil, hintedVerbError(ErrVerbInvalidParams, "unknown agent state "+echoName(name)+" in if_state", &VerbHint{
				Param:      "if_state",
				DidYouMean: closestMatch(name, AgentStateNames),
				Available:  AgentStateNames,
				Detail:     "if_state lists the states the window must be in for the report to apply.",
			})
		}
		ifState = append(ifState, st)
	}
	route, routed := d.routeSharedServerReport(cs, p.Session, p.Window, p.Harness, p.AgentSessionID, p.TranscriptPath)
	if routed {
		p.Session, p.Window = route.sess.Name(), route.windowID
	}
	sess, target, verr := d.reportTarget(cs, p.Session, p.Window)
	if verr != nil {
		return nil, verr
	}
	// A report that names no harness keeps the pane's, so the transcript the
	// session id names is the pane's harness's, as joinReportedTranscript
	// takes it for a reported path.
	harnessID := p.Harness
	var dropWindow, previousSession, previousPath string
	if p.AgentSessionID != "" {
		st := sess.GetState()
		if idx, err := findWindowStateIndex(st.Windows, target); err == nil {
			w := st.Windows[idx]
			if harnessID == "" {
				harnessID = w.AgentHarness
			}
			// An accepted new identity must never retain the previous
			// conversation's history if its replacement is absent or refused
			// by the path allowlist. See newSessionDropsJoin.
			if d.newSessionDropsJoin(harnessID) {
				dropWindow, previousSession = w.ID, w.AgentSessionID
				previousPath, _, _, _, _ = sess.transcriptJoinOf(w.ID)
			}
		}
	}

	report := AgentReport{
		State:      state,
		Message:    p.Message,
		Source:     source,
		Harness:    p.Harness,
		Kind:       p.Kind,
		SessionID:  p.AgentSessionID,
		HarnessPID: p.HarnessPID,
		IfState:    ifState,
		Subagent:   p.SubagentID,
		IfSubagent: p.IfSubagentID,

		// Only a report with a session id records its harness pid, so only
		// that one needs the ancestry walk.
		HarnessIsCaller: p.AgentSessionID != "" && callerRunsHarness(cs, p.HarnessPID),

		SessionStart: p.SessionStart,
		SharedServer: d.agentMatcher.registry.SharedServer(p.Harness),

		event: p.Notification,
	}
	report.foreignPane = d.harnessOutsidePane(cs, sess, target, p.HarnessPID)
	report.harnessGone = p.AgentSessionID != "" && d.harnessLeftPane(cs, sess, target, p.HarnessPID)
	report.fromPane = ownPane || d.reportFromOwnPane(cs, sess, target)
	if routed {
		placeRoutedReport(&report, route)
	}
	// The identity guard is read before the report applies, because it is
	// about the pane as the report found it, and applyAgentReport checks
	// if_state first and so may never reach it.
	var windowID, guard string
	if p.Activity != nil {
		windowID, guard = sess.agentReportGuard(target, report)
	}
	// A pane's first activity gets its ring before the report applies, so
	// the state change the report makes reaches the ring through the session
	// event sink, completion_seq step included, the same as for a pane that
	// already had one. Without this a first report that finished a turn, a
	// Stop after the hooks were installed mid-session or after a daemon
	// restart, kept its turn_end entry but did not count the turn.
	created := false
	if p.Activity != nil && windowID != "" && guard == "" {
		created = d.activity.ensure(sess.ID, windowID)
	}
	effective, applied, reason, err := sess.applyAgentReport(target, report)
	if err != nil {
		if created {
			d.activity.forgetIfEmpty(sess.ID, windowID)
		}
		return nil, mapResolveErr(err, sess)
	}
	// Activity is recorded for a report from the pane's own agent, applied or
	// not: a PostToolUse refused by if_state still finished a tool call. A
	// report the identity guard refuses is a nested run's, and its activity
	// is not the pane's.
	recorded := false
	if p.Activity != nil && windowID != "" && guard == "" && !refusedAsForeign(reason) {
		d.recordAgentActivity(sess, windowID, p.Activity, effective)
		recorded = true
	} else if created {
		// The guard read before the report let it through and the report
		// then found a nested run: the ring made for it holds nothing of the
		// pane's agent.
		d.activity.forgetIfEmpty(sess.ID, windowID)
	}
	if p.AgentCwd != "" && p.AgentSessionID != "" && !refusedAsForeign(reason) {
		d.noteReportedAgentDir(sess, target, p.AgentSessionID, p.AgentCwd)
	}
	if refusedAsForeign(reason) {
		debugLog("[DEBUG] set-agent-state: %s refused session %q of %s", reason, p.AgentSessionID, p.Harness)
	}
	// A pane runs this conversation now, so an offer to resume it is stale.
	if applied && p.AgentSessionID != "" && report.State != AgentStateNone {
		d.attention.closeResumesOf(p.Harness, p.AgentSessionID)
	}
	transcriptRefused, joined := "", false
	switch {
	case applied && p.TranscriptPath != "":
		transcriptRefused = d.joinReportedTranscript(cs, sess, target, p.Harness, p.TranscriptPath, "", p.TranscriptLeaf)
		joined = transcriptRefused == ""
	case applied && p.AgentSessionID != "":
		joined, transcriptRefused = d.joinSessionTranscript(cs, sess, target, harnessID, p.AgentSessionID)
	}
	if applied && dropWindow != "" && previousSession != p.AgentSessionID {
		sess.leaveConversation(dropWindow, previousPath, joined)
	}
	// state is the effective state, so a report a higher-ranked source outranked
	// reports what the pane actually shows rather than what was asked for.
	// applied says which of the two happened, and reason says why not.
	out := map[string]any{
		"type":    "agent_state_set",
		"state":   effective.Name(),
		"message": p.Message,
		"source":  source.Name(),
		"applied": applied,
	}
	if reason != "" {
		out["reason"] = reason
	}
	if p.Activity != nil {
		out["activity_recorded"] = recorded
	}
	if transcriptRefused != "" {
		out["transcript_refused"] = transcriptRefused
	}
	if routed {
		out["session"], out["window"] = sess.Name(), route.windowID
	}
	return out, nil
}

// reportTarget resolves the pane a report is about. A report from inside a
// pane that names no window is about that pane, not about the focused one.
// The pane is the one the daemon placed the caller in, so a hook or a person
// in the pane marks the pane they are in. A caller outside every pane reports
// about the focused window.
func (d *Daemon) reportTarget(cs *connState, sessionName, window string) (*Session, string, *verbError) {
	var own *paneAuth
	if window == "" {
		if pa := d.paneAuthority(cs); pa != nil && !pa.hosted && pa.window != "" && pa.window != unplacedWindow && pa.session != "" {
			own = pa
			if sessionName == "" {
				sessionName = pa.session
			}
		}
	}
	sess, verr := d.resolveVerbSession(cs, sessionName)
	if verr != nil {
		return nil, "", verr
	}
	target := window
	if target == "" && own != nil && sess.Name() == own.session {
		target = own.window
	}
	if target == "" {
		id, err := focusedWindowID(sess.GetState())
		if err != nil {
			return nil, "", mapResolveErr(err, sess)
		}
		target = id
	}
	return sess, target, nil
}

// reportFromOwnPane says the caller on cs runs in the pane target names: a
// process the daemon placed there, or a call run as a pane on another
// machine. A report from it is the pane's word about itself.
func (d *Daemon) reportFromOwnPane(cs *connState, sess *Session, target string) bool {
	if cs == nil {
		return false
	}
	w, ok := findWindowStateByTarget(sess, target)
	if !ok {
		return false
	}
	if cs.hostedWindow != "" {
		return cs.hostedWindow == w.ID
	}
	pa := d.paneAuthority(cs)
	return pa != nil && pa.plugin == "" && !pa.hosted && pa.window == w.ID
}

// findWindowStateByTarget resolves target (an id, a short id or a name) in
// sess.
func findWindowStateByTarget(sess *Session, target string) (WindowState, bool) {
	wins := sess.GetState().Windows
	idx, err := findWindowStateIndex(wins, target)
	if err != nil {
		return WindowState{}, false
	}
	return wins[idx], true
}

// Rates of report-agent-activity. Each event it records may change what the
// rail draws, and so push state to every attached client, and the subagent
// cap bounds memory, not pushes. So a pane may report a burst of
// agentActivityBurst events, then agentActivityRate a second; a call past
// that is refused with rate_limited and records nothing. The burst is a full
// set of subagents starting at once.
const (
	agentActivityRate  = 10.0
	agentActivityBurst = float64(subagentsMax)
)

// verbReportAgentActivity records one hook event of a pane's own agent with
// no state report: a subagent starting or stopping, a conversation starting,
// or any other activity event. The event goes into the pane's ring and moves
// its reserved metadata keys, the subagents key above all, once it passes
// activityReportGuard. Nothing else moves: not the state, its source or its
// stamp, not the message, and not the harness the pane is attributed to.
func (d *Daemon) verbReportAgentActivity(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session        string               `json:"session"`
		Window         string               `json:"window"`
		Harness        string               `json:"harness"`
		AgentSessionID string               `json:"agent_session_id"`
		HarnessPID     int                  `json:"harness_pid"`
		Activity       *AgentActivityReport `json:"activity"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Activity == nil {
		return nil, invalidParam("activity", "activity is required: the hook event to record, with its event")
	}
	if verr := checkActivityReport(p.Activity, reportActivityEvents); verr != nil {
		return nil, verr
	}
	route, routed := d.routeSharedServerReport(cs, p.Session, p.Window, p.Harness, p.AgentSessionID, "")
	if routed {
		p.Session, p.Window = route.sess.Name(), route.windowID
	}
	sess, target, verr := d.reportTarget(cs, p.Session, p.Window)
	if verr != nil {
		return nil, verr
	}
	guarded := AgentReport{
		Harness:      p.Harness,
		SessionID:    p.AgentSessionID,
		HarnessPID:   p.HarnessPID,
		SharedServer: d.agentMatcher.registry.SharedServer(p.Harness),
		foreignPane:  d.harnessOutsidePane(cs, sess, target, p.HarnessPID),
	}
	if routed {
		placeRoutedReport(&guarded, route)
	}
	windowID, state, reason, err := sess.activityReportGuard(target, guarded)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	if !d.activityReports.take(windowID, time.Now(), agentActivityRate, agentActivityBurst) {
		return nil, hintedVerbError(ErrVerbRateLimited, "this pane reports activity too fast", &VerbHint{
			Param:  "activity",
			Detail: fmt.Sprintf("a pane may report a burst of %d events, then %g a second. Nothing was recorded; report again later.", int(agentActivityBurst), agentActivityRate),
		})
	}
	recorded := false
	if reason == "" {
		recorded = d.recordAgentActivity(sess, windowID, p.Activity, state)
	}
	out := map[string]any{
		"type":      "agent_activity_reported",
		"window_id": windowID,
		"state":     state.Name(),
		"recorded":  recorded,
		"subagents": sess.subagentCount(windowID),
	}
	if reason != "" {
		out["reason"] = reason
	}
	return out, nil
}

// verbSetAgentSession stores the conversation id a harness reports for a pane
// without touching the pane's state. See applyAgentSession.
func (d *Daemon) verbSetAgentSession(cs *connState, params json.RawMessage) (any, *verbError) {
	// The herdr socket calls this handler directly, past admitVerb.
	if !d.agentsEnabled() {
		return nil, agentsDisabledError()
	}
	var p struct {
		Session        string  `json:"session"`
		Window         string  `json:"window"`
		Harness        string  `json:"harness"`
		AgentSessionID string  `json:"agent_session_id"`
		HarnessPID     int     `json:"harness_pid"`
		TranscriptPath string  `json:"transcript_path"`
		TranscriptLeaf *string `json:"transcript_leaf"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	harnessID := strings.TrimSpace(p.Harness)
	if verr := d.checkTranscriptSelection(harnessID, p.TranscriptPath, p.TranscriptLeaf); verr != nil {
		return nil, verr
	}
	if harnessID == "" {
		return nil, invalidParam("harness", "harness is required: the id of the harness the conversation belongs to, e.g. qwen")
	}
	sid := strings.TrimSpace(p.AgentSessionID)
	if sid == "" {
		return nil, invalidParam("agent_session_id", "agent_session_id is required: the harness's own id for the conversation")
	}
	if len(sid) > maxAgentSessionIDLen {
		return nil, invalidParam("agent_session_id", fmt.Sprintf("agent_session_id is %d bytes; the limit is %d", len(sid), maxAgentSessionIDLen))
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	target := p.Window
	if target == "" {
		id, err := focusedWindowID(sess.GetState())
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		target = id
	}
	// An accepted new identity must never retain the previous conversation's
	// history if nothing replaces it. See newSessionDropsJoin.
	var dropWindow, previousSession, previousPath string
	if d.newSessionDropsJoin(harnessID) {
		st := sess.GetState()
		if idx, err := findWindowStateIndex(st.Windows, target); err == nil {
			dropWindow, previousSession = st.Windows[idx].ID, st.Windows[idx].AgentSessionID
			previousPath, _, _, _, _ = sess.transcriptJoinOf(dropWindow)
		}
	}
	stored, applied, reason, err := sess.applyAgentSession(target, AgentSessionReport{
		Harness:     harnessID,
		SessionID:   sid,
		HarnessPID:  p.HarnessPID,
		foreignPane: d.harnessOutsidePane(cs, sess, target, p.HarnessPID),

		HarnessIsCaller: callerRunsHarness(cs, p.HarnessPID),
		TranscriptOnly:  p.TranscriptPath != "" || p.TranscriptLeaf != nil,
		harnessGone:     d.harnessLeftPane(cs, sess, target, p.HarnessPID),
	})
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	// A pane runs this conversation now, so an offer to resume it is stale.
	if applied {
		d.attention.closeResumesOf(harnessID, stored)
	}
	out := map[string]any{
		"type":             "agent_session_set",
		"agent_session_id": stored,
		"applied":          applied,
	}
	if reason != "" {
		out["reason"] = reason
	}
	transcriptRefused, joined := "", false
	switch {
	case applied && p.TranscriptPath != "":
		transcriptRefused = d.joinReportedTranscript(cs, sess, target, harnessID, p.TranscriptPath, "", p.TranscriptLeaf)
		joined = transcriptRefused == ""
	case applied:
		joined, transcriptRefused = d.joinSessionTranscript(cs, sess, target, harnessID, sid)
	}
	if transcriptRefused != "" {
		out["transcript_refused"] = transcriptRefused
	}
	if applied && dropWindow != "" && previousSession != stored {
		sess.leaveConversation(dropWindow, previousPath, joined)
	}
	return out, nil
}

// leaveConversation follows a report that changed a pane's session id. A
// pane the report joined to no file drops the previous conversation's join.
// A pane it moved from one file to another gets the transcript event as
// well: the new file may hold no whole record yet, and then reading it
// raises none, so a client would keep showing the previous conversation.
func (s *Session) leaveConversation(windowID, previousPath string, joined bool) {
	if joined {
		if path, _, _, _, ok := s.transcriptJoinOf(windowID); !ok || previousPath == "" || path == previousPath {
			return
		}
	} else {
		s.DropAgentTranscript(windowID)
	}
	s.emit(SessionEvent{Type: EventTranscript, Window: windowID})
}

// joinSessionTranscript joins a pane to the transcript its harness keeps for
// the session id a report names, for a report that names no transcript_path.
// It returns whether the pane is joined to that file now, and the refusal for
// the reply when the file was not joined.
//
// A harness whose hook names its session and not its file (Amp, Antigravity
// CLI): the manifest's session_file names the file, and it is held to the
// same rules as a path a hook reports, joinReportedTranscript's pane checks
// among them. A report with no connection (herdr's socket, which any client
// may write to) names no file, the same as it can name no transcript_path.
//
// The file must exist before it is joined, so a report that comes before the
// harness writes it joins nothing. A later report of the same id is still
// applied and tries again, which is what joins a new conversation once its
// file is there. For a pane already on the file the join is a no-op.
//
// A by_session harness (opencode) keeps every session in one store: the
// session id joins the pane to that session in it, and each report raises
// the transcript event, since the store does not grow as a file the daemon
// can watch.
func (d *Daemon) joinSessionTranscript(cs *connState, sess *Session, target, harnessID, sessionID string) (bool, string) {
	if cs == nil {
		return false, ""
	}
	sid := strings.TrimSpace(sessionID)
	refused := ""
	if path := d.storeTranscriptPath(harnessID); path != "" {
		refused = d.joinReportedTranscript(cs, sess, target, harnessID, path, sid, nil)
	} else if path := d.sessionTranscriptPath(harnessID, sid); path != "" {
		refused = d.joinReportedTranscript(cs, sess, target, harnessID, path, "", nil)
	} else {
		return false, ""
	}
	return refused == "", refused
}

// newSessionDropsJoin says whether a pane of the harness loses its transcript
// join when a report changes its session id and joins no other file. A tree
// of entries is joined only by the file a hook names, and a file the session
// id names (session_file, by_session) only by that id, so nothing else would
// replace the previous conversation's: a new conversation whose file is not
// written yet would keep showing the last one.
func (d *Daemon) newSessionDropsJoin(harnessID string) bool {
	reg := d.agentMatcher.registry
	if harnessID == "" || reg == nil {
		return false
	}
	tr := reg.TranscriptFor(harnessID)
	return tr != nil && (transcriptview.IsTree(tr.Reader) || tr.SessionFile != "" || tr.BySession)
}

// checkTranscriptSelection bounds metadata before a report can change state.
// Paths are checked independently by joinReportedTranscript, including the
// caller's own-pane authority. A leaf never grants access to a different file,
// and only a tree of entries has one.
func (d *Daemon) checkTranscriptSelection(harnessID, path string, leaf *string) *verbError {
	if leaf == nil {
		return nil
	}
	if path == "" || !d.transcriptIsTree(strings.TrimSpace(harnessID)) {
		return invalidParam("transcript_leaf", "a selected leaf needs a harness whose transcript is a tree, and its transcript_path")
	}
	if len(*leaf) > 128 {
		return invalidParam("transcript_leaf", "the selected entry id exceeds 128 bytes")
	}
	for _, c := range *leaf {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return invalidParam("transcript_leaf", "the selected entry id must contain only letters, digits, '-' or '_'")
		}
	}
	return nil
}

// maxAgentSessionIDLen bounds a reported conversation id. Every harness uses a
// uuid or a short token; the cap only stops a caller parking a blob on the
// window, which is synced to every client and persisted.
const maxAgentSessionIDLen = 256

// agentKindNames are the values set-agent-state accepts for kind. They are
// the manifest rule kinds, so a hook and a screen rule describe a block in the
// same words.
var agentKindNames = []string{harness.PromptKindApproval, harness.PromptKindQuestion, harness.PromptKindAuth, AgentKindUsageLimit}

// transcriptIsTree says whether the harness's manifest names a reader for a
// tree of entries, such as Pi's, rather than a log read from an offset.
func (d *Daemon) transcriptIsTree(harnessID string) bool {
	reg := d.agentMatcher.registry
	if harnessID == "" || reg == nil {
		return false
	}
	tr := reg.TranscriptFor(harnessID)
	return tr != nil && transcriptview.IsTree(tr.Reader)
}

// joinReportedTranscript binds a window to the transcript file its harness
// named in a hook. This is the exact join the transcript source was built for:
// the searched join refuses whenever two files could be the pane's, and the
// harness naming its own file settles that. Only a harness whose manifest has
// a transcript reader is joined, since nothing else could read the file, and
// a failure leaves the pane on whatever join it had.
//
// The path is what agent-transcript later reads for the person, so it is held
// to two rules (transcriptPathRefusal): a process in a pane names a file only
// for its own pane, and the file must be a regular file under the harness's
// transcript folder. A refusal is returned for the reply, so the hook's
// --explain shows it, and logged without the path, which is the person's.
func (d *Daemon) joinReportedTranscript(cs *connState, sess *Session, target, harnessID, path, session string, leaf *string) string {
	state := sess.GetState()
	idx, err := findWindowStateIndex(state.Windows, target)
	if err != nil {
		return ""
	}
	w := state.Windows[idx]
	if harnessID == "" {
		harnessID = w.AgentHarness
	}
	reg := d.agentMatcher.registry
	if harnessID == "" || reg == nil || reg.TranscriptFor(harnessID) == nil {
		return ""
	}
	if pa := d.paneAuthority(cs); pa != nil && (pa.hosted || pa.window != w.ID || !paneInSession(pa, sess)) {
		why := "a pane may name a transcript only for its own pane"
		LogBasic("transcript_path refused for window %s: %s", shortWindowID(w.ID), why)
		return why
	}
	if cs != nil && (cs.viaLink || cs.paneOnly) {
		why := "a transcript is named only from this machine"
		LogBasic("transcript_path refused for window %s: %s", shortWindowID(w.ID), why)
		return why
	}
	resolved, why := transcriptPathAllowed(reg.TranscriptFor(harnessID), path, peerGetenv(cs))
	if why != "" {
		LogBasic("transcript_path refused for window %s: %s", shortWindowID(w.ID), why)
		return why
	}
	tr := reg.TranscriptFor(harnessID)
	if tr.BySession {
		if !validReportedSession(session) {
			return "the session id is not one a store names"
		}
		sess.JoinAgentSession(w.ID, harnessID, tr.Reader, resolved, session)
		return ""
	}
	_ = sess.joinAgentTranscriptLeaf(w.ID, harnessID, tr.Reader, resolved, true, leaf)
	return ""
}

// validReportedSession reports a session id a by_session store may be asked
// for: letters, digits, "_" and "-", at most 128 bytes.
func validReportedSession(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// storeTranscriptPath is the store file of a by_session harness, "" for any
// other.
func (d *Daemon) storeTranscriptPath(harnessID string) string {
	reg := d.agentMatcher.registry
	if reg == nil || harnessID == "" {
		return ""
	}
	if tr := reg.TranscriptFor(harnessID); tr != nil {
		return tr.StorePath()
	}
	return ""
}

// sessionTranscriptPath is the transcript a harness keeps for the session a
// hook names, from the manifest's session_file, or "" when it has none.
func (d *Daemon) sessionTranscriptPath(harnessID, sessionID string) string {
	reg := d.agentMatcher.registry
	if reg == nil || harnessID == "" {
		return ""
	}
	tr := reg.TranscriptFor(harnessID)
	if tr == nil {
		return ""
	}
	path := tr.SessionPath(strings.TrimSpace(sessionID))
	if path == "" {
		return ""
	}
	// The file must be there already. A hook path may name a file not yet
	// written, since the harness writes it next. A session id names a file
	// only when the harness has made one for it.
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return path
}

// paneInSession reports whether the pane pa is in sess, by ID when pa has
// one and by name when it was found only through the grant table.
func paneInSession(pa *paneAuth, sess *Session) bool {
	if pa.sessionID != "" {
		return pa.sessionID == sess.ID
	}
	return pa.session == sess.Name()
}

// transcriptPathAllowed checks a reported transcript path against the
// harness's transcript folder (harness.Transcript.Root). It returns the path
// with every symbolic link resolved, or why it is refused. The file need not
// exist yet: a harness reports its path at the start of a session, before it
// writes the first record. What exists of the path is resolved, so a link
// cannot lead out of the folder, and a file that exists must be a regular
// file. Each later open refuses a link or anything but a regular file again
// (transcript.OpenRegular), so a file swapped after this check is not read.
//
// A harness whose folder a variable moves (CLAUDE_CONFIG_DIR, CODEX_HOME)
// writes where the variable in its own environment says, which can differ
// from pane to pane. So the folder is also worked out from peer, the
// environment of the process that sent the report as the kernel holds it,
// which is the hook running inside the harness. The report itself names no
// folder. The sender picks that folder, so once its links are resolved it
// must still end in the folder the manifest names (projects, sessions): a
// profile folder that is itself a link still counts, and a projects folder
// that is a link to somewhere else does not.
func transcriptPathAllowed(tr *harness.Transcript, path string, peer func(string) string) (string, string) {
	roots := []string{tr.Root()}
	if peer != nil {
		if r := tr.RootIn(peer); r != roots[0] {
			roots = append(roots, r)
		}
	}
	if !slices.ContainsFunc(roots, func(r string) bool { return r != "" }) {
		return "", "the harness has no transcript folder"
	}
	if !filepath.IsAbs(path) {
		return "", "the transcript path is not absolute"
	}
	resolved := resolveExisting(filepath.Clean(path))
	realRoot := ""
	for i, root := range roots {
		if root == "" {
			continue
		}
		r := resolveExisting(root)
		if i > 0 && filepath.Base(r) != filepath.Base(root) {
			continue
		}
		rel, err := filepath.Rel(r, resolved)
		if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			realRoot = r
			break
		}
	}
	if realRoot == "" {
		return "", "the transcript is not in the harness's transcript folder"
	}
	if !tr.MatchesGlob(realRoot, resolved) {
		return "", "the transcript file name does not match the harness's pattern"
	}
	if info, err := os.Lstat(resolved); err == nil && !info.Mode().IsRegular() {
		return "", "the transcript is not a regular file"
	}
	return resolved, ""
}

// peerGetenv reads the environment of the process on cs, as pinPeer read it
// at accept, or nil when it could not be read.
func peerGetenv(cs *connState) func(string) string {
	if cs == nil || !cs.peerEnvOK {
		return nil
	}
	return func(name string) string {
		v, _ := cs.peerEnv.Get(name)
		return v
	}
}

// resolveExisting resolves the symbolic links of the longest part of path
// that exists, and keeps the rest as it is.
func resolveExisting(path string) string {
	rest := ""
	for p := path; ; {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return path
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}

func (d *Daemon) verbGetAgentState(cs *connState, params json.RawMessage) (any, *verbError) {
	var p commonParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}

	state := sess.GetState()
	target := p.Window
	if target == "" {
		id, err := focusedWindowID(state)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		target = id
	}
	idx, err := findWindowStateIndex(state.Windows, target)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	w := state.Windows[idx]
	claim := sess.agentClaimFor(w.ID)
	return map[string]any{
		"type":      "agent_state",
		"window_id": w.ID,
		"state":     w.ShownAgentState().Name(),
		// reason says why state is not the state the agent gave: silent
		// for a hooked pane that stopped reporting. Empty otherwise.
		"reason":         w.AgentReason,
		"message":        w.AgentMessage,
		"agent_state_at": w.AgentStateAt,
		// source and harness_id are what make a shown state explainable: which
		// tier put it there and, once the harness registry lands, which harness.
		// harness_id is empty until something names one.
		"source":     claim.source.Name(),
		"harness_id": claim.harness,
		// identity and confidence say what kind of evidence named the harness:
		// a report from the harness itself is certain, a process name is strong,
		// and a pane nothing has named has none.
		"identity":   string(claim.identity),
		"confidence": claim.identity.confidence(),
		// evidence_age_ms is how old the newest evidence behind state is, so
		// a consumer can tell a fresh answer from a stale one.
		"evidence_age_ms": evidenceAgeMS(sess.evidenceStamp(w, claim), d.evidenceNow()),
		// needs_you is the one question a person asks of a pane, answered as a
		// bool so a consumer does not have to know which states mean it.
		"needs_you": w.AgentState.NeedsYou(),
		"quiet":     w.AgentQuiet,
		"activity":  w.ShownAgentState().Activity(),
		// ready and blocked_by are the same answers list-agents gives: whether
		// ask-agent would type at the pane now, and, for a pane on needs_input,
		// whether it waits on an approval or a question. blocked_by is also
		// where the kind a hook reported with set-agent-state reads back.
		"ready":      d.agentReady(w, agentRestStates),
		"blocked_by": agentBlockedBy(w),
		// waits_on is what a done or idle agent still runs, such as "1
		// background shell", from its screen; empty otherwise.
		"waits_on": agentWaitsOn(w),
		// The harness's own conversation id, empty until a hook reports one.
		"agent_session_id": w.AgentSessionID,
		// meta is what set-agent-meta recorded, key to value.
		"meta": agentMetaMap(w.AgentMeta, time.Now().UnixNano()),
		// queued is how many messages wait in the pane's delivery queue.
		"queued": w.AgentQueued,
		// draft_held is true while the person's draft in the input box
		// holds the next queued message.
		"draft_held": w.AgentDraftHeld,
		// settled says the agent sits on the Settled shelf: the person put
		// it away, or it has rested past AgentSettleAfter. list-agents
		// answers the same (agent_settle.go).
		"settled": IsAgentSettled(w.ShownAgentState().Name(), !sess.finishedUnread(&w), w.AgentStateAt, w.AgentSettled, time.Now().UnixNano()),
		// subagents is how many subagents the pane's agent is running, as
		// its hooks reported them; meta's subagents key says the same in
		// words.
		"subagents": w.AgentSubagents,
		// subagent_list is the subagents themselves, in start order, the
		// finished ones for a minute after they end.
		"subagent_list": subagentListOut(w.AgentSubagentList),
		// program_status is the pane's OSC 7501 records, the root first.
		"program_status": programStatusList(w.ProgramStatus),
	}, nil
}

// verbExplainAgentDetect says what the foreground-process detector sees in a
// pane and what every manifest makes of it.
//
// Detection was unfalsifiable from outside. A pane was an agent or it was not,
// with no way to ask which of comm, argv0, argv_path or exe_glob decided it, or
// even what the daemon had read. That is why a registry in which every exe_glob
// matched nothing shipped, and why a rule that matched any process with an
// agent's name anywhere in its arguments went unnoticed until users found
// unrelated panes turning into agents. This is the counterpart to
// explain-agent-screen: that one explains a state, this one explains the name.
//
// The answer leads with a verdict in plain words and the evidence it rests on,
// then lists every word on the command line that looks like an agent's name and
// was not counted. A person who reports a false positive should be able to read
// the answer once and see either the rule that fired or the word they took for
// one.
func (d *Daemon) verbExplainAgentDetect(cs *connState, params json.RawMessage) (any, *verbError) {
	var p commonParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}

	state := sess.GetState()
	target := p.Window
	if target == "" {
		id, err := focusedWindowID(state)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		target = id
	}
	idx, err := findWindowStateIndex(state.Windows, target)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	w := state.Windows[idx]
	claim := sess.agentClaimFor(w.ID)
	// A pane nothing has claimed has no source. The zero claim names itself
	// report, and printing that would say a shell prompt reported for itself.
	source := ""
	if isAgentWindow(w) {
		source = claim.source.Name()
	}

	out := map[string]any{
		"type":            "agent_detect",
		"window_id":       w.ID,
		"state":           w.AgentState.Name(),
		"source":          source,
		"harness_id":      w.AgentHarness,
		"auto_detected":   claim.auto,
		"identity":        string(claim.identity),
		"confidence":      claim.identity.confidence(),
		"evidence_age_ms": evidenceAgeMS(sess.evidenceStamp(w, claim), d.evidenceNow()),
		"needs_you":       w.AgentState.NeedsYou(),
		"activity":        w.AgentState.Activity(),
		"running":         false,
		"matched":         false,
	}
	var evidence []string
	if claim.identity == identityReport && claim.harness != "" {
		evidence = append(evidence, "The harness "+claim.harness+" named itself in a report. That is certain.")
	}

	// Read the process now rather than reporting what the last poll happened to
	// see. A diagnostic that shows a cached answer cannot be used to check a rule
	// against a pane the user is looking at.
	info, running := d.foregroundResolver(sess)(w.PTYID)
	out["running"] = running
	if !running {
		// Not an error: a pane with no live process is the ordinary case, and
		// saying so is the answer.
		out["reason"] = "No foreground process can be read for this pane."
		out["verdict"] = "This pane runs no process that tuios can read."
		out["evidence"] = evidence
		return out, nil
	}

	proc := info.proc()
	out["process"] = harness.Describe(proc)
	if reg := d.agentMatcher.registry; reg != nil {
		out["manifests"] = reg.ExplainDetect(proc)
	}
	if rule, ok := d.agentMatcher.nameRule(proc); ok {
		out["name_list"] = rule
	}
	det, ok := d.agentMatcher.identifyDetail(info)
	if len(det.visited) > 0 {
		group := make([]map[string]any, 0, len(det.visited))
		for _, member := range det.visited {
			_, matched := d.agentMatcher.matchProc(member)
			group = append(group, map[string]any{
				"pid":     member.pid,
				"depth":   member.depth,
				"comm":    member.comm,
				"argv":    member.argv,
				"exe":     member.exe,
				"matched": matched,
			})
		}
		out["group"] = group
	}
	label := processLabel(info)
	switch {
	case ok:
		out["matched"] = true
		out["matched_rule"] = det.rule
		out["matched_harness"] = det.harness
		out["matched_via"] = det.via
		if claim.identity != identityReport {
			out["confidence"] = det.tier.confidence()
			out["identity"] = string(det.tier)
		}
		name := det.harness
		if name == "" {
			name = "an agent named " + processLabel(det.proc)
			out["note"] = "The name list matched, not a manifest. No harness is named, so no screen rules run."
		}
		if det.tier == identityHint {
			// The process itself was not recognised: its environment named
			// the harness. Said as that, so nobody reads it as a name match.
			out["verdict"] = "This pane runs " + name + ", as named by " + AgentHintEnv + "."
			evidence = append(evidence, fmt.Sprintf("Named by %s on pid %d (%s). The process itself is not a known agent.",
				det.rule, det.proc.pid, processLabel(det.proc)))
			break
		}
		what := "The process " + processLabel(det.proc) + " matched " + describeRule(det)
		if len(det.via) > 0 {
			out["verdict"] = "This pane runs " + name + " behind " + strings.Join(det.via, ", ") + "."
			evidence = append(evidence, "The foreground process "+label+" is a wrapper, so tuios read the processes behind it.")
		} else {
			out["verdict"] = "This pane runs " + name + "."
		}
		evidence = append(evidence, what)
		if det.harness == "" {
			evidence = append(evidence, "A process name is strong evidence. It names no harness.")
		} else {
			evidence = append(evidence, "A process name is strong evidence.")
		}
	case info.atShell():
		out["verdict"] = "This pane is at its shell prompt. It runs no agent."
	default:
		out["verdict"] = "This pane does not run an agent. The foreground process is " + label + "."
		if proc.Wraps() {
			if len(det.visited) == 0 {
				evidence = append(evidence, "The process "+label+" is a wrapper. Nothing runs behind it.")
			} else {
				evidence = append(evidence, fmt.Sprintf("The process %s is a wrapper. None of the %d processes behind it is an agent.",
					label, len(det.visited)))
			}
		}
		if info.pid > 0 && info.group == nil && proc.Wraps() {
			evidence = append(evidence, "This platform cannot list the processes behind a wrapper.")
		}
		out["ignored"] = d.agentMatcher.mentions(info)
	}
	out["evidence"] = evidence
	return out, nil
}

// describeRule spells a detection's rule as a sentence fragment: which manifest
// or list it came from, and the predicate.
func describeRule(det detection) string {
	if det.harness != "" {
		return "the manifest " + det.harness + " on " + det.rule + "."
	}
	return "the name list on " + strings.TrimPrefix(det.rule, "name ") + "."
}

// verbExplainAgentScreen dumps a pane's tail exactly as the screen tier reads
// it, with what every rule of its harness made of it.
//
// Writing a screen rule was otherwise guesswork in both directions: the text is
// matched inside the daemon against a pane that has moved on by the time anyone
// looks, and a rule that fails says nothing about which of its strings was the
// reason. This answers both, so adding a harness is an edit and a re-run rather
// than an experiment.
func (d *Daemon) verbExplainAgentScreen(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		commonParams
		Harness string `json:"harness"`
		Lines   int    `json:"lines"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}

	state := sess.GetState()
	target := p.Window
	if target == "" {
		id, err := focusedWindowID(state)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		target = id
	}
	idx, err := findWindowStateIndex(state.Windows, target)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	w := state.Windows[idx]
	claim := sess.agentClaimFor(w.ID)

	// A harness named on the call rather than on the pane is how a rule is tried
	// against a pane the detector has not attributed yet, which is every pane
	// while the rule that would attribute it is still being written.
	hid := strings.TrimSpace(p.Harness)
	if hid == "" {
		hid = w.AgentHarness
	}

	reg := d.agentMatcher.registry
	var m *harness.Manifest
	if reg != nil && hid != "" {
		if m = reg.Lookup(hid); m == nil {
			return nil, hintedVerbError(ErrVerbInvalidParams, "unknown harness "+echoName(hid), &VerbHint{
				Param:      "harness",
				DidYouMean: closestMatch(hid, reg.IDs()),
				Available:  reg.IDs(),
				Detail:     "harness names a manifest in the registry. Drop a file in the user manifest directory to add one.",
			})
		}
	}

	// How far up the rules would read, so what is dumped is what would be
	// matched. An explicit lines wins, for checking whether a rule needs to see
	// further up than its manifest lets it.
	lines := p.Lines
	if lines <= 0 && m != nil {
		lines = m.Screen.Lines
	}
	if lines <= 0 {
		lines = harness.DefaultScreenLines
	}

	// The tail is read whether or not a harness was resolved. Writing the first
	// rule for a harness tuios does not know yet means looking at a pane nothing
	// has claimed, so refusing to dump it there would withhold the diagnostic
	// from the case it is most needed in.
	// The pane title is read here, in the same look as the tail, so the
	// explanation and the classification below run against one reading rather
	// than two of a value that moves.
	var tail []string
	var paneTitle, paneProgress string
	if w.PTYID != "" {
		if pty := sess.GetPTY(w.PTYID); pty != nil {
			tail = pty.tailText(lines)
			paneTitle = pty.Title()
			paneProgress = pty.ProgressText()
		}
	}

	out := map[string]any{
		"type":       "agent_screen",
		"window_id":  w.ID,
		"harness_id": hid,
		"state":      w.AgentState.Name(),
		"source":     claim.source.Name(),
		"lines":      lines,
		"tail":       tail,
		"rules":      []harness.RuleReport{},
		"matched":    false,
		"rule":       -1,
		"title":      paneTitle,
	}
	if m == nil {
		// No harness means no rules to run, which is a fact worth returning
		// rather than an error: it is the answer for most panes.
		return out, nil
	}
	out["enabled"] = m.Screen.Enabled
	// Which file is in force, so a user override that shadows a bundled
	// manifest is visible where its rules are being read.
	source, replaced := m.Source()
	out["manifest_source"] = source
	out["replaces_bundled"] = replaced

	matchedState, rule, reports := reg.Explain(hid, tail)
	out["rules"] = reports
	out["rule"] = rule
	out["matched"] = rule >= 0
	out["rule_state"] = matchedState

	// The title tier, reported beside the screen tier rather than in a verb of
	// its own. Someone asking why a pane reads the way it does is asking about
	// the pane, not about one channel, and a title rule that fired is exactly
	// the thing they would otherwise have no way to see: the string it matched
	// is gone from the screen by the time anyone looks.
	out["title"] = paneTitle
	out["title_enabled"] = m.Title.Enabled
	out["progress"] = paneProgress
	titleState, titleRule, titleReports := reg.ExplainOSC(hid, paneTitle, paneProgress)
	out["title_rules"] = titleReports
	out["title_rule"] = titleRule
	out["title_matched"] = titleRule >= 0
	out["title_rule_state"] = titleState
	return out, nil
}

// captureLineCount is how many lines lines can choose from in content: the
// rows up to the last one that is not blank, as sliceCaptureLines counts them.
func captureLineCount(content string) int {
	split := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	n := len(split)
	for n > 0 && strings.TrimSpace(split[n-1]) == "" {
		n--
	}
	return n
}

// sliceCaptureLines applies the optional region/lines selection to captured
// content. start/end are 1-based inclusive line numbers; when both are zero the
// region is ignored. lines, when > 0 and no region is given, keeps only the last
// N lines. It preserves a trailing newline when the input had one.
func sliceCaptureLines(content string, start, end, lines int) string {
	if start <= 0 && end <= 0 && lines <= 0 {
		return content
	}

	trailing := strings.HasSuffix(content, "\n")
	body := content
	if trailing {
		body = strings.TrimSuffix(body, "\n")
	}
	split := strings.Split(body, "\n")

	var selected []string
	switch {
	case start > 0 || end > 0:
		lo := start
		if lo <= 0 {
			lo = 1
		}
		hi := end
		if hi <= 0 || hi > len(split) {
			hi = len(split)
		}
		if lo > len(split) || lo > hi {
			return ""
		}
		selected = split[lo-1 : hi]
	case lines > 0:
		// A capture ends at the bottom of the pane, so below the cursor there is
		// always a run of empty rows. Counting those as lines makes "the last 20
		// lines" of a quiet pane twenty blanks, which is never what was wanted.
		// start and end stay row-exact for callers who need the geometry.
		body := split
		for len(body) > 0 && strings.TrimSpace(body[len(body)-1]) == "" {
			body = body[:len(body)-1]
		}
		if lines < len(body) {
			body = body[len(body)-lines:]
		}
		selected = body
	default:
		selected = split
	}

	out := strings.Join(selected, "\n")
	if trailing && out != "" {
		out += "\n"
	}
	return out
}

// paneEndedError is the refusal on a window whose pane ran on another machine
// and cannot come back.
func paneEndedError(e *remotePaneEndedError) *verbError {
	return hintedVerbError(ErrVerbPaneEnded, e.Error(), &VerbHint{
		Command: "tuios list-windows",
		Detail:  "Nothing was sent. The window stays until it is closed; list-windows shows it as ended, with host_ended saying why. Close it, or open a new window on " + e.host + ".",
	})
}
