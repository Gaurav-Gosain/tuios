package session

import (
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// ClientAwayPayload is the body of MsgClientAway.
type ClientAwayPayload struct {
	Away bool `json:"away"`
}

func (d *Daemon) handleClientAway(cs *connState, msg *Message) error {
	var p ClientAwayPayload
	if err := msg.ParsePayload(&p); err != nil {
		return errfmt.Errorf("invalid client away payload: %w", err)
	}
	cs.mu.Lock()
	cs.away = p.Away
	cs.mu.Unlock()
	return nil
}
