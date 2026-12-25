package session

import "slices"

type handoffWake struct {
	Window  string              `json:"window"`
	Session string              `json:"session"`
	SID     string              `json:"sid,omitempty"`
	Senders []handoffWakeSender `json:"senders"`
}

type handoffWakeSender struct {
	ID       uint64 `json:"id"`
	Finished string `json:"finished,omitempty"`
	Kind     string `json:"kind"`
	Window   string `json:"window,omitempty"`
	Session  string `json:"session,omitempty"`
	Hosted   bool   `json:"hosted,omitempty"`
	Outside  bool   `json:"outside,omitempty"`
	Peer     string `json:"peer,omitempty"`
	Keyed    bool   `json:"keyed,omitempty"`
	Conn     string `json:"conn,omitempty"`
}

func (d *Daemon) handoffMailWakes(mail *handoffMail) []handoffWake {
	w := &d.mailWake
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []handoffWake
	for window, p := range w.panes {
		var senders []mailWakeSender
		if p.entry != nil && d.queue.waiting(window, p.entry) {
			if n, ok := mail.Noticed[window]; ok && p.entry.claimed > 0 && n.ID == p.entry.claimed && n.Lease == 0 {
				n.ID = p.was
				mail.Noticed[window] = n
			}
			senders = append(senders, p.covered...)
		}
		for _, s := range p.senders {
			found := false
			for _, x := range senders {
				if x.id == s.id {
					found = true
					break
				}
			}
			if !found {
				senders = append(senders, s)
			}
		}
		if len(senders) == 0 {
			continue
		}
		rec := handoffWake{Window: window, SID: p.sid}
		for name, box := range mail.Boxes {
			if box.SID == p.sid {
				rec.Session = name
			}
		}
		for _, s := range senders {
			o := s.origin
			rec.Senders = append(rec.Senders, handoffWakeSender{
				ID: s.id, Finished: s.finished, Kind: o.kind, Window: o.window,
				Session: o.session, Hosted: o.hosted, Outside: o.outside, Peer: o.peer, Keyed: o.keyed, Conn: o.conn,
			})
		}
		out = append(out, rec)
	}
	return out
}

func (d *Daemon) restoreMailWakes(wakes []handoffWake) {
	for _, rec := range wakes {
		for _, s := range rec.Senders {
			d.noteMailSentAs(rec.SID, rec.Window, s.ID, queueOrigin{
				kind: s.Kind, window: s.Window, session: s.Session, hosted: s.Hosted,
				outside: s.Outside, peer: s.Peer, keyed: s.Keyed, conn: s.Conn,
			}, s.Finished)
		}
	}
}

func (q *agentQueues) waiting(window string, e *queueEntry) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if e.id == "" {
		return true
	}
	pq := q.panes[window]
	return pq != nil && slices.ContainsFunc(pq.entries, func(x *queueEntry) bool {
		return x == e && (x.state == queueWaiting || x.state == queueStalled && x.submitted == 0)
	})
}
