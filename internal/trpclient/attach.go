package trpclient

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"
	"tuios.dev/trp/state"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// AttachBacklog limits the bytes queued in each direction of an attach.
const AttachBacklog = 16 << 20

const maxQueuedMessages = 4096

const maxPaneBuf = 4 << 20

const outputChunk = 32 << 10

const (
	maxPaneInserts = 8192
	maxPaneMarks   = 4096
	maxPaneJumps   = 4096
	maxPaint       = 1 << 20
)

var imageWait = 30 * time.Second

const activityEvery = time.Second

// Attach opens an attach of a full tuios client and returns the connection
// the client speaks the attach protocol on, as on the local socket. Pane
// output and input go on streams of their own. The attach goes on after a
// lost connection, with no lost output.
func (c *Client) Attach() (net.Conn, error) { return c.attach(nil) }

// AttachLink is Attach for a host link. open is what the hub says about the
// process that asked for the attach. The server attaches with the identity
// and the rights of a link stream that OpenLink opens with the same open.
func (c *Client) AttachLink(open federation.StreamOpen) (net.Conn, error) {
	link, err := jsonx.Marshal(linkOpen{Human: open.Human, From: open.From})
	if err != nil {
		return nil, err
	}
	if len(link) > session.MaxLinkOpen {
		return nil, errfmt.Errorf("the link stream header is %d bytes, more than %d", len(link), session.MaxLinkOpen)
	}
	return c.attach(link)
}

func (c *Client) attach(link []byte) (net.Conn, error) {
	local, remote := net.Pipe()
	b := &bridge{c: c, link: link, id: rand.Uint64() | 1, local: local, remote: remote, out: trplink.NewOutbox(AttachBacklog), panes: map[string]*paneState{}, inputs: map[string]*inputLane{}, predictors: map[string]*predictor{}}
	b.cond = sync.NewCond(&b.mu)
	c.pmu.Lock()
	c.bridges[b.id] = b
	c.pmu.Unlock()
	go b.readLocal()
	go b.pump()
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	conn, _, err := c.waitUp(ctx)
	if err != nil {
		b.end(err)
		return nil, err
	}
	b.join(conn, false)
	return &attachConn{Conn: local, b: b}, nil
}

type jump struct{ at, to uint64 }

type paneState struct {
	delivered  uint64
	recv       uint64
	buf        []byte
	gen        uint64
	jumps      []jump
	paint      []byte
	inserts    []imageInsert
	refsAtRecv int

	missing      *imageInsert
	missingSince time.Time
	missingConn  transport.Conn
	missingTimer *time.Timer

	repaintAt   int
	repaintFrom *state.Screen

	marks       []uint64
	marksAtRecv int
	early       []uint64
	markTimer   *time.Timer
	markGen     uint64

	states   map[uint64]*state.Screen
	shown    *state.Screen
	shownSeq uint64
	ackSeq   uint64
	ackAt    time.Time
	ackOut   uint64
	ackTimer *time.Timer
}

type inputLane struct {
	mu      sync.Mutex
	log     *session.InputLog
	sender  *session.InputSender
	st      transport.Stream
	opening bool
	ended   bool

	waiting  []byte
	flushing bool
	full     bool
}

const (
	maxWaitingInput = 512 << 10
	flushInputEvery = 20 * time.Millisecond
)

func (l *inputLane) sendLocked(data []byte) error {
	if l.sender == nil {
		_, err := l.log.Add(data)
		return err
	}
	err := l.sender.Send(data)
	if err != nil && !errors.Is(err, session.ErrInputFull) {
		l.sender, err = nil, nil
	}
	return err
}

func (l *inputLane) takeLocked(data []byte) (taken bool) {
	if l.full {
		return false
	}
	if len(l.waiting) == 0 && l.sendLocked(data) == nil {
		return true
	}
	if len(l.waiting)+len(data) > maxWaitingInput {
		l.full = true
		return false
	}
	l.waiting = append(l.waiting, data...)
	return true
}

