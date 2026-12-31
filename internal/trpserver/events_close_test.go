package trpserver_test

import (
	"bufio"
	"io"
	"net"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
)

func TestCloseEndsQuietSubscription(t *testing.T) {
	for _, tcp := range []bool{false, true} {
		t.Run(map[bool]string{false: "quic", true: "tcp"}[tcp], func(t *testing.T) {
			r := newResumeRig(t, time.Minute)
			r.relay.blockUDP.Store(tcp)
			closed := make(chan struct{}, 2)
			r.d.mu.Lock()
			r.d.serveMain = func(conn net.Conn) {
				defer conn.Close()
				if _, err := bufio.NewReader(conn).ReadBytes('\n'); err != nil {
					return
				}
				_, _ = io.WriteString(conn, `{"id":1,"result":{}}`+"\n")
				_, _ = io.Copy(io.Discard, conn)
				closed <- struct{}{}
			}
			r.d.mu.Unlock()
			c := r.dial(t, trpclient.Options{})
			for _, direct := range []bool{true, false} {
				t.Run(map[bool]string{true: "events", false: "verb"}[direct], func(t *testing.T) {
					if direct {
						sub, err := c.Subscribe(nil)
						if err != nil {
							t.Fatal(err)
						}
						_ = sub.Close()
					} else {
						v := c.VerbConn()
						defer v.Close()
						_ = v.SetDeadline(time.Now().Add(5 * time.Second))
						if _, err := io.WriteString(v, `{"verb":"subscribe"}`+"\n"); err != nil {
							t.Fatal(err)
						}
						if _, err := bufio.NewReader(v).ReadBytes('\n'); err != nil {
							t.Fatal(err)
						}
						_ = v.Close()
					}
					select {
					case <-closed:
					case <-time.After(2 * time.Second):
						t.Fatal("The daemon connection stays open after the subscription closes.")
					}
				})
			}
		})
	}
}
