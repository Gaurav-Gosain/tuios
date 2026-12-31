package relay

import (
	"bufio"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

const maxWire = MaxFrame + frame.MaxHeaderLen

type wireBuf struct {
	n int
	b [maxWire]byte
}

var wireBufs = sync.Pool{New: func() any { return new(wireBuf) }}

var batches = sync.Pool{New: func() any { b := make([]byte, 0, batchSize); return &b }}

const batchSize = 32 << 10

type conn struct {
	s    *Server
	nc   net.Conn
	src  string
	node transport.NodeID
	lane uint64
	home bool
	rate *nodeState

	writing atomic.Int64

	known  atomic.Bool
	ticked atomic.Bool

	qmu    sync.Mutex
	queue  []*wireBuf
	closed bool
	last   []byte
	wake   chan struct{}
	done   chan struct{}

	tickets map[transport.NodeID]time.Time

	frames      bucket
	guestFrames bucket
	ticketTimes []time.Time
	goneSent    map[transport.NodeID]time.Time
}

const guestFramesPerSecond = 50

func (c *conn) guest() bool { return !c.home && !c.ticked.Load() && !c.known.Load() }

func (s *Server) refuse(nc net.Conn, code uint32, reason string) {
	_, _ = nc.Write(encodeFrame(TypeClose, (&Close{Code: code, Reason: reason}).Append(nil)))
}

func (s *Server) serve(nc net.Conn, br *bufio.Reader, src string, binding []byte) {
	r := frame.NewReader(br)
	r.SetMaxSize(MaxFrame)
	f, err := r.Next()
	if err != nil {
		return
	}
	var h Hello
	if f.Type != TypeHello || h.Decode(f.Body) != nil {
		s.c.protocolErrors.Add(1)
		return
	}
	if !VerifyProof(h.Node, h.Sig, s.url, binding) {
		s.c.proofsRefused.Add(1)
		s.logf(src, "refused a proof that is not valid")
		return
	}
	known := s.allowed(h.Node)
	if h.Home && !known {
		s.c.homesRefused.Add(1)
		s.logf(src, "refused a home for %s, which is not in the allow list", h.Node)
		s.refuse(nc, CloseHomeRefused, "home refused")
		return
	}
	now := s.now()
	c := &conn{
		s: s, nc: nc, src: src, node: h.Node, lane: h.Lane, home: h.Home,
		wake:    make(chan struct{}, 1),
		done:    make(chan struct{}),
		tickets: map[transport.NodeID]time.Time{},
		frames:  newBucket(s.limits.FramesPerSecond, 2*s.limits.FramesPerSecond, now),

		guestFrames: newBucket(guestFramesPerSecond, 2*guestFramesPerSecond, now),
	}
	c.known.Store(known)
	w := Welcome{
		MaxPacket:      MaxPacket,
		BytesPerSecond: uint64(s.limits.BytesPerSecond),
		Burst:          uint64(s.limits.Burst),
		KeepaliveMS:    uint64(s.limits.Keepalive.Milliseconds()),
		STUNPort:       uint64(s.cfg.STUNPort),
	}
	if why := s.register(c); why != "" {
		s.c.connsRefused.Add(1)
		s.refuse(nc, CloseBusy, why)
		return
	}
	defer s.unregister(c)
	if _, err := nc.Write(encodeFrame(TypeWelcome, w.Append(nil))); err != nil {
		return
	}
	s.leavePending(nc)
	_ = nc.SetDeadline(time.Time{})
	wrote := make(chan struct{})
	go func() {
		defer close(wrote)
		c.writeLoop()
	}()
	c.readLoop(r)
	c.closeAfterQueue(CloseNormal, "")
	<-wrote
}

func (s *Server) register(c *conn) (refused string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return "the relay stops"
	}
	var old *conn
	key := peerKey{c.node, c.lane}
	if c.home {
		old = s.homes[c.node]
	} else {
		old = s.peers[key]
	}
	if old == nil && len(s.conns) >= s.limits.MaxConns {
		return "the relay has too many connections"
	}
	st := s.nodes[c.node]
	if st == nil {
		if len(s.nodes) >= maxSources {
			now := s.now()
			for n, o := range s.nodes {
				if o.conns == 0 && o.bucket.full(now) {
					delete(s.nodes, n)
				}
			}
		}
		st = &nodeState{bucket: newBucket(s.limits.BytesPerSecond, s.limits.Burst, s.now())}
	}
	if old == nil && !c.home && st.conns >= s.limits.ConnsPerNode {
		return "this machine has too many connections"
	}
	s.nodes[c.node] = st
	st.conns++
	c.rate = st
	s.conns[c] = struct{}{}
	s.c.conns.Add(1)
	s.c.accepted.Add(1)
	if old != nil {
		old.closeAfterQueue(CloseReplaced, "a newer connection of this node")
	}
	if c.home {
		if old != nil {
			s.c.homesReplaced.Add(1)
		} else {
			s.c.homes.Add(1)
		}
		s.homes[c.node] = c
		s.logf(c.src, "%s is here as a server", short(c.node))
		return ""
	}
	s.peers[key] = c
	if !c.known.Load() {
		if len(s.guests) >= s.limits.MaxGuests {
			s.guests[0].closeAfterQueue(CloseBusy, "the relay has too many guests")
			s.guests = slices.Delete(s.guests, 0, 1)
		}
		s.guests = append(s.guests, c)
	}
	s.logf(c.src, "%s is here as a client", short(c.node))
	return ""
}