func (l *inputLane) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ended = true
	if l.st != nil {
		_ = l.st.Close()
	}
}

type bridge struct {
	c      *Client
	id     uint64
	link   []byte
	local  net.Conn
	remote net.Conn
	out    *trplink.Outbox
	in     trplink.Inbox

	mu        sync.Mutex
	cond      *sync.Cond
	queue     []trplink.Message
	queueSize int
	panes     map[string]*paneState
	inputs    map[string]*inputLane
	conn      transport.Conn
	attachSt  *detachStream
	attachEnd chan struct{}
	ended     bool
	err       error
	gaps      int
	stateSync bool
	states    int

	checkInput atomic.Bool

	wmu            sync.Mutex
	predMu         sync.Mutex
	predictors     map[string]*predictor
	predictTicking bool
	predictLatch   bool
}

func (b *bridge) paneSeqs() []session.PaneSeq {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]session.PaneSeq, 0, len(b.panes))
	for name, p := range b.panes {
		seq := p.recv
		if len(p.inserts) > 0 {
			seq = min(seq, p.inserts[0].at)
		}
		out = append(out, session.PaneSeq{Pane: trplink.PaneKey(b.id, name), Seq: seq})
	}
	return out
}

func (b *bridge) pane(name string) *paneState {
	p := b.panes[name]
	if p == nil {
		p = &paneState{}
		b.panes[name] = p
	}
	return p
}

func (b *bridge) connected(conn transport.Conn) { b.join(conn, true) }

func (b *bridge) join(conn transport.Conn, move bool) {
	b.mu.Lock()
	if b.ended || b.conn == conn || (b.conn != nil && !move) {
		b.mu.Unlock()
		return
	}
	b.conn = conn
	b.stateSync = b.c.stateSyncOn()
	lanes := maps.Clone(b.inputs)
	b.mu.Unlock()
	go b.runAttach(conn)
	for name, lane := range lanes {
		lane.mu.Lock()
		lane.sender, lane.opening = nil, true
		lane.mu.Unlock()
		go b.openInput(conn, name, lane)
	}
}

func (b *bridge) runAttach(conn transport.Conn) {
	st, err := openStream(conn.Context(), conn, session.StreamOpen{Family: uint32(frame.FamilyAttach), Transfer: b.id, Link: b.link}, nil)
	if err != nil {
		b.lost(conn, err)
		return
	}
	end := make(chan struct{})
	defer close(end)
	ds := &detachStream{Stream: st}
	b.mu.Lock()
	b.attachSt, b.attachEnd = ds, end
	b.mu.Unlock()
	err = trplink.Run(conn.Context(), ds, b.out, &b.in, b.deliver)
	if pe, ok := errors.AsType[*trplink.PeerError](err); ok {
		b.end(pe)
		return
	}
	b.lost(conn, err)
}

func (b *bridge) lost(conn transport.Conn, err error) {
	ended := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, transport.ErrStreamReset)
	if ended && conn.Context().Err() == nil {
		b.end(&trplink.PeerError{Message: trplink.ReasonAttachEnd})
	}
}

func (c *Client) resumedNotice() {
	c.pmu.Lock()
	bridges := slices.Collect(maps.Values(c.bridges))
	c.pmu.Unlock()
	for _, b := range bridges {
		text := "The host is connected again."
		if b.checkInput.Swap(false) {
			text += " Check the pane for missing input."
		}
		b.notice(text)
	}
}

func (b *bridge) notice(text string) {
	msg, err := tuiosession.NewMessage(tuiosession.MsgRemoteCommand, &tuiosession.RemoteCommandPayload{CommandType: "notice", TapeArgs: []string{text}})
	if err == nil {
		b.localMessage(msg)
	}
}

func (b *bridge) localMessage(msg *tuiosession.Message) {
	var buf bytes.Buffer
	if tuiosession.WriteMessage(&buf, msg) == nil {
		_ = b.deliver(trplink.Message{Data: buf.Bytes()})
	}
}

