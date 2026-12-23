package session

import (
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// Keep deadlines on one monotonic timeline. Wire timestamps still use wall time.
var quietEpoch = time.Now()

func quietTick(now time.Time) int64 {
	return quietEpoch.UnixNano() + int64(now.Sub(quietEpoch))
}

func quietTime(tick int64) time.Time {
	return quietEpoch.Add(time.Duration(tick - quietEpoch.UnixNano()))
}

// Wake once for nearby deadlines. The scan still checks each pane against its own cutoff.
func quietDeadline(next int64, delay time.Duration) time.Time {
	step := int64(min(time.Second, delay/5))
	if step > 0 {
		next += (step - next%step) % step
	}
	return quietTime(next)
}

// AgentReasonSilent is WindowState.AgentReason for a hooked pane that
// reported working and then sent no report for the silent window.
const AgentReasonSilent = "silent"

// ShownAgentState is the state a reader is shown: unknown for a silent pane,
// and AgentState for every other.
func (w *WindowState) ShownAgentState() AgentState {
	if w.AgentReason == AgentReasonSilent && w.AgentState == AgentStateWorking {
		return AgentStateUnknown
	}
	return w.AgentState
}

func (s *Session) silentCandidate(w *WindowState) bool {
	if w.AgentState != AgentStateWorking || w.AgentReason != "" || w.AgentStateAt == 0 {
		return false
	}
	claim, held := s.agentClaims[w.ID]
	return held && claim.source.Rank() == AgentSourceReport.Rank() && !claim.blocker && !s.protocolPane(w.ID)
}

func (s *Session) lastHeardLocked(w *WindowState) int64 {
	c := s.agentClaims[w.ID]
	if c.quietAt != 0 {
		return c.quietAt
	}
	return min(w.AgentStateAt, quietEpoch.UnixNano())
}

func (s *Session) noteHeardLocked(w *WindowState, claim agentClaim, held bool, r AgentReport) bool {
	if r.Source != AgentSourceReport || !held || claim.source.Rank() != AgentSourceReport.Rank() ||
		sessionGuard(w, held, s.agentHarnessPIDs[w.ID], s.agentSharedGuards[w.ID], r) != "" {
		return false
	}
	now := time.Now()
	claim.heardAt = now.UnixNano()
	claim.quietAt = quietTick(now)
	s.setAgentClaim(w.ID, claim)
	if w.AgentReason == "" {
		return false
	}
	w.AgentReason = ""
	return true
}

func (s *Session) nextSilentAt(after time.Duration) (int64, bool) {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	var next int64
	found := false
	for i := range s.state.Windows {
		w := &s.state.Windows[i]
		if !s.silentCandidate(w) {
			continue
		}
		if at := s.lastHeardLocked(w) + int64(after); !found || at < next {
			next, found = at, true
		}
	}
	return next, found
}

func (s *Session) markSilent(now time.Time, after time.Duration) int {
	if after <= 0 {
		return 0
	}
	cutoff := quietTick(now.Add(-after))
	marked := 0
	_ = s.mutateState(func(st *SessionState) error {
		for i := range st.Windows {
			w := &st.Windows[i]
			if s.silentCandidate(w) && s.lastHeardLocked(w) <= cutoff {
				w.AgentReason = AgentReasonSilent
				marked++
			}
		}
		if marked == 0 {
			return errNoStallChange
		}
		return nil
	})
	return marked
}

func clearStaleSilenceLocked(before lifecycleSnapshot, st *SessionState) {
	for i := range st.Windows {
		w := &st.Windows[i]
		if w.AgentReason == "" {
			continue
		}
		idx, ok := before.find(i, w.ID)
		if w.AgentState != AgentStateWorking || !ok ||
			before.windows[idx].agentStateAt != w.AgentStateAt {
			w.AgentReason = ""
		}
	}
}

func resolveSilentAfter(cfg time.Duration) time.Duration {
	switch {
	case cfg < 0:
		return 0
	case cfg == 0:
		return config.DefaultSilentAfter
	}
	return cfg
}

type silentAfter struct{ ns atomic.Int64 }

// SetAgentSilentAfter applies [agents] silent_after. Zero turns it off. A
// change wakes silentMonitor, which works out its deadline again.
func (d *Daemon) SetAgentSilentAfter(after time.Duration) {
	after = max(after, 0)
	if d.silent.ns.Swap(int64(after)) != int64(after) {
		d.wakes.silent.Set()
	}
}

func (d *Daemon) silentMonitor() {
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	for {
		if at, ok := d.nextSilentCheck(); ok {
			timer.Reset(time.Until(at))
		} else {
			timer.Stop()
		}
		select {
		case <-d.ctx.Done():
			return
		case <-d.wakes.silent.C():
			d.wakes.silent.Take()
		case <-timer.C:
			d.wakes.silentTicks.Add(1)
			after := time.Duration(d.silent.ns.Load())
			if d.agentsOff.Load() || after <= 0 {
				continue
			}
			now := time.Now()
			for _, sess := range d.manager.AllSessions() {
				d.checkSilent(sess, now, after)
			}
		}
	}
}

func (d *Daemon) nextSilentCheck() (time.Time, bool) {
	after := time.Duration(d.silent.ns.Load())
	if after <= 0 || d.agentsOff.Load() {
		return time.Time{}, false
	}
	var next int64
	found := false
	for _, sess := range d.manager.AllSessions() {
		if at, ok := sess.nextSilentAt(after); ok && (!found || at < next) {
			next, found = at, true
		}
	}
	if !found {
		return time.Time{}, false
	}
	at := quietDeadline(next, after)
	if now := time.Now(); !at.After(now) {
		at = now.Add(time.Second)
	}
	return at, true
}

func silentAfterFromConfig(a config.AgentsConfig) time.Duration {
	if d := a.SilentAfterDuration(); d > 0 {
		return d
	}
	return -1
}

func (d *Daemon) checkSilent(s *Session, now time.Time, after time.Duration) {
	cutoff := quietTick(now.Add(-after))
	var due []string
	s.stateMu.RLock()
	for i := range s.state.Windows {
		w := &s.state.Windows[i]
		if s.silentCandidate(w) && s.lastHeardLocked(w) <= cutoff {
			due = append(due, w.PTYID)
		}
	}
	s.stateMu.RUnlock()
	for _, id := range due {
		d.scanQuietPane(s, id, cutoff)
	}
	if len(due) > 0 {
		s.markSilent(now, after)
	}
}
