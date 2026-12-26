package app

import (
	"runtime"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
)

type frameWrittenClock struct {
	at atomic.Int64
}

var frameClockBase = time.Now()

func (c *frameWrittenClock) note() {
	c.at.Store(int64(max(time.Since(frameClockBase), 1)))
}

func (c *frameWrittenClock) time() time.Time {
	n := c.at.Load()
	if n == 0 {
		return time.Time{}
	}
	return frameClockBase.Add(time.Duration(n))
}

func (m *OS) motionBudgetFrom() time.Time {
	from := m.lastInteractionRender
	if w := m.frameWritten.time(); w.After(from) {
		from = w
	}
	return from
}

const motionSettleMax = 100 * time.Millisecond

type motionSettle struct {
	gen      uint64
	inflight bool
	since    time.Time
}

type motionSettleMsg struct{ gen uint64 }

func (m *OS) budgetPointerMotion(now time.Time) tea.Cmd {
	if now.Sub(m.motionBudgetFrom()) < m.framePeriod() {
		m.renderSkipped = true
		m.pointerMotionPending = true
		m.motionSettle.gen++
		return nil
	}
	if m.renderSkipped {
		return nil
	}
	m.renderSkipped = true
	m.pointerMotionPending = true
	m.motionSettle.gen++
	return m.settleMotion(now)
}

func (m *OS) settleMotion(now time.Time) tea.Cmd {
	s := &m.motionSettle
	if s.inflight {
		return nil
	}
	s.inflight = true
	if s.since.IsZero() {
		s.since = now
	}
	gen := s.gen
	return func() tea.Msg {
		runtime.Gosched()
		return motionSettleMsg{gen: gen}
	}
}

func (m *OS) handleMotionSettle(msg motionSettleMsg, now time.Time) tea.Cmd {
	s := &m.motionSettle
	s.inflight = false
	m.renderSkipped = true
	if !m.pointerMotionPending {
		s.since = time.Time{}
		_, changed, due := m.takePaneOutput(now)
		m.renderSkipped = !changed
		return due
	}
	if msg.gen != s.gen && now.Sub(s.since) < motionSettleMax {
		return m.settleMotion(now)
	}
	s.since = time.Time{}
	m.renderSkipped = false
	m.holdInputFrame()
	_, _, due := m.takePaneOutput(now)
	return due
}

// SettlePointerMotion delivers the settle that a pointer move sent, as the
// program loop does once it has read the input queued behind the move. A
// caller that drives Update without a program calls it to see the move drawn.
func (m *OS) SettlePointerMotion() {
	if m.motionSettle.inflight {
		m.Update(motionSettleMsg{gen: m.motionSettle.gen})
	}
}

func (m *OS) tickPointerMotion(now time.Time) tea.Cmd {
	if !m.pointerMotionPending {
		return nil
	}
	return m.settleMotion(now)
}
