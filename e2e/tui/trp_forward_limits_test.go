package tuie2e

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestTRPForwardHonoursKeyLimits checks that a key whose authorized_keys line
// turns off port forwarding cannot open a forward over TRP. sshd refuses a
// -L forward for such a key, so TRP must refuse it too.
//
// What it must do, and how each check could pass wrongly:
//   - The plain key forwards to a program on the loopback of the server and
//     gets its answer. This is the control: a refusal below comes from the
//     option, not from a broken forward.
//   - The key that tuios pair writes (command="tuios stdio-proxy --as
//     phone",restrict) is refused. restrict turns off port forwarding in sshd.
//   - A key with no-port-forwarding is refused.
//   - The server log shows no forward opened for the limited keys, so a
//     forward that reached the port fails the test even when the client
//     prints an error.
//
// It skips on a tuios without tuios connect --forward.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP forward key limits").
func TestTRPForwardHonoursKeyLimits(t *testing.T) {
	if help, _ := exec.Command(tuiosBin, "connect", "--help").CombinedOutput(); !strings.Contains(string(help), "--forward") {
		t.Skip("this tuios has no tuios connect --forward")
	}
	t.Setenv("SSH_AUTH_SOCK", "")
	remote := remoteMachine(t)
	var report strings.Builder
	defer func() {
		_ = os.WriteFile(filepath.Join(artifactDir(t), "trp-forward-limits.txt"), []byte(report.String()), 0o644)
	}()
	key := func(name, options string) string {
		base := t.TempDir()
		killDaemon(t, base)
		pub := strings.TrimSpace(trpKey(t, base))
		line := pub + " " + name
		if options != "" {
			line = options + " " + line
		}
		trpAuthorize(t, remote, line+"\n")
		fmt.Fprintf(&report, "key %s: %s\n", name, strings.Replace(line, pub, "<key>", 1))
		return base
	}
	plain := key("plain", "")
	paired := key("paired", `command="`+tuiosBin+` stdio-proxy --as phone",restrict`)
	noFwd := key("no-fwd", "no-port-forwarding")
	srv := startTRPServer(t, remote)
	echo := farEcho(t)

	_, addr := startLimitedForward(t, plain, "--pin", srv.pin, srv.uri(""), "--forward", strconv.Itoa(echo), "--local", "0")
	if got := askThrough(t, addr, "control"); got != "far:control" {
		t.Fatalf("ASSERTION: the plain key forward answered %q, want far:control", got)
	}
	fmt.Fprintf(&report, "plain: forward works\n")

	refused := func(what, base string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, tuiosBin, "connect", "--pin", srv.pin, srv.uri(""), "--forward", strconv.Itoa(echo), "--local", "0")
		cmd.Dir = workDirIn(t, base)
		cmd.Env = trpEnv(base)
		ownTuiosEnvGuard(t, cmd.Env)
		out, err := cmd.CombinedOutput()
		fmt.Fprintf(&report, "%s: exit %v\n%s\n", what, err, out)
		if err == nil || ctx.Err() != nil {
			t.Errorf("ASSERTION: %s: the forward was not refused (exit %v, timed out %v):\n%s", what, err, ctx.Err() != nil, out)
		}
	}
	before := strings.Count(trpReadLog(srv.log), "a forward to port "+strconv.Itoa(echo)+" opened")
	refused("paired key with restrict", paired)
	refused("key with no-port-forwarding", noFwd)
	after := strings.Count(trpReadLog(srv.log), "a forward to port "+strconv.Itoa(echo)+" opened")
	fmt.Fprintf(&report, "forwards the server opened for the limited keys: %d\n--- server log\n%s", after-before, trpReadLog(srv.log))
	if after != before {
		t.Fatalf("ASSERTION: the server opened %d forwards for keys that may not forward", after-before)
	}
}

// startLimitedForward runs tuios connect with args in base and returns the
// local address it prints first.
func startLimitedForward(t *testing.T, base string, args ...string) (*exec.Cmd, string) {
	t.Helper()
	cmd := exec.Command(tuiosBin, append([]string{"connect"}, args...)...)
	cmd.Dir = workDirIn(t, base)
	cmd.Env = trpEnv(base)
	ownTuiosEnvGuard(t, cmd.Env)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	errs, err := os.Create(filepath.Join(t.TempDir(), "forward.stderr"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = errs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	lines := make(chan string, 1)
	go func() {
		br := bufio.NewReader(out)
		line, _ := br.ReadString('\n')
		lines <- strings.TrimSpace(line)
		_, _ = io.Copy(io.Discard, br)
	}()
	var addr string
	waitUntil(t, "tuios connect --forward never printed its address", 20*time.Second, func() (bool, string) {
		select {
		case addr = <-lines:
			return true, ""
		default:
			b, _ := os.ReadFile(errs.Name())
			return false, "stderr so far: " + string(b)
		}
	})
	if addr == "" {
		b, _ := os.ReadFile(errs.Name())
		t.Fatalf("ASSERTION: tuios connect --forward printed no address; stderr %q", b)
	}
	return cmd, addr
}
