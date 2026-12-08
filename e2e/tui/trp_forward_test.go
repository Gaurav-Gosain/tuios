package tuie2e

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestTRPForwardReachesAPortOnTheServer runs tuios connect --forward against
// a TRP server, with no daemon link to that machine.
//
// What it must do, and how each check could pass wrongly:
//   - A line sent to the local address comes back from a program on the
//     loopback of the server. The client machine has no [hosts] entry and no
//     ssh stand-in, so the bytes can only go over TRP, and the server logs
//     the forward.
//   - 5 MB sent and then a half-close reach the far program, which answers
//     with the count only after it reads EOF. A forward that drops the
//     half-close never gets the answer.
//   - A port where nothing listens is refused at once, with the reason.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP forwards").
func TestTRPForwardReachesAPortOnTheServer(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	trpAuthorize(t, remote, trpKey(t, base))
	srv := startTRPServer(t, remote)
	if out, err := trpCLI(t, base, nil, "connect", "--pin", srv.pin, srv.uri(""), "--call", "list-sessions"); err != nil {
		t.Fatalf("keep the pin of the server: %v: %s", err, out)
	}
	art := artifactDir(t)
	var report strings.Builder
	defer func() {
		fmt.Fprintf(&report, "--- the TRP server log\n%s", trpReadLog(srv.log))
		_ = os.WriteFile(filepath.Join(art, "trp-forward.txt"), []byte(report.String()), 0o644)
	}()

	echo := farEcho(t)
	_, addr := startTRPForward(t, base, srv.uri(""), "--forward", strconv.Itoa(echo), "--local", "0")
	fmt.Fprintf(&report, "$ tuios connect URI --forward %d --local 0\n%s\n", echo, addr)
	got := askThrough(t, addr, "hello over trp")
	fmt.Fprintf(&report, "sent %q, got %q\n", "hello over trp", got)
	if got != "far:hello over trp" {
		t.Fatalf("ASSERTION: the forward answered %q, want far:hello over trp", got)
	}
	if log := trpReadLog(srv.log); !strings.Contains(log, "a forward to port "+strconv.Itoa(echo)+" opened") {
		t.Fatalf("ASSERTION: the server did not log the forward:\n%s", log)
	}

	sink := farSink(t)
	_, saddr := startTRPForward(t, base, srv.uri(""), "--forward", strconv.Itoa(sink), "--local", "0")
	c, err := net.DialTimeout("tcp", saddr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	const n = 5 << 20
	if _, err := c.Write(make([]byte, n)); err != nil {
		t.Fatalf("write 5 MB through the forward: %v", err)
	}
	if err := c.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	reply, err := io.ReadAll(c)
	fmt.Fprintf(&report, "sent 5 MB and a half-close, got %q\n", reply)
	if want := "got " + strconv.Itoa(n); string(reply) != want {
		t.Fatalf("ASSERTION: after 5 MB and a half-close the far program said %q (%v), want %q", reply, err, want)
	}

	closed := freePort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	refused := exec.CommandContext(ctx, tuiosBin, "connect", srv.uri(""), "--forward", strconv.Itoa(closed), "--local", "0")
	refused.Dir = workDirIn(t, base)
	refused.Env = trpEnv(base)
	ownTuiosEnvGuard(t, refused.Env)
	outb, err := refused.CombinedOutput()
	out := string(outb)
	fmt.Fprintf(&report, "$ tuios connect URI --forward %d (nothing listens)\n%s\n", closed, out)
	if err == nil || !strings.Contains(out, "nothing answers on port "+strconv.Itoa(closed)) {
		t.Fatalf("ASSERTION: a forward to a closed port was not refused with the reason: %v\n%s", err, out)
	}
}

func startTRPForward(t *testing.T, base string, args ...string) (*exec.Cmd, string) {
	t.Helper()
	return startTRPForwardWith(t, base, nil, args...)
}

func startTRPForwardWith(t *testing.T, base string, extra []string, args ...string) (*exec.Cmd, string) {
	t.Helper()
	cmd := exec.Command(tuiosBin, append([]string{"connect"}, args...)...)
	cmd.Dir = workDirIn(t, base)
	cmd.Env = trpEnv(base, extra...)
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
