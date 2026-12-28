package session

import (
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"tuios.dev/trp/frame"
)

type restStream struct{ net.Conn }

func (restStream) Abort(uint64)      {}
func (restStream) CloseWrite() error { return nil }
func (restStream) ID() uint64        { return 1 }

// TestRestStopsThePings: a session at rest leaves the pings to the peer, sees
// a silent peer after two slow beats, and pings at once when the rest ends.
func TestRestStopsThePings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		near, far := net.Pipe()
		c := NewControl(restStream{near}, frame.NewReader(near), frame.NewWriter(near), 2*time.Second)
		defer c.stop(nil)
		defer func() { _ = far.Close() }()
		var mu sync.Mutex
		pings, answers := 0, true
		w := frame.NewWriter(far)
		send := func(typ frame.Type, body []byte) {
			mu.Lock()
			defer mu.Unlock()
			_ = w.WriteFrame(typ, body)
		}
		go func() {
			r := frame.NewReader(far)
			for {
				f, err := r.Next()
				if err != nil {
					return
				}
				if f.Type != frame.TypePing {
					continue
				}
				mu.Lock()
				pings++
				ok := answers
				mu.Unlock()
				if ok {
					go send(frame.TypePong, append([]byte(nil), f.Body...))
				}
			}
		}()
		count := func(d time.Duration) int {
			mu.Lock()
			pings = 0
			mu.Unlock()
			time.Sleep(d)
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			return pings
		}
		if n := count(time.Minute); n < 29 {
			t.Fatalf("an open session sends %d pings in a minute", n)
		}
		c.Rest(true)
		stopped := make(chan struct{})
		go func() {
			for {
				select {
				case <-stopped:
					return
				case <-time.After(10 * time.Second):
				}
				send(frame.TypePing, (&Ping{Seq: 1}).Append(nil))
			}
		}()
		if n := count(2*time.Minute + 5*time.Second); n != 0 {
			t.Fatalf("a session at rest sends %d pings while the peer sends its own", n)
		}
		c.Rest(false)
		if n := count(time.Second); n != 1 {
			t.Fatalf("the end of the rest sends %d pings", n)
		}
		if c.Err() != nil {
			t.Fatalf("the rest ended the session: %v", c.Err())
		}
		c.Rest(true)
		close(stopped)
		mu.Lock()
		answers = false
		mu.Unlock()
		time.Sleep(20 * time.Second)
		if c.Err() != nil {
			t.Fatal("a session at rest ends after one slow beat")
		}
		time.Sleep(40 * time.Second)
		if c.Err() != ErrPeerSilent {
			t.Fatalf("a silent peer gives %v", c.Err())
		}
	})
}