func (b *bridge) deliver(m trplink.Message) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for !b.ended && len(b.queue) > 0 && (len(b.queue) >= maxQueuedMessages || b.queueSize+len(m.Data) > AttachBacklog) {
		b.cond.Wait()
	}
	if b.ended {
		return b.err
	}
	b.queueSize += len(m.Data)
	b.queue = append(b.queue, m)
	b.cond.Broadcast()
	return nil
}

func (b *bridge) readPane(st transport.Stream) {
	defer st.Abort(session.CodeOK)
	po, err := session.ReadPaneOutput(st)
	if err != nil {
		return
	}
	b.mu.Lock()
	p := b.pane(po.Pane)
	p.gen++
	b.cond.Broadcast()
	gen := p.gen
	at := po.Seq
	resynced := false
	switch {
	case po.Replay != nil:
		resynced = p.shown != nil
		p.buf, p.jumps = nil, nil
		p.inserts, p.refsAtRecv = nil, 0
		if len(p.paint)+len(po.Replay) > maxPaint {
			p.paint = nil
		}
		p.paint = append(p.paint, po.Replay...)
		p.repaintAt, p.repaintFrom = len(p.paint), nil
		p.recv, p.delivered = po.Seq, po.Seq
		p.shown, p.shownSeq, p.states = nil, 0, nil
		p.marks, p.marksAtRecv, p.early = nil, 0, nil
		b.cond.Broadcast()
	case po.Seq > p.recv:
		if len(p.jumps) >= maxPaneJumps {
			p.buf, p.jumps = nil, nil
			p.delivered = p.recv
			resynced = true
		}
		p.jumps = append(p.jumps, jump{at: p.recv, to: po.Seq})
		b.gaps++
		b.c.opts.Logf("trp: the server no longer held %d bytes of the output of pane %s", po.Seq-p.recv, po.Pane)
		p.recv = po.Seq
		p.refsAtRecv = 0
		p.marksAtRecv = 0
	}
	b.mu.Unlock()
	if resynced {
		b.askForFrame(po.Pane)
	}
	po.InputAck = func(seq uint64) { b.ackInput(po.Pane, seq) }
	var refSeq uint64
	refN := 0
	po.Ref = func(ref session.ImageRef) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if p.gen != gen || ref.Seq < p.recv {
			return
		}
		if ref.Seq != refSeq {
			refSeq, refN = ref.Seq, 0
		}
		refN++
		if refN <= p.refsAtRecv {
			return
		}
		p.refsAtRecv++
		for len(p.inserts) >= maxPaneInserts && p.gen == gen && !b.ended {
			b.cond.Wait()
		}
		if p.gen != gen || b.ended || ref.Seq < p.recv {
			return
		}
		p.inserts = append(p.inserts, imageInsert{at: ref.Seq, hash: string(ref.Hash), keys: ref.Keys})
		b.cond.Broadcast()
	}
	var markSeq uint64
	markN := 0
	po.Mark = func(seq uint64) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if p.gen != gen || seq < p.recv {
			return
		}
		if seq != markSeq {
			markSeq, markN = seq, 0
		}
		markN++
		if markN <= p.marksAtRecv {
			return
		}
		p.marksAtRecv++
		b.addMarkLocked(po.Pane, p, seq)
	}
	buf := make([]byte, outputChunk)
	for {
		n, err := po.Read(buf)
		if n > 0 {
			data := buf[:n]
			b.mu.Lock()
			if p.gen != gen || b.ended {
				b.mu.Unlock()
				return
			}
			from := at
			at += uint64(n)
			if from < p.recv {
				data = data[min(p.recv-from, uint64(len(data))):]
			}
			p.buf = append(p.buf, data...)
			p.recv = max(p.recv, at)
			b.noteOutputLocked(po.Pane, p)
			if len(data) > 0 {
				p.refsAtRecv = 0
				p.marksAtRecv = 0
				p.early = sortx.DeleteFunc(p.early, func(seq uint64) bool { return seq < p.recv })
			}
			b.cond.Broadcast()
			for len(p.buf) > maxPaneBuf && p.gen == gen && !b.ended {
				b.cond.Wait()
			}
			b.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (b *bridge) askForFrame(pane string) {
	m, err := tuiosession.NewMessage(tuiosession.MsgPTYLag, &tuiosession.PTYLagPayload{PTYID: pane})
	if err != nil {
		return
	}
	var buf bytes.Buffer
	if tuiosession.WriteMessage(&buf, m) != nil {
		return
	}
	_ = b.out.Add(trplink.Message{Data: buf.Bytes()})
}

func (b *bridge) ackInput(pane string, seq uint64) {
	b.mu.Lock()
	lane := b.inputs[pane]
	b.mu.Unlock()
	if lane != nil {
		lane.log.Ack(seq)
	}
}

func (b *bridge) holdFor(name string) (uint64, bool) {
	for _, m := range b.queue {
		if m.Pane == name {
			return m.PaneSeq, true
		}
	}
	return 0, false
}

func (b *bridge) pumpFailedLocked(err error) {
	if errors.Is(err, io.ErrClosedPipe) {
		return
	}
	b.endLocked(err)
}

func replacesScreen(data []byte) bool {
	if len(data) < 5 {
		return false
	}
	t := tuiosession.MessageType(data[4])
	return t == tuiosession.MsgPTYFrame || t == tuiosession.MsgTerminalState
}

var markWait = time.Second

func (b *bridge) addMarkLocked(name string, p *paneState, seq uint64) {
	if i := slices.Index(p.early, seq); i >= 0 {
		p.early = slices.Delete(p.early, i, i+1)
		return
	}
	if len(p.marks) >= maxPaneMarks {
		return
	}
	p.marks = append(p.marks, seq)
	b.armMarkLocked(name, p)
	b.cond.Broadcast()
}

func (b *bridge) armMarkLocked(name string, p *paneState) {
	if p.markTimer != nil || len(p.marks) == 0 {
		return
	}
	at := p.marks[0]
	p.markGen++
	g := p.markGen
	p.markTimer = time.AfterFunc(markWait, func() { b.markExpired(name, p, g, at) })
}

func (b *bridge) markExpired(name string, p *paneState, g, at uint64) {
	b.mu.Lock()
	if p.markGen != g || p.markTimer == nil {
		b.mu.Unlock()
		return
	}
	p.markTimer = nil
	if b.ended || len(p.marks) == 0 || p.marks[0] != at {
		b.armMarkLocked(name, p)
		b.mu.Unlock()
		return
	}
	p.marks = nil
	b.cond.Broadcast()
	b.mu.Unlock()
	b.c.opts.Logf("trp: no screen state came for the output of pane %s at %d", name, at)
	b.askForFrame(name)
}

func (b *bridge) screenAtLocked(name string, p *paneState, seq uint64) {
	i := slices.Index(p.marks, seq)
	if i < 0 {
		if seq >= p.recv && len(p.early) < maxPaneMarks {
			p.early = append(p.early, seq)
		}
		return
	}
	p.marks = slices.Delete(p.marks, i, i+1)
	if i == 0 && p.markTimer != nil {
		p.markTimer.Stop()
		p.markTimer = nil
		b.armMarkLocked(name, p)
	}
}

func (b *bridge) imageLostLocked(p *paneState, ins imageInsert) bool {
	now := time.Now()
	if p.missing == nil || *p.missing != ins || p.missingConn != b.conn {
		p.missing, p.missingSince, p.missingConn = &ins, now, b.conn
	}
	quiet, idle := b.c.images.quietSince()
	if !idle || (b.conn != nil && b.conn.Context().Err() != nil) {
		p.missingSince = now
	} else if quiet.After(p.missingSince) {
		p.missingSince = quiet
	}
	left := imageWait - now.Sub(p.missingSince)
	if left <= 0 {
		p.missing = nil
		return true
	}
	if p.missingTimer == nil {
		p.missingTimer = time.AfterFunc(left, func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			p.missingTimer = nil
			b.cond.Broadcast()
		})
	}
	return false
}

func (b *bridge) pump() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for !b.ended {
		if len(b.queue) > 0 {
			m := b.queue[0]
			if m.Pane == "" || b.pane(m.Pane).delivered >= m.PaneSeq {
				b.queueSize -= len(m.Data)
				b.queue[0] = trplink.Message{}
				b.queue = b.queue[1:]
				if m.Pane != "" && replacesScreen(m.Data) {
					p := b.pane(m.Pane)
					b.screenAtLocked(m.Pane, p, m.PaneSeq)
					if p.delivered > m.PaneSeq {
						b.cond.Broadcast()
						continue
					}
				}
				b.mu.Unlock()
				err := b.writeMessage(m.Pane, m.Data)
				b.mu.Lock()
				if err != nil {
					b.pumpFailedLocked(err)
					return
				}
				b.cond.Broadcast()
				continue
			}
		}
		wrote := false
		for name, p := range b.panes {
			if len(p.paint) > 0 {
				data := p.paint
				p.paint = nil
				b.mu.Unlock()
				err := b.writePane(name, data)
				b.mu.Lock()
				if err != nil {
					b.pumpFailedLocked(err)
					return
				}
				wrote = true
				break
			}
			for len(p.jumps) > 0 && p.delivered >= p.jumps[0].at {
				p.delivered = p.jumps[0].to
				p.jumps = p.jumps[1:]
			}
			for len(p.marks) > 0 && p.marks[0] < p.delivered {
				p.marks = p.marks[1:]
			}
			if len(p.inserts) > 0 && p.inserts[0].at <= p.delivered {
				ins := p.inserts[0]
				img, ok := b.c.images.get(ins.hash)
				if !ok && !b.imageLostLocked(p, ins) {
					continue
				}
				p.inserts = p.inserts[1:]
				b.cond.Broadcast()
				if !ok {
					b.c.opts.Logf("trp: image %x of pane %s did not come. The pane goes on without it.", ins.hash[:min(4, len(ins.hash))], name)
					wrote = true
					break
				}
				b.mu.Unlock()
				err := b.writeImage(name, ins.keys, img)
				b.mu.Lock()
				if err != nil {
					b.pumpFailedLocked(err)
					return
				}
				wrote = true
				break
			}
			limit := uint64(len(p.buf))
			if len(p.jumps) > 0 {
				limit = min(limit, p.jumps[0].at-p.delivered)
			}
			if len(p.inserts) > 0 {
				limit = min(limit, p.inserts[0].at-p.delivered)
			}
			if len(p.marks) > 0 {
				limit = min(limit, p.marks[0]-p.delivered)
			}
			if hold, ok := b.holdFor(name); ok {
				if hold <= p.delivered {
					limit = 0
				} else {
					limit = min(limit, hold-p.delivered)
				}
			}
			if limit == 0 {
				continue
			}
			n := min(limit, outputChunk)
			data := append([]byte(nil), p.buf[:n]...)
			p.buf = p.buf[n:]
			p.delivered += n
			b.cond.Broadcast()
			b.mu.Unlock()
			err := b.writePane(name, data)
			b.mu.Lock()
			if err != nil {
				b.pumpFailedLocked(err)
				return
			}
			wrote = true
			break
		}
		if !wrote {
			b.cond.Wait()
		}
	}
}