func (s *Server) dropGuestLocked(c *conn) {
	if i := slices.Index(s.guests, c); i >= 0 {
		s.guests = slices.Delete(s.guests, i, i+1)
	}
}

func (s *Server) unregister(c *conn) {
	s.mu.Lock()
	delete(s.conns, c)
	if s.closing && len(s.conns) == 0 {
		close(s.empty)
	}
	s.dropGuestLocked(c)
	s.c.conns.Add(-1)
	if c.rate.conns--; c.rate.conns <= 0 && (c.rate.bucket.full(s.now()) || len(s.nodes) > maxSources) {
		delete(s.nodes, c.node)
	}
	var notify []*conn
	if c.home && s.homes[c.node] == c {
		delete(s.homes, c.node)
		s.c.homes.Add(-1)
		for o := range s.conns {
			if _, ok := o.tickets[c.node]; ok {
				notify = append(notify, o)
			}
		}
	}
	if key := (peerKey{c.node, c.lane}); s.peers[key] == c {
		delete(s.peers, key)
	}
	s.mu.Unlock()
	body := (&PeerGone{Node: c.node, Reason: GoneLeft}).Append(nil)
	for _, o := range notify {
		o.sendFrame(TypePeerGone, body)
	}
	s.logf("", "%s left", short(c.node))
}

func short(n transport.NodeID) string { return n.String()[:10] }

func (c *conn) push(w *wireBuf) bool {
	c.qmu.Lock()
	ok := !c.closed && c.last == nil && len(c.queue) < c.s.limits.QueueLen
	full := ok && !c.s.reserve(maxWire)
	ok = ok && !full
	if ok {
		c.queue = append(c.queue, w)
	}
	c.qmu.Unlock()
	if full {
		c.s.endStuck()
	}
	if !ok {
		wireBufs.Put(w)
		return false
	}
	c.signal()
	return true
}

const stuckAfter = time.Second

func (s *Server) endStuck() {
	now := time.Now().UnixNano()
	s.mu.Lock()
	defer s.mu.Unlock()
	var worst *conn
	since := now - int64(stuckAfter)
	for c := range s.conns {
		if at := c.writing.Load(); at != 0 && at < since {
			worst, since = c, at
		}
	}
	if worst != nil {
		_ = worst.nc.SetWriteDeadline(time.Unix(1, 0))
	}
}

func (s *Server) reserve(n int64) bool {
	for {
		have := s.c.queued.Load()
		if have+n > int64(s.limits.QueueBytes) {
			return false
		}
		if s.c.queued.CompareAndSwap(have, have+n) {
			return true
		}
	}
}

func (c *conn) signal() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *conn) sendFrame(t frame.Type, body []byte) bool {
	w := wireBufs.Get().(*wireBuf)
	b, err := frame.Append(w.b[:0], t, body)
	if err != nil || len(b) > len(w.b) {
		wireBufs.Put(w)
		return false
	}
	w.n = len(b)
	return c.push(w)
}

func (c *conn) sendPacket(from transport.NodeID, lane uint64, packet []byte) bool {
	p := Packet{Peer: from, Lane: lane, Packet: packet}
	w := wireBufs.Get().(*wireBuf)
	b := frame.AppendHeader(w.b[:0], TypeRecv, p.size())
	w.n = len(p.Append(b))
	return c.push(w)
}

