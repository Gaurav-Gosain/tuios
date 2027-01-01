package session

import "time"

const silentAnswerWait = 25 * time.Millisecond

func (cs *connState) silent() bool {
	at := cs.silentAt.Load()
	return at != 0 && at == cs.heard.Load()+1
}

func (cs *connState) noteNoAnswer(heard uint64) {
	if cs != nil {
		cs.silentAt.Store(heard + 1)
	}
}

func (d *Daemon) hearing(sessionID string) (*connState, uint64) {
	tui := d.answeringClient(sessionID)
	if tui == nil {
		return nil, 0
	}
	return tui, tui.heard.Load()
}

func (d *Daemon) answeringClient(sessionID string) *connState {
	return d.pickTUIClient(sessionID, true)
}
