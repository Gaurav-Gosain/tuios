package session

import (
	"cmp"
	"slices"
	"time"
)

const (
	rowMail      = "mail"
	rowRead      = "read"
	rowSeen      = "seen"
	rowReleased  = "released"
	rowDelivered = "delivered"
	rowBox       = "box"
	rowNext      = "next"
	rowNotice    = "notice"
	rowWake      = "wake"
	rowForget    = "forget"
	rowQueue     = "queue"
	rowEdit      = "edit"
	rowTyping    = "typing"
	rowUntyped   = "untyped"
	rowEnd       = "end"
	rowClient    = "client"
	rowHold      = "hold"
	rowUnhold    = "unhold"
	rowHandOver  = "handover"
)

type logRow struct {
	Protocol   *promptPosition    `json:"protocol,omitempty"`
	Op         string             `json:"op"`
	Session    string             `json:"sid,omitempty"`
	Window     string             `json:"window,omitempty"`
	Name       string             `json:"name,omitempty"`
	N          uint64             `json:"n,omitempty"`
	IDs        []uint64           `json:"ids,omitempty"`
	At         int64              `json:"at,omitempty"`
	Mail       bool               `json:"mail,omitempty"`
	Msg        *AgentMessage      `json:"msg,omitempty"`
	Box        *handoffMailbox    `json:"box,omitempty"`
	Sender     *handoffWakeSender `json:"sender,omitempty"`
	Entry      *handoffQueueEntry `json:"entry,omitempty"`
	Client     *logClient         `json:"client,omitempty"`
	Hold       *handoffHold       `json:"hold,omitempty"`
	Deliveries []deliveryRecord   `json:"deliveries,omitempty"`
}

type logClient struct {
	Kind       string `json:"kind"`
	Peer       string `json:"peer,omitempty"`
	Window     string `json:"window,omitempty"`
	Target     string `json:"target"`
	ID         string `json:"id"`
	Digest     string `json:"digest,omitempty"`
	Prompt     string `json:"prompt"`
	Position   int    `json:"position,omitempty"`
	Delivering bool   `json:"delivering,omitempty"`
	Parts      int    `json:"parts,omitempty"`
	At         int64  `json:"at"`
}

func (r *logRow) isMail() bool {
	switch r.Op {
	case rowMail, rowRead, rowSeen, rowReleased, rowDelivered, rowBox, rowNotice, rowWake:
		return true
	}
	return r.Mail
}

func (r *logRow) frees() bool {
	switch r.Op {
	case rowRead, rowForget, rowEnd, rowUnhold:
		return true
	}
	return false
}

type savedMessages struct {
	protocol   map[string]sentPrompt
	bus        *agentBus
	deliveries []deliveryRecord
	wakes      map[string]*handoffWake
	panes      map[string]*handoffQueuePane
	mailing    map[string]string
	clients    []*logClient
	holds      map[string]handoffHold
	last       string
}

func newSavedMessages() *savedMessages {
	return &savedMessages{
		protocol: map[string]sentPrompt{},
		bus:      newAgentBus(),
		wakes:    map[string]*handoffWake{},
		panes:    map[string]*handoffQueuePane{},
		mailing:  map[string]string{},
		holds:    map[string]handoffHold{},
	}
}

func (s *savedMessages) box(sid string) *agentMailbox {
	mb := s.bus.boxes[sid]
	if mb == nil {
		mb = newMailbox(sid, "")
		s.bus.boxes[sid] = mb
	}
	return mb
}

func (e *handoffQueueEntry) doubtSubmission() {
	if e.Asks == "" {
		e.Asks = asksTyped
	}
	if e.Submitted == nil || *e.Submitted == 0 {
		e.Submitted = nil
		e.SubmissionUnknown = true
	}
}

