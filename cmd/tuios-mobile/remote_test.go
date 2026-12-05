package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestRemoteOverLink drives the phone's whole path to a daemon without a
// phone: the SSH link, listings, a peek, a pane stream and its input. It
// runs only against a computer named by TUIOS_MOBILE_PROBE_ADDR (with
// _USER and _KEYDIR, the folder of an id_ed25519 the computer takes),
// such as devhost in front of a scratch daemon:
//
//	TUIOS_MOBILE_PROBE_ADDR=127.0.0.1:2222 TUIOS_MOBILE_PROBE_USER=me \
//	TUIOS_MOBILE_PROBE_KEYDIR=/path go test -run TestRemoteOverLink -v
func TestRemoteOverLink(t *testing.T) {
	addr := os.Getenv("TUIOS_MOBILE_PROBE_ADDR")
	if addr == "" {
		t.Skip("set TUIOS_MOBILE_PROBE_ADDR to run against a computer")
	}
	dir := os.Getenv("TUIOS_MOBILE_PROBE_KEYDIR")
	signer, _, err := loadKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	begin := time.Now()
	tr, err := newLinkTransport(SSHConfig{
		Addr: addr, User: os.Getenv("TUIOS_MOBILE_PROBE_USER"), Device: "phone",
		Key: signer, KnownHost: filepath.Join(t.TempDir(), "known_host"),
	})
	if err != nil {
		t.Fatal(err)
	}
	r := newRemote(tr)
	defer r.Close()
	sessions, err := r.Sessions()
	if err != nil {
		t.Fatalf("sessions: %v (%s)", err, tr.Status())
	}
	t.Logf("%d sessions in %v: %s", len(sessions), time.Since(begin), tr.Status())
	agents, err := r.Agents()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range agents {
		t.Logf("agent %s %s/%s %s %q", a.Name, a.Session, a.Window, a.State, a.Message)
		if a.State != "needs_input" {
			continue
		}
		p, err := r.Peek(a.Session, a.Window)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("prompt %s %q actions %v answerable %v lines %d", p.Kind, p.Message, p.Actions, p.Answerable, len(p.Lines))
	}
	if len(sessions) == 0 {
		return
	}
	ws, err := r.Windows(sessions[0].Name)
	if err != nil || len(ws) == 0 {
		t.Fatalf("windows: %v", err)
	}
	ps, reply, err := r.OpenPane(sessions[0].Name, ws[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()
	t.Logf("pane %s %dx%d", reply.Window, reply.Cols, reply.Rows)
	kind, payload, err := ps.ReadFrame()
	if err != nil || kind != session.PaneFrameSnapshot {
		t.Fatalf("first frame %c %v", kind, err)
	}
	t.Logf("snapshot of %d bytes", len(payload))
	if err := ps.Input([]byte("echo phone-was-here\r")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		kind, payload, err = ps.ReadFrame()
		if err != nil {
			t.Fatal(err)
		}
		if kind == session.PaneFrameOutput && len(payload) > 8 && contains(payload[8:], "phone-was-here") {
			t.Logf("the input came back in the output")
			return
		}
	}
	t.Fatal("the input never showed in the pane")
}

func contains(b []byte, s string) bool {
	return len(b) >= len(s) && string(b) != "" && indexOf(string(b), s) >= 0
}

func indexOf(h, n string) int {
	for i := 0; i+len(n) <= len(h); i++ {
		if h[i:i+len(n)] == n {
			return i
		}
	}
	return -1
}