func (c *conn) closeAfterQueue(code uint32, reason string) {
	c.qmu.Lock()
	first := c.last == nil
	if first {
		c.last = encodeFrame(TypeClose, (&Close{Code: code, Reason: reason}).Append(nil))
	}
	c.qmu.Unlock()
	if !first {
		return
	}
	_ = c.nc.SetWriteDeadline(time.Now().Add(time.Second))
	c.signal()
}

func (c *conn) take(b []byte) (out, last []byte, closing bool) {
	c.qmu.Lock()
	defer c.qmu.Unlock()
	n := 0
	for _, w := range c.queue {
		if len(b)+w.n > cap(b) {
			break
		}
		b = append(b, w.b[:w.n]...)
		c.s.c.queued.Add(-maxWire)
		wireBufs.Put(w)
		n++
	}
	c.queue = slices.Delete(c.queue, 0, n)
	if len(c.queue) == 0 {
		if cap(c.queue) > 32 {
			c.queue = nil
		}
		return b, c.last, c.last != nil
	}
	return b, nil, c.last != nil
}

func (c *conn) writeLoop() {
	defer func() {
		c.qmu.Lock()
		c.closed = true
		for _, w := range c.queue {
			c.s.c.queued.Add(-maxWire)
			wireBufs.Put(w)
		}
		c.queue = nil
		c.qmu.Unlock()
		close(c.done)
		_ = c.nc.Close()
	}()
	ping := time.NewTicker(c.s.limits.Keepalive)
	defer ping.Stop()
	var seq uint64
	for {
		select {
		case <-c.wake:
		case <-ping.C:
			if !c.checkAllowed() {
				continue
			}
			seq++
			var d [8]byte
			for i := range d {
				d[i] = byte(seq >> (8 * i))
			}
			c.sendFrame(TypePing, appendPing(nil, d[:]))
			continue
		}
		if !c.flush() {
			return
		}
	}
}

func (c *conn) flush() bool {
	bp := batches.Get().(*[]byte)
	defer batches.Put(bp)
	for {
		b, last, closing := c.take((*bp)[:0])
		if len(b) > 0 {
			if !closing {
				_ = c.nc.SetWriteDeadline(time.Now().Add(c.s.limits.Keepalive))
			}
			c.writing.Store(time.Now().UnixNano())
			_, err := c.nc.Write(b)
			c.writing.Store(0)
			if err != nil {
				return false
			}
		}
		if last != nil {
			_, _ = c.nc.Write(last)
			return false
		}
		if len(b) == 0 {
			return true
		}
	}
}

func (c *conn) checkAllowed() bool {
	known := c.s.allowed(c.node)
	if c.known.Swap(known) == known || known {
		return true
	}
	if c.home {
		c.s.logf(c.src, "%s is not in the allow list any more", short(c.node))
		c.closeAfterQueue(CloseHomeRefused, "home refused")
		return false
	}
	return true
}

func (c *conn) readLoop(r *frame.Reader) {
	s := c.s
	guestUntil := time.Now().Add(s.limits.HelloTimeout)
	for {
		until := time.Now().Add(2 * s.limits.Keepalive)
		guest := c.guest()
		if guest && guestUntil.Before(until) {
			until = guestUntil
		}
		_ = c.nc.SetReadDeadline(until)
		f, err := r.Next()
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				why := "no frame for two keepalive intervals"
				if guest {
					why = "no ticket"
				}
				c.closeAfterQueue(CloseIdle, why)
			} else if err == frame.ErrTooLarge || err == frame.ErrVarint {
				c.protocolError()
			}
			return
		}
		if !c.pace() {
			return
		}
		switch f.Type {
		case TypeSend:
			var p Packet
			if p.Decode(f.Body) != nil {
				c.protocolError()
				return
			}
			c.send(p)
		case TypeTicket:
			t, err := decodeTicketFrame(f.Body)
			if err != nil {
				c.protocolError()
				return
			}
			c.ticket(t)
		case TypePing:
			data, err := decodePing(f.Body)
			if err != nil {
				c.protocolError()
				return
			}
			c.sendFrame(TypePong, appendPing(nil, data))
		case TypePong:
		case TypeClose:
			return
		case TypeHello, TypeWelcome, TypeRecv, TypePeerGone, TypeHealth, TypeRestarting:
			c.protocolError()
			return
		}
	}
}

