package session

import (
	"time"
)

// VisibleWorkspaceScreens requests the visible panes when no previous
// visit has supplied their PTY IDs. Use it alone in EarlyScreens.
const VisibleWorkspaceScreens = ""

type visibleScreenBatch struct {
	Screens [][]byte
}

func (s *Session) visibleScreens() *visibleScreenBatch {
	s.stateMu.RLock()
	var ids []string
	for _, w := range s.state.Windows {
		if !w.Minimized && w.Workspace == s.state.CurrentWorkspace && w.PTYID != "" {
			ids = append(ids, w.PTYID)
			if len(ids) == 16 {
				break
			}
		}
	}
	s.stateMu.RUnlock()

	batch := &visibleScreenBatch{}
	left := 1 << 20
	for _, id := range ids {
		pty := s.GetPTY(id)
		if pty == nil {
			continue
		}
		st, _ := pty.terminalStatePacked(-1, 0, 0, false)
		if st == nil {
			continue
		}
		data, err := encodePayload(&TerminalStatePayload{PTYID: id, State: st})
		if err != nil || len(data) > left {
			break
		}
		batch.Screens = append(batch.Screens, data)
		left -= len(data)
	}
	return batch
}

func (c *TUIClient) sendEarlyScreens() error {
	ids := c.EarlyScreens
	c.EarlyScreens = nil
	if len(ids) == 0 {
		return nil
	}
	c.earlyScreens = make(map[string]chan *Message, len(ids))
	for _, id := range ids {
		msg, err := NewMessage(MsgGetTerminalState, &GetTerminalStatePayload{PTYID: id, Packed: true, Visible: id == VisibleWorkspaceScreens})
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
			if id == VisibleWorkspaceScreens {
				var batch visibleScreenBatch
				if resp.ParsePayload(&batch) == nil {
					for _, data := range batch.Screens {
						takeScreen(out, "", &Message{Type: MsgTerminalState, Payload: data})
					}
				}
			} else {
				takeScreen(out, id, resp)
			}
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

func takeScreen(out map[string]*TerminalState, want string, resp *Message) {
	var p TerminalStatePayload
	if resp.ParsePayload(&p) != nil || p.PTYID == "" || (want != "" && want != p.PTYID) || p.State == nil || p.State.CheckPacked() != nil {
		return
	}
	out[p.PTYID] = p.State
}
