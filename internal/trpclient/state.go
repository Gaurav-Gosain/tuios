package trpclient

import (
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"
	"tuios.dev/trp/state"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

const (
	ackEvery = 20 * time.Millisecond
	ackBytes = 4 << 10
	ackIdle  = time.Second
)

const maxStates = 32

func (c *Client) readDatagrams(conn transport.Conn) {
	for {
		b, err := conn.ReceiveDatagram(conn.Context())
		if err != nil {
			return
		}
		for len(b) > 0 {
			f, rest, err := frame.Parse(b)
			if err != nil {
				break
			}
			b = rest
			if f.Type == frame.TypePaneState {
				c.takeState(f.Body)
			}
		}
	}
}

func (c *Client) readStates(st transport.Stream) {
	defer st.Abort(session.CodeOK)
	r := frame.NewReader(st)
	for {
		f, err := r.Next()
		if err != nil {
			return
		}
		if f.Type == frame.TypePaneState {
			c.takeState(f.Body)
		}
	}
}

func (c *Client) takeState(body []byte) {
	var ps msg.PaneState
	if ps.Unmarshal(body) != nil {
		return
	}
	id, pane, ok := trplink.SplitPaneKey(ps.Pane)
	if !ok {
		return
	}
	c.pmu.Lock()
	b := c.bridges[id]
	c.pmu.Unlock()
	if b != nil {
		b.applyState(pane, &ps)
	}
}

func (b *bridge) applyState(name string, ps *msg.PaneState) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended {
		return
	}
	p := b.pane(name)
	var base *state.Screen
	if ps.BaseSeq != 0 {
		base = p.states[ps.BaseSeq]
		if base == nil {
			b.sendAckLocked(name, p)
			return
		}
	}
	scr, err := state.Apply(base, ps)
	if err != nil {
		return
	}
	if p.states == nil {
		p.states = map[uint64]*state.Screen{}
	}
	p.states[ps.NewSeq] = scr
	for seq := range p.states {
		if seq < ps.BaseSeq && ps.BaseSeq != 0 {
			delete(p.states, seq)
		}
	}
	for len(p.states) > maxStates {
		oldest := ps.NewSeq
		for seq := range p.states {
			oldest = min(oldest, seq)
		}
		delete(p.states, oldest)
	}
	p.ackSeq = max(p.ackSeq, ps.NewSeq)
	b.sendAckLocked(name, p)
	if ps.NewSeq < p.recv || (p.shown != nil && ps.NewSeq == p.shownSeq && p.shown.Equal(scr)) {
		return
	}
	if len(p.paint) == 0 {
		p.repaintAt, p.repaintFrom = 0, p.shown
	}
	next := state.Repaint(p.shown, scr)
	if len(p.paint)+len(next) > maxPaint {
		p.paint = p.paint[:p.repaintAt]
		next = state.Repaint(p.repaintFrom, scr)
	}
	p.paint = append(p.paint, next...)
	p.shown, p.shownSeq = scr, ps.NewSeq
	p.buf, p.jumps = nil, nil
	p.recv = max(p.recv, ps.NewSeq)
	p.delivered = max(p.delivered, ps.NewSeq)
	b.states++
	b.cond.Broadcast()
}

func (b *bridge) noteOutputLocked(name string, p *paneState) {
	if !b.stateSync {
		return
	}
	gap := ackEvery
	if p.recv-p.ackOut < ackBytes {
		gap = ackIdle
	}
	since := time.Since(p.ackAt)
	if since >= gap {
		b.sendAckLocked(name, p)
		return
	}
	if p.ackTimer == nil {
		p.ackTimer = time.AfterFunc(gap-since, func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			p.ackTimer = nil
			if !b.ended {
				b.sendAckLocked(name, p)
			}
		})
	}
}

func (b *bridge) sendAckLocked(name string, p *paneState) {
	conn := b.conn
	if conn == nil || !b.stateSync {
		return
	}
	p.ackAt, p.ackOut = time.Now(), p.recv
	ack := msg.PaneStateAck{Pane: trplink.PaneKey(b.id, name), Seq: p.ackSeq, Output: p.recv}
	fr, err := frame.Append(nil, frame.TypePaneStateAck, ack.AppendProto(nil))
	if err == nil {
		_ = conn.SendDatagram(fr)
	}
}
