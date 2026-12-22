package session

import "github.com/Gaurav-Gosain/tuios/internal/tape"

var daemonActionNames = map[string]bool{
	"break_pane":           true,
	"close_workspace":      true,
	"move_workspace_left":  true,
	"move_workspace_right": true,
	"minimize_window":      true,
	"restore_all":          true,
}

var daemonActionStems = []string{"select_window_", "send_to_workspace_", "move_and_follow_"}

// IsDaemonAction reports whether the keymap action name is one the daemon
// runs itself with a TUI attached, when the daemon says so in its welcome.
func IsDaemonAction(name string) bool {
	if daemonActionNames[name] {
		return true
	}
	for _, stem := range daemonActionStems {
		if _, ok := actionDigit(name, stem); ok {
			return true
		}
	}
	return false
}

// IsDirectionAction reports whether name is a batch B action: a focus move,
// a swap or a resize step toward a side (parity gap 1, step 4, batch B). The
// daemon runs one with a TUI attached only where it arranges the layout
// itself, a tiled workspace in the split layout (daemonArranges): in the
// scrolling and master-stack layouts a side means a column or the master,
// which the attached client works out.
func IsDirectionAction(name string) bool {
	if _, ok := directionOf(name, "focus_", "terminal_focus_", "swap_"); ok {
		return true
	}
	_, _, ok := resizeStepOf(name)
	return ok
}

// RunsHeadless reports whether the daemon runs the keymap action name with
// no client attached, so a client with no keymap of its own (guios, the
// phone, the CLI) can send it through run-command.
func RunsHeadless(name string) bool {
	return IsDaemonAction(name) || IsDirectionAction(name) || IsLayoutAction(name) || IsPaneAction(name) ||
		IsSessionAction(name) && name != "set_session_accent" || name == "kill_session" || name == "last_pane"
}

func (d *Daemon) runsAction(sess *Session, command string, args []string) bool {
	switch command {
	case string(tape.CommandTypeAction):
		if len(args) > 1 && (IsFileAction(args[0]) || args[0] == "set_session_accent") {
			return true
		}
		if len(args) != 1 {
			return false
		}
		switch name := args[0]; {
		case isStepAction(name) || IsDirectionAction(name):
			if !d.daemonArranges(sess, sess.GetState().CurrentWorkspace) {
				return false
			}
		case IsLayoutAction(name), IsDaemonAction(name), isMarkAction(name):
		default:
			return false
		}
	case "RotateSplit", "EqualizeSplits", "ToggleTiling", "AddMaster", "RemoveMaster", "SwapWithMaster", "CycleMasterPosition":
		if len(args) != 0 {
			return false
		}
	case string(tape.CommandTypeMinimizeWindow), string(tape.CommandTypeRestoreWindow):
	default:
		return false
	}
	d.clientsMu.RLock()
	defer d.clientsMu.RUnlock()
	for _, cs := range d.clients {
		cs.mu.Lock()
		old := cs.sessionID == sess.ID && cs.isTUIClient && cs.attached && !cs.daemonActions
		cs.mu.Unlock()
		if old {
			return false
		}
	}
	return true
}

// DaemonActions reports whether the daemon runs the actions IsDaemonAction
// names. When it does, the client sends its key for one as an intent and
// takes the result from the state push.
func (c *TUIClient) DaemonActions() bool {
	return c != nil && c.daemonActions.Load()
}

func (d *Daemon) tuiActionIntent(cs *connState, msg *Message) bool {
	cs.mu.Lock()
	tui := cs.isTUIClient
	cs.mu.Unlock()
	if !tui {
		return false
	}
	var p ExecuteCommandPayload
	if err := msg.ParsePayload(&p); err != nil || p.TapeScript != "" {
		return false
	}
	command, args, ok := resolveCommandName(p.CommandType, p.Args)
	if !ok {
		return false
	}
	sess := d.findTargetSession(cs, p.SessionName)
	return sess != nil && d.runsAction(sess, command, args)
}

func (cs *connState) runIntent(f func()) {
	cs.intentOnce.Do(func() {
		cs.intents = make(chan func(), 64)
		go func() {
			for {
				select {
				case f := <-cs.intents:
					f()
				case <-cs.done:
					return
				}
			}
		}()
	})
	cs.intentsQueued.Add(1)
	select {
	case cs.intents <- func() { defer cs.intentsQueued.Add(-1); f() }:
	case <-cs.done:
		cs.intentsQueued.Add(-1)
	}
}

func (d *Daemon) afterIntents(cs *connState, msg *Message, handle func(*connState, *Message) error) error {
	if cs.intentsQueued.Load() == 0 {
		return handle(cs, msg)
	}
	cs.runIntent(d.gated(cs, func() {
		if err := handle(cs, msg); err != nil {
			LogError("Error handling message from %s: %v", cs.clientID, err)
			_ = d.replyError(cs, msg, ErrCodeInternal, err.Error())
		}
	}))
	return nil
}
