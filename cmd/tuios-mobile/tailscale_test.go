//go:build mygo0

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/tailnet"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/tailnet/tailtest"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
)

type tailRig struct {
	*touchRig
	node    *tailnet.Node
	trp     string
	port    int
	stopTRP func()
}

func (r *touchRig) savedMachine() saved {
	r.t.Helper()
	var list []saved
	data, err := os.ReadFile(filepath.Join(r.dir, "machines.json"))
	if err == nil {
		err = json.Unmarshal(data, &list)
	}
	if err != nil || len(list) != 1 {
		r.t.Fatalf("the saved machines: %s, %v", data, err)
	}
	return list[0]
}

func newTailRig(t *testing.T) *tailRig {
	t.Helper()
	r := &tailRig{touchRig: newTouchRig(t)}
	r.stopTRP = r.serveTRP()
	r.learn()
	m := r.savedMachine()
	r.trp = m.TRPAddr
	_, port, err := net.SplitHostPort(m.Addr)
	if err != nil {
		t.Fatal(err)
	}
	ssh, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r.port = free.Addr().(*net.TCPAddr).Port
	_ = free.Close()

	c := tailtest.Control(t)
	studio := tailtest.Computer(t, c, "studio")
	tailtest.Pass(t, studio, r.port, r.trp)
	tailtest.Pass(t, studio, ssh, m.Addr)
	r.node = tailnet.New(tailnet.Config{
		Dir:        filepath.Join(r.dir, "tailnet"),
		Key:        func() ([]byte, error) { return bytes.Repeat([]byte{7}, 32), nil },
		ControlURL: c.HTTPTestServer.URL,
	})
	r.node.Use(func() string { return "tablet" }, func() {})
	t.Cleanup(r.node.Close)
	if err := r.node.SignIn(); err != nil {
		t.Fatal(err)
	}
	if !waitFor(time.Minute, func() bool { return r.node.Status().Phase == tailnet.On }) {
		t.Fatalf("the node is %+v", r.node.Status())
	}

	name := "studio." + tailtest.Domain
	m.Addr = net.JoinHostPort(name, strconv.Itoa(ssh))
	m.Addrs = []string{m.Addr, "127.0.0.1:1"}
	m.TRPAddr = net.JoinHostPort(name, strconv.Itoa(r.port))
	key, _ := os.ReadFile(filepath.Join(r.dir, "known_host-devbox"))
	m.HostKey = strings.TrimSpace(string(key))
	data, _ := json.Marshal([]saved{m})
	if err := os.WriteFile(filepath.Join(r.dir, "machines.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *tailRig) tailApp() *backend {
	r.t.Helper()
	b, err := newBackendOn(r.dir, func() {}, r.node)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { stopAll(b) })
	return b
}

func (r *tailRig) lan(line tailtest.Line) (stop func()) {
	r.t.Helper()
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(r.port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		r.t.Fatal(err)
	}
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		r.t.Fatal(err)
	}
	stop = tailtest.Forward(ln, pc, r.trp, line)
	r.t.Cleanup(stop)
	return stop
}

func (r *tailRig) goes(b *backend, via, way string, within time.Duration) phone.Machine {
	r.t.Helper()
	var m phone.Machine
	start := time.Now()
	if !waitFor(within, func() bool {
		m = b.Snapshot().Machines[0]
		tail := way == wayTailnet && m.Way == wayRelayed
		return m.Up() && m.Via == via && (m.Way == way || tail)
	}) {
		r.t.Fatalf("the app does not go %s with %s: %+v, %q, %q, advice %q", way, via, m.Status, m.Via, m.Way, m.Advice)
	}
	r.t.Logf("%s, %s after %v: %s", way, via, time.Since(start).Round(time.Millisecond), m.Over())
	return m
}

var counted = regexp.MustCompile(`line (\d+)\b`)

func lines(p phone.Pane) (last int, gap string) {
	for _, m := range counted.FindAllStringSubmatch(paneText(p), -1) {
		n, _ := strconv.Atoi(m[1])
		if last != 0 && n != last+1 {
			gap = fmt.Sprintf("%d comes after %d", n, last)
		}
		last = n
	}
	return last, gap
}

// TestLiveTailnet: a paired machine that only the tailnet inside the app
// reaches connects over tuios://. When the device joins the network of the
// machine, the session moves to the direct way, and back when it leaves, and
// the output of a pane goes on with no line lost. Without a TRP server SSH
// goes through the tailnet, and tuios:// takes over when it is back.
func TestLiveTailnet(t *testing.T) {
	r := newTailRig(t)
	b := r.tailApp()
	m := r.goes(b, "tuios://", wayTailnet, 30*time.Second)
	if !strings.Contains(m.Status.Text, "over quic") {
		t.Errorf("the status is %q, want QUIC through the tailnet", m.Status.Text)
	}
	id := r.pane("count", "line 1", "sh", "-c", "i=0; while :; do i=$((i+1)); echo line $i; sleep 0.05; done")
	p := b.OpenPane("devbox", "qa", id, func() {})
	t.Cleanup(p.Close)
	grows := func(what string) {
		t.Helper()
		from, _ := lines(p)
		if !waitFor(20*time.Second, func() bool { n, _ := lines(p); return n > from+20 }) {
			t.Fatalf("%s: the pane stopped at line %d:\n%s", what, from, paneText(p))
		}
		if _, gap := lines(p); gap != "" {
			t.Errorf("%s: %s:\n%s", what, gap, paneText(p))
		}
	}
	grows("over the tailnet")

	leave := r.lan(tailtest.Line{})
	r.goes(b, "tuios://", wayDirect, 60*time.Second)
	grows("after the move to the direct way")
	leave()
	r.goes(b, "tuios://", wayTailnet, 30*time.Second)
	grows("back on the tailnet")

	r.stopTRP()
	r.goes(b, "SSH", wayTailnet, 60*time.Second)
	grows("over SSH")
}

// TestLiveTailnetSleeps: an app in the background stops the node, and the
// machine is back soon after the app is on the screen again.
func TestLiveTailnetSleeps(t *testing.T) {
	r := newTailRig(t)
	b := r.tailApp()
	r.goes(b, "tuios://", wayTailnet, 30*time.Second)
	b.mu.Lock()
	b.away = true
	b.mu.Unlock()
	b.pause()
	if st := r.node.Status(); st.Phase != tailnet.Asleep {
		t.Fatalf("the node of an app in the background is %+v", st)
	}
	b.SetAway(false)
	r.goes(b, "tuios://", wayTailnet, 30*time.Second)
}

var _ dial.Tailnet = (*tailnet.Node)(nil)
