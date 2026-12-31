package trpclient

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"tuios.dev/trp/transport"
)

func TestRetryWhileDialIsStuck(t *testing.T) {
	for _, key := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			c := &Client{lostAt: start, retryNow: make(chan struct{}, 1)}
			want := retryGap
			if key {
				c.lostAt = start.Add(-2 * time.Minute)
				want = time.Millisecond
				time.AfterFunc(want, c.wakeRetry)
			}
			var calls atomic.Int32
			done := make(chan struct{})
			winner := &countConn{}
			conn, err := c.retryDirect(t.Context(), func(ctx context.Context) (transport.Conn, error) {
				if calls.Add(1) == 1 {
					<-ctx.Done()
					close(done)
					return nil, ctx.Err()
				}
				return winner, nil
			})
			if err != nil || conn != winner || time.Since(start) != want {
				t.Fatalf("dial after %s, err %v", time.Since(start), err)
			}
			<-done
		})
	}
}