func (b *bridge) readLocal() {
	var activityAt time.Time
	for {
		m, err := tuiosession.ReadMessage(b.remote)
		if err != nil {
			b.finish()
			return
		}
		if m.Type == tuiosession.MsgInput {
			pane, data, err := tuiosession.ParseBinaryPTYMessage(m.Payload)
			if err == nil {
				b.input(pane, data)
				continue
			}
		}
		if m.Type == tuiosession.MsgClientActivity {
			now := time.Now()
			if now.Sub(activityAt) < activityEvery {
				continue
			}
			activityAt = now
		}
		if err := b.forward(m); err != nil {
			b.end(err)
			return
		}
	}
}

func (b *bridge) forward(m *tuiosession.Message) error {
	down := b.c.Down() > 0
	if down && m.Type == tuiosession.MsgTypeAtPrompt {
		b.c.wakeRetry()
		reply, err := tuiosession.NewMessage(tuiosession.MsgPromptTyped, &tuiosession.PromptTypedPayload{Refused: "The host is offline. Change the folder after it reconnects."})
		if err != nil {
			return err
		}
		reply.ReqID = m.ReqID
		b.localMessage(reply)
		return nil
	}
	var buf bytes.Buffer
	if err := tuiosession.WriteMessage(&buf, m); err != nil {
		return err
	}
	if err := b.out.Add(trplink.Message{Data: buf.Bytes()}); err != nil {
		return err
	}
	if down {
		switch m.Type {
		case tuiosession.MsgClosePTY:
			b.notice("The host is offline. The pane will close after the host reconnects.")
		case tuiosession.MsgUpdateState:
			b.notice("The host is offline. Tuios will send the layout after the host reconnects.")
		}
	}
	return nil
}

