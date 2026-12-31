package trpclient

import (
	"io"
	"net"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

func TestSlowAttachBoundsQueuedMessages(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int
		max  int
	}{
		{"bytes", 1 << 20, AttachBacklog >> 20},
		{"messages", 8, 4096},
		{"large", AttachBacklog + 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				local, remote := net.Pipe()
				b := &bridge{c: new(Client), local: local, remote: remote, out: trplink.NewOutbox(1024)}
				b.cond = sync.NewCond(&b.mu)
				defer b.end(io.EOF)
				data := make([]byte, tc.size)
				stopped := make(chan struct{})
				go func() {
					defer close(stopped)
					for range tc.max + 2 {
						if err := b.deliver(trplink.Message{Data: data}); err != nil {
							return
						}
					}
				}()
				synctest.Wait()
				b.mu.Lock()
				n := len(b.queue)
				b.mu.Unlock()
				if n != tc.max {
					t.Errorf("The client queued %d messages. Expected %d.", n, tc.max)
				}
				if tc.name == "messages" {
					b.end(io.EOF)
				} else {
					go b.pump()
					if _, err := io.CopyN(io.Discard, local, int64((tc.max+2)*tc.size)); err != nil {
						t.Fatal(err)
					}
				}
				<-stopped
			})
		})
	}
}
