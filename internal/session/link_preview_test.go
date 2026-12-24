package session

import (
	"encoding/json"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestPreviewReachesOnlyTheServersOfPanes: a machine that may only preview
// opens the port of a server that runs in a pane. It cannot type, start a
// program or reach the port of a program outside the panes, and a port that
// another program takes over after the list was read is refused.
//
// Negative controls: with paneAccepted replaced by peerOfPane and the check of
// the cached rows cut from panePortListeners, the port that was taken over
// connects. With the check cut from verbPortConnect, the port of the test
// itself connects.
func TestPreviewReachesOnlyTheServersOfPanes(t *testing.T) {
	if !portsSupported {
		t.Skip("tuios lists no ports on this system")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("needs python3")
	}
	d, sp := startTestDaemon(t)
	_, pane, _ := twoWindowSession(t, d, "work")
	d.SetLinkPolicies(map[string]config.HostConfig{
		"phone": {Allow: []string{config.LinkAllowPreview}},
		"desk":  {Allow: []string{config.LinkAllowOpen}},
		"none":  {Allow: []string{config.LinkAllowList, config.LinkAllowMail, config.LinkAllowWrite}},
	})
	connect := func(peer string, port int) (*verbConn, map[string]any) {
		c := dialLink(t, sp)
		result(t, linkPeer(t, c, peer))
		return c, callP(c, t, "port-connect", map[string]any{"port": port})
	}

	other, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close() }()
	outside := other.Addr().(*net.TCPAddr).Port
	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()

	local := dialVerb(t, sp)
	line := python + " -m http.server --bind 127.0.0.1 " + strconv.Itoa(served) + "\n"
	result(t, callP(local, t, "send-text", map[string]any{"session": "work", "window": pane, "text": line}))
	var row portRow
	deadline := time.Now().Add(20 * time.Second)
	for row.Port == 0 {
		if time.Now().After(deadline) {
			t.Fatal("list-ports never showed the server of the pane")
		}
		rows := d.readPortsSince(time.Now())
		if i := slices.IndexFunc(rows, func(r portRow) bool { return r.Port == served }); i >= 0 {
			row = rows[i]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	c, resp := connect("phone", served)
	result(t, resp)
	if _, err := io.WriteString(c.conn, "GET / HTTP/1.0\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	if line, err := c.r.ReadString('\n'); err != nil || line != "HTTP/1.0 200 OK\r\n" {
		t.Fatalf("the server of the pane answered %q, %v", line, err)
	}

	phone := dialLink(t, sp)
	result(t, linkPeer(t, phone, "phone"))
	for verb, params := range map[string]map[string]any{
		"send-text":     {"session": "work", "window": pane, "text": "x"},
		"run":           {"session": "work", "window": pane, "command": "true"},
		"new-window":    {"session": "work"},
		"new-session":   {"name": "more"},
		"exec":          {"line": "true"},
		"capture-pane":  {"session": "work", "window": pane},
		"list-sessions": {},
	} {
		if got := errCode(t, callP(phone, t, verb, params)); got != ErrVerbForbidden {
			t.Errorf("%s with preview alone gave %q, want forbidden", verb, got)
		}
	}

	_, resp = connect("phone", outside)
	mustRefuse(t, resp, ErrVerbPortClosed, "preview of a program outside the panes")
	_, resp = connect("desk", outside)
	result(t, resp)
	_, resp = connect("none", served)
	mustRefuse(t, resp, ErrVerbForbidden, "port-connect with neither preview nor open")
	data, _ := json.Marshal(resp)
	var refusal struct {
		Error struct {
			Hint VerbHint `json:"hint"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &refusal) != nil || !slices.Equal(refusal.Error.Hint.Missing, []string{config.LinkAllowPreview}) {
		t.Errorf("the refusal names %q, want preview: %s", refusal.Error.Hint.Missing, data)
	}

	server, err := os.FindProcess(row.PID)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Kill(); err != nil {
		t.Fatal(err)
	}
	var taken net.Listener
	for taken == nil {
		if time.Now().After(deadline) {
			t.Fatal("the port never came free")
		}
		if taken, err = net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(served)); err != nil {
			taken = nil
			time.Sleep(20 * time.Millisecond)
		}
	}
	defer func() { _ = taken.Close() }()
	d.ports.mu.Lock()
	d.ports.rows, d.ports.at = []portRow{row}, time.Now()
	d.ports.mu.Unlock()
	_, resp = connect("phone", served)
	mustRefuse(t, resp, ErrVerbPortClosed, "a port that another program took over after the list was read")
}

// TestTheAddressesOfAPanesListener: the preview connects only to the loopback
// addresses that the listener of a pane covers.
func TestTheAddressesOfAPanesListener(t *testing.T) {
	for addr, want := range map[string][]string{
		"0.0.0.0": {"127.0.0.1"}, "127.0.0.1": {"127.0.0.1"}, "::1": {"::1"}, "::": {"127.0.0.1", "::1"}, "192.168.1.5": nil,
	} {
		got := panePortHosts(3000, []listenHit{{pid: 7, port: 3000, addr: addr}, {pid: 8, port: 3001, addr: "127.0.0.1"}})
		if hosts := slices.Sorted(maps.Keys(got)); !slices.Equal(hosts, want) {
			t.Errorf("a listener on %s: %q, want %q", addr, hosts, want)
		}
		for host, pids := range got {
			if !slices.Equal(pids, []int{7}) {
				t.Errorf("a listener on %s: %s is of %v", addr, host, pids)
			}
		}
	}
}
