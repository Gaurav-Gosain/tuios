package session

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
)

// TestAPaneOnWindowsIsNotThePerson: on Windows the daemon read no caller's
// pid, so every local caller was the person, and a program in a pane took a
// human nonce with attach-presence. There the daemon holds every process it
// starts in a job object. A local caller in that job, or one the daemon
// cannot read, counts as inside a pane. A caller outside the job, the
// daemon's own process and a link stream the hub vouched for are the person.
func TestAPaneOnWindowsIsNotThePerson(t *testing.T) {
	d, _ := startTestDaemon(t)
	dir, err := os.MkdirTemp("", "up")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	client, err := net.Dial("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	server, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })

	const paneProc, personProc, goneProc = 4101, 4102, 4103
	d.paneJob.Store(&paneJob{
		member: func(pid int) (bool, bool) {
			switch pid {
			case paneProc:
				return true, true
			case personProc:
				return false, true
			}
			return false, false
		},
	})
	cases := []struct {
		name   string
		pid    int
		person bool
	}{
		{"a process in the daemon's job", paneProc, false},
		{"a caller whose pid the kernel did not give", 0, false},
		{"a caller the daemon cannot open", goneProc, false},
		{"a process outside the job", personProc, true},
		{"the daemon's own process", os.Getpid(), true},
	}
	for _, c := range cases {
		d.paneJob.Load().pidOf = func(net.Conn) int { return c.pid }
		cs := &connState{conn: server, clientID: "job-" + c.name, done: make(chan struct{})}
		if got := d.mayActAsHuman(cs); got != c.person {
			t.Errorf("ASSERTION: %s: may act as the person = %v, want %v", c.name, got, c.person)
		}
		_, verr := d.verbAttachPresence(cs, json.RawMessage(`{}`))
		if (verr == nil) != c.person {
			t.Errorf("ASSERTION: %s: attach-presence gave a presence = %v, want %v", c.name, verr == nil, c.person)
		}
	}

	d.paneJob.Load().pidOf = func(net.Conn) int { return 0 }
	link := &connState{conn: server, clientID: "vouched-link", done: make(chan struct{}), viaLink: true, linkHuman: true}
	if !d.mayActAsHuman(link) {
		t.Errorf("a link stream the hub vouched for is no longer the person")
	}
}
