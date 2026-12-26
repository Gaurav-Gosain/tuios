package session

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

func (d *Daemon) snapshotMail() (handoffMail, []handoffWake) {
	w := &d.mailWake
	w.mu.Lock()
	defer w.mu.Unlock()
	mail := d.agents.handoffState()
	wakes := d.handoffMailWakes(&mail)
	return mail, wakes
}

func (d *Daemon) handoffMailWakes(mail *handoffMail) []handoffWake {
	w := &d.mailWake
	var out []handoffWake
	for e, window := range w.detached {
		if _, submitted := d.queue.wakeState(e); submitted {
			mail.keepWake(window, e.claim)
		}
	}
	for window, p := range w.panes {
		var senders []mailWakeSender
		if p.entry != nil {
			state, submitted := d.queue.wakeState(p.entry)
			switch {
			case submitted || state == queueDelivering && p.entry.claim != nil:
				mail.keepWake(window, p.entry.claim)
			case state != wakeCancelled:
				senders = append(senders, p.covered...)
			}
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

func (q *agentQueues) wakeState(e *queueEntry) (state string, submitted bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return e.state, e.submitted != 0
}

func (m *handoffMail) keepWake(window string, claim *noticeClaim) {
	if n, ok := m.Noticed[window]; ok && claim != nil && claim.id > n.ID {
		n.ID = claim.id
		m.Noticed[window] = n
	}
}
