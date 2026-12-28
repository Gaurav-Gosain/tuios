package trpserver

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"sync"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// PaneRing is how many bytes of the output of each pane the server keeps
// for a resume.
const PaneRing = 1 << 20

// AttachBacklog is how many bytes of attach messages the server keeps for a
// client that has not acknowledged them.
const AttachBacklog = 64 << 20

type attachment struct {
	cs        *clientSession
	id        uint64
	daemon    *daemonConn
	ringBytes int
	wmu       sync.Mutex
	out       *trplink.Outbox
	in        trplink.Inbox

	mu        sync.Mutex
	rings     map[string]*session.OutputRing
	views     map[string]*paneView
	cuts      map[string]*imageCut
	placed    map[string][]placement
	moved     map[string]bool
	acks      map[string]*heldAcks
	lc        *linkConn
	stateSync bool

	images imageStore

	awayMu   sync.Mutex
	awayOK   bool
	away     bool
	awaySent bool

	once sync.Once
	ctx  context.Context
	end  context.CancelFunc
	err  error
}

func (cs *clientSession) attachFor(lc *linkConn, id uint64, link []byte) (*attachment, error) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if a := cs.attaches[id]; a != nil && !a.ended() {
		return a, nil
	}
	if !cs.q.takeAttach() {
		return nil, errTooManyAttaches
	}
	d, err := cs.dialAttach(lc, link)
	if err != nil {
		cs.q.giveAttach()
		return nil, err
	}
	a := &attachment{cs: cs, id: id, daemon: d, out: trplink.NewSharedOutbox(AttachBacklog, cs.q.memory), rings: map[string]*session.OutputRing{}, views: map[string]*paneView{}, cuts: map[string]*imageCut{}, stateSync: lc.stateSync}
	a.ctx, a.end = context.WithCancel(context.Background())
	a.images.memory = cs.q.memory
	cs.attaches[id] = a
	go a.readDaemon()
	return a, nil
}

const minPaneRing = 64 << 10

var errAttachMemory = errors.New(trplink.ReasonMemory + ". Close an attach, then attach again")

func (cs *clientSession) serveAttach(lc *linkConn, open session.StreamOpen, st transport.Stream) {
	a, err := cs.attachFor(lc, open.Transfer, open.Link)
	if err != nil {
		refuse(st, session.CodeNotAllowed, err.Error())
		return
	}
	a.connected(lc)
	err = trplink.Run(lc.ctx, st, a.out, &a.in, a.toDaemon)
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		a.close(errors.New("the client ended the attach"))
		_ = st.Close()
	case a.ended():
		refuse(st, session.CodeOK, a.err.Error())
	}
}

func (a *attachment) ended() bool { return a.ctx.Err() != nil }

