package app

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type reconnectTestConn struct {
	net.Conn
	since   *time.Time
	changed chan struct{}
}

func (c *reconnectTestConn) ReconnectState() (time.Time, <-chan struct{}) {
	return *c.since, c.changed
}

func TestDockShowsOnlyTheLiveAttachReconnect(t *testing.T) {
	var since time.Time
	r := newRigSized(t, 1, 140, 30, func(*rig) {
		socket, err := session.GetSocketPath()
		if err != nil {
			t.Fatal(err)
		}
		session.SetRemoteDaemon(&session.RemoteDaemon{
			Name: "tuios://build",
			Attach: func() (net.Conn, error) {
				conn, err := net.Dial("unix", socket)
				if err != nil {
					return nil, err
				}
				return &reconnectTestConn{Conn: conn, since: &since, changed: make(chan struct{})}, nil
			},
		})
		t.Cleanup(func() { session.SetRemoteDaemon(nil) })
	})
	m := r.m
	for _, name := range []string{federation.LocalHostName, "build", "tuios://build", "other"} {
		m.FederationHosts = append(m.FederationHosts, FederationHost{Name: name, Status: string(federation.StatusReconnecting)})
	}
	m.FederationHosts = append(m.FederationHosts, FederationHost{Name: "steady", Status: string(federation.StatusUp)})
	check := func(stage string, want bool) {
		t.Helper()
		row := dockRow(t, m)
		if strings.Contains(row, "Reconnecting") != want {
			t.Fatalf("%s: want reconnect notice %v in %q", stage, want, row)
		}
		if m.hostReconnect != nil || m.daemonReconnect != nil || m.inputHeld {
			t.Fatalf("%s: the notice started a second reconnect or held input", stage)
		}
	}
	check("stale host list", false)
	since = time.Now()
	check("short outage", false)
	since = time.Now().Add(-hostDropNoticeGrace)
	check("still attached", true)
	hosts := m.FederationHosts
	m.FederationHosts = nil
	check("no host watch", true)
	m.FederationHosts = hosts
	m.AttachedHost = "steady"
	check("another host", false)
	m.AttachedHost = "other"
	check("another host that reconnects", true)
	m.AttachedHost = ""
	since = time.Time{}
	check("recovered with stale host list", false)
	since = time.Now()
	check("new short outage", false)
	since = time.Now().Add(-hostDropNoticeGrace)
	m.DaemonClient = r.ctl
	check("local client", false)
	m.DaemonClient = r.client
}