func (c *Client) lostInput() {
	c.pmu.Lock()
	bridges := slices.Collect(maps.Values(c.bridges))
	c.pmu.Unlock()
	for _, b := range bridges {
		b.mu.Lock()
		lanes := maps.Clone(b.inputs)
		b.mu.Unlock()
		message := "The host stopped answering. Reconnecting."
		for _, lane := range lanes {
			lane.mu.Lock()
			typed := len(lane.waiting) > 0
			lane.waiting = nil
			if lane.log.DiscardPending() || typed {
				b.checkInput.Store(true)
				message = "Reconnecting. The host did not confirm your input. Check the pane before you type again."
			}
			lane.mu.Unlock()
		}
		b.notice(message)
	}
}

func (b *bridge) input(pane string, data []byte) {
	b.mu.Lock()
	lane := b.inputs[pane]
	if lane == nil {
		lane = &inputLane{log: session.NewInputLog()}
		b.inputs[pane] = lane
	}
	conn := b.conn
	b.mu.Unlock()
	lane.mu.Lock()
	if conn != nil && conn.Context().Err() != nil {
		b.c.mu.Lock()
		conn = b.c.conn
		b.c.mu.Unlock()
	}
	if conn == nil || conn.Context().Err() != nil || b.c.Down() > 0 {
		lane.mu.Unlock()
		b.checkInput.Store(true)
		b.c.wakeRetry()
		b.notice("The host is offline. tuios did not send this input. Wait for the connection before you type again.")
		return
	}
	wasFull := lane.full
	taken := lane.takeLocked(data)
	b.reopenLocked(conn, pane, lane)
	seq := lane.log.Last()
	if len(lane.waiting) > 0 {
		seq++
	}
	if (len(lane.waiting) > 0 || lane.full) && !lane.flushing {
		lane.flushing = true
		go b.flushInput(pane, lane)
	}
	lane.mu.Unlock()
	if !taken && !wasFull {
		b.notice("The input queue is full. tuios did not send this input. Check the pane before you type again.")
		b.c.opts.Logf("trp: too much input of pane %s waits for the server. New input is dropped.", pane)
	}
	if !taken {
		return
	}
	b.typed(pane, data, seq)
}

