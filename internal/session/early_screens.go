package session

import (
	"bytes"
	"compress/flate"
	"encoding/gob"
	"io"
	"reflect"
	"sync"
	"time"
)

// VisibleWorkspaceScreens requests the visible panes when no previous
// visit has supplied their PTY IDs. Use it alone in EarlyScreens.
const VisibleWorkspaceScreens = ""

const (
	screenBatchLimit    = 1 << 20
	screenBatchRawLimit = 16 << 20
)

type visibleScreenBatch struct {
	Screens  [][]byte
	Deflated []byte
}

func (b *visibleScreenBatch) snapshots() []TerminalStatePayload {
	if len(b.Deflated) == 0 || len(b.Deflated) > screenBatchLimit {
		return nil
	}
	r := flate.NewReader(bytes.NewReader(b.Deflated))
	defer r.Close()
	lr := &io.LimitedReader{R: r, N: screenBatchRawLimit + 1}
	registerGobTypes()
	var items []TerminalStatePayload
	dec := gob.NewDecoder(lr)
	if dec.Decode(&items) != nil || len(items) > 32 || dec.DecodeValue(reflect.Value{}) != io.EOF || lr.N == 0 {
		return nil
	}
	return items
}

// VisibleScreens decodes the snapshots in a visible workspace reply.
// A request for history ignores preview-only replies from older daemons.
func (m *Message) VisibleScreens(history bool) map[string]*TerminalState {
	var batch visibleScreenBatch
	if m.Type != MsgTerminalState || m.ParsePayload(&batch) != nil {
		return nil
	}
	if history {
		if len(batch.Deflated) == 0 {
			return nil
		}
		items := batch.snapshots()
		if len(items) == 0 {
			return nil
		}
		out := make(map[string]*TerminalState, len(items))
		for i := range items {
			p := &items[i]
			if p.PTYID == "" || p.State == nil || p.State.CheckPacked() != nil {
				continue
			}
			out[p.PTYID] = p.State
		}
		return out
	}
	out := make(map[string]*TerminalState, len(batch.Screens))
	for _, data := range batch.Screens {
		takeScreen(out, "", &Message{Type: MsgTerminalState, Payload: data})
	}
	return out
}

func (s *Session) visibleScreens(history bool) *visibleScreenBatch {
	limit, scrollback := 16, -1
	if history {
		limit, scrollback = 32, 0
	}
	s.stateMu.RLock()
	var ids []string
	for _, w := range s.state.Windows {
		if !w.Minimized && w.Workspace == s.state.CurrentWorkspace && w.PTYID != "" {
			ids = append(ids, w.PTYID)
			if len(ids) == limit {
				break
			}
		}
	}
	s.stateMu.RUnlock()

	if !history {
		batch := &visibleScreenBatch{}
		left := screenBatchLimit
		for _, id := range ids {
			pty := s.GetPTY(id)
			if pty == nil {
				continue
			}
			st, _ := pty.terminalStatePacked(scrollback, 0, false)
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

	type captured struct {
		id     string
		st     *TerminalState
		finish func()
	}
	caps := make([]captured, 0, len(ids))
	for _, id := range ids {
		pty := s.GetPTY(id)
		if pty == nil {
			continue
		}
		st, finish, gfx := pty.captureTerminalStatePacked(scrollback, 0, true)
		if st == nil || len(gfx.kitty) != 0 || len(gfx.sixels) != 0 || gfx.remap {
			continue
		}
		caps = append(caps, captured{id: id, st: st, finish: finish})
	}
	var wg sync.WaitGroup
	for i := range caps {
		c := &caps[i]
		wg.Go(func() { c.finish() })
	}
	wg.Wait()

	items := make([]TerminalStatePayload, 0, len(caps))
	rawEst := 0
	for _, c := range caps {
		est := len(c.st.PackedScreen) + len(c.st.PackedScrollback) + len(c.st.PackedMain) + 512
		if rawEst+est > screenBatchRawLimit {
			continue
		}
		rawEst += est
		items = append(items, TerminalStatePayload{PTYID: c.id, State: c.st})
	}
	deflateItems := func(list []TerminalStatePayload) ([]byte, bool) {
		var buf bytes.Buffer
		w, err := flate.NewWriter(&buf, flate.BestSpeed)
		if err != nil {
			return nil, false
		}
		registerGobTypes()
		cw := &batchCountWriter{w: w}
		if err := gob.NewEncoder(cw).Encode(list); err != nil || w.Close() != nil {
			return nil, false
		}
		if cw.n > screenBatchRawLimit || buf.Len() > screenBatchLimit {
			return nil, false
		}
		return buf.Bytes(), true
	}
	for len(items) > 0 {
		if deflated, ok := deflateItems(items); ok {
			batch := &visibleScreenBatch{Deflated: deflated}
			if data, err := encodePayload(batch); err == nil && len(data) <= screenBatchLimit {
				return batch
			}
		}
		items = items[:len(items)/2]
	}
	return &visibleScreenBatch{}
}

type batchCountWriter struct {
	w io.Writer
	n int
}

func (c *batchCountWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += n
	return n, err
}

func (c *TUIClient) sendEarlyScreens() error {
	ids := c.EarlyScreens
	c.EarlyScreens = nil
	if len(ids) == 0 {
		return nil
	}
	c.earlyScreens = make(map[string]chan *Message, len(ids))
	for _, id := range ids {
		msg, err := NewMessage(MsgGetTerminalState, &GetTerminalStatePayload{PTYID: id, Packed: true, IncludeScrollback: c.EarlyHistory, Visible: id == VisibleWorkspaceScreens})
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
	history := c.EarlyHistory
	c.EarlyHistory = false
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
				for pane, state := range resp.VisibleScreens(history) {
					out[pane] = state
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
