package session

import (
	"time"
)

func (c *TUIClient) sendEarlyScreens() error {
	ids := c.EarlyScreens
	c.EarlyScreens = nil
	if len(ids) == 0 {
		return nil
	}
	c.earlyScreens = make(map[string]chan *Message, len(ids))
	for _, id := range ids {
		msg, err := NewMessage(MsgGetTerminalState, &GetTerminalStatePayload{PTYID: id, Packed: true})
		if err != nil {
			return err
		}
		msg.ReqID = c.nextReqID.Add(1)
		ch := make(chan *Message, 1)
		c.pendingResponsesMu.Lock()
		c.pendingByID[msg.ReqID] = &pendingReply{ch: ch}
		c.pendingResponsesMu.Unlock()
		c.earlyScreens[id] = ch
		if err := c.send(msg); err != nil {
			return err
		}
	}
	return nil
}

// TakeEarlyScreens returns the screens EarlyScreens asked for, by pane. It
// needs the read loop. A pane the daemon did not answer for within wait, or
// answered with an error (a pane closed since), is left out.
func (c *TUIClient) TakeEarlyScreens(wait time.Duration) map[string]*TerminalState {
	pending := c.earlyScreens
	c.earlyScreens = nil
	out := make(map[string]*TerminalState, len(pending))
	if len(pending) == 0 {
		return out
	}
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	for id, ch := range pending {
		select {
		case resp := <-ch:
			if resp.Type != MsgTerminalState {
				continue
			}
			var p TerminalStatePayload
			if err := resp.ParsePayload(&p); err != nil || p.PTYID != id || p.State == nil {
				continue
			}
			if err := p.State.CheckPacked(); err != nil {
				continue
			}
			out[id] = p.State
		case <-timeout.C:
			c.dropEarlyScreens(pending)
			return out
		case <-c.done:
			return out
		}
	}
	return out
}

func (c *TUIClient) dropEarlyScreens(pending map[string]chan *Message) {
	c.pendingResponsesMu.Lock()
	defer c.pendingResponsesMu.Unlock()
	for reqID, p := range c.pendingByID {
		for _, ch := range pending {
			if p.ch == ch {
				delete(c.pendingByID, reqID)
			}
		}
	}
}