func (b *bridge) reopenLocked(conn transport.Conn, pane string, lane *inputLane) {
	if lane.sender == nil && !lane.opening && conn != nil {
		lane.opening = true
		go b.openInput(conn, pane, lane)
	}
}

func (b *bridge) flushInput(pane string, lane *inputLane) {
	tick := time.NewTicker(flushInputEvery)
	defer tick.Stop()
	for {
		b.mu.Lock()
		conn := b.conn
		b.mu.Unlock()
		lane.mu.Lock()
		if len(lane.waiting) > 0 && !lane.ended && lane.sendLocked(lane.waiting) == nil {
			lane.waiting = nil
			b.reopenLocked(conn, pane, lane)
		}
		if len(lane.waiting) == 0 || lane.ended {
			lane.waiting, lane.full, lane.flushing = nil, false, false
			lane.mu.Unlock()
			return
		}
		lane.mu.Unlock()
		select {
		case <-tick.C:
		case <-b.c.ctx.Done():
			return
		}
	}
}

func (b *bridge) openInput(conn transport.Conn, pane string, lane *inputLane) {
	st, err := openStream(conn.Context(), conn, session.StreamOpen{Family: uint32(frame.FamilyInput), Pane: pane, Transfer: b.id, Link: b.link}, nil)
	lane.mu.Lock()
	defer lane.mu.Unlock()
	lane.opening = false
	if err != nil {
		return
	}
	if lane.ended || conn.Context().Err() != nil {
		st.Abort(session.CodeOK)
		return
	}
	lane.st = st
	s, err := session.NewInputSender(st, lane.log)
	if err != nil {
		st.Abort(session.CodeOK)
		return
	}
	lane.sender = s
	go b.watchInput(conn, pane, lane, s)
}

