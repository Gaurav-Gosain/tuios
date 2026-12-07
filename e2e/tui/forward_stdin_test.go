package tuie2e

import (
	"bufio"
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

// TestForwardStopsWhenStdinCloses checks --until-stdin-closes, which a program
// that starts tuios forward, such as guios, uses so that a forward cannot
// outlive it: the program holds the forward's stdin, and the forward stops
// when it closes, also when the program crashes.
//
// How this could fail, and what each subtest checks:
//   - open: with the flag, the forward does not start or does not serve.
//   - held: the forward stops while its stdin is still open.
//   - closed: after stdin closes, the process keeps running or its port
//     still answers.
//
// Negative control: on origin/main tuios forward has no --until-stdin-closes,
// so it exits with an unknown flag and open fails.
func TestForwardStopsWhenStdinCloses(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	env := []string{"TUIOS_SSH=" + ssh}
	killDaemon(t, remote)
	if out, err := tuiosCLI(t, remote, "new", "far", "--detach"); err != nil {
		t.Fatalf("start build's daemon: %v\n%s", err, out)
	}
	killDaemon(t, base)
	if out, err := tuiosCLIEnv(t, base, env, "new", "home", "--detach"); err != nil {
		t.Fatalf("start this machine's daemon: %v\n%s", err, out)
	}
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "up") }, "the daemon never reported build up")
	port := farEcho(t)

	cmd := exec.Command(tuiosBin, "forward", "build:"+strconv.Itoa(port), "--local", "0", "--until-stdin-closes")
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
	for _, key := range xdgKeys {
		cmd.Env = append(cmd.Env, key+"="+xdgDir(base, key))
	}
	cmd.Env = append(cmd.Env, env...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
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
	ended := make(chan error, 1)
	lines := make(chan string, 1)
	go func() {
		br := bufio.NewReader(out)
		line, _ := br.ReadString('\n')
		lines <- strings.TrimSpace(line)
		_, _ = io.Copy(io.Discard, br)
		ended <- cmd.Wait()
	}()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	stderr := func() string {
		b, _ := os.ReadFile(errs.Name())
		return string(b)
	}

	var addr string
	t.Run("open", func(t *testing.T) {
		waitUntil(t, "tuios forward prints its address", 20*time.Second, func() (bool, string) {
			select {
			case addr = <-lines:
				return true, ""
			default:
				return false, "stderr so far: " + stderr()
			}
		})
		if addr == "" {
			t.Fatalf("ASSERTION: tuios forward --until-stdin-closes printed no address; stderr %q", stderr())
		}
		if got := askThrough(t, addr, "one"); got != "far:one" {
			t.Fatalf("ASSERTION: through %s the far program answered %q, want far:one", addr, got)
		}
	})
	if addr == "" {
		t.FailNow()
	}

	t.Run("held", func(t *testing.T) {
		if got := askThrough(t, addr, "two"); got != "far:two" {
			t.Fatalf("ASSERTION: with stdin open, the second answer through %s was %q, want far:two", addr, got)
		}
		select {
		case err := <-ended:
			t.Fatalf("ASSERTION: the forward ended while its stdin was open: %v; stderr %q", err, stderr())
		default:
		}
	})

	t.Run("closed", func(t *testing.T) {
		if err := stdin.Close(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Fatalf("ASSERTION: the forward still runs 10 s after its stdin closed; stderr %q", stderr())
		}
		if c, err := net.DialTimeout("tcp", addr, 2*time.Second); err == nil {
			_ = c.Close()
			t.Fatalf("ASSERTION: %s still accepts connections after the forward ended", addr)
		}
	})
}
