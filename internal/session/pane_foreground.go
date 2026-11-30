package session

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
)

const (
	foregroundShell        = "shell"
	foregroundProgramState = "program"
	foregroundUnknown      = "unknown"
)

type paneForeground struct {
	shellPID int
	pgid     int
	state    string
	procs    []herdrProcessItem
}

func readPaneForeground(pty *PTY, shell string, full bool) paneForeground {
	fg := paneForeground{state: foregroundUnknown}
	if pty == nil {
		return fg
	}
	fg.shellPID = pty.ShellPID()
	if fg.shellPID <= 0 || pty.IsExited() {
		return fg
	}
	pgid, ok := foregroundPGID(fg.shellPID)
	if !ok || pgid <= 0 {
		return fg
	}
	// On Windows the leader is a pid and not a group, and a client would
	// signal it as one.
	if foregroundIsGroup {
		fg.pgid = pgid
	}
	leader := readProcessInfo(pgid)
	leader.pid = pgid
	procs := []foregroundInfo{leader}
	if walk := foregroundGroup(pgid, agentGroupWalkLimit, agentGroupWalkDepth); walk != nil {
		for p := range walk {
			procs = append(procs, p)
		}
	}
	for _, p := range procs {
		if p.comm == "" && len(p.argv) == 0 {
			continue
		}
		item := herdrProcessItem{PID: p.pid, Name: p.comm}
		if item.Name == "" && len(p.argv) > 0 {
			item.Name = agentBaseName(p.argv[0])
		}
		if full {
			item.Argv, item.Cmdline = p.argv, strings.Join(p.argv, " ")
			if len(p.argv) > 0 {
				item.Argv0 = p.argv[0]
			}
			item.Cwd, _ = ptyspawn.ProcessCwd(p.pid)
		}
		fg.procs = append(fg.procs, item)
	}
	switch {
	case leader.comm == "" && len(leader.argv) == 0:
	case pgid != fg.shellPID, len(procs) > 1, foregroundCommand(leader, true, shell) != "":
		fg.state = foregroundProgramState
	case !foregroundIsGroup:
		// On Windows a shell with no console child is often busy all the
		// same, so the shell alone is not a prompt.
	default:
		fg.state = foregroundShell
	}
	return fg
}

func (d *Daemon) seesArguments(cs *connState, sess *Session, windowID string) bool {
	pa := d.paneAuthority(cs)
	if pa == nil || pa.window == windowID {
		return true
	}
	return (pa.grants.Has(GrantAdmin) || pa.grants.Has(GrantWrite)) && d.paneWriteReach(pa, sess.Name()) == ""
}

func (d *Daemon) addForeground(cs *connState, sess *Session, win *WindowState, entry map[string]any) {
	fg := readPaneForeground(sess.GetPTY(win.PTYID), agentBaseName(sess.getShell()), d.seesArguments(cs, sess, win.ID))
	entry["foreground_state"] = fg.state
	if fg.pgid > 0 {
		entry["foreground_process_group_id"] = fg.pgid
	}
	if len(fg.procs) > 0 {
		entry["foreground_processes"] = fg.procs
	}
}