func (a *attachment) paneContext(lc *linkConn) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(lc.ctx)
	stop := context.AfterFunc(a.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

func (a *attachment) close(err error) {
	a.once.Do(func() {
		a.cs.s.cfg.Logf("trp: an attach ended: %v", err)
		a.err = err
		a.end()
		a.out.Close(err)
		a.daemon.close()
		a.cs.mu.Lock()
		if a.cs.attaches[a.id] == a {
			delete(a.cs.attaches, a.id)
		}
		a.cs.mu.Unlock()
		a.mu.Lock()
		a.cs.q.memory.Release(a.ringBytes)
		a.ringBytes = 0
		a.mu.Unlock()
		a.images.close()
		a.cs.q.giveAttach()
	})
}

func (a *attachment) connected(lc *linkConn) {
	a.mu.Lock()
	if a.lc != lc {
		a.lc = lc
		for pane, ring := range a.rings {
			a.servePane(lc, pane, ring, lc.panes[trplink.PaneKey(a.id, pane)])
		}
	}
	a.awayMu.Lock()
	a.away = false
	a.flushAwayLocked()
	a.awayMu.Unlock()
	a.mu.Unlock()
}

func (a *attachment) disconnected(lc *linkConn) {
	a.mu.Lock()
	if a.lc != lc {
		a.mu.Unlock()
		return
	}
	a.lc = nil
	a.awayMu.Lock()
	a.away = true
	a.flushAwayLocked()
	a.awayMu.Unlock()
	a.mu.Unlock()
}

func (a *attachment) flushAwayLocked() {
	if !a.awayOK || a.away == a.awaySent || a.ended() {
		return
	}
	m, err := tuiosession.NewMessage(tuiosession.MsgClientAway, &tuiosession.ClientAwayPayload{Away: a.away})
	if err != nil {
		return
	}
	a.wmu.Lock()
	err = tuiosession.WriteMessage(a.daemon.conn, m)
	a.wmu.Unlock()
	if err == nil {
		a.awaySent = a.away
	}
}

func (a *attachment) welcomed(m *tuiosession.Message) {
	var w tuiosession.WelcomePayload
	if m.ParsePayload(&w) != nil || !slices.Contains(w.Features, string(tuiosession.FeatureClientAway)) {
		return
	}
	a.awayOK = true
	a.flushAwayLocked()
}

func (a *attachment) servePane(lc *linkConn, pane string, ring *session.OutputRing, from uint64) {
	v := a.views[pane]
	go func() {
		ctx, cancel := a.paneContext(lc)
		defer cancel()
		if v != nil && lc.stateSync {
			v.serve(ctx, lc, a, from)
			return
		}
		for {
			st, err := session.OpenStream(ctx, lc.c, session.StreamOpen{Family: uint32(frame.FamilyPaneOutput), Pane: pane, Transfer: a.id}, nil)
			if err != nil {
				return
			}
			err = session.ServePaneOutputRefs(ctx, st, session.PaneOutputServe{Pane: pane, Ring: ring, Seq: from, Image: func(ref session.ImageRef) session.ImageRef { return a.imageFor(lc, ref) }, InputAck: a.outputAcks(lc, pane)})
			if !errors.Is(err, session.ErrOutputOverrun) || ctx.Err() != nil {
				_ = st.Close()
				return
			}
			a.cs.s.cfg.Logf("trp: the client fell behind the output of pane %s", pane)
			st.Abort(session.CodeOK)
			from = 0
		}
	}()
}

func (a *attachment) ring(pane string) *session.OutputRing {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.rings[pane]
	if r == nil {
		if a.ended() {
			return nil
		}
		size := PaneRing
		if !a.cs.q.memory.Take(size) {
			size = minPaneRing
			if !a.cs.q.memory.Take(size) {
				return nil
			}
		}
		a.ringBytes += size
		r = session.NewOutputRing(size)
		r.Dropped = a.images.drop
		a.rings[pane] = r
		if a.stateSync {
			a.views[pane] = newPaneView(a.id, pane, r)
		}
		if a.lc != nil && a.lc.ctx.Err() == nil {
			a.servePane(a.lc, pane, r, 0)
		}
	}
	return r
}

func (a *attachment) readDaemon() {
	for {
		m, err := tuiosession.ReadMessage(a.daemon.br)
		if err != nil {
			a.close(errors.New(trplink.ReasonDaemonEnd))
			return
		}
		if m.Type == tuiosession.MsgPTYOutput {
			pane, data, err := tuiosession.ParseBinaryPTYMessage(m.Payload)
			if err == nil {
				a.flushAcks(pane)
				r := a.ring(pane)
				if r == nil {
					a.close(errAttachMemory)
					return
				}
				a.cutImages(pane, data)
			}
			continue
		}
		if m.Type == tuiosession.MsgWelcome {
			a.awayMu.Lock()
			a.welcomed(m)
			a.awayMu.Unlock()
		}
		var at uint64
		pane := paneOf(m)
		if pane != "" {
			r := a.ring(pane)
			if r == nil {
				a.close(errAttachMemory)
				return
			}
			if m.Type == tuiosession.MsgPTYFrame || m.Type == tuiosession.MsgTerminalState {
				at = r.AddMark()
			} else {
				at = r.End()
			}
			if v := a.view(pane); v != nil {
				feedView(v, m)
			}
		}
		var buf bytes.Buffer
		if err := tuiosession.WriteMessage(&buf, m); err != nil {
			a.close(err)
			return
		}
		if err := a.out.Add(trplink.Message{Data: buf.Bytes(), Pane: pane, PaneSeq: at}); err != nil {
			a.close(err)
			return
		}
		if pane == "" && a.stateSync && m.Type == tuiosession.MsgTerminalState {
			for id, state := range m.VisibleScreens(true) {
				r := a.ring(id)
				if r == nil {
					a.close(errAttachMemory)
					return
				}
				if r.End() == 0 {
					a.view(id).primeEarly(state)
				}
			}
		}
	}
}

func (a *attachment) view(pane string) *paneView {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.views[pane]
}

func feedView(v *paneView, m *tuiosession.Message) {
	switch m.Type {
	case tuiosession.MsgPTYResized:
		var p tuiosession.PTYResizedPayload
		if m.ParsePayload(&p) == nil {
			v.resize(p.Width, p.Height)
		}
	case tuiosession.MsgTerminalState:
		var p tuiosession.TerminalStatePayload
		if m.ParsePayload(&p) == nil {
			v.prime(p.State)
		}
	case tuiosession.MsgPTYFrame:
		var p tuiosession.PTYFramePayload
		if m.ParsePayload(&p) == nil {
			v.prime(p.State)
		}
	}
}

func (cs *clientSession) ackState(ack *msg.PaneStateAck) {
	id, pane, ok := trplink.SplitPaneKey(ack.Pane)
	if !ok {
		return
	}
	cs.mu.Lock()
	a := cs.attaches[id]
	cs.mu.Unlock()
	if a == nil {
		return
	}
	if v := a.view(pane); v != nil {
		v.ack(ack)
	}
}

func paneOf(m *tuiosession.Message) string {
	switch m.Type {
	case tuiosession.MsgPTYResized, tuiosession.MsgTerminalState, tuiosession.MsgPTYClosed, tuiosession.MsgPTYFrame:
		var p struct{ PTYID string }
		if m.ParsePayload(&p) == nil {
			return p.PTYID
		}
	}
	return ""
}

func (a *attachment) toDaemon(m trplink.Message) error {
	a.wmu.Lock()
	defer a.wmu.Unlock()
	_, err := a.daemon.conn.Write(m.Data)
	return err
}

func (a *attachment) writeInput(pane string, data []byte) error {
	if v := a.view(pane); v != nil {
		v.kick()
	}
	a.wmu.Lock()
	defer a.wmu.Unlock()
	return tuiosession.WritePTYInput(a.daemon.conn, pane, data)
}

func (cs *clientSession) serveInput(lc *linkConn, open session.StreamOpen, st transport.Stream) {
	id, pane := open.Transfer, open.Pane
	a, err := cs.attachFor(lc, id, open.Link)
	if err != nil {
		refuse(st, session.CodeNotAllowed, err.Error())
		return
	}
	h := &heldAcks{Stream: st}
	a.holdAcks(pane, h)
	defer a.dropAcks(pane, h)
	err = session.ServeInput(lc.ctx, h, cs.inputState(id, pane), func(b []byte) error { return a.writeInput(pane, b) })
	if err != nil && !errors.Is(err, io.EOF) && lc.ctx.Err() == nil {
		cs.s.cfg.Logf("trp: the input of pane %s ended: %v", pane, err)
		st.Abort(session.CodeOK)
		return
	}
	_ = h.Close()
}
