package session

import (
	"time"
)

const leaseInterval = 100 * time.Millisecond

type paneLease struct {
	width, height int
	fit, yield    bool
	cellW, cellH  int
	owner         string
}

func (p *PTY) leasedSizeLocked(width, height int) (int, int) {
	detached := p.noClients.Load()
	lead, leads := p.leadLeaseLocked()
	if leads {
		width, height = lead.width, lead.height
	}
	grows := !leads && (detached || p.zoomed)
	if grows {
		fw, fh := 0, 0
		for _, l := range p.leases {
			if l.fit && (detached || !l.yield) {
				fw, fh = max(fw, l.width), max(fh, l.height)
			}
		}
		if fw > 0 && fh > 0 {
			width, height = fw, fh
		}
	}
	for _, l := range p.leases {
		if l.fit && (grows || l.yield) {
			continue
		}
		if width > 0 && l.width < width {
			width = l.width
		}
		if height > 0 && l.height < height {
			height = l.height
		}
	}
	return width, height
}

func (p *PTY) setNoClients(none bool) {
	p.streamMu.Lock()
	defer p.streamMu.Unlock()
	if p.noClients.Swap(none) == none {
		return
	}
	fit := false
	for _, l := range p.leases {
		fit = fit || l.fit
	}
	if !fit || p.ctx.Err() != nil {
		return
	}
	if err := p.applyLeasesLocked(); err != nil {
		LogBasic("PTY %s: a viewer lease could not resize the pane: %v", shortID(p.ID), err)
	}
}

func (p *PTY) setZoomed(on bool) {
	p.streamMu.Lock()
	defer p.streamMu.Unlock()
	if p.zoomed == on {
		return
	}
	p.zoomed = on
	fit := false
	for _, l := range p.leases {
		fit = fit || l.fit && !l.yield
	}
	if !fit || p.noClients.Load() || p.ctx.Err() != nil {
		return
	}
	if err := p.applyLeasesLocked(); err != nil {
		LogBasic("PTY %s: a viewer lease could not resize the zoomed pane: %v", shortID(p.ID), err)
	}
}

func (s *Session) syncZoomed(p *PTY) {
	s.zoomSyncMu.Lock()
	defer s.zoomSyncMu.Unlock()
	s.stateMu.RLock()
	on := false
	if s.state != nil {
		for i := range s.state.Windows {
			if s.state.Windows[i].PTYID == p.ID && s.state.Windows[i].Zoomed {
				on = true
				break
			}
		}
	}
	s.stateMu.RUnlock()
	p.setZoomed(on)
}

func (s *Session) noteZoomLocked(before, after lifecycleSnapshot) {
	for i := range after.windows {
		w := &after.windows[i]
		was := false
		if j, ok := before.find(i, w.id); ok {
			was = before.windows[j].zoomed
		}
		if w.zoomed == was || w.ptyID == "" {
			continue
		}
		id := w.ptyID
		s.afterStateUnlockLocked(func() {
			if p := s.GetPTY(id); p != nil {
				s.syncZoomed(p)
			}
		})
	}
}

// SetLease holds the pane at most at width by height for holder, or with a
// zero size releases holder's lease. The pane is resized to what the leases
// now allow, or back to the size its clients last asked for: at once, or
// when leaseInterval has passed since the last resize a lease made.
func (p *PTY) SetLease(holder string, width, height int) error {
	return p.SetViewerLease(holder, paneLease{width: width, height: height})
}

// SetViewerLease is SetLease with the viewer's terms: a fit lease sizes the
// pane while no client shows the session. See paneLease.
func (p *PTY) SetViewerLease(holder string, l paneLease) error {
	width, height := l.width, l.height
	p.streamMu.Lock()
	defer p.streamMu.Unlock()
	if width <= 0 || height <= 0 {
		if _, ok := p.leases[holder]; !ok {
			return nil
		}
		delete(p.leases, holder)
	} else {
		if p.leases == nil {
			p.leases = make(map[string]paneLease)
		}
		p.leases[holder] = l
	}
	if wait := leaseInterval - time.Since(p.leaseAt); wait > 0 {
		if p.leaseTimer == nil {
			p.leaseTimer = time.AfterFunc(wait, p.applyLeases)
		}
		return nil
	}
	return p.applyLeasesLocked()
}

func (p *PTY) setViewerLeaseNow(holder string, l paneLease) error {
	p.streamMu.Lock()
	defer p.streamMu.Unlock()
	if p.leases == nil {
		p.leases = make(map[string]paneLease)
	}
	p.leases[holder] = l
	if p.leaseTimer != nil {
		p.leaseTimer.Stop()
		p.leaseTimer = nil
	}
	return p.applyLeasesLocked()
}

func (p *PTY) applyLeases() {
	p.streamMu.Lock()
	defer p.streamMu.Unlock()
	p.leaseTimer = nil
	if p.ctx.Err() != nil {
		return
	}
	if err := p.applyLeasesLocked(); err != nil {
		LogBasic("PTY %s: a lease could not resize the pane: %v", shortID(p.ID), err)
	}
}

func (p *PTY) applyLeasesLocked() error {
	p.leaseAt = time.Now()
	askedW, askedH := p.askedW, p.askedH
	if askedW <= 0 || askedH <= 0 {
		p.terminalMu.RLock()
		askedW, askedH = p.width, p.height
		p.terminalMu.RUnlock()
		p.askedW, p.askedH = askedW, askedH
	}
	w, h := p.leasedSizeLocked(askedW, askedH)
	if lead, ok := p.leadLeaseLocked(); ok && lead.cellW > 0 && lead.cellH > 0 {
		if err := p.UpdatePixelDimensions(lead.cellW, lead.cellH); err != nil {
			LogBasic("PTY %s: a viewer's cell could not be set: %v", shortID(p.ID), err)
		}
	} else if p.noClients.Load() {
		for _, l := range p.leases {
			if l.fit && l.cellW > 0 && l.cellH > 0 {
				if err := p.UpdatePixelDimensions(l.cellW, l.cellH); err != nil {
					LogBasic("PTY %s: a viewer's cell could not be set: %v", shortID(p.ID), err)
				}
				break
			}
		}
	}
	return p.resizeStreamLocked(w, h)
}
