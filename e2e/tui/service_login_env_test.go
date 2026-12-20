package tuie2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestServiceDaemonGivesProgramsTheInteractivePath starts the daemon the
// way the service does, through a login shell with a bare PATH. The PATH
// the person sets in .bashrc is read only by an interactive shell. A
// program a pane runs by name from that PATH must start and see it.
//
// How it could pass wrongly, and what holds each case:
//   - The daemon could already have the PATH: its own environment must not
//     name the folder.
//   - The program could be found but run with the bare PATH: it writes
//     the PATH it sees, and that must name the folder.
func TestServiceDaemonGivesProgramsTheInteractivePath(t *testing.T) {
	requireReal(t, "starts a daemon through a real login shell")
	bash := needTool(t, "bash")
	base := t.TempDir()
	killDaemon(t, base)
	home := xdgDir(base, "HOME")
	rcbin := filepath.Join(home, "rcbin")
	probeOut := filepath.Join(home, "probe-path")
	files := map[string]string{
		".bash_profile": "case $- in *i*) . \"$HOME/.bashrc\";; esac\n",
		".bashrc":       "export PATH=\"$HOME/rcbin:$PATH\"\n",
		"rcbin/rcprobe": "#!/bin/sh\necho \"$PATH\" > \"$HOME/probe-path\"\n",
	}
	for rel, body := range files {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	env := slices.DeleteFunc(cliEnv(base), func(kv string) bool {
		return strings.HasPrefix(kv, "PATH=") || strings.HasPrefix(kv, "SHELL=")
	})
	env = append(env, "PATH=/usr/local/bin:/usr/bin:/bin", "SHELL="+bash)
	daemon := exec.Command(bash, "-l", "-c", "exec "+tuiosBin+" daemon --service")
	daemon.Env = env
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = daemon.Process.Kill()
		_ = daemon.Wait()
	})
	run := func(args ...string) (string, error) {
		cmd := exec.Command(tuiosBin, args...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	waitUntil(t, "the service daemon never answered", shellTimeout, func() (bool, string) {
		out, err := run("ls")
		return err == nil, out
	})
	if environ, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", daemon.Process.Pid)); err == nil && strings.Contains(string(environ), rcbin) {
		t.Fatalf("ASSERTION: the daemon already has %s in its environment, so the test proves nothing", rcbin)
	}
	if out, err := run("call", "new-session", `{"name":"svc"}`); err != nil {
		t.Fatalf("new-session: %v\n%s", err, out)
	}
	if out, err := run("new-window", "-s", "svc", "probe", "--", "rcprobe"); err != nil {
		t.Fatalf("ASSERTION: the daemon could not start a program on the interactive PATH: %v\n%s", err, out)
	}
	waitUntil(t, "the program never wrote its PATH", shellTimeout, func() (bool, string) {
		data, err := os.ReadFile(probeOut)
		return err == nil && len(data) > 0, string(data)
	})
	data, _ := os.ReadFile(probeOut)
	if !strings.Contains(string(data), rcbin) {
		t.Fatalf("ASSERTION: the program saw PATH %q, without %s", strings.TrimSpace(string(data)), rcbin)
	}
}
