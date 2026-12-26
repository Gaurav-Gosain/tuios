package tuie2e

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"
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
	env, sshMark = startTRPHub(t, near, srv, pin(srv), knobs)
	return near, env, sshMark, srv
}

func startTRPHub(t *testing.T, near string, srv trpServer, pin, knobs string) (env []string, sshMark string) {
	t.Helper()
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
	if pin != "" {
		if err := os.WriteFile(filepath.Join(pins, "known_pins"), []byte(addr+" "+pin+"\n"), 0o600); err != nil {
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
	return env, sshMark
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

// TestTRPHostRunSurvivesCuts runs one command on a host linked over TRP with
// tuios run --host, and cuts the TRP connection three times while the
// command runs. The run must finish with every line of its output, in order,
// and exit 0. A cut used to end the link stream, so the run failed with
// "failed to read response: EOF". TUIOS_E2E_RUN_SECONDS sets how long the
// command runs, 12 seconds by default.
//
// How it could pass wrongly, and what holds each case:
//   - The cuts could miss the link: each cut file must be read and removed
//     by a TRP connection before the next one.
//   - The cuts could land before the command starts or after it ends: the
//     command counts in a file, and each cut waits for a count past its
//     mark, and the last cut must land before the count ends.
//   - The run could be started again after a cut: each line is numbered,
//     and the output must hold each number once, in order.
func TestTRPHostRunSurvivesCuts(t *testing.T) {
	secs := 12
	if v, err := strconv.Atoi(os.Getenv("TUIOS_E2E_RUN_SECONDS")); err == nil && v >= 8 {
		secs = v
	}
	cut := filepath.Join(t.TempDir(), "cut")
	near, env, _ := trpHostRig(t, func(s trpServer) string { return s.pin }, "trp_cut="+cut)
	waitUntil(t, "the TRP host never came up", 30*time.Second, func() (bool, string) {
		h, out := farHost(t, near, env)
		return h.Status == "up", out
	})
	count := filepath.Join(t.TempDir(), "count")
	line := "i=0; while [ $i -lt " + strconv.Itoa(secs) + " ]; do i=$((i+1)); echo line-$i; echo $i > " + count + "; sleep 1; done; echo run-done"
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := trpCLI(t, near, env, "run", "--host", "far", "--timeout", strconv.Itoa((secs+120)*1000), "--", line)
		done <- result{out, err}
	}()
	reached := func(n int) bool {
		b, err := os.ReadFile(count)
		if err != nil {
			return false
		}
		got, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		return got >= n
	}
	for i, mark := range []int{secs / 4, secs / 2, secs * 3 / 4} {
		waitUntil(t, "the command never counted to its mark", time.Duration(secs+60)*time.Second, func() (bool, string) {
			return reached(max(mark, 1)), ""
		})
		if err := os.WriteFile(cut, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "no TRP connection read cut "+strconv.Itoa(i+1), 30*time.Second, func() (bool, string) {
			_, err := os.Stat(cut)
			return err != nil, ""
		})
	}
	if reached(secs) {
		t.Fatal("the command ended before the last cut, so the cuts proved nothing")
	}
	var r result
	select {
	case r = <-done:
	case <-time.After(time.Duration(secs+120) * time.Second):
		t.Fatal("ASSERTION: the run never ended")
	}
	if r.err != nil {
		t.Fatalf("ASSERTION: the run failed across the cuts: %v\n%s", r.err, r.out)
	}
	var want strings.Builder
	for i := 1; i <= secs; i++ {
		want.WriteString("line-")
		want.WriteString(strconv.Itoa(i))
		want.WriteString("\n")
	}
	want.WriteString("run-done\n")
	if r.out != want.String() {
		t.Fatalf("ASSERTION: the run printed lines lost, repeated or out of order:\n%s", r.out)
	}
	if h, out := farHost(t, near, env); h.Drops != 0 {
		t.Fatalf("ASSERTION: the link was dialed again instead of resumed: %+v\n%s", h, out)
	}
}

// TestTRPHostLinkRefusal checks refusals during sign-in, hello and file
// transfer. An unrelated failure cannot pass: cp must give the reason and
// leave the destination empty. Only a refused file stream leaves the link up.
func TestTRPHostLinkRefusal(t *testing.T) {
	requireReal(t, "two daemons linked over TRP")
	for _, phase := range []string{"hello", "copy", "keys"} {
		t.Run(phase, func(t *testing.T) {
			r := newTRPLimitRig(t, "trp_max_daemon_conns = 4\n")
			want, reason := "unreachable", "too many connections"
			hold := 4
			switch phase {
			case "keys":
				hold = 0
				r.near = t.TempDir()
				killDaemon(t, r.near)
				trpKey(t, r.near)
				reason = "SSH keys"
			case "copy":
				want, hold = "up", 3
			}
			if hold > 0 {
				lc := r.open(t)
				for range hold {
					st, err := session.OpenStream(t.Context(), lc.c, session.StreamOpen{Family: uint32(frame.FamilyLink)}, nil)
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = st.Close() })
					_ = st.SetReadDeadline(time.Now().Add(5 * time.Second))
					f, err := frame.NewReader(st).Next()
					var reply session.ErrorMsg
					if err != nil || f.Type != frame.TypeError || reply.Decode(f.Body) != nil || reply.Code != session.CodeOK {
						t.Fatalf("could not hold a connection: %v, %v", err, reply)
					}
				}
			}
			env, mark := startTRPHub(t, r.near, r.srv, r.srv.pin, "")
			waitUntil(t, "the host did not settle as "+want, 15*time.Second, func() (bool, string) {
				h, out := farHost(t, r.near, env)
				return h.Status == want, out
			})
			listing, err := trpCLI(t, r.near, env, "hosts")
			if err != nil || want != "up" && (!strings.Contains(listing, "refused this link") || !strings.Contains(listing, reason)) {
				t.Errorf("ASSERTION: hosts lost the refusal: %v\n%s", err, listing)
			}
			src := filepath.Join(workDirIn(t, r.near), "refused.txt")
			if err := os.WriteFile(src, []byte("test"), 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, tuiosBin, "cp", "--json", src, "far:~/")
			cmd.Dir, cmd.Env = filepath.Dir(src), trpEnv(r.near, env...)
			out, err := cmd.Output()
			t.Logf("hosts:\n%s\ncp:\n%s", listing, out)
			events := cpEvents(t, cpRun{Stdout: string(out)})
			failed := eventsNamed(events, "failed")
			if ctx.Err() != nil || err == nil || len(eventsNamed(events, "waiting")) != 0 || len(failed) != 1 {
				t.Fatalf("ASSERTION: cp must stop with the refusal: %v, %v", err, ctx.Err())
			}
			message, _ := failed[0]["message"].(string)
			if failed[0]["code"] != "forbidden" || !strings.Contains(message, reason) {
				t.Errorf("ASSERTION: cp lost the refusal: %v", failed[0])
			}
			if _, err := os.Stat(filepath.Join(farHome(r.srv.base), "refused.txt")); !os.IsNotExist(err) {
				t.Errorf("ASSERTION: the destination must stay absent: %v", err)
			}
			noSSH(t, mark)
		})
	}
}
