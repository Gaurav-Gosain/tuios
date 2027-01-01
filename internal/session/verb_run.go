package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"
)

const captureLastCommand = "last-command-output"

const waitCommandFinished = "command-finished"

const defaultRunTimeout = defaultWaitTimeout

var runFirstPromptWait = 3 * time.Second

func inputEscape(state byte, data []byte) byte {
	if i := bytes.LastIndexByte(data, '\x1b'); i >= 0 {
		state, data = '\x1b', data[i+1:]
	}
	for _, b := range data {
		switch {
		case state == '\x1b' && (b == '[' || b == 'O'):
			state = b
		case (state == '[' || state == 'O') && b >= 0x20 && b <= 0x3f:
		default:
			return 0
		}
	}
	return state
}

func typeRunCommand(ctx context.Context, pane promptPane, command string) error {
	for range 4 {
		if _, err := submitPrompt(ctx, pane, command, harness.DefaultInputProfile()); !errors.Is(err, errPasteModeChanged) {
			return err
		}
	}
	return errPasteModeChanged
}

func (p *PTY) runHasInput() bool {
	p.line.mu.Lock()
	escape, ended, openAt := p.line.escape, p.line.ended, p.line.openAt
	p.line.mu.Unlock()
	_, started, _ := p.shell.promptTimes()
	if escape != 0 || ended && openAt.After(started) {
		return true
	}
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	term := p.terminal
	if term == nil || term.SemanticMarkers() == nil {
		return false
	}
	marks := term.SemanticMarkers().Markers()
	if len(marks) == 0 || marks[len(marks)-1].Type != vt.MarkerCommandStart {
		return false
	}
	m, at := marks[len(marks)-1], term.CursorPosition()
	row := m.AbsLine - term.ScrollbackLen()
	if row > at.Y || row == at.Y && m.Col > at.X {
		return false
	}
	width := term.Width()
	mci, _ := term.(mainCellIntoTerminal)
	var scratch uv.Cell
	first, end := -1, 0
	for y := max(row, 0); y <= at.Y; y++ {
		start := 0
		if y == row {
			start = m.Col
		}
		for x := start; x < width; x++ {
			c := readMainCell(term, mci, x, y, &scratch)
			if c == nil || c.Content == "" || c.Content == " " {
				continue
			}
			if y < at.Y || x < at.X {
				return true
			}
			if c.Style.Attrs&uv.AttrFaint != 0 || c.Style.Fg == ansi.BrightBlack || c.Style.Fg == ansi.IndexedColor(8) {
				continue
			}
			if fg, ok := c.Style.Fg.(ansi.IndexedColor); ok && fg >= 232 {
				continue
			}
			if first < 0 {
				first = x
			}
			end = x + c.Width
		}
	}
	return first >= 0 && (first == at.X || end < width-1)
}

func (p *PTY) runPromptSettling() bool {
	_, _, key := p.line.read()
	ready, ran, shown := p.shell.promptTimes()
	if !ready || !key.After(ran) {
		return false
	}
	return time.Since(key) < promptSubmitQuiet || time.Since(shown) < promptSubmitQuiet || !p.quietFor(promptSubmitQuiet)
}

func shellStarting(f ShellFacts) bool {
	return !f.Seen || (!f.PromptReady && !f.PromptOnly && (f.AtPrompt || !f.Executing && f.CommandSeq == 0))
}

func (d *Daemon) resolveWindowPTY(sess *Session, target string) (WindowState, *PTY, *verbError) {
	w, pty, resolved, err := sess.resolveWindow(target)
	if err != nil {
		return WindowState{}, nil, mapResolveErr(err, sess)
	}
	if pty == nil {
		return WindowState{}, nil, mapResolveErr(errfmt.Errorf("PTY for window %q is gone", resolved), sess)
	}
	return w, pty, nil
}

func shellFactsData(f ShellFacts) map[string]any {
	if !f.Seen {
		return nil
	}
	out := map[string]any{
		"at_prompt":      f.AtPrompt,
		"command_seq":    f.CommandSeq,
		"marks_commands": f.MarksCommands,
	}
	if f.PromptOnly {
		out["prompt_marks_only"] = true
	}
	if f.Running != "" {
		out["running_cmdline"] = f.Running
	}
	if f.CommandSeq > 0 {
		out["last_cmdline"] = f.LastCmdline
		out["last_duration_ms"] = f.LastDuration.Milliseconds()
		if f.LastExit != nil {
			out["last_exit_code"] = *f.LastExit
		}
	}
	return out
}

