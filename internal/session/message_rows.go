package session

import (
	"cmp"
	"slices"
	"time"
)

const (
	rowMail     = "mail"
	rowRead     = "read"
	rowSeen     = "seen"
	rowReleased = "released"
	rowBox      = "box"
	rowNext     = "next"
	rowNotice   = "notice"
	rowWake     = "wake"
	rowForget   = "forget"
	rowRename   = "rename"
	rowQueue    = "queue"
	rowTyping   = "typing"
	rowUntyped  = "untyped"
	rowEnd      = "end"
	rowClient   = "client"
	rowHold     = "hold"
	rowUnhold   = "unhold"
	rowHandOver = "handover"
)

type logRow struct {
	Op      string             `json:"op"`
	Session string             `json:"session,omitempty"`
	Window  string             `json:"window,omitempty"`
	Name    string             `json:"name,omitempty"`
	N       uint64             `json:"n,omitempty"`
	IDs     []uint64           `json:"ids,omitempty"`
	At      int64              `json:"at,omitempty"`
	Mail    bool               `json:"mail,omitempty"`
	Msg     *AgentMessage      `json:"msg,omitempty"`
	Box     *handoffMailbox    `json:"box,omitempty"`
	Sender  *handoffWakeSender `json:"sender,omitempty"`
	Entry   *handoffQueueEntry `json:"entry,omitempty"`
	Client  *logClient         `json:"client,omitempty"`
	Hold    *handoffHold       `json:"hold,omitempty"`
}

type logClient struct {
	Kind     string `json:"kind"`
	Peer     string `json:"peer,omitempty"`
	Window   string `json:"window,omitempty"`
	Target   string `json:"target"`
	ID       string `json:"id"`
	Prompt   string `json:"prompt"`
	Position int    `json:"position,omitempty"`
	At       int64  `json:"at"`
}

func (r *logRow) isMail() bool {
	switch r.Op {
	case rowMail, rowRead, rowSeen, rowReleased, rowBox, rowNotice, rowWake:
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
	bus     *agentBus
	wakes   map[string]*handoffWake
	panes   map[string]*handoffQueuePane
	mailing map[string]string
	clients []*logClient
	holds   map[string]handoffHold
	handed  bool
}

func newSavedMessages() *savedMessages {
	return &savedMessages{
		bus:     newAgentBus(),
		wakes:   map[string]*handoffWake{},
		panes:   map[string]*handoffQueuePane{},
		mailing: map[string]string{},
		holds:   map[string]handoffHold{},
	}
}

func (s *savedMessages) apply(r *logRow) {
	switch r.Op {
	case rowMail:
		if mb := s.bus.box(r.Session); r.Msg != nil && mb.find(r.Msg.ID) == nil {
			r.Msg.Session = r.Session
			mb.append(r.Msg)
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
		if r.Box != nil {
			mb := s.bus.box(r.Session)
			mb.evicted, mb.evictedUnread, mb.evictedUnreadGone = r.Box.Evicted, r.Box.EvictedUnread, r.Box.EvictedUnreadGone
		}
	case rowNext:
		s.bus.nextID = max(s.bus.nextID, r.N)
	case rowNotice:
		if s.bus.noticed == nil {
			s.bus.noticed = map[string]noticeMark{}
		}
		s.bus.noticed[r.Window] = noticeMark{id: r.N, session: r.Session}
	case rowWake:
		w := s.wakes[r.Window]
		if w == nil {
			w = &handoffWake{Window: r.Window}
			s.wakes[r.Window] = w
		}
		w.Session = r.Session
		if r.Sender != nil && !slices.ContainsFunc(w.Senders, func(x handoffWakeSender) bool { return x.ID == r.Sender.ID }) {
			w.Senders = append(w.Senders, *r.Sender)
			w.Senders = w.Senders[max(0, len(w.Senders)-mailWakeMaxSenders):]
		}
	case rowForget:
		s.forget(r.Session)
	case rowRename:
		s.rename(r.Session, r.Name)
	case rowQueue:
		s.queue(r)
	case rowTyping, rowUntyped:
		if r.Mail {
			s.mailing[r.Window] = r.Name
		}
		s.entry(r.Name, func(p *handoffQueuePane, i int) {
			p.Entries[i].Asks = ""
			if r.Op == rowTyping {
				p.Entries[i].Asks = asksTyped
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
		s.handed = true
	}
}

func (s *savedMessages) queue(r *logRow) {
	if r.Entry == nil {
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
	p.Session = r.Session
	p.Entries = append(p.Entries, *r.Entry)
	if r.Client != nil {
		s.clients = append(s.clients, r.Client)
	}
}

func (s *savedMessages) entry(id string, f func(p *handoffQueuePane, i int)) {
	for _, p := range s.panes {
		if i := slices.IndexFunc(p.Entries, func(e handoffQueueEntry) bool { return e.ID == id }); i >= 0 {
			f(p, i)
			return
		}
	}
}

func (s *savedMessages) forget(session string) {
	delete(s.bus.boxes, session)
	for window, p := range s.panes {
		if p.Session == session {
			delete(s.panes, window)
		}
	}
}

func (s *savedMessages) rename(old, name string) {
	s.bus.renameLocked(old, name)
	for _, p := range s.panes {
		if p.Session == old {
			p.Session = name
		}
	}
}

func mailRows(mail *handoffMail, wakes []handoffWake, now time.Time) (rows []*logRow, oldest int64) {
	for name, box := range mail.Boxes {
		for _, m := range box.Msgs {
			if !waitsToBeRead(m) {
				at := cmp.Or(m.ReadAt, m.SentAt)
				if now.Sub(time.Unix(0, at)) > mailKeptRead {
					continue
				}
				if oldest == 0 || at < oldest {
					oldest = at
				}
			}
			rows = append(rows, &logRow{Op: rowMail, Session: name, Msg: m})
		}
		if box.Evicted > 0 {
			box.Msgs = nil
			rows = append(rows, &logRow{Op: rowBox, Session: name, Box: &box})
		}
	}
	for window, n := range mail.Noticed {
		if _, ok := mail.Boxes[n.Session]; ok {
			rows = append(rows, &logRow{Op: rowNotice, Session: n.Session, Window: window, N: n.ID})
		}
	}
	for _, w := range wakes {
		for i := range w.Senders {
			rows = append(rows, &logRow{Op: rowWake, Session: w.Session, Window: w.Window, Sender: &w.Senders[i]})
		}
	}
	return rows, oldest
}

func (d *Daemon) messageRows(mail bool) (rows []*logRow, oldest int64) {
	queued := d.queue.savedRows(mail)
	boxes := d.agents.handoffState()
	if mail {
		rows, oldest = mailRows(&boxes, d.handoffMailWakes(&boxes), time.Now())
	}
	rows = append(rows, &logRow{Op: rowNext, N: boxes.NextID})
	rows = append(rows, queued...)
	rows = append(rows, d.queueDedup.savedRows(queueDedupNow())...)
	for _, h := range d.holds.handoffState() {
		rows = append(rows, &logRow{Op: rowHold, Hold: &h})
	}
	return rows, oldest
}
