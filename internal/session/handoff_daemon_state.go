package session

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

type handoffEvents struct {
	eventCounters
	Ring        []streamEvent `json:"ring,omitempty"`
	RelayedSeqs []uint64      `json:"relayed_seqs,omitempty"`
}

type handoffMailbox struct {
	EvictedThreads    [][2]uint64       `json:"evicted_threads,omitempty"`
	Closed            []closedInbox     `json:"closed,omitempty"`
	SID               string            `json:"sid,omitempty"`
	Msgs              []*AgentMessage   `json:"msgs,omitempty"`
	Bytes             int               `json:"bytes,omitempty"`
	Evicted           uint64            `json:"evicted,omitempty"`
	EvictedUnread     map[string]uint64 `json:"evicted_unread,omitempty"`
	EvictedUnreadGone uint64            `json:"evicted_unread_gone,omitempty"`
}

type handoffNotice struct {
	ID         uint64    `json:"id,omitempty"`
	Session    string    `json:"session,omitempty"`
	SID        string    `json:"sid,omitempty"`
	Lease      uint64    `json:"lease,omitempty"`
	LeaseTo    uint64    `json:"lease_to,omitempty"`
	LeaseUntil time.Time `json:"lease_until,omitzero"`
}

type handoffMail struct {
	NextID     uint64                    `json:"next_id"`
	Boxes      map[string]handoffMailbox `json:"boxes,omitempty"`
	Noticed    map[string]handoffNotice  `json:"noticed,omitempty"`
	Deliveries []deliveryRecord          `json:"deliveries,omitempty"`
	LeaseSeq   uint64                    `json:"lease_seq,omitempty"`
}

func (h *eventHub) handoffState() handoffEvents {
	h.mu.Lock()
	defer h.mu.Unlock()
	ev := handoffEvents{eventCounters: h.eventCounters}
	for i := range len(h.ring) {
		e := h.ring[(h.ringStart+i)%len(h.ring)]
		ev.Ring = append(ev.Ring, e)
		if e.relayed {
			ev.RelayedSeqs = append(ev.RelayedSeqs, e.Seq)
		}
	}
	return ev
}

func (h *eventHub) restore(ev handoffEvents) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ev.BootID = cmp.Or(ev.BootID, h.BootID)
	h.eventCounters = ev.eventCounters
	ring := ev.Ring
	if len(ring) > h.ringCap {
		h.EvictedSeq = ring[len(ring)-h.ringCap-1].Seq
		ring = ring[len(ring)-h.ringCap:]
	}
	h.ring = append(make([]streamEvent, 0, len(ring)), ring...)
	h.ringStart = 0
	for i := range h.ring {
		h.ring[i].relayed = slices.Contains(ev.RelayedSeqs, h.ring[i].Seq)
	}
}

func (b *agentBus) handoffState() handoffMail {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := handoffMail{NextID: b.nextID, LeaseSeq: b.leaseSeq, Boxes: make(map[string]handoffMailbox, len(b.boxes))}
	for sid, mb := range b.boxes {
		box := handoffMailbox{Closed: slices.Clone(mb.closed), SID: sid, Bytes: mb.bytes, Evicted: mb.evicted, EvictedUnread: maps.Clone(mb.evictedUnread), EvictedUnreadGone: mb.evictedUnreadGone}
		for _, id := range mb.evictedOrder {
			box.EvictedThreads = append(box.EvictedThreads, [2]uint64{id, mb.evictedThread[id]})
		}
		for _, msg := range mb.msgs {
			c := *msg
			c.Attachments = slices.Clone(msg.Attachments)
			box.Msgs = append(box.Msgs, &c)
		}
		name := mb.name
		if _, taken := m.Boxes[name]; taken {
			name = sid
		}
		m.Boxes[name] = box
	}
	if len(b.noticed) > 0 {
		m.Noticed = make(map[string]handoffNotice, len(b.noticed))
		for inbox, n := range b.noticed {
			m.Noticed[inbox] = handoffNotice{ID: n.id, Session: b.box(n.sid).name, SID: n.sid, Lease: n.lease, LeaseTo: n.leaseTo, LeaseUntil: n.leaseUntil}
		}
	}
	m.Deliveries = b.deliveries.archivedNotIn(b.boxes)
	return m
}

func (b *agentBus) restore(m handoffMail, ids map[string]string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID, b.leaseSeq = m.NextID, m.LeaseSeq
	for name, box := range m.Boxes {
		sid := cmp.Or(box.SID, ids[name])
		if sid == "" {
			if len(box.Msgs) > 0 {
				LogError("Dropped %d messages of %q: no session has this name", len(box.Msgs), name)
			}
			continue
		}
		b.boxes[sid] = &agentMailbox{closed: slices.Clone(box.Closed), sid: sid, name: name, msgs: box.Msgs, bytes: box.Bytes, evicted: box.Evicted, evictedUnread: box.EvictedUnread, evictedUnreadGone: box.EvictedUnreadGone, buckets: map[string]*sendBucket{}}
		for _, pair := range box.EvictedThreads {
			b.boxes[sid].noteEvictedThreads([]*AgentMessage{{ID: pair[0], ThreadID: pair[1]}})
		}
	}
	for inbox, n := range m.Noticed {
		if b.noticed == nil {
			b.noticed = map[string]noticeMark{}
		}
		b.noticed[inbox] = noticeMark{id: n.ID, sid: cmp.Or(n.SID, ids[n.Session]), lease: n.Lease, leaseTo: n.LeaseTo, leaseUntil: n.LeaseUntil}
	}
	b.deliveries.rebuildFromBoxes(b.boxes, m.Deliveries, true)
}