func commandID(ptyID string, seq uint64) string {
	if ptyID == "" || seq == 0 {
		return ""
	}
	return ptyID + ":" + strconv.FormatUint(seq, 10)
}

func (f ShellFacts) commandID(ptyID string) string {
	seq := f.CommandSeq
	if f.Executing {
		seq++
	}
	return commandID(ptyID, seq)
}

func addShellFacts(sess *Session, data map[string]any) {
	windows, _ := data["windows"].([]map[string]any)
	for _, w := range windows {
		id, _ := w["pty_id"].(string)
		pty := sess.GetPTY(id)
		if pty == nil {
			continue
		}
		facts := pty.ShellFacts()
		maps.Copy(w, shellFactsData(facts))
		if cid := facts.commandID(id); cid != "" && !pty.IsExited() {
			w["command_id"] = cid
			w["command_running"] = facts.Executing
		}
	}
}

func addPaneMeta(sess *Session, data map[string]any) {
	windows, _ := data["windows"].([]map[string]any)
	for _, w := range windows {
		id, _ := w["pty_id"].(string)
		if pty := sess.GetPTY(id); pty != nil {
			addOnePaneMeta(pty, w)
		}
		if win, _ := w["window_id"].(string); win != "" {
			if blocks := sess.rexBlocksOf(win); len(blocks) > 0 {
				w["rex_blocks"] = blocks
			}
		}
	}
}

func addOnePaneMeta(pty *PTY, w map[string]any) {
	m := pty.Meta()
	w["history_rows"] = m.HistoryRows
	w["revision"] = m.Revision
	if pid := pty.ShellPID(); pid > 0 {
		w["pid"] = pid
	}
	if tty := pty.TTYName(); tty != "" {
		w["tty"] = tty
	}
	if pty.keepOpen != nil {
		w["keep_open"] = true
	}
	if pty.IsExited() {
		w["exited"] = true
		exitResult(pty, w)
	}
}

func commandFinishedData(sessionName, window string, ev *streamEvent) map[string]any {
	out := map[string]any{
		"session":     sessionName,
		"window":      window,
		"cmdline":     ev.Cmdline,
		"duration_ms": ev.DurationMS,
		"command_seq": ev.CommandSeq,
	}
	if id := commandID(ev.PTYID, ev.CommandSeq); id != "" {
		out["command_id"] = id
	}
	if ev.ExitCode != nil {
		out["exit_code"] = *ev.ExitCode
	}
	return out
}

func (d *Daemon) prepareCommandFinished(cs *connState, sessionName, window string, commandSeq *uint64, id string, deadline <-chan struct{}) (waitFunc, *verbError) {
	sess, verr := d.resolveVerbSession(cs, sessionName)
	if verr != nil {
		return nil, verr
	}
	if window == "" && commandSeq != nil {
		return nil, invalidParam("command_seq", "command_seq counts one pane's commands, so it needs a window")
	}
	filter := eventFilter{session: sess.Name(), sess: sess, types: map[string]bool{EventCommandFinished: true}}
	var (
		target WindowState
		pty    *PTY
	)
	if window != "" {
		target, pty, verr = d.resolveWindowPTY(sess, window)
		if verr != nil {
			return nil, verr
		}
		filter.ptyID = pty.ID
		filter.types[EventWindowExit] = true
		filter.types[EventWindowClosed] = true
	}
	return func() (any, *verbError) {
		return d.waitCommandFinishedFor(sess, target.ID, pty, filter, commandSeq, id, deadline)
	}, nil
}