func (s *savedMessages) apply(r *logRow) {
	switch r.Op {
	case rowMail:
		if r.Msg == nil || r.Session == "" {
			break
		}
		if mb := s.box(r.Session); mb.find(r.Msg.ID) == nil {
			for _, gone := range mb.append(r.Msg) {
				if rec, ok := deliveryRecordOf(gone); ok {
					s.deliveries = append(s.deliveries, rec)
				}
			}
			if len(s.deliveries) > 2*deliveryHistory {
				s.deliveries = mergeDeliveryRecords(s.deliveries)
			}
			s.bus.nextID = max(s.bus.nextID, r.Msg.ID)
		}
	case rowRead, rowSeen, rowReleased:
		for _, m := range s.bus.box(r.Session).msgs {
			if !slices.Contains(r.IDs, m.ID) {
				continue
			}
			if r.Op == rowSeen {
				m.SeenAt = r.At
				continue
			}
			m.Released = m.Released || r.Op == rowReleased
			if m.ReadAt == 0 {
				m.ReadAt = r.At
			}
		}
	case rowBox:
		if r.Box != nil && r.Session != "" {
			mb := s.box(r.Session)
			mb.evictedThread, mb.evictedOrder = nil, nil
			mb.restoreEvictedThreads(r.Box.EvictedThreads)
			mb.evicted, mb.evictedUnread, mb.evictedUnreadGone = r.Box.Evicted, r.Box.EvictedUnread, r.Box.EvictedUnreadGone
		}
	case rowNext:
		s.bus.nextID = max(s.bus.nextID, r.N)
	case rowNotice:
		if s.bus.noticed == nil {
			s.bus.noticed = map[string]noticeMark{}
		}
		s.bus.noticed[r.Window] = noticeMark{id: r.N, sid: r.Session}
	case rowWake:
		w := s.wakes[r.Window]
		if w == nil {
			w = &handoffWake{Window: r.Window}
			s.wakes[r.Window] = w
		}
		w.SID = r.Session
		if r.Sender != nil {
			seen := false
			for _, x := range w.Senders {
				if x.ID == r.Sender.ID {
					seen = true
					break
				}
			}
			if !seen {
				w.Senders = append(w.Senders, *r.Sender)
				w.Senders = w.Senders[max(0, len(w.Senders)-mailWakeMaxSenders):]
			}
		}
	case rowDelivered:
		for _, rec := range r.Deliveries {
			s.deliveries = append(s.deliveries, rec)
			s.bus.nextID = max(s.bus.nextID, rec.Message)
		}
		if len(s.deliveries) > 2*deliveryHistory {
			s.deliveries = mergeDeliveryRecords(s.deliveries)
		}
	case rowForget:
		if mb := s.bus.boxes[r.Session]; mb != nil {
			for _, m := range mb.msgs {
				if rec, ok := deliveryRecordOf(m); ok {
					s.deliveries = appendDeliveryRecord(s.deliveries, rec)
				}
			}
		}
		delete(s.bus.boxes, r.Session)
	case rowEdit:
		if r.Entry != nil {
			s.entry(r.Entry.ID, func(p *handoffQueuePane, i int) { p.Entries[i] = *r.Entry })
		}
	case rowQueue:
		s.queue(r)
	case rowTyping, rowUntyped:
		if r.Mail {
			s.mailing[r.Window] = r.Name
		}
		s.entry(r.Name, func(p *handoffQueuePane, i int) {
			e := &p.Entries[i]
			switch {
			case r.Op == rowUntyped:
				e.Asks, e.Submitted, e.SubmissionUnknown = "", new(int64), false
			case r.Entry != nil:
				e.Asks, e.Submitted, e.SubmissionUnknown = r.Entry.Asks, r.Entry.Submitted, r.Entry.SubmissionUnknown
			default:
				e.doubtSubmission()
			}
		})
	case rowEnd:
		if s.mailing[r.Window] == r.Name {
			delete(s.mailing, r.Window)
		}
		s.entry(r.Name, func(p *handoffQueuePane, i int) { p.Entries = slices.Delete(p.Entries, i, i+1) })
	case rowClient:
		if r.Client != nil {
			s.clients = append(s.clients, r.Client)
		}
	case rowHold:
		if r.Hold != nil {
			s.holds[r.Hold.Name] = *r.Hold
		}
	case rowUnhold:
		delete(s.holds, r.Name)
	case rowHandOver:
		s.doubt()
		clear(s.holds)
	}
	if r.Protocol != nil && r.Protocol.Protocol && (r.Protocol.Ticket != "" || r.Protocol.legacy()) && r.At > 0 {
		id := r.Name
		if r.Op == rowQueue && r.Entry != nil {
			id = r.Entry.ID
		}
		if id != "" && (r.Op == rowQueue || r.Op == rowTyping) {
			s.protocol[id] = sentPrompt{ID: id, Window: r.Window, Position: *r.Protocol, At: r.At, Pinned: true, Stalled: true}
		}
	}
	if r.Op == rowEnd || r.Op == rowUntyped {
		delete(s.protocol, r.Name)
	}
	s.last = r.Op
}

