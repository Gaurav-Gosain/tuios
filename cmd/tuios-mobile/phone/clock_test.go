package phone

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// Settle runs the frames requested by input, posted work and transitions.
// A repeating animation must not consume the lifetime of a notice.
func Settle(tt *ui.Tester) {
	end := tt.Now().Add(time.Second)
	for {
		runtime.Gosched()
		tt.Frame()
		runtime.Gosched()
		if !tt.FrameRequested() && !tt.Animating() || !tt.Now().Before(end) {
			return
		}
	}
}

// Until checks every frame, including the one that first shows a transient label.
func Until(t testing.TB, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	for end := tt.Now().Add(10 * time.Second); !ok(); tt.Frame() {
		if !tt.Now().Before(end) {
			t.Fatalf("%s: %q", what, tt.Texts())
		}
		runtime.Gosched()
	}
}

// ClockView gives each mount its own epoch, including mounts on a reused
// window. Workers see the last published frame without reading MyGo off-thread.
// The startup tests use View directly and exercise speculative font warming.
func (a *App) ClockView() {
	c := ui.Current()
	start := c.Now()
	var elapsed atomic.Int64
	a.Now = func() time.Time {
		d := c.Now().Sub(start)
		elapsed.Store(int64(d))
		return talkNow.Add(d)
	}
	ui.AfterFrame(func() { a.Now() })
	closed := make(chan struct{})
	ui.OnCleanup(func() { close(closed) })
	a.workTime = &workerClock{
		now: func() time.Time { return talkNow.Add(time.Duration(elapsed.Load())) },
		wait: func(ctx context.Context, d time.Duration) bool {
			due := make(chan struct{})
			c.Post(func() {
				c.After(d, func() { a.Now(); close(due) })
			})
			select {
			case <-ctx.Done():
				return false
			case <-closed:
				return false
			case <-due:
				return true
			}
		},
	}
	a.view(false)
}

// WithWorkers runs an in-memory test with a private scheduler and clock.
func WithWorkers(run func(*testing.T)) func(*testing.T) {
	return func(t *testing.T) { synctest.Test(t, run) }
}

func TestWorkerFollowsWindowTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := New(&artBackend{}, Hooks{}, Settings{})
		tt := ui.NewTesterWith(a.ClockView, 393, 852, ui.TesterOptions{Now: talkNow})
		defer tt.Close()
		wake := make(chan time.Time, 1)
		start := tt.Now()
		go func() {
			if a.waitFor(t.Context(), time.Second) {
				wake <- a.workerNow()
			}
		}()
		synctest.Wait()
		tt.Advance(time.Second - 32*time.Millisecond)
		synctest.Wait()
		if len(wake) != 0 {
			t.Fatal("The worker woke before one second.")
		}
		tt.Frame()
		synctest.Wait()
		if len(wake) == 0 {
			t.Fatal("The worker did not wake after one second.")
		}
		if got := <-wake; !got.Equal(start.Add(time.Second)) || !got.Equal(a.now()) {
			t.Fatalf("The worker reads %v. The app reads %v. The test starts at %v.", got, a.now(), start)
		}
	})
}