func (d *Daemon) waitCommandFinishedFor(sess *Session, window string, pty *PTY, filter eventFilter, commandSeq *uint64, id string, deadline <-chan struct{}) (any, *verbError) {
	sub := d.events.subscribe(filter, defaultEventQueue)
	defer d.events.unsubscribe(sub)

	var baseline uint64
	if pty != nil {
		facts := pty.ShellFacts()
		baseline = facts.CommandSeq
		if id != "" {
			if id != facts.commandID(pty.ID) || sess.GetPTY(pty.ID) != pty || pty.IsExited() {
				return nil, expiredCommandID()
			}
		}
		if commandSeq != nil {
			baseline = *commandSeq
		}
		if facts.CommandSeq > baseline || id != "" && !facts.Executing {
			ev := &streamEvent{PTYID: pty.ID, Cmdline: facts.LastCmdline, DurationMS: facts.LastDuration.Milliseconds(), CommandSeq: facts.CommandSeq, ExitCode: facts.LastExit}
			return waitMatched(waitCommandFinished, commandFinishedData(sess.Name(), window, ev)), nil
		}
	}
	for {
		select {
		case <-deadline:
			hint := &VerbHint{
				Param:  "timeout",
				Detail: "No command finished before the timeout. A pane whose shell does not send OSC 133 marks never reports one; list-windows shows at_prompt for a pane whose shell does.",
			}
			return nil, hintedVerbError(ErrVerbTimeout, "timed out waiting for a command to finish", hint)
		case ev := <-sub.ch:
			switch ev.Type {
			case EventWindowExit, EventWindowClosed:
				return nil, newVerbError(ErrVerbPTYNotFound, "the pane's shell exited before a command finished")
			case EventCommandFinished:
				if pty != nil && ev.CommandSeq <= baseline {
					continue
				}
				if id != "" && (id != commandID(ev.PTYID, ev.CommandSeq) || sess.GetPTY(pty.ID) != pty || pty.IsExited()) {
					return nil, expiredCommandID()
				}
				return waitMatched(waitCommandFinished, commandFinishedData(sess.Name(), ev.Window, ev)), nil
			}
		}
	}
}

func expiredCommandID() *verbError {
	return verbErrParam(ErrVerbConditionFailed, "The command ID expired or does not match this pane.", "command_id", "Check the current ID with tuios list-windows --json.")
}

func commandWaitHint(sess *Session, w WindowState, pty *PTY, f ShellFacts) string {
	wait := "tuios wait-for command-finished " + paneArgs(sess, w.ID)
	if f.Executing {
		return wait + " --command-id " + f.commandID(pty.ID)
	}
	return wait + " --command-seq " + strconv.FormatUint(f.CommandSeq, 10)
}

func noShellIntegration(sess *Session, windowID, window string) *verbError {
	return verbErrCmd(ErrVerbNoShellIntegration, "the shell in window "+echoName(window)+" has not sent OSC 133 marks, so the daemon cannot tell where a command starts and ends", "tuios wait-for window-output "+paneArgs(sess, windowID)+" --pattern <marker>", "Nothing was typed. Turn on the shell's prompt integration (OSC 133), or type with send-text and wait for a marker the command prints.")
}

func promptMarksOnly(window, what string) *verbError {
	return verbErrCmd(ErrVerbNoShellIntegration, "the shell in window "+echoName(window)+" sends prompt marks only: it ran a command without the OSC 133 C mark, so the daemon cannot tell a running command from a prompt", "tuios doctor shell", what+" bash needs 4.4 or newer for the C mark (older bash ignores PS0), and a prompt theme that sends only A needs the full integration. Until then, type with send-text and wait for a marker the command prints.")
}

