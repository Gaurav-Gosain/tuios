package app

import (
	"fmt"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type delayedReply struct {
	net.Conn
	until atomic.Int64
}

func (c *delayedReply) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if until := c.until.Load(); until != 0 {
		time.Sleep(time.Until(time.Unix(0, until)))
	}
	return n, err
}

func TestLinkSplitFrame(t *testing.T) {
	for _, delay := range []int{0, 30, 150, 400} {
		t.Run(fmt.Sprint(delay), func(t *testing.T) {
			r := newRigSized(t, 1, 120, 36)
			r.detach()
			path, err := session.GetSocketPath()
			if err != nil {
				t.Fatal(err)
			}
			link := &delayedReply{}
			session.SetRemoteDaemon(&session.RemoteDaemon{Name: "test-link", Attach: func() (net.Conn, error) {
				c, err := daemonsock.Dial(path)
				if err != nil {
					return nil, err
				}
				link.Conn = c
				return link, nil
			}})
			t.Cleanup(func() { session.SetRemoteDaemon(nil) })
			r.attach()
			session.SetRemoteDaemon(nil)
			m := r.m
			m.layoutInstant = true
			m.ApplyLayoutModeName(LayoutModeBSP)
			if !m.AutoTiling {
				m.ToggleAutoTiling()
			}
			m.SyncStateToDaemon()
			updates := make(chan *session.SessionState, 64)
			r.client.OnStateSync(func(s *session.SessionState, _, _ string) { updates <- s })
			frame := func(label string) time.Time {
				view := string(m.composeView())
				shown := time.Now()
				if dir := os.Getenv("LINK_FRAMES"); dir != "" && delay == 150 {
					if err := os.WriteFile(dir+"/"+label+".ansi", []byte(view), 0600); err != nil {
						t.Fatal(err)
					}
				}
				return shown
			}
			frame("start")
			start := time.Now()
			link.until.Store(start.Add(time.Duration(delay) * time.Millisecond).UnixNano())
			m.SplitFocusedVertical()
			m.SyncStateToDaemon()
			local := len(m.Windows) == 2
			if !local {
				if os.Getenv("LINK_BASELINE") == "" {
					t.Fatal("the split waited for the daemon")
				}

				for len(m.Windows) < 2 {
					select {
					case s := <-updates:
						if err := m.ApplyStateSync(s); err != nil {
							t.Fatal(err)
						}
					case <-time.After(3 * time.Second):
						t.Fatal("no split")
					}
				}
			}
			shown := frame("split")
			t.Logf("first frame %.3f ms, local %v", float64(shown.Sub(start))/1e6, local)
			if local {
				if err := m.GetFocusedWindow().SendInput([]byte("printf 'time%s\\n' ly\n")); err != nil {
					t.Fatal(err)
				}

				for len(m.Windows) == 2 && m.GetFocusedWindow().PTYID == "" {
					select {
					case s := <-updates:
						if err := m.ApplyStateSync(s); err != nil {
							t.Fatal(err)
						}
					case <-time.After(3 * time.Second):
						t.Fatal("no state")
					}
				}
				if len(m.Windows) != 2 {
					t.Fatal("split refused")
				}
				r.waitDaemonShows(m.GetFocusedWindow().PTYID, "timely")
				if r.daemonShows(m.Windows[0].PTYID, "timely") {
					t.Fatal("the original pane received input")
				}
			}
			frame("end")
		})
	}
}
