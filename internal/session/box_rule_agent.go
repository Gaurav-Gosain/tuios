package session

func (d *Daemon) boxRuleHarness(sess *Session, target *WindowState, pty *PTY) string {
	hid := firstNonEmpty(target.AgentHarness, sess.agentClaimFor(target.ID).harness)
	if hid == "" || pty == nil || pty.IsExited() {
		return hid
	}
	if _, _, remote := pty.remoteForeground(); remote {
		return hid
	}
	pid := pty.ShellPID()
	if pid <= 0 {
		return hid
	}
	if pgid, ok := readForegroundPGID(pid); ok && pgid == pid {
		if _, agent := d.agentMatcher.matchProc(readProcessInfo(pid)); !agent {
			return ""
		}
	}
	return hid
}