func (d *Daemon) verbRun(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string   `json:"session"`
		Window  string   `json:"window"`
		Command string   `json:"command"`
		Args    []string `json:"args"`
		Timeout int      `json:"timeout"`
		Lines   int      `json:"lines"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Command != "" && len(p.Args) > 0 {
		return nil, invalidParam("args", "give command or args, not both")
	}
	if p.Command == "" && len(p.Args) == 0 {
		return nil, invalidParam("command", `command is required: the command line to run, e.g. "go test ./..."`)
	}
	for _, r := range p.Command {
		if unicode.IsControl(r) {
			return nil, invalidParam("command", "command is one line with no control characters. Join several commands with ; or &&, or put them in a script")
		}
	}
	if p.Timeout < 0 || p.Lines < 0 {
		return nil, invalidParam("timeout", "timeout and lines cannot be negative")
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	w, pty, verr := d.resolveWindowPTY(sess, p.Window)
	if verr != nil {
		return nil, verr
	}
	timeout := defaultRunTimeout
	if p.Timeout > 0 {
		timeout = time.Duration(p.Timeout) * time.Millisecond
	}

	sub := d.events.subscribe(eventFilter{
		session: sess.Name(),
		sess:    sess,
		ptyID:   pty.ID,
		types: map[string]bool{
			EventPrompt: true, EventCommandStarted: true, EventCommandFinished: true,
			EventWindowExit: true, EventWindowClosed: true,
		},
	}, defaultEventQueue)
	defer d.events.unsubscribe(sub)

	gone, stopGone := askCancel(cs)
	defer stopGone()

	typed := pty.typedSeq.Load()
	facts := pty.ShellFacts()
	if shellStarting(facts) || pty.runPromptSettling() {
		poll := time.NewTicker(promptSubmitPoll)
		defer poll.Stop()
		first := time.NewTimer(runFirstPromptWait)
		defer first.Stop()
	waitFirst:
		for shellStarting(facts) || pty.runPromptSettling() {
			select {
			case <-poll.C:
			case <-first.C:
				facts = pty.ShellFacts()
				break waitFirst
			case <-gone:
				return nil, newVerbError(ErrVerbInternal, "the caller went away")
			case <-d.ctx.Done():
				return nil, newVerbError(ErrVerbInternal, "daemon is shutting down")
			case ev := <-sub.ch:
				if ev.Type == EventWindowExit || ev.Type == EventWindowClosed {
					return nil, newVerbError(ErrVerbPTYNotFound, "the pane's shell exited before it showed a prompt")
				}
			}
			facts = pty.ShellFacts()
		}
	}
	if !facts.Seen {
		return nil, noShellIntegration(sess, w.ID, windowLabelFor(w))
	}
	if !pty.runClaim.CompareAndSwap(false, true) {
		return nil, verbErrCmd(ErrVerbNotAtPrompt, "another run is typing or running in window "+echoName(windowLabelFor(w)), commandWaitHint(sess, w, pty, facts), "Nothing was typed. Wait for that command to finish, then run again, or run in another pane.")
	}
	defer pty.endRun()
	if verr := d.recheckTyping(cs, "run", sess, w.ID); verr != nil {
		return nil, verr
	}
	facts = pty.ShellFacts()
	if facts.PromptOnly {
		return nil, promptMarksOnly(windowLabelFor(w), "Nothing was typed.")
	}
	if !facts.PromptReady {
		msg := "the shell in window " + echoName(windowLabelFor(w)) + " is not at its prompt"
		if facts.Running != "" {
			msg += ": it is running " + strconv.Quote(facts.Running)
		}
		return nil, verbErrCmd(ErrVerbNotAtPrompt, msg, commandWaitHint(sess, w, pty, facts), "Nothing was typed. Wait for the running command to finish, then run again, or run in another pane.")
	}
	if foregroundIsGroup && !shellAtPrompt(pty) {
		return nil, verbErrDetail(ErrVerbNotAtPrompt, "a program other than the shell holds the terminal in window "+echoName(windowLabelFor(w)), "Nothing was typed. Wait for the program to end, then run again, or run in another pane.")
	}
	if len(p.Args) > 0 {
		line, verr := runArgsLine(pty, p.Args)
		if verr != nil {
			return nil, verr
		}
		p.Command = line
	}
	baseline := facts.CommandSeq

	ctx, cancel := context.WithTimeout(d.ctx, timeout)
	defer cancel()
	pty.shell.expect()
	defer pty.shell.stopExpecting()
	ctx = withPasteGuard(ctx, func(bool) *verbError {
		current := pty.ShellFacts()
		if !current.PromptReady || current.CommandSeq != baseline || pty.typedSeq.Load() != typed || pty.runPromptSettling() {
			return verbErrDetail(ErrVerbNotAtPrompt, "The shell prompt changed.", "Check the pane before you try again.")
		}
		if pty.runHasInput() {
			return verbErrDetail(ErrVerbNotAtPrompt, "The shell has pending input.", "Press Ctrl+C to cancel the line. To erase the text, press Ctrl+E, then Ctrl+U.")
		}
		return nil
	})
	ctx = withSubmitGuard(ctx, func() *verbError { return d.recheckTyping(cs, "run", sess, w.ID) })
	if err := typeRunCommand(ctx, pty, p.Command); err != nil {
		return nil, promptWriteError(err)
	}
	LogBasic("run: typed a command in %s of %s", shortID(w.ID), sess.Name())

	for {
		select {
		case <-ctx.Done():
			if d.ctx.Err() != nil {
				return nil, newVerbError(ErrVerbInternal, "daemon is shutting down")
			}
			detail := "The command was typed and is still running; nothing was stopped. Wait for it with the command shown, then read its output with capture-pane --source last-command-output."
			if !facts.Executing {
				detail = "The command was typed and the shell has not reported it running. Look at the pane with capture-pane: the line may sit at the prompt, or the shell may have stopped sending OSC 133 marks."
			}
			return nil, verbErrCmd(ErrVerbTimeout, "timed out waiting for the command to finish", commandWaitHint(sess, w, pty, facts), detail)
		case <-gone:
			return nil, newVerbError(ErrVerbInternal, "the caller went away. The command keeps running")
		case ev := <-sub.ch:
			switch ev.Type {
			case EventWindowExit, EventWindowClosed:
				return nil, newVerbError(ErrVerbPTYNotFound, "the pane's shell exited before the command finished")
			case EventCommandStarted:
				facts.Executing = true
			case EventPrompt:
				if !facts.Executing && pty.ShellFacts().PromptOnly {
					return nil, promptMarksOnly(windowLabelFor(w), "The command was typed and the shell has likely run it, but its exit status and output are not known.")
				}
			case EventCommandFinished:
				if ev.CommandSeq <= baseline {
					continue
				}
				output, truncated, _ := pty.LastCommandOutput(false)
				after := pty.ShellFacts()
				if ev.CommandSeq != baseline+1 || after.CommandSeq != ev.CommandSeq {
					return nil, verbErrDetail(ErrVerbConditionFailed, "A later command replaced the output.", "The command ran. Check the pane before you run it again.")
				}
				if after.implicit {
					output, truncated = "", true
				}
				output = sliceCaptureLines(output, 0, 0, p.Lines)
				res := commandFinishedData(sess.Name(), w.ID, ev)
				res["type"] = "command_result"
				res["output"] = output
				res["truncated"] = truncated
				return res, nil
			}
		}
	}
}

func captureLastCommandOutput(sess *Session, pty *PTY, window string, styled, unwrap, trim bool, start, end, lines int) (any, *verbError) {
	if styled {
		return nil, invalidParam("styled", "last-command-output is plain text. Leave out styled, ansi and resolved")
	}
	facts := pty.ShellFacts()
	output, truncated, ok := pty.LastCommandOutput(unwrap)
	if !facts.Seen || !ok {
		if window == "" {
			window = "focused"
		}
		if facts.Seen {
			return nil, verbErrVerb(ErrVerbNoShellIntegration, "no command has finished in window "+echoName(window)+" since its shell started sending OSC 133 marks", "run", "Run a command in the pane first, or read the screen with source recent.")
		}
		windowID := ""
		for _, w := range sess.GetState().Windows {
			if w.PTYID == pty.ID {
				windowID = w.ID
			}
		}
		return nil, noShellIntegration(sess, windowID, window)
	}
	if trim {
		output = trimCapture(output)
	}
	res := map[string]any{
		"type":        "pane_content",
		"content":     sliceCaptureLines(output, start, end, lines),
		"source":      captureLastCommand,
		"styled":      false,
		"resolved":    false,
		"truncated":   truncated,
		"cmdline":     facts.LastCmdline,
		"command_seq": facts.CommandSeq,
	}
	if facts.LastExit != nil {
		res["exit_code"] = *facts.LastExit
	}
	if unwrap {
		res["unwrapped"] = true
	}
	if trim {
		res["trimmed"] = true
	}
	return res, nil
}

func windowLabelFor(w WindowState) string {
	if w.CustomName != "" {
		return w.CustomName
	}
	return w.ID
}

func runArgsLine(pty *PTY, args []string) (string, *verbError) {
	target := pastequote.Target{GOOS: runtime.GOOS, Program: ForegroundProgram(pty.ShellPID())}
	if info, _, remote := pty.remoteForeground(); remote {
		target = pastequote.Target{Program: agentBaseName(info.comm)}
		if rp, ok := pty.pty.(*remotePane); ok {
			target.Dir, _ = rp.Cwd()
		}
	}
	return quoteRunArgs(target.Dialect(), args)
}

func quoteRunArgs(d pastequote.Dialect, args []string) (string, *verbError) {
	words := make([]string, len(args))
	for i, a := range args {
		text, why := pastequote.Word(d, a)
		if why != "" {
			return "", invalidParam("args", "word "+strconv.Itoa(i+1)+" "+why+". Nothing was typed. Put the whole command line in one word")
		}
		words[i] = text
	}
	return strings.Join(words, " "), nil
}
