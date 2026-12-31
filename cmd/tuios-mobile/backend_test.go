package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/pairclient"
)

// TestOldMachinesLoad: machines.json from before the app kept every address
// holds one address. Such a machine loads, is dialed, and says what to do when
// nothing answers.
func TestOldMachinesLoad(t *testing.T) {
	dir := t.TempDir()
	old := `[{"name":"studio","addr":"127.0.0.1:1","user":"me","command":"tuios","device":"phone"}]`
	if err := os.WriteFile(filepath.Join(dir, "machines.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := newBackend(dir, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, c := range b.conns {
			c.stop()
		}
	})
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		ms := b.Snapshot().Machines
		if len(ms) != 1 || ms[0].Name != "studio" || !slices.Equal(ms[0].Addrs, []string{"127.0.0.1:1"}) {
			t.Fatalf("the old machine loads as %+v", ms)
		}
		if ms[0].Status.State == dc.TransportDown {
			if ms[0].Over() != "" || !strings.Contains(ms[0].Advice, "Turn on SSH") {
				t.Fatalf("a refused machine shows %q and advises %q", ms[0].Over(), ms[0].Advice)
			}
			return
		}
		if time.Now().After(end) {
			t.Fatalf("the machine is not down: %+v", ms[0].Status)
		}
	}
}

// TestLastGoodAddressGoesFirst: the address that worked is tried first the
// next time, over SSH and over TRP, and the others stay.
func TestLastGoodAddressGoesFirst(t *testing.T) {
	m := saved{Name: "studio", Addr: "192.0.2.7:22", Addrs: []string{"192.0.2.7:22", "studio.example.ts.net:22"}, TRPAddr: "192.0.2.7:7681"}
	got := m.used("studio.example.ts.net:7681")
	if want := []string{"studio.example.ts.net:22", "192.0.2.7:22"}; got.Addr != want[0] || !slices.Equal(got.sshAddrs(), want) {
		t.Errorf("SSH tries %q first of %q, want %q", got.Addr, got.sshAddrs(), want)
	}
	if want := []string{"studio.example.ts.net:7681", "192.0.2.7:7681"}; !slices.Equal(got.trpAddrs(), want) {
		t.Errorf("TRP tries %q, want %q", got.trpAddrs(), want)
	}
}

// TestAdviceNamesTheNetwork: only a machine with a Tailscale address asks for
// Tailscale.
func TestAdviceNamesTheNetwork(t *testing.T) {
	lan := saved{Name: "studio", Addr: "192.0.2.7:22"}
	tail := saved{Name: "studio", Addr: "192.0.2.7:22", Addrs: []string{"192.0.2.7:22", "100.64.0.9:22"}}
	if got := lan.advice(dial.FaultUnreachable); strings.Contains(got, "Tailscale") || !strings.Contains(got, "Wi-Fi") {
		t.Errorf("on a LAN: %q", got)
	}
	if got := tail.advice(dial.FaultUnreachable); got != "Turn on Tailscale on this device, or join the same Wi-Fi network as studio." {
		t.Errorf("with a Tailscale address: %q", got)
	}
}

// TestAMachineWithoutADaemon: the app says in words that tuios does not run, and
// never shows the state of the link as the program names it.
func TestAMachineWithoutADaemon(t *testing.T) {
	for status, want := range map[federation.Status]string{federation.StatusNoDaemon: "tuios is not running on devbox. Start tuios there.", federation.StatusDisconnected: "Check the address and the connection. Then try again."} {
		c := &conn{b: &backend{changed: func() {}}, m: saved{Name: "devbox"}}
		c.failed(fmt.Errorf("list: %w", &federation.UnreachableError{Host: "computer", Status: status}), "")
		if c.advice != want || c.status.Text != "Not connected" {
			t.Errorf("%s: %q, %q", status, c.advice, c.status.Text)
		}
	}
}

func TestOlderDaemonRefusesYield(t *testing.T) {
	for _, param := range []string{"yield", "window"} {
		calls := 0
		open := func(_ context.Context, p map[string]any) (*dc.PaneStream, dc.PaneStreamReply, error) {
			calls++
			if calls == 1 {
				return nil, dc.PaneStreamReply{}, &dc.VerbCallError{Code: "invalid_params", Hint: &dc.VerbHint{Param: param}}
			}
			if len(p) != 2 || p["session"] != "atlas" || p["window"] != "console" {
				t.Fatalf("retry changed target or requested a resize: %v", p)
			}
			return nil, dc.PaneStreamReply{Cols: 100}, nil
		}
		_, reply, err := openPaneStream(t.Context(), open, map[string]any{"session": "atlas", "window": "console", "yield": true, "lease_cols": 44, "lease_rows": 20})
		if param == "yield" {
			if calls != 2 || err != nil || reply.Cols != 100 {
				t.Fatal(calls, reply, err)
			}
		} else if calls != 1 || err == nil {
			t.Fatal("retried an unrelated error")
		}
	}
}

func TestMachineDetailsStayOffThePage(t *testing.T) {
	const raw = "verb file-stat has no parameter hold"
	c := &conn{b: &backend{changed: func() {}}, m: saved{Name: "desk"}}
	c.failed(&dc.VerbCallError{Code: "invalid_params", Message: raw}, raw)
	if !strings.Contains(c.advice, "Update tuios") || strings.Contains(c.advice+c.status.Text+c.status.Detail, "file-stat") {
		t.Fatalf("connection: %q %v", c.advice, c.status)
	}
	err := pairError(pairclient.Link{Machine: "desk"}, &pairclient.Error{Status: 400, Text: raw})
	if strings.Contains(err.Error(), "file-stat") || !strings.Contains(err.Error(), "tuios pair") {
		t.Fatalf("pairing: %q", err)
	}
}

type failedLink struct {
	dc.Transport
	reason string
}

func (l failedLink) Status() dc.TransportStatus {
	return dc.TransportStatus{State: dc.TransportDown, Text: l.reason, Detail: l.reason}
}

func TestLiveMachineWords(t *testing.T) {
	for _, raw := range []string{"Verb file-stat has no parameter hold", "rpc: invalid_params"} {
		c := &conn{b: &backend{}, m: saved{Name: "desk"}, t: failedLink{reason: raw}}
		m := c.machine()
		if strings.Contains(raw, "file-stat") && !strings.Contains(m.Advice, "Update tuios") {
			t.Errorf("missing update advice: %q", m.Advice)
		}
		if strings.Contains(m.Status.Text+m.Advice, raw) || !strings.Contains(m.Advice, "try again") {
			t.Errorf("live link: %q %q", m.Status.Text, m.Advice)
		}
	}
}

func TestSavedNotificationWords(t *testing.T) {
	for _, raw := range []string{"Verb file-stat has no parameter hold", "rpc: invalid_params", "unknown verb list-push"} {
		p := &pusher{on: func() bool { return true }, regs: map[string]*pushReg{"one": {Machine: "desk", Error: raw}, "two": {Machine: "studio", Registered: true}}}
		words := p.Status()
		if raw != "rpc: invalid_params" && !strings.Contains(words, "Update tuios") {
			t.Errorf("missing update advice: %q", words)
		}
		if strings.Contains(words, raw) || !strings.Contains(words, "studio") || !strings.Contains(words, "desk") || !strings.Contains(words, "try again") {
			t.Errorf("notifications: %q", words)
		}
	}
}