func (c *conn) pace() bool {
	if c.guest() && !c.guestFrames.take(1, c.s.now()) {
		c.closeAfterQueue(CloseBusy, "too many frames with no ticket")
		return false
	}
	d := c.frames.wait(1, c.s.now())
	if d <= 0 {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-c.done:
		return false
	}
}

func (c *conn) protocolError() {
	c.s.c.protocolErrors.Add(1)
	c.closeAfterQueue(CloseProtocol, "protocol error")
}

func (c *conn) gone(node transport.NodeID, lane uint64, why GoneReason, always bool) {
	now := c.s.now()
	if last, ok := c.goneSent[node]; ok && !always && now.Sub(last) < time.Second {
		return
	}
	if c.goneSent == nil {
		c.goneSent = map[transport.NodeID]time.Time{}
	}
	if len(c.goneSent) >= 2*c.s.limits.MaxDestinations {
		clear(c.goneSent)
	}
	c.goneSent[node] = now
	c.s.c.peerGone.Add(1)
	c.sendFrame(TypePeerGone, (&PeerGone{Node: node, Lane: lane, Reason: why}).Append(nil))
}

func (c *conn) ticket(b []byte) {
	s := c.s
	now := s.now()
	c.ticketTimes = slices.DeleteFunc(c.ticketTimes, func(t time.Time) bool { return now.Sub(t) >= time.Minute })
	t, err := ParseTicket(b)
	if err != nil {
		s.c.ticketsRefused.Add(1)
		return
	}
	if len(c.ticketTimes) >= s.limits.TicketsPerMinute {
		s.c.ticketsRefused.Add(1)
		c.gone(t.Issuer, 0, GoneTicketRefused, false)
		return
	}
	c.ticketTimes = append(c.ticketTimes, now)
	if !s.allowed(t.Issuer) {
		err = ErrTicketIssuer
	} else {
		err = t.Verify(c.node, now)
	}
	if err == nil && !c.keepTicket(t, now) {
		err = ErrTicketIssuer
	}
	if err != nil {
		s.c.ticketsRefused.Add(1)
		s.logf(c.src, "refused a ticket from %s for %s: %v", short(c.node), short(t.Issuer), err)
		c.gone(t.Issuer, 0, GoneTicketRefused, true)
		return
	}
	s.c.ticketsAccepted.Add(1)
	c.ticked.Store(true)
	delete(c.goneSent, t.Issuer)
}

func (c *conn) keepTicket(t Ticket, now time.Time) bool {
	s := c.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := c.tickets[t.Issuer]; !ok && len(c.tickets) >= s.limits.MaxDestinations {
		for n, exp := range c.tickets {
			if !now.Before(exp) {
				delete(c.tickets, n)
			}
		}
		if len(c.tickets) >= s.limits.MaxDestinations {
			return false
		}
	}
	c.tickets[t.Issuer] = t.Expiry
	s.dropGuestLocked(c)
	return true
}

func (c *conn) holds(node transport.NodeID, now time.Time) bool {
	exp, ok := c.tickets[node]
	return ok && now.Before(exp)
}

func (c *conn) send(p Packet) {
	s := c.s
	now := s.now()
	s.mu.Lock()
	if !c.rate.bucket.take(len(p.Packet)+perPacket, now) {
		s.mu.Unlock()
		s.c.droppedRate.Add(1)
		return
	}
	dst, why, from := s.routeLocked(c, p, now)
	s.mu.Unlock()
	if dst == nil {
		c.gone(p.Peer, p.Lane, why, false)
		return
	}
	if !dst.sendPacket(c.node, from, p.Packet) {
		s.c.droppedQueue.Add(1)
		return
	}
	s.c.packets.Add(1)
	s.c.bytes.Add(int64(len(p.Packet)))
}

const perPacket = 48

func (s *Server) routeLocked(c *conn, p Packet, now time.Time) (dst *conn, why GoneReason, from uint64) {
	if !c.home {
		home := s.homes[p.Peer]
		switch {
		case !c.known.Load() && !c.holds(p.Peer, now):
			return nil, GoneTicketRefused, 0
		case home == nil:
			return nil, GoneNotHomed, 0
		}
		return home, 0, c.lane
	}
	peer := s.peers[peerKey{p.Peer, p.Lane}]
	if peer == nil || !peer.known.Load() && !peer.holds(c.node, now) {
		return nil, GoneNotHomed, 0
	}
	return peer, 0, 0
}
