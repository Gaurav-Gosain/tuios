package session

import (
	"strconv"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type viewerLeadState struct {
	mu       sync.Mutex
	sessions map[string]*viewerLead
}

type viewerLead struct {
	owner string
	at    time.Time
	holds bool
	timer *time.Timer
}

func (d *Daemon) viewerOwner(cs *connState, yield bool) string {
	if !yield || cs == nil || !d.mayActAsHuman(cs) {
		return ""
	}
	cs.mu.Lock()
	peer := cs.linkPeer
	cs.mu.Unlock()
	switch {
	case cs.viaLink && peer != "":
		return "link:" + peer
	case cs.viaLink:
		return "conn:" + cs.clientID
	case cs.peerPID > 0:
		return "pid:" + strconv.Itoa(cs.peerPID)
	}
	return "conn:" + cs.clientID
}

func (d *Daemon) viewerLeadOwner(sessionID string) string {
	d.viewerLead.mu.Lock()
	defer d.viewerLead.mu.Unlock()
	if st := d.viewerLead.sessions[sessionID]; st != nil && st.holds {
		return st.owner
	}
	return ""
}

func (d *Daemon) noteViewerActivity(sessionID, owner string) {
	if sessionID == "" || owner == "" {
		return
	}
	now := time.Now()
	d.viewerLead.mu.Lock()
	if d.viewerLead.sessions == nil {
		d.viewerLead.sessions = make(map[string]*viewerLead)
	}
	st := d.viewerLead.sessions[sessionID]
	if st == nil {
		st = &viewerLead{}
		d.viewerLead.sessions[sessionID] = st
	}
	same := st.owner == owner && st.holds && now.Sub(st.at) < activityRecalcGap
	st.owner, st.at = owner, now
	d.viewerLead.mu.Unlock()
	if !same {
		d.decideViewerLead(sessionID)
	}
}

func (d *Daemon) decideViewerLead(sessionID string) {
	sess := d.manager.GetSessionByID(sessionID)
	if sess == nil {
		d.forgetViewerLead(sessionID)
		return
	}
	clients := d.sessionSizedClients(sessionID)
	latest := d.sessionWindowSize(sess) == config.WindowSizeLatest
	var tui time.Time
	for _, c := range sizingClients(config.WindowSizeLatest, clients) {
		if c.activity.After(tui) {
			tui = c.activity
		}
	}
	now := time.Now()
	d.viewerLead.mu.Lock()
	st := d.viewerLead.sessions[sessionID]
	if st == nil {
		d.viewerLead.mu.Unlock()
		return
	}
	was := st.holds
	var wait time.Duration
	switch {
	case !latest:
		st.holds = false
	case !st.holds && st.at.After(tui):
		if tui.IsZero() || now.Sub(tui) >= latestHold {
			st.holds = true
		} else {
			wait = tui.Add(latestHold).Sub(now)
		}
	case st.holds && tui.After(st.at):
		if now.Sub(st.at) >= latestHold {
			st.holds = false
		} else {
			wait = st.at.Add(latestHold).Sub(now)
		}
	}
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	if wait > 0 {
		st.timer = time.AfterFunc(wait, func() { d.decideViewerLead(sessionID) })
	}
	holds, owner := st.holds, ""
	if holds {
		owner = st.owner
	}
	d.viewerLead.mu.Unlock()
	if was != holds || holds {
		switch {
		case was && !holds:
			LogBasic("Session %s: a viewer is no longer the latest client", sess.Name())
		case !was && holds:
			LogBasic("Session %s: a viewer is now the latest client", sess.Name())
		}
		for _, p := range sess.allPTYs() {
			p.setLeadOwner(owner)
		}
	}
}

func (d *Daemon) viewerLeadTUIActivity(sessionID string) {
	d.viewerLead.mu.Lock()
	st := d.viewerLead.sessions[sessionID]
	contended := st != nil && (st.holds || st.timer != nil)
	d.viewerLead.mu.Unlock()
	if contended {
		d.decideViewerLead(sessionID)
	}
}

func (d *Daemon) forgetViewerLead(sessionID string) {
	d.viewerLead.mu.Lock()
	defer d.viewerLead.mu.Unlock()
	if st := d.viewerLead.sessions[sessionID]; st != nil {
		if st.timer != nil {
			st.timer.Stop()
		}
		delete(d.viewerLead.sessions, sessionID)
	}
}

func (p *PTY) setLeadOwner(owner string) {
	p.streamMu.Lock()
	defer p.streamMu.Unlock()
	if p.leadOwner == owner {
		return
	}
	old := p.leadOwner
	p.leadOwner = owner
	held := false
	for _, l := range p.leases {
		held = held || l.yield && l.owner != "" && (l.owner == owner || l.owner == old)
	}
	if !held || p.ctx.Err() != nil {
		return
	}
	if err := p.applyLeasesLocked(); err != nil {
		LogBasic("PTY %s: the latest viewer's lease could not resize the pane: %v", shortID(p.ID), err)
	}
}

func (p *PTY) noteLeadOwner(owner string) {
	p.streamMu.Lock()
	p.leadOwner = owner
	p.streamMu.Unlock()
}

func (p *PTY) leadLeaseLocked() (paneLease, bool) {
	if p.leadOwner == "" {
		return paneLease{}, false
	}
	detached := p.noClients.Load()
	var lead paneLease
	found := false
	for _, l := range p.leases {
		if detached && l.fit && !l.yield {
			return paneLease{}, false
		}
		if l.yield && l.owner == p.leadOwner && l.width > 0 && l.height > 0 {
			if !found || l.width*l.height > lead.width*lead.height {
				lead = l
			}
			found = true
		}
	}
	return lead, found
}
