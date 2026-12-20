package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

type hostState struct {
	Host   string `json:"host"`
	Status string `json:"status"`
	Reason string `json:"reason"`
	Detail string `json:"detail"`
	Drops  int    `json:"drops"`
}

func trpHostRig(t *testing.T, pin func(trpServer) string, knobs string) (near string, env []string, sshMark string) {
	near, env, sshMark, _ = trpHostRigServer(t, pin, knobs)
	return near, env, sshMark
}

func trpHostRigServer(t *testing.T, pin func(trpServer) string, knobs string) (near string, env []string, sshMark string, srv trpServer) {
	t.Helper()
	requireReal(t, "a near daemon linked to a far daemon over TRP")
	near = t.TempDir()
	far := remoteMachine(t)
	killDaemon(t, near)
	trpAuthorize(t, far, trpKey(t, near))
	if out, err := tuiosCLI(t, far, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	var serverEnv []string
	if knobs != "" {
		serverEnv = []string{testknob.Env + "=" + knobs}
	}
	srv = startTRPServerEnv(t, far, serverEnv)
	addr := "127.0.0.1:" + strconv.Itoa(srv.port)

	dir := filepath.Join(xdgDir(near, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := "[hosts.far]\naddr = \"nobody@127.0.0.1\"\ntransport = \"trp\"\ntrp_addr = \"" + addr + "\"\nconnect_timeout = 5\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	pins := filepath.Join(xdgDir(near, "XDG_STATE_HOME"), "tuios", "trp")
	if err := os.MkdirAll(pins, 0o700); err != nil {
		t.Fatal(err)
	}
	if p := pin(srv); p != "" {
		if err := os.WriteFile(filepath.Join(pins, "known_pins"), []byte(addr+" "+p+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	sshMark = filepath.Join(t.TempDir(), "ssh-ran")
	ssh := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\ntouch "+sshMark+"\nexit 255\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	env = []string{"TUIOS_SSH=" + ssh}
	if knobs != "" {
		env = append(env, testknob.Env+"="+knobs)
	}
	if out, err := trpCLI(t, near, env, "new", "here", "--detach"); err != nil {
		t.Fatalf("start the near daemon: %v: %s", err, out)
	}
	return near, env, sshMark, srv
}

func farHost(t *testing.T, near string, env []string) (hostState, string) {
	t.Helper()
	out, err := trpCLI(t, near, env, "hosts", "--json")
	if err != nil {
		return hostState{}, out
	}
	var res struct {
		Hosts []hostState `json:"hosts"`
	}
	if json.Unmarshal([]byte(out), &res) != nil {
		return hostState{}, out
	}
	for _, h := range res.Hosts {
		if h.Host == "far" {
			return h, out
		}
	}
	return hostState{}, out
}

func noSSH(t *testing.T, mark string) {
	t.Helper()
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("ASSERTION: the near daemon ran ssh for a host whose transport is trp")
	}
}

// TestTRPHostLinkRefusesAWrongPin links a host over TRP with a pin that is
// not the server's. The host must stay unreachable with the pin named, and
// the daemon must not try ssh in its place.
//
// How it could pass wrongly, and what holds each case:
//   - The host could be unreachable for another reason, such as a server
//     that is not running: the detail must name the pin.
//   - The link could fall back to ssh and fail there: the ssh stand-in
//     leaves a mark, and there must be none.
func TestTRPHostLinkRefusesAWrongPin(t *testing.T) {
	near, env, mark := trpHostRig(t, func(trpServer) string { return transport.PinOf([]byte("another key")).String() }, "")
	var h hostState
	waitUntil(t, "the host with a wrong pin never settled as unreachable", 30*time.Second, func() (bool, string) {
		var out string
		h, out = farHost(t, near, env)
		return h.Status == "unreachable", out
	})
	if !strings.Contains(h.Detail, "pin") {
		t.Fatalf("ASSERTION: the host is unreachable, but the detail does not name the pin: %+v", h)
	}
	if strings.Contains(strings.ToLower(h.Reason), "ssh") {
		t.Fatalf("ASSERTION: a TRP failure is reported as an ssh failure: %+v", h)
	}
	if out, _ := trpCLI(t, near, env, "ls", "--all-hosts"); strings.Contains(out, "work") {
		t.Fatalf("ASSERTION: the far session is listed through a server with a wrong pin:\n%s", out)
	}
	noSSH(t, mark)
}

// TestTRPHostLinkResumesAfterADrop cuts the TRP connection of a host link
// once. The TRP client must resume the session under the link: the link
// counts no drop, stays up, and lists the far session again.
//
// How it could pass wrongly, and what holds each case:
//   - The link could stay up on a dead control stream: the listing after the
//     cut must reach the far session.
//   - The cut could miss the link: the cut file must be gone, which only a
//     TRP connection that read it and closed does.
//   - The link could be dialed again from the start: the drop count must
//     stay 0.
//   - The link could come back over ssh: the ssh stand-in leaves a mark.
func TestTRPHostLinkResumesAfterADrop(t *testing.T) {
	cut := filepath.Join(t.TempDir(), "cut")
	near, env, mark := trpHostRig(t, func(s trpServer) string { return s.pin }, "trp_cut="+cut)
	listsWork := func(why string) {
		t.Helper()
		waitTextOf(t, why, 30*time.Second, func() string {
			out, _ := trpCLI(t, near, env, "ls", "--all-hosts")
			return out
		}, func(s string) bool { return strings.Contains(s, "work") })
	}
	waitUntil(t, "the TRP host never came up", 30*time.Second, func() (bool, string) {
		h, out := farHost(t, near, env)
		return h.Status == "up", out
	})
	if h, _ := farHost(t, near, env); h.Drops != 0 {
		t.Fatalf("the link dropped before the cut: %+v", h)
	}
	listsWork("tuios ls --all-hosts never listed the far session over TRP")

	if err := os.WriteFile(cut, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "no TRP connection read the cut file", 30*time.Second, func() (bool, string) {
		_, err := os.Stat(cut)
		return err != nil, ""
	})
	listsWork("ASSERTION: tuios ls --all-hosts did not list the far session after the cut")
	if h, out := farHost(t, near, env); h.Drops != 0 || h.Status != "up" {
		t.Fatalf("ASSERTION: the link was dialed again instead of resumed: %+v\n%s", h, out)
	}
	noSSH(t, mark)
}

// TestTRPHostConnectKeepsOnlyAProvenPin connects by name to a host that links
// over TRP and has no kept pin, first with a wrong pin and then with the
// right one. Only the pin the server proved may be kept, and a connect with
// no pin must then work.
//
// How it could pass wrongly, and what holds each case:
//   - The wrong pin could be kept and still let the right one in: the pins
//     file must not name the address after the wrong pin.
//   - The right pin could connect once without being kept: the last connect
//     gives no pin and must still list the far session.
func TestTRPHostConnectKeepsOnlyAProvenPin(t *testing.T) {
	near, env, mark, srv := trpHostRigServer(t, func(trpServer) string { return "" }, "")
	addr := "127.0.0.1:" + strconv.Itoa(srv.port)
	pins := filepath.Join(xdgDir(near, "XDG_STATE_HOME"), "tuios", "trp", "known_pins")
	wrong := transport.PinOf([]byte("another key")).String()
	if out, err := trpCLI(t, near, env, "connect", "far", "--pin", wrong, "--call", "list-sessions"); err == nil {
		t.Fatalf("ASSERTION: tuios connect far with a wrong pin worked:\n%s", out)
	}
	if b, _ := os.ReadFile(pins); strings.Contains(string(b), addr) {
		t.Fatalf("ASSERTION: a wrong pin was kept:\n%s", b)
	}
	if out, err := trpCLI(t, near, env, "connect", "far", "--pin", srv.pin, "--call", "list-sessions"); err != nil || !strings.Contains(out, "work") {
		t.Fatalf("ASSERTION: tuios connect far with the right pin did not list the far session: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(pins); !strings.Contains(string(b), addr+" "+srv.pin) {
		t.Fatalf("ASSERTION: the proven pin was not kept for %s:\n%s", addr, b)
	}
	if out, err := trpCLI(t, near, env, "connect", "far", "--call", "list-sessions"); err != nil || !strings.Contains(out, "work") {
		t.Fatalf("ASSERTION: tuios connect far with the kept pin did not list the far session: %v\n%s", err, out)
	}
	noSSH(t, mark)
}
