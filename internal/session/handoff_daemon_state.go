package session

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

type handoffEvents struct {
	BootID            string        `json:"boot_id"`
	Seq               uint64        `json:"seq"`
	Ring              []streamEvent `json:"ring,omitempty"`
	RelayedSeqs       []uint64      `json:"relayed_seqs,omitempty"`
	EvictedSeq        uint64        `json:"evicted_seq,omitempty"`
	LastOutputSeq     uint64        `json:"last_output_seq,omitempty"`
	LastActivitySeq   uint64        `json:"last_activity_seq,omitempty"`
	LastTranscriptSeq uint64        `json:"last_transcript_seq,omitempty"`
	LastProgressSeq   uint64        `json:"last_progress_seq,omitempty"`
	LastFileSeq       uint64        `json:"last_file_seq,omitempty"`
	LastLayoutSeq     uint64        `json:"last_layout_seq,omitempty"`
	LastTMLSeq        uint64        `json:"last_tml_seq,omitempty"`
	LastTMLSurfaceSeq uint64        `json:"last_tml_surface_seq,omitempty"`
}

type handoffMailbox struct {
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
	ev := handoffEvents{
		BootID: h.bootID, Seq: h.seq, EvictedSeq: h.evictedSeq,
		LastOutputSeq: h.lastOutputSeq, LastActivitySeq: h.lastActivitySeq,
		LastTranscriptSeq: h.lastTranscriptSeq, LastProgressSeq: h.lastProgressSeq,
		LastFileSeq: h.lastFileSeq, LastLayoutSeq: h.lastLayoutSeq,
		LastTMLSeq: h.lastTMLSeq, LastTMLSurfaceSeq: h.lastTMLSurfaceSeq,
	}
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
	if ev.BootID != "" {
		h.bootID = ev.BootID
	}
	h.seq, h.evictedSeq = ev.Seq, ev.EvictedSeq
	h.lastOutputSeq, h.lastActivitySeq = ev.LastOutputSeq, ev.LastActivitySeq
	h.lastTranscriptSeq, h.lastProgressSeq = ev.LastTranscriptSeq, ev.LastProgressSeq
	h.lastFileSeq, h.lastLayoutSeq = ev.LastFileSeq, ev.LastLayoutSeq
	h.lastTMLSeq, h.lastTMLSurfaceSeq = ev.LastTMLSeq, ev.LastTMLSurfaceSeq
	ring := ev.Ring
	if len(ring) > h.ringCap {
		h.evictedSeq = ring[len(ring)-h.ringCap-1].Seq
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
		box := handoffMailbox{SID: sid, Bytes: mb.bytes, Evicted: mb.evicted, EvictedUnread: maps.Clone(mb.evictedUnread), EvictedUnreadGone: mb.evictedUnreadGone}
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
		b.boxes[sid] = &agentMailbox{sid: sid, name: name, msgs: box.Msgs, bytes: box.Bytes, evicted: box.Evicted, evictedUnread: box.EvictedUnread, evictedUnreadGone: box.EvictedUnreadGone, buckets: map[string]*sendBucket{}}
	}
	for inbox, n := range m.Noticed {
		if b.noticed == nil {
			b.noticed = map[string]noticeMark{}
		}
		b.noticed[inbox] = noticeMark{id: n.ID, sid: cmp.Or(n.SID, ids[n.Session]), lease: n.Lease, leaseTo: n.LeaseTo, leaseUntil: n.LeaseUntil}
	}
	b.deliveries.rebuildFromBoxes(b.boxes, m.Deliveries, true)
}