func (b *bridge) watchInput(conn transport.Conn, pane string, lane *inputLane, s *session.InputSender) {
	<-s.Done()
	select {
	case <-conn.Context().Done():
		return
	case <-time.After(100 * time.Millisecond):
	}
	b.mu.Lock()
	ended := b.ended
	b.mu.Unlock()
	lane.mu.Lock()
	again := !ended && lane.sender == s && !lane.opening
	if again {
		lane.sender, lane.opening = nil, true
	}
	lane.mu.Unlock()
	if again {
		b.openInput(conn, pane, lane)
	}
}

func (b *bridge) finish() {
	now := time.Now()
	b.detach(now.Add(time.Second), now.Add(2*time.Second))
	b.end(io.EOF)
}

func (b *bridge) detach(flushBy, endBy time.Time) {
	for b.out.Pending() > 0 && time.Now().Before(flushBy) {
		select {
		case <-b.c.ctx.Done():
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
	b.mu.Lock()
	st, end := b.attachSt, b.attachEnd
	b.mu.Unlock()
	if st == nil {
		return
	}
	_ = st.SetWriteDeadline(endBy)
	_ = st.CloseWrite()
	defer func() { _ = st.Close() }()
	t := time.NewTimer(time.Until(endBy))
	defer t.Stop()
	select {
	case <-end:
	case <-t.C:
		return
	case <-b.c.ctx.Done():
		return
	}
	st.drain(endBy)
}

type detachStream struct {
	transport.Stream
	mu     sync.Mutex
	shut   bool
	drain1 sync.Once
}

func (s *detachStream) drain(by time.Time) {
	s.drain1.Do(func() {
		_ = s.SetReadDeadline(by)
		_, _ = io.Copy(io.Discard, s.Stream)
	})
}

func (s *detachStream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shut {
		return 0, errDetached
	}
	return s.Stream.Write(p)
}

var errDetached = errors.New("trp: the attach is closing")

func (s *detachStream) CloseWrite() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shut = true
	return s.Stream.CloseWrite()
}

func (b *bridge) end(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.endLocked(err)
}

func (b *bridge) endLocked(err error) {
	if b.ended {
		return
	}
	b.ended = true
	b.err = err
	b.cond.Broadcast()
	for _, lane := range b.inputs {
		go lane.end()
	}
	b.out.Close(err)
	_ = b.local.Close()
	_ = b.remote.Close()
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, ErrClosed) {
		b.c.opts.Logf("trp: the attach ended: %v", err)
	}
	go func() {
		b.c.pmu.Lock()
		delete(b.c.bridges, b.id)
		b.c.pmu.Unlock()
	}()
}