func (s *savedMessages) queue(r *logRow) {
	if r.Entry == nil {
		if p := s.panes[r.Window]; p != nil {
			p.SID = r.Session
		}
		return
	}
	known := false
	s.entry(r.Entry.ID, func(*handoffQueuePane, int) { known = true })
	if known {
		return
	}
	p := s.panes[r.Window]
	if p == nil {
		p = &handoffQueuePane{Window: r.Window}
		s.panes[r.Window] = p
	}
	p.SID = r.Session
	p.Entries = append(p.Entries, *r.Entry)
	if r.Client != nil {
		s.clients = append(s.clients, r.Client)
	}
}

func (s *savedMessages) entry(id string, f func(p *handoffQueuePane, i int)) {
	for _, p := range s.panes {
		i := -1
		for idx, e := range p.Entries {
			if e.ID == id {
				i = idx
				break
			}
		}
		if i >= 0 {
			f(p, i)
			return
		}
	}
}

//go:noinline
func appendDeliveryRecord(list []deliveryRecord, r deliveryRecord) []deliveryRecord {
	for i := range list {
		if list[i].deliveryKey == r.deliveryKey {
			list = append(list[:i], list[i+1:]...)
			break
		}
	}
	list = append(list, r)
	return trimDeliveryRecords(list)
}

func mailRows(mail *handoffMail, wakes []handoffWake, now time.Time) (rows []*logRow, oldest int64) {
	archived := append([]deliveryRecord(nil), mail.Deliveries...)
	addedOld := false
	for _, box := range mail.Boxes {
		for _, m := range box.Msgs {
			if !waitsToBeRead(m) {
				at := cmp.Or(m.ReadAt, m.SentAt)
				if now.Sub(time.Unix(0, at)) > mailKeptRead {
					if rec, ok := deliveryRecordOf(m); ok {
						archived = append(archived, rec)
						addedOld = true
					}
					continue
				}
				if oldest == 0 || at < oldest {
					oldest = at
				}
			}
			rows = append(rows, &logRow{Op: rowMail, Session: box.SID, Msg: m})
		}
		if box.Evicted > 0 {
			box.Msgs = nil
			rows = append(rows, &logRow{Op: rowBox, Session: box.SID, Box: &box})
		}
	}
	if addedOld {
		archived = mergeDeliveryRecords(archived)
	}
	if len(archived) > 0 {
		rows = append(rows, &logRow{Op: rowDelivered, Deliveries: archived})
	}
	for window, n := range mail.Noticed {
		if n.SID != "" {
			rows = append(rows, &logRow{Op: rowNotice, Session: n.SID, Window: window, N: n.ID})
		}
	}
	for _, w := range wakes {
		for i := range w.Senders {
			rows = append(rows, &logRow{Op: rowWake, Session: w.SID, Window: w.Window, Sender: &w.Senders[i]})
		}
	}
	return rows, oldest
}

func (d *Daemon) messageRows(mail bool) (rows []*logRow, oldest int64) {
	queued := d.queue.savedRows(mail)
	var next uint64
	if mail {
		boxes, wakes := d.snapshotMail()
		rows, oldest = mailRows(&boxes, wakes, time.Now())
		next = boxes.NextID
	} else {
		next = d.agents.highestID()
	}
	rows = append(rows, &logRow{Op: rowNext, N: next})
	rows = append(rows, queued...)
	rows = append(rows, d.queueDedup.savedRows(queueDedupNow())...)
	for _, h := range d.holds.handoffState() {
		rows = append(rows, &logRow{Op: rowHold, Hold: &h})
	}
	return rows, oldest
}
