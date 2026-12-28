package session

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

// TestLinkX11AllowedFollowsThePolicy: the far daemon lets a peer forward X11
// only with the x11 capability, on by default, and a pinned name wins over
// the name the hub gave.
func TestLinkX11AllowedFollowsThePolicy(t *testing.T) {
	d, sp := startTestDaemon(t)
	d.SetLinkPolicies(map[string]config.HostConfig{
		"laptop": {Allow: []string{"list", "open"}},
		"desk":   {Allow: []string{"list", "x11"}},
	})
	if err := LinkX11Allowed(sp, federation.StreamOpen{From: "laptop"}, "", ""); err == nil {
		t.Error("ASSERTION: a peer without x11 in allow may forward X11")
	} else if !strings.Contains(err.Error(), "x11") || !strings.Contains(err.Error(), "laptop") {
		t.Errorf("the refusal %q does not name x11 and the peer", err)
	}
	if err := LinkX11Allowed(sp, federation.StreamOpen{From: "desk"}, "", ""); err != nil {
		t.Errorf("a peer with x11 was refused: %v", err)
	}
	if err := LinkX11Allowed(sp, federation.StreamOpen{From: "desk"}, "laptop", ""); err == nil {
		t.Error("ASSERTION: the hub's name won over the pinned one")
	}
	if err := LinkX11Allowed(sp, federation.StreamOpen{From: "other"}, "", ""); err != nil {
		t.Errorf("a peer with the default policy was refused: %v", err)
	}
}

// TestDialForLinkX11IsAccepted: the daemon takes the X11 display that
// stdio-proxy names in link-peer. A refused parameter would fail every
// stream of a link that forwards X11.
func TestDialForLinkX11IsAccepted(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	conn, err := DialForLinkX11(sp, federation.StreamOpen{From: "laptop"}, "", "", "localhost:10.0", "/run/user/1/tuios/x11-laptop.auth")
	if err != nil {
		t.Fatalf("ASSERTION: a link connection that names its X11 display was refused: %v", err)
	}
	_ = conn.Close()
}

func TestLinkX11ReserveKeepsTheNumberAcrossALinkDrop(t *testing.T) {
	d, sp := startTestDaemon(t)
	d.SetLinkPolicies(map[string]config.HostConfig{"desk": {Allow: []string{"x11"}, HostedGrace: "300ms"}})
	n, ls, release, err := LinkX11Reserve(sp, federation.StreamOpen{From: "desk"}, "", "")
	if err != nil {
		t.Fatalf("ASSERTION: the daemon kept no X display: %v", err)
	}
	addr := "127.0.0.1:" + strconv.Itoa(6000+n)
	for _, l := range ls {
		_ = l.Close()
	}
	release()
	time.Sleep(50 * time.Millisecond)
	if l, err := net.Listen("tcp4", addr); err == nil {
		_ = l.Close()
		t.Fatalf("ASSERTION: %s was free right after the link dropped", addr)
	}

	n2, ls, release, err := LinkX11Reserve(sp, federation.StreamOpen{From: "desk"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if n2 != n {
		t.Fatalf("ASSERTION: the redial got display %d, want %d", n2, n)
	}
	for _, l := range ls {
		_ = l.Close()
	}
	release()

	deadline := time.Now().Add(5 * time.Second)
	for {
		l, err := net.Listen("tcp4", addr)
		if err == nil {
			_ = l.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the daemon still holds %s after the grace: %v", addr, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestTheXDisplayStaysWithAPaneThatOutlivesTheHold: a pane keeps the grace it
// started with, so a grace that got shorter must not free the display number
// that the pane still has in its DISPLAY.
func TestTheXDisplayStaysWithAPaneThatOutlivesTheHold(t *testing.T) {
	for _, grace := range []string{"0", "50ms"} {
		t.Run(grace, func(t *testing.T) {
			d, sp := startTestDaemon(t)
			d.SetLinkPolicies(map[string]config.HostConfig{"desk": {Allow: []string{"x11"}, HostedGrace: grace}})
			n, ls, release, err := LinkX11Reserve(sp, federation.StreamOpen{From: "desk"}, "", "")
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range ls {
				_ = l.Close()
			}
			spec := hostedPaneSpec{Width: 80, Height: 24, Command: []string{"/bin/sh", "-c", "sleep 60"}}
			hp, err := d.registerHostedPane(spec, time.Minute, []string{"DISPLAY=localhost:" + strconv.Itoa(n) + ".0"})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(hp.close)
			release()
			addr := "127.0.0.1:" + strconv.Itoa(6000+n)
			for end := time.Now().Add(500 * time.Millisecond); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
				if l, err := net.Listen("tcp4", addr); err == nil {
					_ = l.Close()
					t.Fatalf("ASSERTION: %s was free while a pane still used it", addr)
				}
			}
			hp.close()
			deadline := time.Now().Add(5 * time.Second)
			for {
				l, err := net.Listen("tcp4", addr)
				if err == nil {
					_ = l.Close()
					return
				}
				if time.Now().After(deadline) {
					t.Fatalf("the daemon still holds %s after the last pane ended: %v", addr, err)
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
}

// TestLinkX11ReserveCarriesThePairID: a paired device gets its kept X
// display only with the pair id of its table.
func TestLinkX11ReserveCarriesThePairID(t *testing.T) {
	d, sp := startTestDaemon(t)
	d.SetLinkPolicies(map[string]config.HostConfig{"phone": {Allow: []string{"x11"}, Pair: "PAIRING"}})
	_, ls, release, err := LinkX11Reserve(sp, federation.StreamOpen{From: "laptop"}, "phone", "PAIRING")
	if err != nil {
		t.Fatalf("ASSERTION: the paired device got no X display: %v", err)
	}
	for _, l := range ls {
		_ = l.Close()
	}
	release()
	for _, pair := range []string{"", "OTHER"} {
		if _, ls, release, err := LinkX11Reserve(sp, federation.StreamOpen{From: "laptop"}, "phone", pair); err == nil {
			for _, l := range ls {
				_ = l.Close()
			}
			release()
			t.Errorf("ASSERTION: pair id %q got the X display of the table of another pairing", pair)
		}
	}
}

func TestValidX11Env(t *testing.T) {
	ok := [][2]string{{"localhost:10.0", "/run/user/1/tuios/x11-a.auth"}}
	bad := [][2]string{
		{"", "/x"},
		{":0", "/x"},
		{"evil:10.0", "/x"},
		{"localhost:10.0", "relative"},
		{"localhost:10.0", "/x\ny"},
	}
	for _, c := range ok {
		if !validX11Env(c[0], c[1]) {
			t.Errorf("%q %q was refused", c[0], c[1])
		}
	}
	for _, c := range bad {
		if validX11Env(c[0], c[1]) {
			t.Errorf("ASSERTION: %q %q was taken", c[0], c[1])
		}
	}
	if p := LinkX11AuthPath("/run/tuios/s.sock", "../evil"); !strings.HasSuffix(p, "/x11-link.auth") {
		t.Errorf("a bad peer name gave the path %q", p)
	}
}
