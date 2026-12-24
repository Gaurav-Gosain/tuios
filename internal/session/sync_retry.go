package session

import "time"

const (
	syncRetryFirst = 5 * time.Second
	syncRetryMax   = 5 * time.Minute
)

type syncRetry struct {
	timer *time.Timer
	pause time.Duration
}

func (r *syncRetry) later(f func()) {
	r.cancel()
	r.pause = min(max(2*r.pause, syncRetryFirst), syncRetryMax)
	r.timer = time.AfterFunc(r.pause, f)
}

func (r *syncRetry) cancel() {
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

func (r *syncRetry) done() {
	r.cancel()
	r.pause = 0
}
