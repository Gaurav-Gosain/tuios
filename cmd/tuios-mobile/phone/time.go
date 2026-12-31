package phone

import (
	"context"
	"time"
)

type workerClock struct {
	now  func() time.Time
	wait func(context.Context, time.Duration) bool
}

func (a *App) workerNow() time.Time {
	if a.workTime != nil {
		return a.workTime.now()
	}
	return a.now()
}

func (a *App) waitFor(ctx context.Context, d time.Duration) bool {
	if a.workTime != nil {
		return a.workTime.wait(ctx, d)
	}
	if ctx.Done() == nil {
		time.Sleep(d)
		return true
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
