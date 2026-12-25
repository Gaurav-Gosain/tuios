package session

import (
	"sync"
	"sync/atomic"
)

type mailQuestion struct {
	item    string
	request string
	sid     string
	newest  uint64
	state   string
	started bool
}

type mailQuestions struct {
	mu    sync.Mutex
	open  map[string]*mailQuestion
	count atomic.Int32
}

func (q *mailQuestions) put(window string, mq *mailQuestion) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.open == nil {
		q.open = map[string]*mailQuestion{}
	}
	q.open[window] = mq
	q.count.Store(int32(len(q.open))) //nolint:gosec // at most one for each window
}

func (q *mailQuestions) take(window string, when func(*mailQuestion) bool) *mailQuestion {
	if q.count.Load() == 0 {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	mq := q.open[window]
	if mq == nil || !when(mq) {
		return nil
	}
	delete(q.open, window)
	q.count.Store(int32(len(q.open))) //nolint:gosec // at most one for each window
	return mq
}

func (mq *mailQuestion) turnEnded(ev SessionEvent) bool {
	if ev.Reason == AgentReasonSilent {
		return false
	}
	was := mq.state
	mq.state = ev.State
	switch ev.State {
	case AgentStateWorking.Name():
		mq.started = mq.started || was != ev.State && was != AgentStateNeedsInput.Name()
	case AgentStateIdle.Name(), AgentStateDone.Name():
		return mq.started
	}
	return false
}

func (d *Daemon) noteMailQuestionEvent(ev SessionEvent) {
	if ev.Type != EventAgentState {
		return
	}
	d.settleMailQuestion(ev.Window, d.mailAsks.take(ev.Window, func(mq *mailQuestion) bool { return mq.turnEnded(ev) }))
}

func (d *Daemon) noteMailQuestionRead(window string) {
	d.settleMailQuestion(window, d.mailAsks.take(window, func(mq *mailQuestion) bool {
		for _, m := range d.agents.unreadFor(mq.sid, window) {
			if m.ID <= mq.newest {
				return false
			}
		}
		return true
	}))
}

func (d *Daemon) settleMailQuestion(window string, mq *mailQuestion) {
	if mq == nil {
		return
	}
	d.queue.mailAnswered(window)
	d.attention.closeItem(mq.item)
	LogBasic("The question about the mail of window %s closed: the agent went on", shortWindowID(window))
}
